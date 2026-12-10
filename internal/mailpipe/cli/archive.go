package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mrothroc/agentio"
	"github.com/mrothroc/mailpipe/pkg/graph"
	"github.com/mrothroc/mailpipe/pkg/grapharchive"
	"github.com/mrothroc/mailpipe/pkg/mailbox"
	"github.com/mrothroc/mailpipe/pkg/msauth"
	"github.com/spf13/cobra"
)

const archiveLoginHint = "mailpipe auth login --archive"

func archiveReader(ctx context.Context, deps Deps) (*grapharchive.Client, error) {
	cfg, err := routing()
	if err != nil {
		return nil, err
	}
	if cfg.Mode() != "graph" {
		return nil, &mailbox.UnsupportedError{Operation: "Online Archive preview search"}
	}
	if cfg.AccountID == "" {
		return nil, agentio.NewStaleError("archive reads require a configured immutable account", "mailpipe account bind")
	}
	if deps.ArchiveAuth == nil || deps.ArchiveGraph == nil {
		return nil, errors.New("Online Archive dependencies unavailable")
	}
	a, err := deps.ArchiveAuth()
	if err != nil {
		return nil, err
	}
	identity, ok := a.(subjectAuth)
	if !ok {
		return nil, errors.New("authenticated immutable mailbox subject is required")
	}
	subject, err := identity.Subject(ctx)
	if err != nil {
		return nil, archiveError(err)
	}
	if subject.Account().Validate() != nil || string(subject.Account().ID) != cfg.AccountID {
		return nil, mailbox.ErrAccountMismatch
	}
	return grapharchive.New(deps.ArchiveGraph(pinnedAuth{a, identity, subject}), subject)
}
func archiveError(err error) error {
	if errors.Is(err, msauth.ErrNotSignedIn) {
		return agentio.NewStaleError("Online Archive preview needs a usable sign-in with Mail.Read and User.Read.All consent (administrator consent may be required)", archiveLoginHint)
	}
	var api *graph.APIError
	if errors.As(err, &api) && (api.Status == 401 || api.Status == 403) {
		return agentio.NewStaleError("Online Archive access denied; discovery requires User.Read.All and content requires Mail.Read (administrator consent may be required)", archiveLoginHint)
	}
	return err
}
func newArchiveCommand(deps Deps) *cobra.Command {
	info := newAgentCommand("info", "Discover this account's Online Archive through the Graph preview API", cobra.NoArgs, func(cmd *cobra.Command, a *agentio.AgentIO, _ []string) error {
		c, err := archiveReader(cmd.Context(), deps)
		if err != nil {
			return err
		}
		d, err := c.Discover(cmd.Context())
		if err != nil {
			return archiveError(err)
		}
		return agentio.Tabled(a, []string{"archive_id"}, []grapharchive.Discovery{d}, func(d grapharchive.Discovery) []string { return []string{d.ArchiveID} }, func(d grapharchive.Discovery) map[string]any {
			return map[string]any{"archive_id": d.ArchiveID, "preview": true, "read_only": true}
		})
	})
	search := newAgentCommand("search <text> [text...]", "Search full Online Archive message text for any literal term (preview; read-only)", cobra.MinimumNArgs(1), func(cmd *cobra.Command, a *agentio.AgentIO, args []string) error {
		maxPages, _ := cmd.Flags().GetInt("max-pages")
		maxMatches, _ := cmd.Flags().GetInt("max-matches")
		if maxPages < 1 || maxPages > 100000 || maxMatches < 1 || maxMatches > 10000 {
			return agentio.NewUsageError("max-pages must be 1..100000 and max-matches 1..10000", cmd.CommandPath()+" --help")
		}
		for _, term := range args {
			if strings.TrimSpace(term) == "" {
				return agentio.NewUsageError("search terms cannot be empty", cmd.CommandPath()+" --help")
			}
		}
		c, err := archiveReader(cmd.Context(), deps)
		if err != nil {
			return err
		}
		indexed, _ := cmd.Flags().GetBool("indexed")
		search := c.Search
		mode := "full-text enumeration"
		if indexed {
			search = c.SearchIndexed
			mode = "Microsoft index candidates with full-text verification"
		}
		scope := "including hidden/nested folders"
		if indexed {
			scope = "archive mailbox message collection; index coverage is not an exhaustive inventory"
		}
		fmt.Fprintf(a.Stderr(), "[archive] Reading %s (%s); no attachment-content search or mailbox changes.\n", mode, scope)
		r, err := search(cmd.Context(), args, grapharchive.Limits{Pages: maxPages, Matches: maxMatches})
		if err != nil {
			return archiveError(err)
		}
		fmt.Fprintf(a.Stderr(), "[archive] Completed %s: folders=%d messages=%d pages=%d matches=%d; not a point-in-time snapshot.\n", mode, r.Folders, r.Messages, r.Pages, len(r.Matches))
		return archiveMessages(a, r.Matches, false)
	})
	search.Flags().Bool("indexed", false, "use Microsoft keyword-index candidates; fails at the service result cap; not an exhaustive inventory")
	search.Flags().Int("max-pages", 10000, "maximum collection pages; exceeding it fails as incomplete")
	search.Flags().Int("max-matches", 1000, "maximum matches; exceeding it fails as incomplete")
	show := newAgentCommand("show <archive-id> <folder-id> <message-id>", "Read one exact archive search result (preview; no Inbox message number)", cobra.ExactArgs(3), func(cmd *cobra.Command, a *agentio.AgentIO, args []string) error {
		c, err := archiveReader(cmd.Context(), deps)
		if err != nil {
			return err
		}
		m, err := c.Show(cmd.Context(), args[0], args[1], args[2])
		if err != nil {
			return archiveError(err)
		}
		return archiveMessages(a, []grapharchive.Message{m}, true)
	})
	return newGroup("archive", "Read-only Online Archive discovery, search and message reads (Graph beta preview; separate from sync/plans)", info, search, show)
}
func archiveMessages(a *agentio.AgentIO, ms []grapharchive.Message, body bool) error {
	header := []string{"archive_id", "folder_id", "message_id", "received", "sender", "subject"}
	if body {
		header = append(header, "body")
	}
	return agentio.Tabled(a, header, ms, func(m grapharchive.Message) []string {
		row := []string{m.ArchiveID, m.FolderID, m.ID, m.Received, oneLine(m.Sender), oneLine(m.Subject)}
		if body {
			row = append(row, oneLine(m.Text))
		}
		return row
	}, func(m grapharchive.Message) map[string]any {
		row := map[string]any{"archive_id": m.ArchiveID, "folder_id": m.FolderID, "folder": m.Folder, "message_id": m.ID, "received": m.Received, "sender": m.Sender, "sender_name": m.SenderName, "recipients": m.Recipients, "subject": m.Subject, "internet_message_id": m.InternetMessageID, "has_attachments": m.HasAttachments, "preview_api": true}
		if body {
			row["body"] = m.Text
		}
		return row
	})
}
