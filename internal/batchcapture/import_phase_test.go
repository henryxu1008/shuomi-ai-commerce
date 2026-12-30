package batchcapture

import (
	"os"
	"strings"
	"testing"
)

// The submit-intent record must be written at the handoff boundary, not when the item
// is selected.
//
// D2.1 places phase one before the first click capable of handing off a
// payload. Navigation, page checks and popup preparation are still local so
// a crash there must leave the item re-doable.
//
// The bug only shows up when the process is killed mid-navigation, which a producing
// test cannot reproduce, so this pins the source order instead: the record has to come
// after the handoff has been prepared and before it is dispatched.
func TestSubmittingIntentIsRecordedAtTheHandoffBoundary(t *testing.T) {
	raw, err := os.ReadFile("import.go")
	if err != nil {
		t.Fatalf("read import.go: %v", err)
	}
	text := string(raw)

	index := func(marker string) int {
		t.Helper()
		i := strings.Index(text, marker)
		if i < 0 {
			t.Fatalf("import.go no longer contains %q", marker)
		}
		return i
	}
	prepareItem := index("popup, err := driver.PrepareItem(item.URL)")
	prepare := index("popup.PrepareHandoff()")
	phaseOne := index("item.State = ItemSubmitting")
	dispatch := index("popup.DispatchHandoff()")

	if !(prepareItem < prepare && prepare < phaseOne && phaseOne < dispatch) {
		t.Fatalf("the submit intent is not recorded at the handoff boundary: "+
			"PrepareItem@%d PrepareHandoff@%d submitting@%d DispatchHandoff@%d",
			prepareItem, prepare, phaseOne, dispatch)
	}
	// Naming the state is not enough: the record has to be flushed before the click,
	// or a crash between the two would still allow the click without a durable record.
	between := text[phaseOne:dispatch]
	if !strings.Contains(between, "persist(queue, opts.QueuePath)") {
		t.Fatalf("the submit intent is assigned but not persisted before the dispatch")
	}
}
