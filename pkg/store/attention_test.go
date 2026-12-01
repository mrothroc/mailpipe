package store

import (
	"context"
	"github.com/mrothroc/mailpipe/pkg/attention"
	"github.com/mrothroc/mailpipe/pkg/mailbox"
	"strings"
	"testing"
	"time"
)

func TestAttentionPersistsOwnerDecisions(t *testing.T) {
	a, _, n := epochFixture(t)
	ctx := context.Background()
	v := Verdict{Stage: "watch", Attention: []attention.Finding{{Key: "legal", Reason: "Formal claim", RequestedAction: "Review notice", Evidence: "File a response"}}}
	if e := a.AddVerdict(ctx, n, v); e != nil {
		t.Fatal(e)
	}
	items, e := a.AttentionItems(ctx)
	if e != nil || len(items) != 1 {
		t.Fatalf("%+v %v", items, e)
	}
	id := items[0].ID
	if e = a.DecideAttention(ctx, id, "acknowledged", "Reviewing", "", time.Now()); e != nil {
		t.Fatal(e)
	}
	if e = a.AddVerdict(ctx, n, Verdict{Stage: "watch"}); e != nil {
		t.Fatal(e)
	}
	items, e = a.AttentionItems(ctx)
	if e != nil || len(items) != 1 || items[0].State != "acknowledged" {
		t.Fatalf("lost unresolved state: %+v %v", items, e)
	}
	if e = a.DecideAttention(ctx, id, "dismissed", "Not applicable", "", time.Now()); e != nil {
		t.Fatal(e)
	}
	v.Attention[0].Reason = "Classifier rerun changed wording"
	if e = a.AddVerdict(ctx, n, v); e != nil {
		t.Fatal(e)
	}
	items, e = a.AttentionItems(ctx)
	if e != nil || len(items) != 1 || items[0].State != "dismissed" {
		t.Fatalf("rerun overwrote owner: %+v %v", items, e)
	}
	history, e := a.AttentionHistory(ctx, id)
	if e != nil || len(history) < 3 {
		t.Fatalf("missing audit %+v %v", history, e)
	}
	b, e := OpenAccount(ctx, a.store.life.entry.path, fixtureAccount)
	if e != nil {
		t.Fatal(e)
	}
	defer b.Close()
	items, e = b.AttentionItems(ctx)
	if e != nil || len(items) != 1 || items[0].State != "dismissed" {
		t.Fatal("state not durable", items, e)
	}
	wrong := n
	wrong.AccountID = mailbox.AccountID("other")
	if e = a.AddVerdict(ctx, wrong, v); e == nil {
		t.Fatal("cross-account write")
	}
}
func TestAttentionBlocksStoredDeletion(t *testing.T) {
	a, _, n := epochFixture(t)
	ctx := context.Background()
	id, e := a.CreateBoundPlan(ctx, "test", []PlanItem{{N: n.N, Action: "delete"}})
	if e != nil {
		t.Fatal(e)
	}
	if e = a.AddVerdict(ctx, n, Verdict{Stage: "watch", Attention: []attention.Finding{{Key: "legal", Reason: "Review", RequestedAction: "Read", Evidence: "Formal notice"}}}); e != nil {
		t.Fatal(e)
	}
	if _, e = a.LoadReviewedAction(ctx, id, n, fixtureAccount); e == nil {
		t.Fatal("stale deletion authorized for unresolved attention")
	}
	blocked := false
	if e = a.WithAttentionGuard(ctx, func(items []attention.Item) error { blocked = len(items) == 1 && items[0].N == n.N; return nil }); e != nil || !blocked {
		t.Fatal("missing execution protection", e)
	}
}

func TestAttentionMigrationFromPreviousSchema(t *testing.T) {
	a, _, n := epochFixture(t)
	ctx := context.Background()
	path := a.store.life.entry.path
	if e := a.Close(); e != nil {
		t.Fatal(e)
	}
	db := rawFixtureDB(t, path)
	if _, e := db.ExecContext(ctx, "drop table attention_events; drop table attention_items; pragma user_version=2"); e != nil {
		t.Fatal(e)
	}
	db.Close()
	b, e := OpenAccount(ctx, path, fixtureAccount)
	if e != nil {
		t.Fatal(e)
	}
	defer b.Close()
	if e = b.AddVerdict(ctx, n, Verdict{Stage: "watch", Attention: []attention.Finding{{Key: "legal", Reason: "Notice", RequestedAction: "Review", Evidence: "Respond"}}}); e != nil {
		t.Fatal(e)
	}
	v, e := b.Verdicts(ctx, n)
	if e != nil || len(v) < 2 {
		t.Fatal("migration lost verdicts", e)
	}
}
func TestAttentionGuardSerializesPublication(t *testing.T) {
	a, _, n := epochFixture(t)
	ctx := context.Background()
	b, e := OpenAccount(ctx, a.store.life.entry.path, fixtureAccount)
	if e != nil {
		t.Fatal(e)
	}
	defer b.Close()
	early := false
	started := make(chan struct{})
	finished := make(chan error, 1)
	e = a.WithAttentionGuard(ctx, func(items []attention.Item) error {
		go func() {
			close(started)
			finished <- b.AddVerdict(ctx, n, Verdict{Stage: "watch", Attention: []attention.Finding{{Key: "legal", Reason: "Notice", RequestedAction: "Review", Evidence: "Respond"}}})
		}()
		<-started
		select {
		case e := <-finished:
			early = true
			if e == nil {
				t.Fatal("competing publication escaped protection")
			}
			if !strings.Contains(e.Error(), "locked") {
				t.Fatal(e)
			}
		case <-time.After(40 * time.Millisecond):
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	if !early {
		if e = <-finished; e != nil {
			t.Fatal(e)
		}
	} else {
		if e = b.AddVerdict(ctx, n, Verdict{Stage: "watch", Attention: []attention.Finding{{Key: "legal", Reason: "Notice", RequestedAction: "Review", Evidence: "Respond"}}}); e != nil {
			t.Fatal(e)
		}
	}
}

func TestAttentionSnoozeAndNewMessages(t *testing.T) {
	a, c, n := epochFixture(t)
	ctx := context.Background()
	now := time.Now()
	v := Verdict{Stage: "watch", Attention: []attention.Finding{{Key: "legal", Reason: "Notice", RequestedAction: "Review", Evidence: "Respond", DeadlineText: "2030-01-01", Deadline: "2030-01-01"}}}
	if e := a.AddVerdict(ctx, n, v); e != nil {
		t.Fatal(e)
	}
	items, _ := a.AttentionItems(ctx)
	id := items[0].ID
	until := now.Add(time.Hour).UTC().Format(time.RFC3339)
	if e := a.DecideAttention(ctx, id, "snoozed", "Review tomorrow", until, now); e != nil {
		t.Fatal(e)
	}
	items, _ = a.AttentionItems(ctx)
	if items[0].Visible(now) || !attention.Unresolved(items[0].State) || !items[0].Visible(now.Add(2*time.Hour)) {
		t.Fatal("snooze changed protection or never expired")
	}
	if _, e := a.CreateBoundPlan(ctx, "test", []PlanItem{{N: n.N, Action: "delete"}}); e == nil {
		t.Fatal("snoozed item could be deleted")
	}
	if e := a.DecideAttention(ctx, id, "resolved", "Response completed", "", now); e != nil {
		t.Fatal(e)
	}
	record := fixtureRecord("separate-notice")
	record.IMAP = &IMAPLocator{CollectionID: c.Ref.CollectionID, MailboxID: "mailbox-a", UIDValidity: 10, UID: 5, EpochGeneration: 1}
	n2, e := a.UpsertMessage(ctx, c, record)
	if e != nil {
		t.Fatal(e)
	}
	if e = a.AddVerdict(ctx, n2, v); e != nil {
		t.Fatal(e)
	}
	items, _ = a.AttentionItems(ctx)
	if len(items) != 2 || items[0].State != "resolved" || items[1].State != "open" {
		t.Fatal("owner decision leaked across messages", items)
	}
}

func TestAttentionCoverageUsesLatestAttempt(t *testing.T) {
	a, _, n := epochFixture(t)
	ctx := context.Background()
	if e := a.AddVerdict(ctx, n, Verdict{Stage: "watch"}); e != nil {
		t.Fatal(e)
	}
	pending, e := a.PendingAttention(ctx, AccountFilter{}, "watch")
	if e != nil || len(pending) != 0 {
		t.Fatal(pending, e)
	}
	if e = a.AddVerdict(ctx, n, Verdict{Stage: "watch", Error: "incomplete assessment"}); e != nil {
		t.Fatal(e)
	}
	pending, e = a.PendingAttention(ctx, AccountFilter{}, "watch")
	if e != nil || len(pending) != 1 {
		t.Fatal("failed rerun treated as completed", pending, e)
	}
}
