package agent

import (
	"context"
	"errors"
	"testing"
)

func TestMessageGoalDisclosureRequiresFreshPrivateGate(t *testing.T) {
	if !errors.Is(CheckMessageGoalDisclosure(context.Background()), ErrUnavailable) {
		t.Fatal("no gate")
	}
	var active = true
	calls := 0
	ctx := WithMessageGoalDisclosure(context.Background(), func(ctx context.Context) error {
		calls++
		if !active {
			return ErrUnavailable
		}
		return ctx.Err()
	})
	if err := CheckMessageGoalDisclosure(ctx); err != nil {
		t.Fatal(err)
	}
	active = false
	if err := CheckMessageGoalDisclosure(ctx); !errors.Is(err, ErrUnavailable) {
		t.Fatal("cached source/destination permission")
	}
	child, cancel := context.WithCancel(ctx)
	cancel()
	if err := CheckMessageGoalDisclosure(child); !errors.Is(err, ErrUnavailable) || calls != 2 {
		t.Fatal(err, calls)
	}
}
