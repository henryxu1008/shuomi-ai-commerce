package review

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/stretchr/testify/require"
)

func TestSourceRenewalOnlyOnceWithinOriginalRequest(t *testing.T) {
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), authidentity.AuthenticatedIdentity{UserID: "u", TenantID: "org", EffectiveOrganizationID: "org", TokenExpiresAt: time.Now().Add(time.Hour)})
	for _, tc := range []struct {
		name        string
		first, want error
		calls       int
	}{
		{"second expiry", errTransactionProofExpired, ErrUnavailable, 2},
		{"access denied", ErrForbidden, ErrForbidden, 1},
		{"source forbidden", sourcing.ErrPublicationForbidden, sourcing.ErrPublicationForbidden, 1},
		{"commit error", ErrUnavailable, ErrUnavailable, 1},
		{"canceled", context.Canceled, context.Canceled, 1},
		{"mixed result", errors.Join(errTransactionProofExpired, ErrConflict), ErrConflict, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var deadline time.Time
			calls := 0
			_, err := withSourceRenewal(ctx, func(ctx context.Context) (View, error) {
				calls++
				d, ok := ctx.Deadline()
				require.True(t, ok)
				if calls == 1 {
					deadline = d
					return View{}, tc.first
				}
				require.Equal(t, deadline, d)
				return View{}, errTransactionProofExpired
			})
			require.ErrorIs(t, err, tc.want)
			require.Equal(t, tc.calls, calls)
		})
	}
	canceled, cancel := context.WithCancel(ctx)
	calls := 0
	_, err := withSourceRenewal(canceled, func(context.Context) (View, error) {
		calls++
		cancel()
		return View{}, errTransactionProofExpired
	})
	require.ErrorIs(t, err, context.Canceled)
	require.Equal(t, 1, calls)
}

// Model the transaction returning the private, pre-write read failure.
// A subsequent read-only denial cannot erase the original transaction attempt.
type renewalGateStore struct {
	*candidateGateStore
	t     *testing.T
	held  bool
	calls int
	op    Operation
}

func (s *renewalGateStore) Preflight(_ context.Context, op Operation) (View, bool, error) {
	require.False(s.t, s.held)
	if s.calls > 0 {
		require.Equal(s.t, s.op, op)
		return View{}, false, ErrForbidden
	}
	return View{}, false, nil
}
func (s *renewalGateStore) Run(_ context.Context, op Operation, _ func(Tx) (View, error)) (View, error) {
	require.True(s.t, s.held)
	s.calls++
	s.op = op
	return View{}, errTransactionProofExpired
}

func TestCandidateRenewalReleasesGateAndPreservesAttempt(t *testing.T) {
	service, store, ctx, input := skillCandidateInput(t)
	probe := &renewalGateStore{candidateGateStore: store, t: t}
	service.store = probe
	service.WithExecutionGate(func(context.Context, ExecutionProvenance) (func(), error) {
		require.False(t, probe.held)
		probe.held = true
		return func() { probe.held = false }, nil
	})
	_, attempted, err := service.CreateFromCandidateWithTransactionAttempt(ctx, "agent:renewal", input)
	require.ErrorIs(t, err, ErrForbidden)
	require.True(t, attempted)
	require.Equal(t, 1, probe.calls)
	require.False(t, probe.held)
	require.Zero(t, store.saved)
	require.Zero(t, store.completed)
}
