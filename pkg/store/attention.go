package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/mrothroc/mailpipe/pkg/attention"
)

func recordAttention(ctx context.Context, q execer, v Verdict) error {
	if v.Error != "" {
		return nil
	}
	for _, f := range v.Attention {
		payload, e := json.Marshal(f)
		if e != nil {
			return e
		}
		// Owner state is intentionally absent from the conflict update. A rerun
		// cannot dismiss an item, reopen an owner's decision or change its snooze.
		_, e = q.ExecContext(ctx, `insert into attention_items(n,source,finding_key,finding,state,created_at,updated_at) values(?,?,?,?,'open',?,?) on conflict(n,source,finding_key) do update set finding=excluded.finding,updated_at=excluded.updated_at`, v.N, v.Stage, f.Key, string(payload), v.At, v.At)
		if e != nil {
			return e
		}
		_, e = q.ExecContext(ctx, `insert into attention_events(item_id,kind,detail,at) select id,'observation',?,? from attention_items where n=? and source=? and finding_key=?`, string(payload), v.At, v.N, v.Stage, f.Key)
		if e != nil {
			return e
		}
	}
	return nil
}
func attentionItems(ctx context.Context, q sqlAccess) ([]attention.Item, error) {
	rows, e := q.QueryContext(ctx, `select a.id,a.n,a.source,a.finding,a.state,a.snoozed_until,a.created_at,a.updated_at,coalesce(m.sender,''),coalesce(m.subject,''),m.removed=0 and m.identity_valid=1 from attention_items a join messages m on m.n=a.n order by a.id`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []attention.Item{}
	for rows.Next() {
		var i attention.Item
		var payload string
		if e = rows.Scan(&i.ID, &i.N, &i.Source, &payload, &i.State, &i.SnoozedUntil, &i.CreatedAt, &i.UpdatedAt, &i.Sender, &i.Subject, &i.Available); e != nil {
			return nil, e
		}
		if e = json.Unmarshal([]byte(payload), &i.Finding); e != nil {
			return nil, e
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// AttentionItems includes historical/moved messages so an outstanding obligation
// never silently disappears when sync retires a provider occurrence.
func (a *AccountStore) AttentionItems(ctx context.Context) (out []attention.Item, err error) {
	err = a.transaction(ctx, func(q sqlAccess) error { var e error; out, e = attentionItems(ctx, q); return e })
	return
}

// DecideAttention records an explicit owner decision, independent of verdicts.
func (a *AccountStore) DecideAttention(ctx context.Context, id int64, state, note, until string, now time.Time) error {
	if e := attention.ValidateDecision(state, note, until, now); e != nil {
		return e
	}
	return a.transaction(ctx, func(q sqlAccess) error {
		res, e := q.ExecContext(ctx, `update attention_items set state=?,snoozed_until=?,updated_at=? where id=?`, state, until, now.UTC().Format(time.RFC3339Nano), id)
		if e != nil {
			return e
		}
		n, e := res.RowsAffected()
		if e != nil {
			return e
		}
		if n != 1 {
			return errors.New("attention: item not found in this account")
		}
		detail, _ := json.Marshal(map[string]string{"reason": note, "snoozed_until": until})
		_, e = q.ExecContext(ctx, `insert into attention_events(item_id,kind,detail,at) values(?,?,?,?)`, id, state, string(detail), now.UTC().Format(time.RFC3339Nano))
		return e
	})
}
func (a *AccountStore) AttentionHistory(ctx context.Context, id int64) (out []attention.Event, err error) {
	err = a.transaction(ctx, func(q sqlAccess) error {
		var exists int
		if e := q.QueryRowContext(ctx, "select id from attention_items where id=?", id).Scan(&exists); e != nil {
			return e
		}
		rows, e := q.QueryContext(ctx, "select id,item_id,kind,detail,at from attention_events where item_id=? order by id", id)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var v attention.Event
			if e = rows.Scan(&v.ID, &v.ItemID, &v.Kind, &v.Detail, &v.At); e != nil {
				return e
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return
}
func unresolvedAttention(ctx context.Context, q sqlAccess, n int64) (bool, error) {
	var count int
	e := q.QueryRowContext(ctx, `select count(*) from attention_items where n=? and state in ('open','acknowledged','snoozed')`, n).Scan(&count)
	return count > 0, e
}

// WithAttentionGuard reserves the SQLite writer before observing protection and
// holds it through work, serializing state publication with remote mutations.
// work must not call this store: it receives a complete protection snapshot.
func (a *AccountStore) WithAttentionGuard(ctx context.Context, work func([]attention.Item) error) error {
	if work == nil {
		return errors.New("attention: guard callback required")
	}
	return a.transaction(ctx, func(q sqlAccess) error {
		if _, e := q.ExecContext(ctx, "update store_binding set generation=generation where singleton=1"); e != nil {
			return e
		}
		items, e := attentionItems(ctx, q)
		if e != nil {
			return e
		}
		return work(items)
	})
}

// PendingAttention retries a failed latest attempt even when an older successful
// verdict exists. Ordinary stage caching intentionally retains its own semantics.
func (a *AccountStore) PendingAttention(ctx context.Context, f AccountFilter, source string) ([]StoredMessage, error) {
	return a.messages(ctx, f, `not exists(select 1 from verdicts v where v.n=messages.n and v.stage=? and v.error='' and v.id=(select max(last.id) from verdicts last where last.n=v.n and last.stage=v.stage))`, []any{source})
}
