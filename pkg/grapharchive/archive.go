// Package grapharchive provides read-only preview discovery and full-text search
// of Exchange Online Archive mailboxes, separate from the actionable mail mirror.
package grapharchive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode"

	"github.com/mrothroc/mailpipe/pkg/msauth"
)

// Getter must use the Graph beta endpoint, origin-validated redirects/paging,
// bounded responses and tokens pinned to the authenticated subject passed to New.
type Getter interface {
	Get(context.Context, string, url.Values, any) error
}

// ErrNoArchive means discovery succeeded but reported no archive mailbox.
var ErrNoArchive = errors.New("no Online Archive mailbox reported for the authenticated account")

// Client exposes only archive reads. It never accepts an arbitrary mailbox target.
type Client struct {
	g       Getter
	subject msauth.Subject
}

// New constructs a reader for an authenticated immutable subject.
func New(g Getter, subject msauth.Subject) (*Client, error) {
	if g == nil || subject.Account().Validate() != nil {
		return nil, errors.New("archive: authenticated immutable subject and Graph transport required")
	}
	return &Client{g: g, subject: subject}, nil
}

// Discovery is the archive identity returned by Exchange settings, never guessed.
type Discovery struct {
	PrimaryID string `json:"primaryMailboxId"`
	ArchiveID string `json:"inPlaceArchiveMailboxId"`
}

func validID(s string) bool {
	return strings.TrimSpace(s) != "" && strings.TrimSpace(s) == s && s != "." && s != ".." && strings.IndexFunc(s, unicode.IsControl) < 0
}

// Discover reads Exchange settings for the pinned user, not an input address.
func (c *Client) Discover(ctx context.Context) (Discovery, error) {
	var d Discovery
	if err := c.g.Get(ctx, "/users/"+url.PathEscape(c.subject.ObjectID)+"/settings/exchange", nil, &d); err != nil {
		return d, fmt.Errorf("discover Online Archive: %w", err)
	}
	if d.ArchiveID == "" {
		return d, ErrNoArchive
	}
	if !validID(d.ArchiveID) || d.ArchiveID == d.PrimaryID {
		return Discovery{}, errors.New("archive: invalid archive identity in discovery response")
	}
	return d, nil
}
func archivePath(id string) string { return "/users/" + url.PathEscape(id) + "/mailFolders" }

type address struct {
	Email struct {
		Name    string `json:"name"`
		Address string `json:"address"`
	} `json:"emailAddress"`
}
type body struct {
	ContentType string  `json:"contentType"`
	Content     *string `json:"content"`
}
type wireMessage struct {
	ID             string    `json:"id"`
	ParentID       string    `json:"parentFolderId"`
	Subject        string    `json:"subject"`
	Received       string    `json:"receivedDateTime"`
	From           address   `json:"from"`
	Sender         address   `json:"sender"`
	To             []address `json:"toRecipients"`
	MessageID      string    `json:"internetMessageId"`
	HasAttachments bool      `json:"hasAttachments"`
	Body           *body     `json:"body"`
}

// Message is an archive-scoped read result, with no mirror-local message number.
type Message struct {
	ArchiveID         string   `json:"archive_id"`
	FolderID          string   `json:"folder_id"`
	Folder            string   `json:"folder"`
	ID                string   `json:"message_id"`
	Received          string   `json:"received"`
	Sender            string   `json:"sender"`
	SenderName        string   `json:"sender_name"`
	Recipients        []string `json:"recipients"`
	Subject           string   `json:"subject"`
	InternetMessageID string   `json:"internet_message_id"`
	HasAttachments    bool     `json:"has_attachments"`
	Text              string   `json:"body"`
}

func message(w wireMessage, archive, folder, name string) (Message, error) {
	if !validID(w.ID) || w.Body == nil || w.Body.Content == nil || w.Body.ContentType != "text" {
		return Message{}, errors.New("archive: missing message identity or complete text body; search incomplete")
	}
	sender := w.From.Email
	if sender.Address == "" {
		sender = w.Sender.Email
	}
	m := Message{ArchiveID: archive, FolderID: folder, Folder: name, ID: w.ID, Received: w.Received, Sender: sender.Address, SenderName: sender.Name, Subject: w.Subject, InternetMessageID: w.MessageID, HasAttachments: w.HasAttachments, Text: *w.Body.Content, Recipients: []string{}}
	for _, r := range w.To {
		m.Recipients = append(m.Recipients, r.Email.Address)
	}
	return m, nil
}

const selectMessage = "id,parentFolderId,subject,receivedDateTime,from,sender,toRecipients,internetMessageId,hasAttachments,body"

// Show freshly verifies discovery and reads an exact archive/folder/message tuple.
func (c *Client) Show(ctx context.Context, archive, folder, id string) (Message, error) {
	if !validID(archive) || !validID(folder) || !validID(id) {
		return Message{}, errors.New("archive: valid archive, folder and message IDs required")
	}
	d, err := c.Discover(ctx)
	if err != nil {
		return Message{}, err
	}
	if archive != d.ArchiveID {
		return Message{}, errors.New("archive: selected archive differs from current account discovery")
	}
	var w wireMessage
	err = c.g.Get(ctx, archivePath(d.ArchiveID)+"/"+url.PathEscape(folder)+"/messages/"+url.PathEscape(id), url.Values{"$select": {selectMessage}}, &w)
	if err != nil {
		return Message{}, err
	}
	if w.ID != id {
		return Message{}, errors.New("archive: returned message identity differs from requested identity")
	}
	return message(w, d.ArchiveID, folder, "")
}

// Limits are safety bounds, not pagination truncation. Hitting either is an error.
type Limits struct{ Pages, Matches int }

// Result is returned only after all discovered folders and pages were read.
// This is an enumeration, not a transactionally consistent mailbox snapshot.
type Result struct {
	Matches                  []Message
	Folders, Messages, Pages int
}
type folder struct {
	ID       string `json:"id"`
	Name     string `json:"displayName"`
	Children *int   `json:"childFolderCount"`
}
type page[T any] struct {
	Value *[]T   `json:"value"`
	Next  string `json:"@odata.nextLink"`
}
type walk struct {
	g          Getter
	max, pages int
	seen       map[string]bool
}

func pages[T any](ctx context.Context, w *walk, path string, q url.Values, fn func(T) error) error {
	for path != "" {
		if err := ctx.Err(); err != nil {
			return err
		}
		key := path + "?" + q.Encode()
		if w.seen[key] {
			return errors.New("archive: repeated pagination link; search incomplete")
		}
		w.seen[key] = true
		if w.pages >= w.max {
			return errors.New("archive: page limit reached; search incomplete (increase --max-pages)")
		}
		w.pages++
		var p page[T]
		if err := w.g.Get(ctx, path, q, &p); err != nil {
			return err
		}
		if p.Value == nil {
			return errors.New("archive: missing collection value; search incomplete")
		}
		for _, v := range *p.Value {
			if err := fn(v); err != nil {
				return err
			}
		}
		path, q = p.Next, nil
	}
	return nil
}

// Search performs case-insensitive literal OR matching in sender, recipients,
// subject and full text bodies. Terms never become OData/KQL expressions.
// Every folder (including hidden children) is enumerated; attachment contents
// are not searched. Any failure discards collected matches.
func (c *Client) Search(ctx context.Context, terms []string, limit Limits) (Result, error) {
	return c.search(ctx, terms, limit, false)
}

// SearchIndexed uses Microsoft's keyword index to select candidates from the archive
// mailbox's message collection, then applies the same full-text literal matcher. Index coverage
// is not an exhaustive inventory. Reaching the service's result cap is an error.
func (c *Client) SearchIndexed(ctx context.Context, terms []string, limit Limits) (Result, error) {
	return c.search(ctx, terms, limit, true)
}
func (c *Client) search(ctx context.Context, terms []string, limit Limits, indexed bool) (Result, error) {
	if len(terms) == 0 || limit.Pages <= 0 || limit.Matches <= 0 {
		return Result{}, errors.New("archive: terms and positive limits required")
	}
	needles := make([]string, len(terms))
	for i, t := range terms {
		if strings.TrimSpace(t) == "" {
			return Result{}, errors.New("archive: empty search term")
		}
		needles[i] = strings.ToLower(t)
	}
	d, err := c.Discover(ctx)
	if err != nil {
		return Result{}, err
	}
	w := &walk{g: c.g, max: limit.Pages, seen: map[string]bool{}}
	base := archivePath(d.ArchiveID)
	var folders []folder
	seenFolders := map[string]folder{}
	add := func(f folder) error {
		if !validID(f.ID) || f.Children == nil || *f.Children < 0 {
			return errors.New("archive: incomplete folder metadata; search incomplete")
		}
		if prior, exists := seenFolders[f.ID]; exists {
			if prior.Name != f.Name || *prior.Children != *f.Children {
				return errors.New("archive: conflicting repeated folder metadata; search incomplete")
			}
			// Root and child listings can overlap. Queue the same identity once;
			// this also bounds traversal when an alias links back to a parent.
			return nil
		}
		seenFolders[f.ID] = f
		folders = append(folders, f)
		if len(folders) > limit.Pages*100 {
			return errors.New("archive: folder limit reached; search incomplete")
		}
		return nil
	}
	fq := url.Values{"includeHiddenFolders": {"true"}, "$select": {"id,displayName,childFolderCount"}, "$top": {"100"}}
	if indexed {
		zero := 0
		folders = []folder{{Children: &zero}}
	} else if err := pages(ctx, w, base, fq, add); err != nil {
		return Result{}, err
	}
	candidateFolders := map[string]bool{}
	r := Result{Matches: []Message{}}
	for i := 0; i < len(folders); i++ {
		f := folders[i]
		fp := base + "/" + url.PathEscape(f.ID)
		if indexed {
			fp = "/users/" + url.PathEscape(d.ArchiveID)
		}
		if *f.Children > 0 {
			if err := pages(ctx, w, fp+"/childFolders", fq, add); err != nil {
				return Result{}, err
			}
		}
		seenMessages := map[string]bool{}
		queries := []string{""}
		if indexed {
			queries = terms
		}
		for _, term := range queries {
			q := url.Values{"$select": {selectMessage}, "$top": {"50"}}
			if indexed {
				encoded, _ := json.Marshal(term)
				q.Set("$search", string(encoded))
			}
			returned := 0
			seenQuery := map[string]bool{}
			err := pages(ctx, w, fp+"/messages", q, func(w wireMessage) error {
				returned++
				if indexed && returned >= 1000 {
					return errors.New("archive: indexed query reached Microsoft's 1,000-result cap; search incomplete (narrow terms or omit --indexed)")
				}
				folderID := f.ID
				if indexed {
					if !validID(w.ParentID) {
						return errors.New("archive: missing indexed message parent folder; search incomplete")
					}
					folderID = w.ParentID
				}
				m, err := message(w, d.ArchiveID, folderID, f.Name)
				if err != nil {
					return err
				}
				if seenQuery[m.ID] {
					return errors.New("archive: repeated message in query; search incomplete")
				}
				seenQuery[m.ID] = true
				if seenMessages[m.ID] {
					return nil
				}
				seenMessages[m.ID] = true
				candidateFolders[m.FolderID] = true
				r.Messages++
				hay := strings.ToLower(strings.Join([]string{m.Sender, m.SenderName, strings.Join(m.Recipients, " "), m.Subject, m.Text}, "\n"))
				for _, n := range needles {
					if strings.Contains(hay, n) {
						if len(r.Matches) >= limit.Matches {
							return errors.New("archive: match limit reached; search incomplete (increase --max-matches)")
						}
						// Search returns metadata only; full bodies are read explicitly by Show.
						m.Text = ""
						r.Matches = append(r.Matches, m)
						break
					}
				}
				return nil
			})
			if err != nil {
				return Result{}, err
			}
		}
		r.Folders++
	}
	if indexed {
		r.Folders = len(candidateFolders)
	}
	r.Pages = w.pages
	return r, nil
}
