//go:build integration

package routeconfiguration

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
)

// Both credential owners use the same synthetic provider in an isolated
// ledger. No request id header is required to recognize a synchronous refusal.
func TestProbeResponseBudgetPostgres(t *testing.T) {
	ctx := t.Context()
	_, ledger := ownedTestLedger(t)
	service := TextTests{ledger: ledger}
	allow := func(context.Context) bool { return true }
	for _, owned := range []bool{false, true} {
		op := PlatformOpenAITextProbeOperator{"ops", "project", "operator", "member"}
		conn := ai.ScopedCommandID("uc-", "fixture", op.Organization, op.Actor, "bailian")
		makeClaim := func(model, ability string) ai.InvocationRecord {
			key, now := uuid.NewString(), time.Now().UTC().Truncate(time.Microsecond)
			offer := ai.ScopedCommandID("oaip-offer-", "test", op.Organization, op.Actor, key)
			ev := &ai.TextTestEvidence{Project: op.Project, RequestKey: key, OfferID: offer, CredentialRevision: 1, RegistrationRevision: 1, Expires: now.Add(time.Minute), Ability: ability, InputMicros: 750000, OutputMicros: 4500000, CachedMicros: 75000, WorstMicros: 3261}
			p := &ai.PlatformVerificationEvidence{ConnectionID: conn, EndpointSHA: strings.Repeat("c", 64), Account: ai.TextTestAccount("bailian"), Reference: offer, ClaimRevision: offer, PriceID: offer, TextTest: ev}
			f := ai.InvocationRecord{PlatformVerification: p, InvocationID: ai.TextTestInvocationID(key), TenantID: op.Organization, UserID: op.Actor, MemberID: op.Member, Attempt: 1, Operation: ai.OperationPlatformModelVerification, Capability: ai.CapabilityPlatformModelVerification, BillingMode: ai.ModelPlatformVerification, PromptVersion: ai.TextTestVersion, PolicyVersion: "test-policy", ConfigurationVersion: "model-v1", ProviderID: "bailian", ModelID: model, CredentialReference: "channel-credential-v1:fixture", Currency: "CNY", InputHash: strings.Repeat("a", 64), StartedAt: now, Outcome: ai.InvocationDispatched, MaximumPromptTokens: 4096, MaximumCompletionTokens: 42}
			if owned {
				f.Operation, f.Capability, f.BillingMode = ai.OperationOwnedTextVerification, ai.CapabilityOwnedTextVerification, ai.ModelUsageOnly
				f.PromptVersion, f.InvocationID = ai.OwnedTextTestVersion, ai.OwnedTextTestInvocationID(op.Organization, key)
				p.Account = ai.OwnedTextTestAccount(op.Organization, "bailian")
				ev.Owned = &ai.OwnedTextTestEvidence{Template: cred.EnterpriseBailianCatalog, InferenceSHA: strings.Repeat("d", 64), MaxInput: 8192, SourceSHA: strings.Repeat("b", 64)}
			}
			return f
		}
		first := makeClaim("first-model", "")
		claimed, err := ledger.ClaimTextTest(ctx, first, allow)
		require.NoError(t, err)
		require.True(t, claimed)
		pending := first
		p := *first.PlatformVerification
		q := *p.TextTest
		p.TextTest = &q
		pending.PlatformVerification = &p
		require.True(t, recordTextTestObservation(textTestTarget{}, textTestQuote{}, &pending, governed.OpenAITextProbeObservation{Sent: true, ResponseStatus: 429, Status: "probe_rate_limit"}, ""))
		require.NoError(t, ledger.RecordInvocation(ctx, pending))
		read := func() TextTestView {
			v, found, e := service.receipt(ctx, op, conn, first.ModelID, q.RequestKey, "", nil, owned)
			require.NoError(t, e)
			require.True(t, found)
			return v
		}
		old := read()
		require.Equal(t, "failed", old.Status)
		require.Equal(t, "probe_rate_limit", old.Reason)
		require.NotNil(t, old.NewTestAfter)
		require.Nil(t, old.Usage)
		require.Empty(t, old.Currency)
		require.False(t, pending.UsageKnown)
		claimed, err = ledger.ClaimTextTest(ctx, first, allow)
		require.NoError(t, err)
		require.False(t, claimed)
		q.ReturnedAt = q.ReturnedAt.Add(time.Second)
		require.Error(t, ledger.RecordInvocation(ctx, pending))
		require.Equal(t, old, read())
		next := makeClaim("second-model", "vision")
		claimed, err = ledger.ClaimTextTest(ctx, next, allow)
		require.NoError(t, err)
		require.True(t, claimed)
		require.True(t, recordTextTestObservation(textTestTarget{}, textTestQuote{}, &next, governed.OpenAITextProbeObservation{Sent: true, ResponseStatus: 200, Status: "probe_usage_unverified"}, ""))
		require.NoError(t, ledger.RecordInvocation(ctx, next))
		_, err = ledger.ClaimTextTest(ctx, makeClaim("third-model", ""), allow)
		require.ErrorIs(t, err, ai.ErrPlatformVerificationPayerBusy)
		require.Equal(t, old, read())

		// A later trusted meter on the same frozen identity must replace
		// the reservation with actual cost, never publish a rejected model.
		first.PlatformVerification.Sent = true
		first.ErrorCode, first.Outcome = "probe_reply_unverified", ai.InvocationUsageObservedFailed
		first.UsageKnown, first.FinishedAt = true, time.Now().UTC()
		first.PromptTokens, first.CompletionTokens, first.TotalTokens = 10, 2, 12
		first.BillableUsage = &ai.BillableModelUsage{MappingVersion: ai.ReferenceTextTotalsV1, Complete: true, InputText: 10, OutputText: 2}
		require.NoError(t, ledger.RecordInvocation(ctx, first))
		late := read()
		require.Equal(t, "failed", late.Status)
		require.Nil(t, late.NewTestAfter)
		require.EqualValues(t, 17, late.CostMicros)
		require.Equal(t, "CNY", late.Currency)
		require.Error(t, ledger.RecordInvocation(ctx, pending))
		require.Equal(t, late, read())
	}
}
