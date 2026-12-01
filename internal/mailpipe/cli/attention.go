package cli

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/mrothroc/agentio"
	"github.com/mrothroc/mailpipe/internal/mailpipe/config"
	"github.com/mrothroc/mailpipe/pkg/attention"
	"github.com/mrothroc/mailpipe/pkg/store"
	"github.com/spf13/cobra"
)

func (s *commandStore) attentionItems(ctx context.Context) ([]attention.Item, error) {
	if s.bound == nil {
		return nil, nil
	}
	return s.bound.AttentionItems(ctx)
}
func attentionOrder(items []attention.Item, now time.Time) {
	rank := func(i attention.Item) int {
		if i.Overdue(now) {
			return 0
		}
		if i.Deadline == "" {
			return 1
		}
		return 2
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if rank(a) != rank(b) {
			return rank(a) < rank(b)
		}
		if a.Deadline != b.Deadline {
			return a.Deadline < b.Deadline
		}
		return a.ID < b.ID
	})
}
func attentionTable(agent *agentio.AgentIO, items []attention.Item) error {
	return agentio.Tabled(agent, []string{"id", "n", "state", "overdue", "deadline", "subject", "reason", "requested_action", "uncertainty"}, items,
		func(i attention.Item) []string {
			return []string{strconv.FormatInt(i.ID, 10), strconv.FormatInt(i.N, 10), i.State, strconv.FormatBool(i.Overdue(time.Now())), i.DeadlineText, oneLine(i.Subject), oneLine(i.Reason), oneLine(i.RequestedAction), oneLine(i.Uncertainty)}
		},
		func(i attention.Item) map[string]any {
			data := map[string]any{"id": i.ID, "n": i.N, "source": i.Source, "state": i.State, "overdue": i.Overdue(time.Now()), "key": i.Key, "reason": i.Reason, "requested_action": i.RequestedAction, "evidence": i.Evidence, "deadline_text": i.DeadlineText, "deadline": i.Deadline, "uncertainty": i.Uncertainty, "subject": i.Subject, "sender": i.Sender, "available": i.Available, "snoozed_until": i.SnoozedUntil, "created_at": i.CreatedAt, "updated_at": i.UpdatedAt}
			return data
		})
}

// attentionCoverage describes all pending messages for explicitly enabled
// attention stages; a clean queue must never imply assessment completed.
func attentionCoverage(ctx context.Context, s *commandStore, c config.Stages, targets map[int64]bool) (int, int, error) {
	configured, pending := 0, map[int64]bool{}
	for _, d := range c.Stages {
		if d.Type != "attention" && !d.Attention {
			continue
		}
		configured++
		filter := store.Filter{Folder: "inbox"}
		if targets != nil {
			filter.Folder = ""
		}
		ms, e := s.pendingAttention(ctx, filter, d.Name)
		if e != nil {
			return 0, 0, e
		}
		for _, m := range ms {
			if targets == nil || targets[m.N] {
				pending[m.N] = true
			}
		}
	}
	return configured, len(pending), nil
}
func requireAttentionCoverage(ctx context.Context, s *commandStore, c config.Stages, targets map[int64]bool) error {
	_, n, e := attentionCoverage(ctx, s, c, targets)
	if e != nil {
		return e
	}
	if n > 0 {
		return agentio.NewStaleError(fmt.Sprintf("attention assessment incomplete: %d unassessed messages in action scope", n), "mailpipe attention list")
	}
	return nil
}
func reportAttention(ctx context.Context, s *commandStore, agent *agentio.AgentIO, c config.Stages) error {
	items, e := s.attentionItems(ctx)
	if e != nil {
		return e
	}
	visible, unresolved := 0, 0
	for _, i := range items {
		if attention.Unresolved(i.State) {
			unresolved++
		}
		if i.Visible(time.Now()) {
			visible++
		}
	}
	configured, pending, e := attentionCoverage(ctx, s, c, nil)
	if e != nil {
		return e
	}
	if unresolved > 0 || configured > 0 {
		fmt.Fprintf(agent.Stderr(), "[hint] needs your attention: %d visible, %d unresolved; %d unassessed Inbox messages. Try: mailpipe attention list\n", visible, unresolved, pending)
	}
	if configured == 0 {
		fmt.Fprintln(agent.Stderr(), "[hint] automatic attention detection is not configured; a clear queue does not establish complete assessment")
	}
	return nil
}
func newAttentionCommand(deps Deps) *cobra.Command {
	list := newAgentCommand("list", "List unresolved consequential mail across folders, independently of scan dates", cobra.NoArgs, func(cmd *cobra.Command, agent *agentio.AgentIO, _ []string) error {
		s, e := openStore(cmd, deps)
		if e != nil {
			return e
		}
		defer s.Close()
		items, e := s.attentionItems(cmd.Context())
		if e != nil {
			return e
		}
		all, _ := cmd.Flags().GetBool("all")
		out := []attention.Item{}
		for _, i := range items {
			if all || i.Visible(time.Now()) {
				out = append(out, i)
			}
		}
		attentionOrder(out, time.Now())
		c, e := config.LoadStages(config.DefaultStagesPath())
		if e != nil && !errors.Is(e, config.ErrNotConfigured) {
			return stagesError(e)
		}
		if e = reportAttention(cmd.Context(), s, agent, c); e != nil {
			return e
		}
		return attentionTable(agent, out)
	})
	list.Flags().Bool("all", false, "include resolved, dismissed and currently snoozed items")
	show := newAgentCommand("show <id>", "Show an attention item and its observation/owner audit history", cobra.ExactArgs(1), func(cmd *cobra.Command, agent *agentio.AgentIO, args []string) error {
		id, e := parseAttentionID(args[0])
		if e != nil {
			return e
		}
		s, e := openStore(cmd, deps)
		if e != nil {
			return e
		}
		defer s.Close()
		items, e := s.attentionItems(cmd.Context())
		if e != nil {
			return e
		}
		for _, i := range items {
			if i.ID == id {
				h, e := s.bound.AttentionHistory(cmd.Context(), id)
				if e != nil {
					return e
				}
				return agentio.Tabled(agent, []string{"id", "n", "state", "evidence", "history"}, []attention.Item{i}, func(i attention.Item) []string {
					return []string{strconv.FormatInt(id, 10), strconv.FormatInt(i.N, 10), i.State, oneLine(i.Evidence), fmt.Sprint(h)}
				}, func(i attention.Item) map[string]any { return map[string]any{"item": i, "history": h} })
			}
		}
		return agentio.NewUsageError("attention item not found in this account", "mailpipe attention list --all")
	})
	commands := []*cobra.Command{list, show}
	for _, d := range []struct{ command, state, help string }{{"acknowledge", "acknowledged", "Mark seen while retaining unresolved protection"}, {"snooze", "snoozed", "Defer reminders while retaining deletion protection"}, {"resolve", "resolved", "Record completion and release attention protection"}, {"dismiss", "dismissed", "Record that this finding does not require action"}, {"reopen", "open", "Explicitly reopen a prior owner decision"}} {
		d := d
		cmd := newAgentCommand(d.command+" <id>", d.help, cobra.ExactArgs(1), func(cmd *cobra.Command, agent *agentio.AgentIO, args []string) error {
			id, e := parseAttentionID(args[0])
			if e != nil {
				return e
			}
			note, _ := cmd.Flags().GetString("reason")
			until, _ := cmd.Flags().GetString("until")
			if e = attention.ValidateDecision(d.state, note, until, time.Now()); e != nil {
				return agentio.NewUsageError(e.Error(), cmd.CommandPath()+" --help")
			}
			s, e := openStore(cmd, deps)
			if e != nil {
				return e
			}
			defer s.Close()
			if s.bound == nil {
				return agentio.NewStaleError("attention owner decisions require an account-bound mirror", "mailpipe account show")
			}
			if e = s.bound.DecideAttention(cmd.Context(), id, d.state, note, until, time.Now()); e != nil {
				return e
			}
			items, e := s.attentionItems(cmd.Context())
			if e != nil {
				return e
			}
			for _, i := range items {
				if i.ID == id {
					return attentionTable(agent, []attention.Item{i})
				}
			}
			return fmt.Errorf("attention item disappeared")
		})
		cmd.Flags().String("reason", "", "owner's reason for this explicit decision (required)")
		if d.state == "snoozed" {
			cmd.Flags().String("until", "", "future RFC3339 reminder time, including timezone (required)")
		}
		commands = append(commands, cmd)
	}
	return newGroup("attention", "Review consequential mail and record explicit owner decisions; classifier output cannot resolve items", commands...)
}
func parseAttentionID(s string) (int64, error) {
	id, e := strconv.ParseInt(s, 10, 64)
	if e != nil || id < 1 {
		return 0, agentio.NewUsageError("attention id must be a positive integer", "mailpipe attention list")
	}
	return id, nil
}
func attentionSenders(items []attention.Item) map[string]bool {
	out := map[string]bool{}
	for _, i := range items {
		if attention.Unresolved(i.State) {
			out[strings.ToLower(strings.TrimSpace(i.Sender))] = true
		}
	}
	return out
}

func protectsSender(sender string, protected map[string]bool) bool {
	sender = strings.ToLower(strings.TrimSpace(sender))
	if protected[sender] {
		return true
	}
	if strings.HasPrefix(sender, "@") {
		for address := range protected {
			if strings.HasSuffix(address, sender) {
				return true
			}
		}
	}
	return false
}

func (s *commandStore) pendingAttention(ctx context.Context, f store.Filter, name string) ([]store.Message, error) {
	if s.bound == nil {
		return s.legacy.Pending(ctx, f, name)
	}
	ms, e := s.bound.PendingAttention(ctx, s.filter(f), name)
	return s.views(ms), e
}
