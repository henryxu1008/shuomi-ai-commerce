package routeconfiguration

import (
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
)

func TestDecisionUsesSelectedTextWithinOriginalEnvelope(t *testing.T) {
	c, store := setupTitleCatalog(t)
	const org = "org"
	ctx := t.Context()
	svc := &d.SharedModelService{Catalog: c, Repository: store}
	reader := SharedTextReader{Service: svc}
	conn := store.accounts[cred.PlatformOwner].reg.ConnectionID
	fixed := store.heads[d.PlatformChannelScope(conn)].Payload.PlatformChannel.Reference()
	extra := store.heads[d.PlatformRegisteredTextScope(conn)].Payload.PlatformChannel.TextModels[0].Reference(conn)
	scope := d.Scope{OrganizationID: org, Capability: d.SharedModelCapability}
	choice := store.heads[scope].Payload.SharedModels
	for _, op := range []ai.Operation{ai.OperationProductSelectionDecision, ai.OperationProductResearchDecision} {
		key := governed.RouteKey{OrganizationID: org, Operation: op}
		choice.Text = store.owned.Reference()
		original, err := reader.ReadPolicy(ctx, key)
		require.NoError(t, err)
		require.Equal(t, ai.ModelUsageOnly, original.Profile.BillingMode)
		for _, ref := range []d.ModelBindingReference{extra, fixed} {
			choice.Text = ref
			c.DecisionLimits = agent.Limits{}
			_, _, err = svc.ReadModelPurpose(ctx, org, op, "")
			require.ErrorIs(t, err, d.ErrNeedsConfiguration)
			c.DecisionLimits = agent.Limits{Tokens: 40960, CostMicros: 61440, Steps: 8, ModelCalls: 3, Currency: "USD", Runtime: 110 * time.Second}
			sc := d.Scope{OrganizationID: org, Capability: string(op)}
			id := c.Catalog.Candidates(sc)[0]
			def := c.Catalog.definitions[sc][id]
			// No independent point limit means the original member budget
			// remains in force for exact partitions. Fix the reservation to
			// this model's full envelope, never an FX conversion of a budget.
			def.MaximumMicropoints = 0
			c.Catalog.definitions[sc][id] = def
			first, e := reader.ReadPolicy(ctx, key)
			require.NoError(t, e)
			require.Equal(t, ref.ID, first.Profile.ClientName)
			full, e := first.Profile.OfficialTariff.ReserveTextMicropoints(first.Profile.MaximumPromptTokens, first.Profile.MaximumCompletionTokens)
			require.NoError(t, e)
			require.Positive(t, full)
			require.Equal(t, full, first.TextPurposeSpendLimits.MaximumMicropoints)
			def.MaximumMicropoints = 22000000
			c.Catalog.definitions[sc][id] = def
			q, _, err := svc.ReadModelPurpose(ctx, org, op, "")
			require.NoError(t, err, q.Reason)
			policy, err := reader.ReadPolicy(ctx, key)
			require.NoError(t, err)
			require.Equal(t, ref.ID, policy.Profile.ClientName)
			require.Equal(t, cred.PlatformOwner, policy.CredentialOwner)
			require.True(t, governed.SupportsSharedDecision(policy.Profile, op))
			require.Equal(t, ai.ModelPlatformPoints, policy.Profile.BillingMode)
			require.EqualValues(t, 30720, policy.TextPurposeSpendLimits.MaximumCostMicros)
			require.Positive(t, policy.TextPurposeSpendLimits.MaximumMicropoints)
			const content = string(ai.OperationProductContentDecision)
			source, _, e := svc.ReadModelPurpose(ctx, org, ai.OperationProductContentDecision, ai.ContentDescription)
			require.NoError(t, e)
			require.True(t, c.DecisionFromText(org, op, source).Ready)
			prior := source.TextPurposeSpendLimits
			source.TextPurposeSpendLimits = map[string]ai.TextPurposeSpendLimits{content: {MaximumMicropoints: full - 1}}
			require.False(t, c.DecisionFromText(org, op, source).Ready)
			source.TextPurposeSpendLimits = prior
			source.TextCapacities = map[string]ai.TextCapacityEvidence{content: {ValidUntil: 1}}
			rejected := c.DecisionFromText(org, op, source)
			require.False(t, rejected.Ready)
			require.Equal(t, "MODEL_EVIDENCE_MISSING", rejected.Reason)
			view, err := svc.ModelPurposes(ctx, org, string(op))
			require.NoError(t, err)
			require.True(t, view.Rows[0].Current.Ready)
			require.NotEmpty(t, view.Options)
			def.MaximumMicropoints = -1
			c.Catalog.definitions[sc][id] = def
			_, _, err = svc.ReadModelPurpose(ctx, org, op, "")
			require.ErrorIs(t, err, d.ErrNeedsConfiguration)
			def.MaximumMicropoints = full - 1
			c.Catalog.definitions[sc][id] = def
			_, _, err = svc.ReadModelPurpose(ctx, org, op, "")
			require.ErrorIs(t, err, d.ErrNeedsConfiguration)
			_, _, err = svc.ReadModelPurpose(ctx, org, ai.OperationProductContentDecision, ai.ContentDescription)
			require.NoError(t, err, "one blocked purpose must not disable another")
		}
	}
}
