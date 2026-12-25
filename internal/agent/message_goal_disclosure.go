package agent

import (
	"context"
	"errors"
)

// ErrMessageGoalLocalOnly is an explicit owner decision: the original goal
// observations were verified for local use, but must not leave the system.
// Other authorization, lookup and transport failures must never use it.
var ErrMessageGoalLocalOnly = errors.New("message goal evidence is local only")

type messageGoalDisclosureKey struct{}

// WithMessageGoalDisclosure attaches a private per-decision check. A model sees
// only the public evidence view, never the proof used to license that view.
func WithMessageGoalDisclosure(ctx context.Context, check func(context.Context) error) context.Context {
	return context.WithValue(ctx, messageGoalDisclosureKey{}, check)
}
func CheckMessageGoalDisclosure(ctx context.Context) error {
	if ctx == nil || ctx.Err() != nil {
		return ErrUnavailable
	}
	check, ok := ctx.Value(messageGoalDisclosureKey{}).(func(context.Context) error)
	if !ok || check == nil {
		return ErrUnavailable
	}
	return check(ctx)
}
