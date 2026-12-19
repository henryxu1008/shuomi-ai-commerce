package routeconfiguration

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
)

const solCountKey = "b8094f71-65eb-4f0a-91f5-1d27823a6933"

func newSolCountPlan() OpenAISolCountPlan {
	now := time.Now()
	return OpenAISolCountPlan{RequestKey: solCountKey, Version: "sol-fixture-standard-v1", IssuedAt: now.Add(-time.Second), ExpiresAt: now.Add(35 * time.Second),
		Target: OpenAISolCountTarget{
			Operator:     PlatformOpenAITextProbeOperator{Organization: "native-org", Project: "operator-project", Actor: "actor", Member: "member"},
			ConnectionID: "uc-11111111-1111-8111-8111-111111111111", CredentialReference: "fixture-reference-v1", EndpointDigest: governed.EndpointIdentityDigest(credential.OfficialOpenAIBaseURL),
			ModelVersion: "enrolled-sol-version", Payer: aicapability.OpenAITextProbeAccount, CredentialRevision: 3, RegistrationRevision: 2,
		}}
}
func TestOpenAISolCountBindsOriginalActorAndPlan(t *testing.T) {
	ctx := t.Context()
	plan := newSolCountPlan()
	op := plan.Target.Operator
	var calls atomic.Int32
	count := func(_ context.Context, target OpenAISolCountTarget, wire governed.OpenAISolCountWire) ([]byte, error) {
		calls.Add(1)
		if target != plan.Target || wire.Endpoint != governed.OpenAISolCountEndpoint {
			t.Error("misbound fake count")
		}
		return []byte(`{"object":"response.input_tokens","input_tokens":128}`), nil
	}
	p, err := NewOpenAISolCountPreparation(plan, count)
	require.NoError(t, err)
	resolve := func(context.Context) (OpenAISolCountTarget, string, error) { return plan.Target, plan.Version, nil }
	_, err = p.Receipt(ctx, op, solCountKey, resolve)
	require.ErrorIs(t, err, d.ErrNotFound)
	wrong := op
	wrong.Actor = "other"
	_, err = p.Prepare(ctx, wrong, solCountKey, resolve)
	require.ErrorIs(t, err, ErrModelQueryForbidden)
	_, err = p.Prepare(ctx, op, "a8094f71-65eb-4f0a-91f5-1d27823a6933", resolve)
	require.ErrorIs(t, err, ErrModelQueryForbidden)
	for _, tc := range []OpenAISolCountTarget{
		func() OpenAISolCountTarget {
			v := plan.Target
			v.ConnectionID = "uc-22222222-2222-8222-8222-222222222222"
			return v
		}(),
		func() OpenAISolCountTarget { v := plan.Target; v.CredentialRevision++; return v }(),
		func() OpenAISolCountTarget { v := plan.Target; v.RegistrationRevision++; return v }(),
		func() OpenAISolCountTarget { v := plan.Target; v.ModelVersion = "other-model-version"; return v }(),
	} {
		_, err = p.Prepare(ctx, op, solCountKey, func(context.Context) (OpenAISolCountTarget, string, error) { return tc, plan.Version, nil })
		require.ErrorIs(t, err, d.ErrConflict)
	}
	_, err = p.Prepare(ctx, op, solCountKey, func(context.Context) (OpenAISolCountTarget, string, error) { return plan.Target, "replaced-plan", nil })
	require.ErrorIs(t, err, d.ErrConflict)
	require.Zero(t, calls.Load())
	receipt, err := p.Prepare(ctx, op, solCountKey, resolve)
	require.NoError(t, err)
	require.Equal(t, "counted-no-generation-proof", receipt.Status)
	require.Equal(t, solCountKey, receipt.RequestKey)
	require.Equal(t, plan.ExpiresAt, receipt.ExpiresAt)
	require.EqualValues(t, 128, receipt.InputTokens)
	require.NotEmpty(t, receipt.CountSHA)
	require.NotEqual(t, receipt.CountSHA, receipt.CreateSHA)
	recovered, err := p.Receipt(ctx, op, solCountKey, resolve)
	require.NoError(t, err)
	require.Equal(t, receipt, recovered)
	duplicate, err := p.Prepare(ctx, op, solCountKey, resolve)
	require.NoError(t, err)
	require.Equal(t, receipt, duplicate)
	require.EqualValues(t, 1, calls.Load())
	_, err = p.Receipt(ctx, op, solCountKey, func(context.Context) (OpenAISolCountTarget, string, error) {
		return OpenAISolCountTarget{}, "", ErrModelQueryForbidden
	})
	require.ErrorIs(t, err, ErrModelQueryForbidden)
	invalid := plan
	invalid.Target.EndpointDigest = "another-endpoint"
	_, err = NewOpenAISolCountPreparation(invalid, count)
	require.ErrorIs(t, err, d.ErrInvalid)
	invalid = plan
	invalid.ExpiresAt = plan.IssuedAt.Add(time.Minute + time.Second)
	_, err = NewOpenAISolCountPreparation(invalid, count)
	require.ErrorIs(t, err, d.ErrInvalid)
	expired := plan
	expired.ExpiresAt = plan.IssuedAt.Add(time.Millisecond)
	stale, err := NewOpenAISolCountPreparation(expired, count)
	require.NoError(t, err)
	_, err = stale.Prepare(ctx, op, solCountKey, resolve)
	require.ErrorIs(t, err, d.ErrConflict)
	require.EqualValues(t, 1, calls.Load())
}

func TestOpenAISolCountOriginalReceiptSurvivesCancelledOrLateCounter(t *testing.T) {
	plan := newSolCountPlan()
	op := plan.Target.Operator
	resolve := func(context.Context) (OpenAISolCountTarget, string, error) { return plan.Target, plan.Version, nil }
	started, release, latest := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	counter := func(context.Context, OpenAISolCountTarget, governed.OpenAISolCountWire) ([]byte, error) {
		calls.Add(1)
		close(started)
		<-release
		defer close(latest)
		return []byte(`{"object":"response.input_tokens","input_tokens":12}`), nil
	}
	p, err := NewOpenAISolCountPreparation(plan, counter)
	require.NoError(t, err)
	request, cancel := context.WithCancel(t.Context())
	defer cancel()
	finished := make(chan error, 1)
	go func() { _, err := p.Prepare(request, op, solCountKey, resolve); finished <- err }()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("fake counter not started")
	}
	concurrent, err := p.Prepare(t.Context(), op, solCountKey, resolve)
	require.NoError(t, err)
	require.Equal(t, "checking", concurrent.Status)
	cancel()
	select {
	case err = <-finished:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(time.Second):
		t.Fatal("preparation remained blocked by the fake")
	}
	terminal, err := p.Receipt(t.Context(), op, solCountKey, resolve)
	require.NoError(t, err)
	require.Equal(t, "count-outcome-unknown", terminal.Status)
	require.Empty(t, terminal.CountSHA)
	require.Zero(t, terminal.InputTokens)
	close(release)
	<-latest
	repeat, err := p.Prepare(t.Context(), op, solCountKey, resolve)
	require.NoError(t, err)
	require.Equal(t, terminal, repeat)
	require.EqualValues(t, 1, calls.Load())
}

func TestOpenAISolCountDoesNotKeepAnOverLimitOrStaleMeasurement(t *testing.T) {
	plan := newSolCountPlan()
	op := plan.Target.Operator
	var rotated atomic.Bool
	resolve := func(context.Context) (OpenAISolCountTarget, string, error) {
		t := plan.Target
		if rotated.Load() {
			t.CredentialRevision++
		}
		return t, plan.Version, nil
	}
	limit, err := NewOpenAISolCountPreparation(plan, func(context.Context, OpenAISolCountTarget, governed.OpenAISolCountWire) ([]byte, error) {
		return []byte(`{"object":"response.input_tokens","input_tokens":129}`), nil
	})
	require.NoError(t, err)
	rejected, err := limit.Prepare(t.Context(), op, solCountKey, resolve)
	require.NoError(t, err)
	require.Equal(t, "input-over-limit", rejected.Status)
	require.Zero(t, rejected.InputTokens)
	require.Empty(t, rejected.CreateSHA)
	stale, err := NewOpenAISolCountPreparation(plan, func(context.Context, OpenAISolCountTarget, governed.OpenAISolCountWire) ([]byte, error) {
		rotated.Store(true)
		return []byte(`{"object":"response.input_tokens","input_tokens":12}`), nil
	})
	require.NoError(t, err)
	_, err = stale.Prepare(t.Context(), op, solCountKey, resolve)
	require.ErrorIs(t, err, d.ErrConflict)
	rotated.Store(false)
	rest, err := stale.Receipt(t.Context(), op, solCountKey, resolve)
	require.NoError(t, err)
	require.Equal(t, "target-changed", rest.Status)
	require.Zero(t, rest.InputTokens)
}
