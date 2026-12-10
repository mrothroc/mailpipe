package cli_test

import (
	"context"
	"github.com/mrothroc/mailpipe/pkg/apply"
	"github.com/mrothroc/mailpipe/pkg/attention"
	"github.com/mrothroc/mailpipe/pkg/graphmail"
	"github.com/mrothroc/mailpipe/pkg/mailbox"
	"github.com/mrothroc/mailpipe/pkg/store"
	"strings"
	"testing"
)

// Embedding the domain interface deliberately exposes no batch methods, so the
// real bound apply path exercises its single-message inspection and mutation.
type attentionDuringInspect struct {
	mailbox.Provider
	raise func()
	trash mailbox.TrashCapability
}

func (p attentionDuringInspect) Inspect(ctx context.Context, ref mailbox.MessageRef) (mailbox.State, error) {
	state, e := p.Provider.Inspect(ctx, ref)
	if e == nil {
		p.raise()
	}
	return state, e
}
func (p attentionDuringInspect) Trash(ctx context.Context, ref mailbox.ReviewedAction) (mailbox.State, error) {
	return p.trash.Trash(ctx, ref)
}
func TestAttentionRaisedDuringRemoteInspectionStopsDeletion(t *testing.T) {
	e := digestEnv(t)
	if code, _, err := e.run("plan", "create"); code != 0 {
		t.Fatal(err)
	}
	subject, err := e.auth.Subject(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	p, err := graphmail.New(e.graph, subject.Account())
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.OpenAccount(context.Background(), e.db, subject.Account())
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	provider := attentionDuringInspect{Provider: p, trash: p, raise: func() {
		err := s.AddVerdict(context.Background(), mailbox.LocalRef{AccountID: p.Account().ID, N: 1}, store.Verdict{Stage: "watch", Attention: []attention.Finding{{Key: "legal", Reason: "Notice arrived", RequestedAction: "Review", Evidence: "Formal response required"}}})
		if err != nil {
			t.Fatal(err)
		}
	}}
	var outcomes []apply.Outcome
	sum, err := apply.RunBound(context.Background(), s, provider, 1, apply.Options{Execute: true, Action: "delete", Destination: "deleteditems"}, func(o apply.Outcome) error { outcomes = append(outcomes, o); return nil })
	if err != nil || sum.Moved != 0 || sum.Skipped != 1 || len(e.graph.moved) > 0 || len(outcomes) != 1 || !strings.Contains(outcomes[0].Detail, "unresolved attention") {
		t.Fatalf("%+v %+v %v", sum, outcomes, err)
	}
}
