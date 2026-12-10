package grapharchive_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/mrothroc/mailpipe/pkg/grapharchive"
	"github.com/mrothroc/mailpipe/pkg/msauth"
)

type getter func(context.Context, string, url.Values, any) error

func (g getter) Get(ctx context.Context, p string, q url.Values, v any) error { return g(ctx, p, q, v) }
func decode(v any, s string) error                                            { return json.Unmarshal([]byte(s), v) }

var subject = msauth.Subject{TenantID: "22222222-2222-4222-8222-222222222222", ObjectID: "33333333-3333-4333-8333-333333333333"}

func TestSearchTraversesHiddenNestedFoldersAndAllPagesMatchesFullBody(t *testing.T) {
	var paths []string
	g := getter(func(ctx context.Context, p string, q url.Values, v any) error {
		paths = append(paths, p)
		switch {
		case strings.HasSuffix(p, "/settings/exchange"):
			return decode(v, `{"primaryMailboxId":"MBX:primary@example.org","inPlaceArchiveMailboxId":"MBX:archive@example.org"}`)
		case strings.HasSuffix(p, "/mailFolders"):
			if q.Get("includeHiddenFolders") != "true" {
				t.Fatal("hidden folders omitted")
			}
			return decode(v, `{"value":[{"id":"f1","displayName":"Old mail","childFolderCount":1}]}`)
		case strings.HasSuffix(p, "/f1/childFolders"):
			return decode(v, `{"value":[{"id":"f2","displayName":"Nested","childFolderCount":0}]}`)
		case strings.HasSuffix(p, "/f1/messages"):
			return decode(v, `{"value":[{"id":"m1","subject":"Unrelated","body":{"contentType":"text","content":"nothing"}}],"@odata.nextLink":"https://graph.microsoft.com/beta/next"}`)
		case p == "https://graph.microsoft.com/beta/next":
			if len(q) != 0 {
				t.Fatal("modified opaque next link")
			}
			return decode(v, `{"value":[{"id":"m2","subject":"Account","body":{"contentType":"text","content":"reference NEEDLE deep in the body"}}]}`)
		case strings.HasSuffix(p, "/f2/messages"):
			return decode(v, `{"value":[{"id":"m3","subject":"Other term","from":{"emailAddress":{"address":"sender@example.org"}},"body":{"contentType":"text","content":"alternate"}}]}`)
		default:
			t.Fatalf("unexpected request %s", p)
			return nil
		}
	})
	c, err := grapharchive.New(g, subject)
	if err != nil {
		t.Fatal(err)
	}
	r, err := c.Search(context.Background(), []string{"needle", "alternate"}, grapharchive.Limits{Pages: 20, Matches: 10})
	if err != nil || len(r.Matches) != 2 || r.Messages != 3 || r.Folders != 2 {
		t.Fatalf("result=%+v err=%v paths=%v", r, err, paths)
	}
	if r.Matches[0].FolderID != "f1" || r.Matches[1].FolderID != "f2" || r.Matches[0].ArchiveID != "MBX:archive@example.org" {
		t.Fatalf("lost archive scope: %+v", r)
	}
}

func TestSearchNeverReturnsPartialSuccess(t *testing.T) {
	for _, mode := range []string{"error", "cycle", "limit", "missing-body", "missing-value", "matches"} {
		t.Run(mode, func(t *testing.T) {
			g := getter(func(_ context.Context, p string, _ url.Values, v any) error {
				if strings.HasSuffix(p, "/settings/exchange") {
					return decode(v, `{"inPlaceArchiveMailboxId":"MBX:archive@example.org"}`)
				}
				if strings.HasSuffix(p, "/mailFolders") {
					return decode(v, `{"value":[{"id":"f","childFolderCount":0}]}`)
				}
				switch mode {
				case "error":
					return errors.New("read failed")
				case "missing-body":
					return decode(v, `{"value":[{"id":"m","subject":"needle"}]}`)
				case "missing-value":
					return decode(v, `{}`)
				case "matches":
					return decode(v, `{"value":[{"id":"m1","subject":"needle","body":{"contentType":"text","content":""}},{"id":"m2","subject":"needle","body":{"contentType":"text","content":""}}]}`)
				default:
					return decode(v, `{"value":[],"@odata.nextLink":"https://graph.microsoft.com/beta/loop"}`)
				}
			})
			c, _ := grapharchive.New(g, subject)
			pages := 10
			if mode == "limit" {
				pages = 2
			}
			r, err := c.Search(context.Background(), []string{"needle"}, grapharchive.Limits{Pages: pages, Matches: 1})
			if err == nil || len(r.Matches) != 0 {
				t.Fatalf("partial success: %+v %v", r, err)
			}
		})
	}
}

func TestAbsentArchiveAndInvalidInputs(t *testing.T) {
	calls := 0
	g := getter(func(_ context.Context, _ string, _ url.Values, v any) error {
		calls++
		return decode(v, `{"primaryMailboxId":"MBX:primary@example.org"}`)
	})
	c, _ := grapharchive.New(g, subject)
	if _, err := c.Discover(context.Background()); !errors.Is(err, grapharchive.ErrNoArchive) {
		t.Fatal(err)
	}
	calls = 0
	if _, err := c.Search(context.Background(), []string{" "}, grapharchive.Limits{Pages: 10, Matches: 10}); err == nil || calls != 0 {
		t.Fatalf("bad input sent: %v calls=%d", err, calls)
	}
	if _, err := grapharchive.New(g, msauth.Subject{}); err == nil {
		t.Fatal("invalid subject accepted")
	}
}

func TestShowChecksDiscoveredArchiveAndExactMessage(t *testing.T) {
	g := getter(func(_ context.Context, p string, q url.Values, v any) error {
		if strings.HasSuffix(p, "/settings/exchange") {
			return decode(v, `{"inPlaceArchiveMailboxId":"MBX:archive@example.org"}`)
		}
		if !strings.Contains(p, "/users/MBX:archive@example.org/mailFolders/f/messages/m") {
			t.Fatalf("unexpected scope %s", p)
		}
		return decode(v, `{"id":"different","body":{"contentType":"text","content":"private body"}}`)
	})
	c, _ := grapharchive.New(g, subject)
	if _, err := c.Show(context.Background(), "MBX:other@example.org", "f", "m"); err == nil {
		t.Fatal("wrong archive accepted")
	}
	if _, err := c.Show(context.Background(), "MBX:archive@example.org", "f", "m"); err == nil {
		t.Fatal("wrong message accepted")
	}
}

func TestSearchDeduplicatesOverlappingFolderListings(t *testing.T) {
	reads := map[string]int{}
	g := getter(func(_ context.Context, p string, _ url.Values, v any) error {
		switch {
		case strings.HasSuffix(p, "/settings/exchange"):
			return decode(v, `{"inPlaceArchiveMailboxId":"MBX:archive@example.org"}`)
		case strings.HasSuffix(p, "/mailFolders"):
			return decode(v, `{"value":[{"id":"parent","displayName":"Old mail","childFolderCount":1},{"id":"child","displayName":"Records","childFolderCount":0}]}`)
		case strings.HasSuffix(p, "/parent/childFolders"):
			return decode(v, `{"value":[{"id":"child","displayName":"Records","childFolderCount":0}]}`)
		case strings.HasSuffix(p, "/messages"):
			reads[p]++
			return decode(v, `{"value":[{"id":"m","subject":"needle","body":{"contentType":"text","content":"account record"}}]}`)
		default:
			t.Fatalf("unexpected request %s", p)
			return nil
		}
	})
	c, _ := grapharchive.New(g, subject)
	r, err := c.Search(context.Background(), []string{"needle"}, grapharchive.Limits{Pages: 20, Matches: 10})
	if err != nil || r.Folders != 2 || r.Messages != 2 || len(r.Matches) != 2 {
		t.Fatalf("result=%+v err=%v", r, err)
	}
	for path, count := range reads {
		if count != 1 {
			t.Fatalf("folder read repeatedly: %s %d", path, count)
		}
	}
}

func TestIndexedSearchUsesServerCandidatesAndDeduplicatesTerms(t *testing.T) {
	queries := []string{}
	g := getter(func(_ context.Context, p string, q url.Values, v any) error {
		if strings.HasSuffix(p, "/settings/exchange") {
			return decode(v, `{"inPlaceArchiveMailboxId":"MBX:archive@example.org"}`)
		}
		if strings.HasSuffix(p, "/mailFolders") {
			t.Fatal("indexed search enumerated folders instead of the mailbox message collection")
		}
		if !strings.HasSuffix(p, "/messages") || strings.Contains(p, "/mailFolders/") {
			t.Fatalf("unexpected indexed scope %s", p)
		}
		queries = append(queries, q.Get("$search"))
		return decode(v, `{"value":[{"id":"m","parentFolderId":"f","subject":"Account","body":{"contentType":"text","content":"needle alternate"}}]}`)
	})
	c, _ := grapharchive.New(g, subject)
	r, err := c.SearchIndexed(context.Background(), []string{"needle", "alternate"}, grapharchive.Limits{Pages: 20, Matches: 10})
	if err != nil || len(r.Matches) != 1 || r.Messages != 1 || len(queries) != 2 || queries[0] != `"needle"` || queries[1] != `"alternate"` {
		t.Fatalf("result=%+v queries=%v err=%v", r, queries, err)
	}
}

func TestIndexedSearchRejectsServerResultCap(t *testing.T) {
	g := getter(func(_ context.Context, p string, _ url.Values, v any) error {
		if strings.HasSuffix(p, "/settings/exchange") {
			return decode(v, `{"inPlaceArchiveMailboxId":"MBX:archive@example.org"}`)
		}
		if strings.HasSuffix(p, "/mailFolders") {
			t.Fatal("indexed search enumerated folders instead of the mailbox message collection")
		}
		if !strings.HasSuffix(p, "/messages") || strings.Contains(p, "/mailFolders/") {
			t.Fatalf("unexpected indexed scope %s", p)
		}
		var messages []map[string]any
		for i := 0; i < 1000; i++ {
			messages = append(messages, map[string]any{"id": fmt.Sprint(i), "parentFolderId": "f", "body": map[string]any{"contentType": "text", "content": "needle"}})
		}
		b, _ := json.Marshal(map[string]any{"value": messages})
		return json.Unmarshal(b, v)
	})
	c, _ := grapharchive.New(g, subject)
	r, err := c.SearchIndexed(context.Background(), []string{"needle"}, grapharchive.Limits{Pages: 20, Matches: 2000})
	if err == nil || len(r.Matches) != 0 || !strings.Contains(err.Error(), "1,000") {
		t.Fatalf("partial indexed success: %+v %v", r, err)
	}
}
