package cli

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/mrothroc/agentio"
	"github.com/mrothroc/mailpipe/internal/mailpipe/config"
	"github.com/mrothroc/mailpipe/pkg/graph"
	"github.com/mrothroc/mailpipe/pkg/grapharchive"
	"github.com/mrothroc/mailpipe/pkg/graphmail"
	"github.com/mrothroc/mailpipe/pkg/imapauth"
	"github.com/mrothroc/mailpipe/pkg/imapmail"
	"github.com/mrothroc/mailpipe/pkg/keychain"
	"github.com/mrothroc/mailpipe/pkg/mailbox"
	"github.com/mrothroc/mailpipe/pkg/msauth"
	"github.com/mrothroc/mailpipe/pkg/render"
	"github.com/mrothroc/mailpipe/pkg/store"
	"github.com/spf13/cobra"
)

// The Entra app registration (client and tenant IDs) comes from the user's
// configuration (~/mail/config.json, see internal/mailpipe/config), never from
// code.
const (
	// keychainService holds the MSAL token cache (account msauth.CacheAccount).
	keychainService = "mailpipe"
	dbEnv           = "MAILPIPE_DB"
	dataDir         = "mail"
	loginHint       = "mailpipe auth login"
	// rerunHint follows an interruption: every command resumes where it stopped.
	rerunHint = "rerun the same command to continue"
)

var scopes = []string{"Mail.ReadWrite", "MailboxSettings.ReadWrite"}

// Authenticator is the sign-in surface the commands use.
type Authenticator interface {
	Token(ctx context.Context) (string, error)
	Status(ctx context.Context) (msauth.Status, error)
	Login(ctx context.Context, notify func(string)) (string, error)
	Logout(ctx context.Context) error
}

// Graph is the adapter transport supplied only at dependency wiring. Command
// content and action consumers use mailbox.Provider.
type Graph interface {
	graphmail.Transport
	// Raw returns a response body as is, such as a message's MIME source.
	Raw(ctx context.Context, path string) ([]byte, error)
}

// Deps builds the collaborators lazily, so `mailpipe --help` needs no
// Keychain, network or database. Tests replace every field.
type Deps struct {
	Credentials     func() (imapauth.Store, error)
	CredentialInput func(context.Context, io.Reader, io.Writer, bool) ([]byte, error)
	NewIMAP         func(imapmail.Config, imapmail.CredentialFunc) (*imapmail.Client, error)
	// SaveConfig follows config.Save's acknowledgement contract: failure may
	// publish nonready state, while ready publication is the final operation.
	SaveConfig func(string, config.Config) error
	Auth       func() (Authenticator, error)
	// ArchiveAuth requests extra permissions only for explicit preview operations.
	ArchiveAuth  func() (Authenticator, error)
	ArchiveGraph func(Authenticator) grapharchive.Getter
	Store        func(path string) (*store.Store, error)
	AccountStore func(context.Context, string, mailbox.Account) (*store.AccountStore, error)
	Provider     func(context.Context) (mailbox.Provider, error)
	Graph        func(auth Authenticator) Graph
	// Secret reads a Keychain item (keychain.ErrNotFound when absent).
	Secret func(ctx context.Context, service, account string) (string, error)
	// Render turns an offline HTML page into a PDF.
	Render func(ctx context.Context, page string) ([]byte, error)
}

// DefaultDeps wires lazy Keychain, MSAL, Graph, read-only IMAP and SQLite access.
func DefaultDeps() Deps {
	return Deps{
		CredentialInput: readCredentialInput,
		NewIMAP:         imapmail.New,
		SaveConfig:      config.Save,
		Credentials: func() (imapauth.Store, error) {
			home, e := os.UserHomeDir()
			if e != nil {
				return nil, errors.New("cannot locate current user credential lock")
			}
			return imapauth.NewKeychain(keychain.New(imapauth.Service, nil).WithLock(filepath.Join(home, "mail", "imap-keychain-v1.lock"))), nil
		},
		Auth:        func() (Authenticator, error) { return graphAuth(scopes) },
		ArchiveAuth: func() (Authenticator, error) { return graphAuth([]string{"Mail.Read", "User.Read.All"}) },
		ArchiveGraph: func(a Authenticator) grapharchive.Getter {
			c := graph.New(a.Token)
			c.Base = "https://graph.microsoft.com/beta"
			return c
		},
		Store:        store.Open,
		AccountStore: store.OpenAccount,
		Graph:        func(a Authenticator) Graph { return graph.New(a.Token) },
		Secret: func(ctx context.Context, service, account string) (string, error) {
			return keychain.New(service, nil).Get(ctx, account)
		},
		Render: func(ctx context.Context, page string) ([]byte, error) {
			return render.Chrome{Path: render.FindChrome()}.PDF(ctx, page)
		},
	}
}

// dbPath applies --db, then $MAILPIPE_DB, then ~/mail/mailpipe.db.
func dbPath(cmd *cobra.Command) string {
	if f, err := cmd.Flags().GetString("db"); err == nil && strings.TrimSpace(f) != "" {
		return strings.TrimSpace(f)
	}
	if p := strings.TrimSpace(os.Getenv(dbEnv)); p != "" {
		return p
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "mailpipe.db"
	}
	return filepath.Join(home, dataDir, "mailpipe.db")
}

// interrupted reports a cancelled or timed-out command (Ctrl-C), which says
// nothing about sign-in or the mailbox.
func interrupted(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// classify maps collaborator errors onto the contract's exit codes and hints.
func classify(err error) error {
	var coded *agentio.CodedError
	if errors.As(err, &coded) {
		return err
	}
	if interrupted(err) {
		return agentio.NewError(err.Error(), rerunHint)
	}
	if errors.Is(err, mailbox.ErrAccountMismatch) {
		return agentio.NewStaleError(err.Error(), "mailpipe account bind")
	}
	if errors.Is(err, mailbox.ErrStaleIdentity) {
		return agentio.NewStaleError(err.Error(), "mailpipe sync --full")
	}
	if errors.Is(err, config.ErrNotConfigured) {
		return agentio.NewStaleError(err.Error(), config.InitHint)
	}
	if errors.Is(err, imapauth.ErrCredential) {
		return agentio.NewStaleError(imapauth.ErrCredential.Error(), loginHint)
	}
	if errors.Is(err, msauth.ErrNotSignedIn) {
		return agentio.NewStaleError(err.Error(), loginHint)
	}
	var apiErr *graph.APIError
	if errors.As(err, &apiErr) {
		switch apiErr.Status {
		case http.StatusUnauthorized, http.StatusForbidden:
			return agentio.NewStaleError(apiErr.Error(), "mailpipe auth status")
		case http.StatusTooManyRequests:
			return agentio.NewStaleError(apiErr.Error()+" (throttled; wait, then rerun the command)", "")
		}
	}
	return err
}

func graphAuth(requested []string) (Authenticator, error) {
	cfg, err := config.Load(config.DefaultPath())
	if err != nil {
		return nil, err
	}
	kc := keychain.New(keychainService, nil).WithLock(filepath.Join(filepath.Dir(config.DefaultPath()), "keychain.lock"))
	return msauth.New(msauth.Config{ClientID: cfg.ClientID, TenantID: cfg.TenantID, Scopes: requested}, kc)
}
