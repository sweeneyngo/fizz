package domain

import "testing"

func TestTransitions(t *testing.T) {
	i := Item{State: Pending}
	if i.Move(Approved) || i.Move(Complete) {
		t.Fatal("link-only approval")
	}
	i.Files = []Attachment{{Result: Result{Label: Review}}}
	if i.Move(Approved) {
		t.Fatal("uncertain approval")
	}
	i.Files[0].Override = Safe
	if !i.Move(Approved) || i.Move(Verified) || i.Move(Cleanup) {
		t.Fatal("unverified approval")
	}
	i.Files[0].Verified = true
	i.Files[0].Asset = "a"
	if !i.Move(Verified) || !i.Move(Cleanup) || !i.Move(Complete) || i.Move(Approved) {
		t.Fatal("terminal state")
	}
}
