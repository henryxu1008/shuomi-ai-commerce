package review

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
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

func TestAccessRecheckSharesProofBudgetAndNeverReplaysStoreErrors(t *testing.T) {
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), authidentity.AuthenticatedIdentity{UserID: "u", TenantID: "o", EffectiveOrganizationID: "o", TokenExpiresAt: time.Now().Add(time.Hour)})
	for _, tc := range []struct {
		first, second, want error
		calls               int
	}{
		{accessReadError(ErrAccessUnavailable), nil, nil, 2},
		{accessReadError(ErrAccessUnavailable), errTransactionProofExpired, ErrUnavailable, 2},
		{errTransactionProofExpired, accessReadError(ErrAccessUnavailable), ErrAccessUnavailable, 2},
		{ErrAccessUnavailable, nil, ErrAccessUnavailable, 1}, // not vouched for by an access read
		{accessReadError(errors.Join(ErrAccessUnavailable, ErrForbidden)), nil, ErrForbidden, 1},
		{accessReadError(ErrNotFound), nil, ErrNotFound, 1},
	} {
		calls := 0
		_, err := withSourceRenewal(ctx, func(context.Context) (View, error) {
			calls++
			if calls == 1 {
				return View{}, tc.first
			}
			return View{}, tc.second
		})
		require.ErrorIs(t, err, tc.want)
		require.Equal(t, tc.calls, calls)
	}
}

func TestCandidateAccessOutageReacquiresGateAndSavesOnce(t *testing.T) {
	service, store, ctx, input := skillCandidateInput(t)
	calls, held := 0, false
	service.WithExecutionGate(func(context.Context, ExecutionProvenance) (func(), error) {
		require.False(t, held)
		held = true
		calls++
		return func() { held = false }, nil
	})
	original := service.executionPolicy
	service.executionPolicy = func(ctx context.Context, e ExecutionProvenance, c reviewproposal.Candidate, human bool) (PolicyProvenance, error) {
		require.True(t, held)
		if calls == 1 {
			return PolicyProvenance{}, ErrAccessUnavailable
		}
		return original(ctx, e, c, human)
	}
	_, attempted, err := service.CreateFromCandidateWithTransactionAttempt(ctx, "agent:outage", input)
	require.NoError(t, err)
	require.True(t, attempted)
	require.Equal(t, 2, calls)
	require.False(t, held)
	require.Equal(t, 1, store.saved)
	require.Equal(t, 1, store.completed)
}

func TestRenewalSharedAcrossOriginalRequest(t *testing.T) {
	ctx := WithRenewalBudget(authidentity.WithAuthenticatedIdentity(context.Background(), authidentity.AuthenticatedIdentity{UserID: "actor", TenantID: "org", EffectiveOrganizationID: "org", TokenExpiresAt: time.Now().Add(time.Minute)}))
	tried := 0
	_, err := withSourceRenewal(ctx, func(context.Context) (View, error) {
		tried++
		if tried == 1 {
			return View{}, errRecheckAccess
		}
		return View{}, nil
	})
	require.NoError(t, err)
	for _, cause := range []error{errTransactionProofExpired, errRecheckAccess, ErrAccessCheckFailed} {
		tried = 0
		_, err = withSourceRenewal(WithRenewalBudget(ctx), func(context.Context) (View, error) {
			tried++
			return View{}, cause
		})
		require.ErrorIs(t, err, ErrUnavailable)
		require.Equal(t, 1, tried)
	}
}
