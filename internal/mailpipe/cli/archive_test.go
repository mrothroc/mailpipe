package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/mrothroc/mailpipe/internal/mailpipe/cli"
	"github.com/mrothroc/mailpipe/internal/mailpipe/config"
	"github.com/mrothroc/mailpipe/pkg/graph"
	"github.com/mrothroc/mailpipe/pkg/grapharchive"
	"github.com/mrothroc/mailpipe/pkg/msauth"
	"github.com/mrothroc/mailpipe/pkg/store"
)

type archiveGetter func(context.Context, string, url.Values, any) error

func (g archiveGetter) Get(c context.Context, p string, q url.Values, v any) error {
	return g(c, p, q, v)
}
func archiveRun(t *testing.T, a *fakeAuth, g grapharchive.Getter, args ...string) (int, string, string) {
	t.Helper()
	deps := cli.Deps{
		Auth:        func() (cli.Authenticator, error) { t.Fatal("normal authentication used for preview"); return nil, nil },
		ArchiveAuth: func() (cli.Authenticator, error) { return a, nil },
		ArchiveGraph: func(auth cli.Authenticator) grapharchive.Getter {
			// The supplied transport must get subject-pinned tokens.
			if _, err := auth.Token(context.Background()); err != nil {
				return archiveGetter(func(context.Context, string, url.Values, any) error { return err })
			}
			return g
		},
		Store: func(string) (*store.Store, error) { t.Fatal("archive read opened mirror"); return nil, nil },
	}
	var out, stderr bytes.Buffer
	root := cli.NewRootCommand(deps)
	root.SetOut(&out)
	root.SetErr(&stderr)
	root.SetArgs(args)
	err := root.ExecuteContext(context.Background())
	return cli.ExitCode(err), out.String(), stderr.String()
}
func archiveConfig(t *testing.T, e *env) {
	t.Helper()
	c, err := config.Load(config.DefaultPath())
	if err != nil {
		t.Fatal(err)
	}
	s, _ := e.auth.Subject(context.Background())
	c.AccountID = string(s.Account().ID)
	if err = config.Save(config.DefaultPath(), c); err != nil {
		t.Fatal(err)
	}
}
func TestArchiveCLIReadOnlySearchAndShow(t *testing.T) {
	e := newEnv(t)
	archiveConfig(t, e)
	g := archiveGetter(func(_ context.Context, p string, q url.Values, v any) error {
		raw := `{"value":[]}`
		switch {
		case strings.HasSuffix(p, "/settings/exchange"):
			raw = `{"inPlaceArchiveMailboxId":"MBX:archive@example.org"}`
		case strings.HasSuffix(p, "/mailFolders"):
			raw = `{"value":[{"id":"f","displayName":"Old mail","childFolderCount":0}]}`
		case strings.HasSuffix(p, "/messages"):
			raw = `{"value":[{"id":"m","parentFolderId":"f","subject":"Account","body":{"contentType":"text","content":"needle account record"}}]}`
		case strings.HasSuffix(p, "/messages/m"):
			raw = `{"id":"m","subject":"Account","body":{"contentType":"text","content":"needle account record"}}`
		default:
			t.Fatalf("unexpected request %s", p)
		}
		return json.Unmarshal([]byte(raw), v)
	})
	code, out, stderr := archiveRun(t, e.auth, g, "archive", "search", "needle", "--json")
	if code != 0 || !strings.Contains(out, `"message_id":"m"`) || strings.Contains(out, `"n":`) || !strings.Contains(stderr, "messages=1") || strings.Contains(out, "needle account record") {
		t.Fatalf("%d %s %s", code, out, stderr)
	}
	code, out, stderr = archiveRun(t, e.auth, g, "archive", "search", "needle", "--indexed", "--json")
	if code != 0 || !strings.Contains(stderr, "Microsoft index candidates") || !strings.Contains(out, `"message_id":"m"`) {
		t.Fatalf("%d %s %s", code, out, stderr)
	}
	code, out, stderr = archiveRun(t, e.auth, g, "archive", "show", "MBX:archive@example.org", "f", "m", "--json")
	if code != 0 || !strings.Contains(out, `"body":"needle account record"`) {
		t.Fatalf("%d %s %s", code, out, stderr)
	}
}
func TestArchiveCLIRefusesWrongAccountAndUnavailablePermission(t *testing.T) {
	e := newEnv(t)
	archiveConfig(t, e)
	g := archiveGetter(func(context.Context, string, url.Values, any) error {
		t.Fatal("wrong account sent request")
		return nil
	})
	e.auth.subject = msauth.Subject{TenantID: "22222222-2222-4222-8222-222222222222", ObjectID: "44444444-4444-4444-8444-444444444444"}
	code, out, stderr := archiveRun(t, e.auth, g, "archive", "info", "--json")
	if code != 3 || out != "" {
		t.Fatalf("%d %s %s", code, out, stderr)
	}
	e.auth.subject = msauth.Subject{}
	g = archiveGetter(func(context.Context, string, url.Values, any) error {
		return &graph.APIError{Status: 403, Code: "ErrorAccessDenied"}
	})
	code, out, stderr = archiveRun(t, e.auth, g, "archive", "search", "needle")
	if code != 3 || out != "" || !strings.Contains(stderr, "auth login --archive") || !strings.Contains(stderr, "User.Read.All") {
		t.Fatalf("%d %s %s", code, out, stderr)
	}
	e.auth.err = msauth.ErrNotSignedIn
	code, out, stderr = archiveRun(t, e.auth, g, "archive", "info")
	if code != 3 || out != "" || !strings.Contains(stderr, "auth login --archive") {
		t.Fatalf("%d %s %s", code, out, stderr)
	}
}
func TestArchiveCLIRejectsUnboundAndInvalidSearchBeforeAuth(t *testing.T) {
	e := newEnv(t)
	for _, args := range [][]string{{"archive", "search", " "}, {"archive", "search", "needle", "--max-pages", "0"}} {
		code, out, _ := archiveRun(t, e.auth, nil, args...)
		if code != 2 || out != "" {
			t.Fatalf("args=%v code=%d out=%s", args, code, out)
		}
	}
	code, out, stderr := archiveRun(t, e.auth, nil, "archive", "info")
	if code != 3 || out != "" || !strings.Contains(stderr, "account bind") {
		t.Fatalf("%d %s %s", code, out, stderr)
	}
}
func TestArchiveCLINoOutputOnIncompleteSearch(t *testing.T) {
	e := newEnv(t)
	archiveConfig(t, e)
	g := archiveGetter(func(_ context.Context, p string, _ url.Values, v any) error {
		if strings.HasSuffix(p, "/settings/exchange") {
			return json.Unmarshal([]byte(`{"inPlaceArchiveMailboxId":"MBX:archive@example.org"}`), v)
		}
		return errors.New("synthetic interrupted read")
	})
	code, out, stderr := archiveRun(t, e.auth, g, "archive", "search", "needle", "--json")
	if code != 1 || out != "" || strings.Contains(stderr, "[archive] Completed") {
		t.Fatalf("%d %s %s", code, out, stderr)
	}
}
func TestArchiveLoginExplicitOptIn(t *testing.T) {
	e := newEnv(t)
	code, out, stderr := archiveRun(t, e.auth, nil, "auth", "login", "--archive")
	if code != 0 || !strings.Contains(out, "alex@example.com") {
		t.Fatalf("%d %s %s", code, out, stderr)
	}
}

func TestArchiveCLIRejectsYahoo(t *testing.T) {
	e := newYahooEnv(t)
	code, out, stderr := e.run("archive", "info")
	if code == 0 || out != "" || !strings.Contains(stderr, "unsupported") {
		t.Fatalf("%d %s %s", code, out, stderr)
	}
	code, out, stderr = e.run("auth", "login", "--archive")
	if code != 2 || out != "" {
		t.Fatalf("%d %s %s", code, out, stderr)
	}
}
