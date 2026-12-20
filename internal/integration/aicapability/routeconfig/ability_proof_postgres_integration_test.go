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
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/stretchr/testify/require"
)

func TestAbilityProofPostgres(t *testing.T) {
	ctx := t.Context()
	_, ledger := ownedTestLedger(t)
	allow := func(context.Context) bool { return true }
	for _, owner := range []string{cred.PlatformOwner, "enterprise"} {
		owned := owner != cred.PlatformOwner
		m := cred.Metadata{OrganizationID: owner, ConnectionID: ai.ScopedCommandID("uc-", "fixture", owner, "admin", "one"),
			Provider: "bailian", Region: "cn-beijing", Account: "default", Revision: 1, Enabled: true, KeyPresent: true,
			Channel: cred.EnterpriseBailianCatalog, BaseURL: cred.EnterpriseBailianCatalogBase("llm-fixture")}
		if !owned {
			m.Channel = providerpreset.PlatformBailianTextSetup
			m.BaseURL = cred.EnterpriseBailianInferenceBase(m.BaseURL)
		}
		m = m.WithIdentity()
		claim := func(ability string, price int64) ai.InvocationRecord {
			now := time.Now().UTC().Truncate(time.Microsecond)
			key := uuid.NewString()
			offer := ai.ScopedCommandID("oaip-offer-", "quote", owner, "admin", key)
			q := &ai.TextTestEvidence{Ability: ability, ImageMicros: price, WorstMicros: price, RequestKey: key, OfferID: offer, Project: "model-test",
				CredentialRevision: 1, RegistrationRevision: 1, Expires: now.Add(time.Minute)}
			p := &ai.PlatformVerificationEvidence{EndpointSHA: m.EndpointDigest, ConnectionID: m.ConnectionID, Account: ai.TextTestAccount(m.Provider),
				Reference: offer, PriceID: offer, ClaimRevision: offer, TextTest: q}
			f := ai.InvocationRecord{InvocationID: ai.TextTestInvocationID(key), TenantID: "ops", UserID: "admin", MemberID: "member",
				Operation: ai.OperationPlatformModelVerification, Capability: ai.CapabilityPlatformModelVerification, BillingMode: ai.ModelPlatformVerification,
				PlatformVerification: p, Attempt: 1, InputHash: strings.Repeat("b", 64), StartedAt: now, Outcome: ai.InvocationDispatched,
				PromptVersion: ai.TextTestVersion, ProviderID: m.Provider, CredentialReference: m.Reference, Currency: "CNY",
				PolicyVersion: "policy", ConfigurationVersion: "registration", ModelID: "future-model"}
			if owned {
				f.TenantID = owner
				f.InvocationID = ai.OwnedTextTestInvocationID(owner, key)
				f.Operation, f.Capability, f.BillingMode, f.PromptVersion = ai.OperationOwnedTextVerification, ai.CapabilityOwnedTextVerification, ai.ModelUsageOnly, ai.OwnedTextTestVersion
				p.Account = ai.OwnedTextTestAccount(owner, m.Provider)
				q.Owned = &ai.OwnedTextTestEvidence{Template: m.Channel, InferenceSHA: ownedInferenceSHA(m), SourceSHA: strings.Repeat("a", 64)}
			}
			return f
		}
		f := claim("generation", 400000)
		read := func(ability string) bool {
			got, found, e := ledger.AbilityProof(ctx, m, f.ModelID, f.ConfigurationVersion, f.PolicyVersion, "model-test", ability, 1)
			require.NoError(t, e)
			if found {
				require.Equal(t, f.InvocationID, got.InvocationID)
			}
			return found
		}
		ok, err := ledger.ClaimTextTest(ctx, f, allow)
		require.NoError(t, err)
		require.True(t, ok)
		require.False(t, read("generation"))
		ok, err = ledger.ClaimTextTest(ctx, f, allow)
		require.NoError(t, err)
		require.False(t, ok)
		q := f.PlatformVerification.TextTest
		q.Ability = "editing"
		_, err = ledger.ClaimTextTest(ctx, f, allow)
		require.ErrorIs(t, err, ai.ErrInvalidInvocationUsage)
		q.Ability = "generation"
		_, err = ledger.ClaimTextTest(ctx, claim("editing", 200000), allow)
		require.ErrorIs(t, err, ai.ErrPlatformVerificationPayerBusy)
		f.PlatformVerification.Sent, f.PlatformVerification.Passed = true, true
		f.UsageKnown, f.Outcome, f.FinishedAt = true, ai.InvocationSucceeded, time.Now().UTC()
		f.BillableUsage = &ai.BillableModelUsage{MappingVersion: ai.QwenImageCountV1, Complete: true, OutputImageItems: 1}
		require.NoError(t, ledger.RecordInvocation(ctx, f))
		require.NoError(t, ledger.RecordInvocation(ctx, f))
		require.True(t, read("generation"))
		require.False(t, read("editing"))
		require.False(t, read(""))
		_, err = ledger.ClaimTextTest(ctx, claim("editing", 300001), allow)
		require.ErrorIs(t, err, store.ErrOpenAITextProbeBudget)
		latest := claim("generation", 300000)
		ok, err = ledger.ClaimTextTest(ctx, latest, allow)
		require.NoError(t, err)
		require.True(t, ok)
		require.False(t, read("generation"))
		latest.ErrorCode, latest.Outcome, latest.FinishedAt = "rejected_before_dispatch", ai.InvocationFailed, time.Now().UTC()
		require.NoError(t, ledger.RecordInvocation(ctx, latest))
		require.False(t, read("generation"))
	}
}
