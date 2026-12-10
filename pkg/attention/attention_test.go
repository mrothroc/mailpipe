package attention

import (
	"testing"
	"time"
)

func TestFindingValidationAndDeadline(t *testing.T) {
	f := Finding{Key: "legal", Reason: "A response may be required", RequestedAction: "Review the claim notice", Evidence: "Respond by 2030-03-04", DeadlineText: "2030-03-04", Deadline: "2030-03-04", Uncertainty: "Sender not verified"}
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
	if !f.Overdue(time.Date(2030, 3, 5, 0, 0, 0, 0, time.UTC)) {
		t.Fatal("date-only deadline not overdue next day")
	}
	f.Deadline = "next Tuesday"
	if f.Validate() == nil {
		t.Fatal("ambiguous date accepted as normalized deadline")
	}
	f.Deadline = "2030-03-04T12:00:00"
	if f.Validate() == nil {
		t.Fatal("timezone-free instant accepted")
	}
	f.Deadline = ""
	f.DeadlineText = "within ten days"
	if f.Validate() != nil || f.Overdue(time.Now()) {
		t.Fatal("unresolved deadline must remain uncertain")
	}
}
func TestOwnerTransitions(t *testing.T) {
	for _, state := range []string{"open", "acknowledged", "snoozed"} {
		if !Unresolved(state) {
			t.Fatal(state)
		}
	}
	for _, state := range []string{"resolved", "dismissed"} {
		if Unresolved(state) {
			t.Fatal(state)
		}
	}
	if err := ValidateDecision("snoozed", "", "", time.Now()); err == nil {
		t.Fatal("snooze without time")
	}
	if err := ValidateDecision("resolved", "", "", time.Now()); err == nil {
		t.Fatal("decision without reason")
	}
}
