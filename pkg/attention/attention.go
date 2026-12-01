// Package attention defines consequential-mail findings and explicit owner
// decisions. Findings are untrusted evidence, independent of retention policy.
package attention

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Finding is a classifier observation. Key is stable within its source stage.
// Deadline is optional: either YYYY-MM-DD or an RFC3339 instant with timezone.
// DeadlineText preserves the source wording, including unresolved relative dates.
type Finding struct {
	Key             string `json:"key"`
	Reason          string `json:"reason"`
	RequestedAction string `json:"requested_action"`
	Evidence        string `json:"evidence"`
	DeadlineText    string `json:"deadline_text,omitempty"`
	Deadline        string `json:"deadline,omitempty"`
	Uncertainty     string `json:"uncertainty,omitempty"`
}

var keyPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

func (f Finding) Validate() error {
	if !keyPattern.MatchString(f.Key) {
		return errors.New("attention: invalid finding key")
	}
	for _, s := range []string{f.Reason, f.RequestedAction, f.Evidence} {
		if strings.TrimSpace(s) == "" || len(s) > 8192 {
			return errors.New("attention: reason, requested action and evidence must be nonempty and bounded")
		}
	}
	if len(f.DeadlineText) > 8192 || len(f.Uncertainty) > 8192 {
		return errors.New("attention: oversized deadline or uncertainty")
	}
	if f.Deadline != "" {
		if f.DeadlineText == "" {
			return errors.New("attention: normalized deadline requires original wording")
		}
		if _, e := time.Parse(time.DateOnly, f.Deadline); e != nil {
			if _, e = time.Parse(time.RFC3339, f.Deadline); e != nil {
				return errors.New("attention: deadline must be a date or timezone-qualified instant")
			}
		}
	}
	return nil
}

// Overdue treats date-only deadlines as calendar dates without inventing an hour.
func (f Finding) Overdue(now time.Time) bool {
	if len(f.Deadline) == 10 {
		return now.Format(time.DateOnly) > f.Deadline
	}
	d, e := time.Parse(time.RFC3339, f.Deadline)
	return e == nil && now.After(d)
}

// Item retains owner state separately from changing classifier evidence.
type Item struct {
	ID     int64  `json:"id"`
	N      int64  `json:"n"`
	Source string `json:"source"`
	Finding
	State        string `json:"state"`
	SnoozedUntil string `json:"snoozed_until,omitempty"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
	Sender       string `json:"sender"`
	Subject      string `json:"subject"`
	Available    bool   `json:"available"`
}

func Unresolved(state string) bool {
	return state == "open" || state == "acknowledged" || state == "snoozed"
}
func (i Item) Visible(now time.Time) bool {
	if !Unresolved(i.State) {
		return false
	}
	if i.State != "snoozed" {
		return true
	}
	until, e := time.Parse(time.RFC3339, i.SnoozedUntil)
	return e != nil || !now.Before(until)
}

// ValidateDecision requires explicit reasons; seen/snoozed items remain protected.
func ValidateDecision(state, note, until string, now time.Time) error {
	switch state {
	case "open", "acknowledged", "snoozed", "resolved", "dismissed":
	default:
		return errors.New("attention: invalid owner state")
	}
	if strings.TrimSpace(note) == "" || len(note) > 8192 {
		return errors.New("attention: an owner decision requires a bounded reason")
	}
	if state == "snoozed" {
		t, e := time.Parse(time.RFC3339, until)
		if e != nil || !t.After(now) {
			return errors.New("attention: snooze requires a future RFC3339 time with timezone")
		}
	} else if until != "" {
		return fmt.Errorf("attention: %s cannot have a snooze time", state)
	}
	return nil
}

// Event is an append-only observation or explicit owner decision.
type Event struct {
	ID     int64  `json:"id"`
	ItemID int64  `json:"item_id"`
	Kind   string `json:"kind"`
	Detail string `json:"detail"`
	At     string `json:"at"`
}
