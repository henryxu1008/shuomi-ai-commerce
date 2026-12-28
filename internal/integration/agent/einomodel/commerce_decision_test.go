package einomodel

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent/goalresult"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
)

// Replays the boundary output of a round already durably recorded by the
// SDK (covered separately on loopback). Never constructs a live transport.
type completedCommerceTestRound struct {
	usage governed.ObservedUsage
	err   error
}

func (m completedCommerceTestRound) GenerateWithGates(ctx context.Context, i ai.TextInputIdentity, q ai.TextQuote, validate func(string) error, check func(context.Context) error, send func(context.Context) (func(), error)) (governed.TextOutput, error) {
	if err := check(ctx); err != nil {
		return governed.TextOutput{}, errors.Join(governed.ErrNotDispatched, err)
	}
	cleanup, err := send(ctx)
	if err != nil {
		return governed.TextOutput{}, errors.Join(governed.ErrNotDispatched, err)
	}
	if cleanup != nil {
		defer cleanup()
	}
	return governed.TextOutput{Usage: m.usage}, m.err
}

// The public projection can be a different domain shape. No full Binding,
// prior-model token receipt, ledger proof or hidden owner key should appear.
func TestCommerceDecisionQuotesOnlyPublicProjection(t *testing.T) {
	id := agent.ExecutionIdentity{OrganizationID: "shop-org", ActorID: "private-user", MemberID: "private-member"}
	b, e := agent.NewMessageGoalBinding("1715a430-4a84-42a1-8612-a9168ac96311", "255410a2-2b20-4087-aa17-d7212da45701", id.MemberID, "")
	require.NoError(t, e)
	conn := ai.ScopedCommandID("uc-", "connection", id.OrganizationID, id.ActorID, "fixture")
	p := ai.ModelProfile{ProviderID: "openai", ModelID: "owned-example", OwnedTextSnapshot: "owned-example", OwnedTextEvidence: "private-owner-receipt",
		ConnectionID: conn, ClientName: ai.ScopedCommandID("um-", "owned-model", id.OrganizationID, conn, "owned-example"), CredentialVersion: "private-key-version",
		EndpointIdentityDigest: fmt.Sprintf("%x", sha256.Sum256([]byte(ai.OfficialOpenAITextEndpoint))), RoutingPolicyVersion: "route-version",
		AdapterKind: "openai-responses", AdapterPolicyVersion: ai.PlatformOpenAITextPolicy, CommerceDecisionEvidence: strings.Repeat("1", 64),
		UsageMappingVersion: "openai-text-v1", BillingMode: ai.ModelUsageOnly, PromptVersion: ai.CommerceDecisionPrompt, OutputSchemaVersion: ai.CommerceDecisionSchema,
		MaximumPromptTokens: 32768, MaximumCompletionTokens: 256, MaximumInputBytes: 64 << 10, MaximumOutputBytes: 16 << 10, DeadlineBound: time.Second}
	profile := aiworkbench.CommerceGoalProfile{Model: p, RouteID: p.ClientName, Revision: p.RoutingPolicyVersion, DisclosureRevision: "disclosure-fixture", CredentialOwner: id.OrganizationID, Qualification: strings.Repeat("2", 64), Limits: agent.Limits{Steps: 8, ModelCalls: 3, Tokens: 80000, CostMicros: 100000, Currency: "USD", Runtime: time.Minute}}
	bound, e := NewCommerceDecisionModel(new(governed.Executor), id, profile, nil)
	require.NoError(t, e)
	model := bound.(*commerceDecisionModel)
	_, e = NewCommerceDecisionModel(new(governed.Executor), id, profile, []ai.PlainReplyTurn{{User: "different task", Assistant: "sensitive history"}})
	require.Error(t, e)
	bad := profile
	bad.CredentialOwner = "different-enterprise"
	_, e = NewCommerceDecisionModel(new(governed.Executor), id, bad, nil)
	require.Error(t, e)
	ref := commercetool.ToolRef{ID: "ecommerce.item.read", Version: "v1.0.0"}
	in := agent.ModelInput{AgentRunID: "run", Binding: b, GoalSummary: "What do we know?", GoalTools: []agent.GoalTool{{Ref: ref, Description: "read"}},
		History:             []agent.Observation{{Step: 1, CallID: "private-inv-123", InvocationID: "private-inv-123"}, {Step: 2, Tool: ref, CallID: "run:step:2", AuditStatus: commercetool.AuditStatusRecorded, Output: json.RawMessage(`{"publicFact":"synthetic blue"}`)}},
		GoalObservationRefs: map[string][]string{"run:step:2": {"s1"}}}
	input, q, _, e := model.prepare(in)
	require.NoError(t, e)
	require.True(t, q.MaximumTokens > 0)
	require.Contains(t, input.Prompt, "synthetic blue")
	require.Contains(t, input.Prompt, "s1")
	for _, hidden := range []string{id.OrganizationID, id.ActorID, id.MemberID, b.ContextID, b.MessageGoal.ConversationID, p.CredentialVersion, p.OwnedTextEvidence, p.CommerceDecisionEvidence, model.profile.Qualification, "private-inv-123"} {
		require.NotContains(t, input.Prompt, hidden)
	}
	// A known billed overrun is not an unknown send. Preserve the count and
	// original invocation, admit no action, and keep enterprise accounting usage-only.
	model.exec = completedCommerceTestRound{usage: governed.ObservedUsage{Known: true, PromptTokens: 32, CompletionTokens: 270, TotalTokens: 302}, err: errors.Join(governed.ErrObservedInvalidSettled, governed.ErrCommerceUsageExceeded)}
	in.UpperBound, e = model.Quote(t.Context(), in)
	require.NoError(t, e)
	in.InvocationID = agent.StepCallID(in.AgentRunID, 1)
	round, e := model.Decide(agent.WithMessageGoalDisclosure(t.Context(), func(context.Context) error { return nil }), in)
	require.ErrorIs(t, e, agent.ErrTaskUsageExceeded)
	require.True(t, round.Usage.Known)
	require.Equal(t, int64(302), round.Usage.Tokens)
	require.Equal(t, in.InvocationID, round.InvocationID)
	require.True(t, round.Usage.UsageOnly)
	require.Empty(t, round.Action.Kind)
	round, e = model.Decide(t.Context(), in)
	require.ErrorIs(t, e, agent.ErrModelNotDispatched)
	require.True(t, round.Usage.Known)
	require.Zero(t, round.Usage.Tokens)
	// The original account owner's reasons may change the stop reason only
	// after the executor has proved the round never reached the supplier.
	for _, tc := range []struct {
		name                     string
		category                 ai.ErrorCategory
		notSent, unknown, budget bool
	}{
		{"task-cap", ai.ErrorBudgetExceeded, true, false, true}, {"account-balance", ai.ErrorOrganizationPointBalance, true, false, true},
		{"member-limit", ai.ErrorMemberPointLimit, true, false, true}, {"other-error", ai.ErrorProviderRejected, true, false, false},
		{"ambiguous-account-balance", ai.ErrorOrganizationPointBalance, true, true, false}, {"unconfirmed-member-limit", ai.ErrorMemberPointLimit, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var failure error = ai.NewError(tc.category, "fixture", nil)
			if tc.notSent {
				failure = errors.Join(governed.ErrNotDispatched, failure)
			}
			if tc.unknown {
				failure = errors.Join(governed.ErrOutcomeUnknown, failure)
			}
			copy := *model
			copy.exec = completedCommerceTestRound{err: failure}
			result, err := copy.Decide(agent.WithMessageGoalDisclosure(t.Context(), func(context.Context) error { return nil }), in)
			require.Equal(t, tc.budget, errors.Is(err, agent.ErrTaskBudgetExceeded))
			require.Equal(t, in.InvocationID, result.InvocationID)
			require.Equal(t, tc.notSent && !tc.unknown, errors.Is(err, agent.ErrModelNotDispatched))
			require.Equal(t, tc.notSent && !tc.unknown, result.Usage.Known)
			require.Zero(t, result.Usage.Tokens)
			require.Empty(t, result.Action.Kind)
		})
	}
	in.History[1].Output = json.RawMessage(`{"proof":"unsafe","publicFact":"blue"}`)
	_, _, _, e = model.prepare(in)
	require.Error(t, e)
}

// Counted routes allocate the original Run's residual allowance at Quote and
// at Decide without mutating the qualified route or treating bytes as a Count.
func TestCountedCommerceDecisionAdaptsToRemainingRun(t *testing.T) {
	id := agent.ExecutionIdentity{OrganizationID: "shop-org", ActorID: "actor", MemberID: "member"}
	binding, err := agent.NewMessageGoalBinding("1715a430-4a84-42a1-8612-a9168ac96311", "255410a2-2b20-4087-aa17-d7212da45701", id.MemberID, "")
	require.NoError(t, err)
	now := time.Now()
	conn := ai.ScopedCommandID("uc-", "connection", id.OrganizationID, id.ActorID, "fixture")
	model := "fixture-model"
	version := ai.CommerceDecisionSchemaV2
	protocol, ok := ai.CommerceProtocolForSchema(version)
	require.True(t, ok)
	p := ai.ModelProfile{CommerceExecutionVersion: ai.CommerceExecutionCountedStreamV1, ClientName: ai.ScopedCommandID("um-commerce-", "purpose", id.OrganizationID, conn, model), ConnectionID: conn,
		ProviderID: "openai", AdapterKind: "openai-responses", ModelID: model, EndpointIdentityDigest: fmt.Sprintf("%x", sha256.Sum256([]byte(ai.OfficialOpenAITextEndpoint))),
		CredentialVersion: "private-version", RoutingPolicyVersion: "route-version", AdapterPolicyVersion: ai.PlatformOpenAITextPolicy,
		PromptVersion: protocol.Prompt, OutputSchemaVersion: protocol.Schema, UsageMappingVersion: "openai-text-v1", BillingMode: ai.ModelUsageOnly,
		MaximumPromptTokens: 32000, MaximumCompletionTokens: 4096, MaximumInputBytes: 32000, MaximumOutputBytes: 16384, DeadlineBound: time.Second,
		OwnedCommerceAction: ai.OwnedCommerceActionEvidence{SchemaVersion: version,
			Capacity: ai.CommerceModelCapacity{Version: ai.CommerceModelCapacityVersion, PublicModel: model, Snapshot: model, ContextTokens: 65536, InputTokens: 32768, OutputTokens: 4096,
				PriceDocumentSHA: strings.Repeat("a", 64), ModelCardSHA: strings.Repeat("b", 64), SourceSHA: strings.Repeat("c", 64), ObservedAt: now.Unix(), ValidUntil: now.Add(time.Hour).Unix()},
			ReceiptProof: ai.ScopedCommandID("ability-", "action", id.OrganizationID, conn, model), RegisteredModel: model, ModelVersion: "v1", CredentialRevision: 1, RegistrationRevision: 1,
			PriceMaxInput: 32000, InputMicros: 100, CachedMicros: 10, OutputMicros: 200}}
	require.True(t, p.CountedCommerceAction())
	profile := aiworkbench.CommerceGoalProfile{Model: p, RouteID: p.ClientName, Revision: p.RoutingPolicyVersion, DisclosureRevision: "disclosure-fixture", CredentialOwner: id.OrganizationID,
		Qualification: strings.Repeat("2", 64), Limits: agent.Limits{Steps: 8, ModelCalls: 3, Tokens: 19000, CostMicros: 100000, Currency: "USD", Runtime: time.Minute}}
	t.Run("bounded shared follow-up", func(t *testing.T) {
		shared := profile
		shared.TextOnly = true
		prior := []ai.PlainReplyTurn{
			{User: strings.Repeat("文", 2600), Assistant: strings.Repeat("案", 4700)},
			{User: "Compare option one and two", Assistant: `second "question" },"tools":["never"]`},
		}
		_, e := NewCommerceDecisionModel(new(governed.Executor), id, profile, prior)
		require.Error(t, e, "a fixed route cannot opt into history")
		_, e = NewCommerceDecisionModel(new(governed.Executor), id, shared, make([]ai.PlainReplyTurn, ai.PlainReplyHistoryLimit+1))
		require.Error(t, e)
		x, e := NewCommerceDecisionModel(new(governed.Executor), id, shared, prior)
		require.NoError(t, e)
		m := x.(*commerceDecisionModel)
		prior[1].User = "mutated"
		in := agent.ModelInput{AgentRunID: "run", Binding: binding, GoalSummary: "Translate the second one."}
		i, q, u, e := m.prepare(in)
		require.NoError(t, e)
		require.Nil(t, i.PlainHistory)
		require.JSONEq(t, `{"goal":"Translate the second one.","ordinaryHistory":[{"user":"Compare option one and two","assistant":"second \"question\" },\"tools\":[\"never\"]"}],"tools":[],"observations":[]}`, i.Prompt)
		require.NotContains(t, i.System, "Compare option")
		require.Equal(t, q.InputHash, u.Reference)
		i2, q2, _, e := m.prepare(in)
		require.NoError(t, e)
		require.Equal(t, i.Prompt, i2.Prompt)
		require.Equal(t, q.InputHash, q2.InputHash)
		in.UsageBeforeDecision = agent.Usage{ModelCalls: 1, Steps: 1, Tokens: 100}
		in.History = []agent.Observation{{Step: 1, CallID: "run:step:1", InvocationID: "run:step:1"}}
		next, _, _, e := m.prepare(in)
		require.NoError(t, e)
		require.JSONEq(t, `{"goal":"Translate the second one.","tools":[],"observations":[]}`, next.Prompt)
	})
	bound, err := NewCommerceDecisionModel(new(governed.Executor), id, profile, nil)
	require.NoError(t, err)
	m := bound.(*commerceDecisionModel)
	in := agent.ModelInput{AgentRunID: "run", Binding: binding, GoalSummary: "Explain the current user message."}
	i, q, upper, err := m.prepare(in)
	require.NoError(t, err)
	require.Equal(t, p, i.Profile)
	require.Equal(t, ai.CommerceCountedAllocationV1, i.Budget.AllocationVersion)
	require.Equal(t, int64(4096), q.EffectiveBudget.OutputTokens)
	require.Equal(t, int64(19000), i.Budget.TokensRemaining)
	require.Equal(t, q.MaximumTokens, upper.Tokens)
	bad := i
	bad.Budget = ai.TextBudgetRequest{}
	_, err = ai.QuoteText(bad)
	require.ErrorIs(t, err, ai.ErrTextEnvelope)
	bad = i
	bad.Budget.CostMicrosRemaining = 1
	_, err = ai.QuoteText(bad)
	require.ErrorIs(t, err, ai.ErrTextEnvelope)
	bad = i
	bad.Profile.CommerceExecutionVersion = "future-unknown"
	require.Error(t, bad.Profile.Validate())
	old := i
	old.Profile.CommerceExecutionVersion = ""
	_, err = ai.QuoteText(old)
	require.ErrorIs(t, err, ai.ErrTextEnvelope)
	old.Budget = ai.TextBudgetRequest{}
	oldQuote, err := ai.QuoteText(old)
	require.NoError(t, err)
	require.Equal(t, p.MaximumPromptTokens+p.MaximumCompletionTokens, oldQuote.MaximumTokens)
	// A small context can still execute a small actual round; independent
	// documented maxima do not fit simultaneously, but the selected pair must.
	small := i
	small.Profile.OwnedCommerceAction.Capacity.ContextTokens = q.EffectiveBudget.WireBytes + 600
	small.Profile.OwnedCommerceAction.Capacity.InputTokens = small.Profile.OwnedCommerceAction.Capacity.ContextTokens
	small.Profile.OwnedCommerceAction.Capacity.OutputTokens = small.Profile.OwnedCommerceAction.Capacity.ContextTokens
	small.Profile.MaximumPromptTokens = small.Profile.OwnedCommerceAction.Capacity.ContextTokens - 16
	small.Profile.MaximumCompletionTokens = min(int64(4096), small.Profile.OwnedCommerceAction.Capacity.ContextTokens-1)
	small.Profile.MaximumInputBytes = int(small.Profile.MaximumPromptTokens)
	require.Greater(t, small.Profile.MaximumPromptTokens+small.Profile.MaximumCompletionTokens, small.Profile.OwnedCommerceAction.Capacity.ContextTokens)
	require.NoError(t, small.Profile.Validate())
	limited, err := ai.QuoteText(small)
	require.NoError(t, err)
	require.Equal(t, small.Profile.OwnedCommerceAction.Capacity.ContextTokens, limited.MaximumTokens)
	require.Equal(t, int64(600), limited.EffectiveBudget.OutputTokens)
	small.Profile.CommerceExecutionVersion = ""
	require.Error(t, small.Profile.Validate(), "the old non-adaptive profile still requires the simultaneous bounds")

	require.Less(t, q.MaximumTokens, p.MaximumPromptTokens+p.MaximumCompletionTokens)
	// Later round has just enough allowance for the same input + 500 output.
	in.UsageBeforeDecision = agent.Usage{Steps: 1, ModelCalls: 1, Tokens: profile.Limits.Tokens - q.EffectiveBudget.WireBytes - 500}
	second, shrunk, _, err := m.prepare(in)
	require.NoError(t, err)
	require.Equal(t, i.Profile, second.Profile)
	require.Equal(t, 2, second.Budget.ModelCallsRemaining)
	require.InDelta(t, 500, shrunk.EffectiveBudget.OutputTokens, 2)
	require.Equal(t, second.Budget.TokensRemaining, shrunk.MaximumTokens)
	require.NotEqual(t, q.InputHash, shrunk.InputHash)
	// The original Quote is not accepted after the Run's remaining allowance changes.
	in.UpperBound = upper
	in.InvocationID = agent.StepCallID(in.AgentRunID, 2)
	_, err = m.Decide(t.Context(), in)
	require.ErrorIs(t, err, agent.ErrUnavailable)
	in.UsageBeforeDecision.Tokens = profile.Limits.Tokens - 15
	_, err = m.Quote(t.Context(), in)
	require.ErrorIs(t, err, ai.ErrTextBudgetInsufficient)
	in.UsageBeforeDecision = agent.Usage{ModelCalls: profile.Limits.ModelCalls}
	_, err = m.Quote(t.Context(), in)
	require.ErrorIs(t, err, ai.ErrTextBudgetInsufficient)

	t.Run("platform-shared-run", func(t *testing.T) {
		p.ClientName, p.BillingMode, p.Currency = ai.PlatformTextBindingID(conn, model), ai.ModelPlatformPoints, "USD"
		p.CostPricingVersion = "synthetic-v1"
		p.InputMicrosPerMillion, p.OutputMicrosPerMillion = 2000000, 10000000
		p.OwnedCommerceAction.InputMicros, p.OwnedCommerceAction.OutputMicros, p.OwnedCommerceAction.CachedMicros = 2000000, 10000000, 100000
		p.OfficialTariff = ai.OfficialModelTariff{UnitVersion: ai.AIPointMicrounitV1, PriceVersion: p.CostPricingVersion, FXVersion: "fixture", Currency: "USD", CNYMicrosPerCurrencyUnit: 7000000, Model: model, Channel: "openai-direct", UsageVersion: "openai-text-v1", Rates: ai.OfficialModelRates{InputText: 2000000, OutputText: 10000000, CachedInputText: 100000}}
		p.PlatformTextLimits = ai.TextPurposeSpendLimits{MaximumCostMicros: 100000, MaximumMicropoints: 70000000}
		profile.Model, profile.RouteID, profile.CredentialOwner, profile.MaxMicropoints = p, p.ClientName, cred.PlatformOwner, 70000000
		billed := &ai.BillableModelUsage{Complete: true, MappingVersion: "openai-text-v1", InputText: 1000, CachedInputText: 900, OutputText: 10}
		round := completedCommerceTestRound{usage: governed.ObservedUsage{Known: true, PromptTokens: 1000, CompletionTokens: 10, TotalTokens: 1010, BillableUsage: billed}, err: governed.ErrObservedInvalidSettled}
		gate := func(context.Context, ai.TextInputIdentity) (func(), error) { return nil, nil }
		_, err := NewCommerceDecisionModel(round, id, profile, []ai.PlainReplyTurn{{User: "prior", Assistant: "previous answer"}}, gate)
		require.ErrorIs(t, err, agent.ErrUnavailable)
		paid, err := NewCommerceDecisionModel(round, id, profile, nil, gate)
		require.NoError(t, err)
		in.UsageBeforeDecision = agent.Usage{Steps: 1, ModelCalls: 1, Tokens: 1000, CostMicros: 70000}
		next, quote, upper, err := paid.(*commerceDecisionModel).prepare(in)
		require.NoError(t, err)
		require.Equal(t, int64(100000), next.CommerceTaskBudget.MaxCostMicros)
		require.Equal(t, int64(30000), next.Budget.CostMicrosRemaining)
		require.Equal(t, int64(21000000), next.Budget.PointsRemaining)
		require.LessOrEqual(t, quote.MaximumCostMicros, next.Budget.CostMicrosRemaining)
		require.LessOrEqual(t, upper.BudgetMicropoints, next.Budget.PointsRemaining)
		in.UpperBound, in.InvocationID = upper, agent.StepCallID(in.AgentRunID, 2)
		result, err := paid.Decide(agent.WithMessageGoalDisclosure(t.Context(), func(context.Context) error { return nil }), in)
		require.ErrorIs(t, err, agent.ErrModelInvalidOutput)
		require.Equal(t, int64(390), result.Usage.CostMicros)
		require.False(t, result.Usage.UsageOnly)
		in.UsageBeforeDecision.CostMicros = 100000
		_, err = paid.Quote(t.Context(), in)
		require.ErrorIs(t, err, ai.ErrTextBudgetInsufficient)
	})
}

func TestCommerceDecisionUsesOneActionAndOnlyLocalDisclosedRefs(t *testing.T) {
	menu := commercetool.ToolRef{ID: "ecommerce.item.read", Version: "v1.0.0"}
	in := agent.ModelInput{AgentRunID: "run", GoalTools: []agent.GoalTool{{Ref: menu, Description: "read"}}, History: []agent.Observation{{Step: 2, Tool: menu, CallID: "run:step:2", AuditStatus: commercetool.AuditStatusRecorded, Output: json.RawMessage(`{"any":"public shape"}`)}}, GoalObservationRefs: map[string][]string{"run:step:2": {"s1", "next"}}}
	requests := []struct{ name, raw, kind string }{
		{"new-read", `{"action":{"kind":"tool","tool":{"id":"ecommerce.item.read","version":"v1.0.0"},"from":null}}`, "tool"},
		{"follow-up", `{"action":{"kind":"tool","tool":{"id":"ecommerce.item.read","version":"v1.0.0"},"from":{"callId":"run:step:2","refs":["s1"]}}}`, "tool"},
		{"page", `{"action":{"kind":"tool","tool":{"id":"ecommerce.item.read","version":"v1.0.0"},"from":{"callId":"run:step:2","refs":["next"]}}}`, "tool"},
		{"advisory", `{"action":{"kind":"propose","text":"Source lacks demand figures.","sources":[{"callId":"run:step:2","refs":["s1"]}]}}`, "propose"},
		{"stop", `{"action":{"kind":"interrupt","reason":"No comparison price."}}`, "interrupt"},
		{"different-skill", `{"action":{"kind":"tool","tool":{"id":"ecommerce.item.buy","version":"v1.0.0"},"from":null}}`, ""},
		{"fabricated-source", `{"action":{"kind":"propose","text":"seller claims","sources":[{"callId":"run:step:2","refs":["s2"]}]}}`, ""},
		{"other-run", `{"action":{"kind":"propose","text":"a","sources":[{"callId":"other:step:2","refs":["s1"]}]}}`, ""},
		{"no-citations", `{"action":{"kind":"propose","text":"invented","sources":[]}}`, ""},
		{"provider-tool-call", `{"function_call":{"name":"buy"}}`, ""},
		{"mixed-kind", `{"action":{"kind":"interrupt","reason":"stop","text":"actually buy"}}`, ""},
		{"two-actions", `{"action":[{"kind":"interrupt","reason":"a"},{"kind":"interrupt","reason":"b"}]}`, ""},
		{"duplicate", `{"action":{"kind":"interrupt","reason":"a","reason":"b"}}`, ""},
		{"authorizes-cost", `{"action":{"kind":"interrupt","reason":"x"},"maxMicropoints":999}`, ""},
		{"raw-proof", `{"action":{"kind":"propose","text":"x","sources":[{"callId":"run:step:2","refs":["s1"],"proof":"trust-me"}]}}`, ""},
		{"trailing", `{"action":{"kind":"interrupt","reason":"x"}} {}`, ""},
	}
	for _, tc := range requests {
		t.Run(tc.name, func(t *testing.T) {
			a, e := commerceAction(tc.raw, in)
			if tc.kind == "" {
				require.Error(t, e)
				require.Empty(t, a.Kind)
				return
			}
			require.NoError(t, e)
			require.Equal(t, tc.kind, a.Kind)
			if tc.kind == "propose" {
				require.Equal(t, goalresult.Kind, a.DomainProposal.Kind)
			}
		})
	}
}

func TestVersionedCommercePreparationIsNotTextOrExecution(t *testing.T) {
	const ready = `{"action":{"kind":"prepare","operation":{"id":"collection.create_own_product","version":"v1.0.0"},"args":{"title":"Desk tray","description":"","brand":null,"attributes":[],"variants":[{"attributes":[],"evidence":"SKU X1, 0 in stock","sku":"X1","priceSuggestion":null,"stockSuggestion":{"quantity":0,"evidence":"0 in stock"}}],"questions":["Price and currency?"]}}}`
	in := agent.ModelInput{GoalSummary: "Add my own Desk tray; SKU X1, 0 in stock"}
	a, err := commerceActionForSchema(ready, in, ai.CommerceDecisionSchemaV2)
	require.NoError(t, err)
	require.Equal(t, "propose", a.Kind)
	var result goalresult.Result
	require.NoError(t, json.Unmarshal(a.DomainProposal.Payload, &result))
	require.NotNil(t, result.Preparation)
	require.Contains(t, string(result.Preparation.Args), `"quantity":0`)
	require.NotContains(t, string(result.Preparation.Args), "priceSuggestion")
	require.Empty(t, result.Text)
	// A cropped quote from a larger statement remains a preparation, but
	// cannot auto-fill even an exact literal zero from incomplete evidence.
	cropped := agent.ModelInput{GoalSummary: "Add my own Desk tray SKU X1, 0 in stock."}
	croppedAction, err := commerceActionForSchema(ready, cropped, ai.CommerceDecisionSchemaV2)
	require.NoError(t, err)
	var croppedResult goalresult.Result
	require.NoError(t, json.Unmarshal(croppedAction.DomainProposal.Payload, &croppedResult))
	require.NotNil(t, croppedResult.Preparation)
	require.Contains(t, string(croppedResult.Preparation.Args), `"sku":"X1"`)
	require.NotContains(t, string(croppedResult.Preparation.Args), `"quantity":0`)
	require.NotContains(t, string(croppedResult.Preparation.Args), "stockSuggestion")
	for _, raw := range []string{ready, strings.Replace(ready, "v1.0.0", "v2.0.0", 1), strings.Replace(ready, "collection.create_own_product", "collection.publish", 1), strings.Replace(ready, `"title":"Desk tray"`, `"title":"Desk tray","extra":0`, 1)} {
		_, err = commerceActionForSchema(raw, in, ai.CommerceDecisionSchema)
		require.Error(t, err)
		if raw != ready {
			_, err = commerceActionForSchema(raw, in, ai.CommerceDecisionSchemaV2)
			require.Error(t, err)
		}
	}
	in.History = []agent.Observation{{Step: 1}}
	_, err = commerceActionForSchema(ready, in, ai.CommerceDecisionSchemaV2)
	require.Error(t, err)
	in.History = nil
	raw, _ := json.Marshal(map[string]any{"action": map[string]any{"kind": "propose", "text": ready, "sources": []any{}}})
	a, err = commerceActionForSchema(string(raw), in, ai.CommerceDecisionSchemaV2)
	require.NoError(t, err)
	result = goalresult.Result{}
	require.NoError(t, json.Unmarshal(a.DomainProposal.Payload, &result))
	require.Nil(t, result.Preparation)
	require.Equal(t, ready, result.Text)
}

func TestCommercePreparationExplicitMultipleRowsAndMissingSpecs(t *testing.T) {
	const prefix = `{"action":{"kind":"prepare","operation":{"id":"collection.create_own_product","version":"v1.0.0"},"args":{"title":"Desk tray","description":"","brand":null,"attributes":[],"variants":`
	const suffix = `,"questions":[]}}}`
	const row1 = `{"attributes":[{"name":"Color","value":"Black"},{"name":"Size","value":"M"}],"evidence":"Black M SKU BM USD 10 stock 0","sku":"BM","priceSuggestion":{"amount":10,"currency":"USD","evidence":"USD 10"},"stockSuggestion":{"quantity":0,"evidence":"stock 0"}}`
	const row2 = `{"attributes":[{"name":"Color","value":"Black"},{"name":"Size","value":"L"}],"evidence":"Black L SKU BL CNY 20","sku":"BL","priceSuggestion":{"amount":20,"currency":"CNY","evidence":"CNY 20"},"stockSuggestion":null}`
	const row3 = `{"attributes":[{"name":"Color","value":"White"},{"name":"Size","value":"M"}],"evidence":"White M SKU WM EUR 12","sku":"WM","priceSuggestion":{"amount":12,"currency":"EUR","evidence":"EUR 12"},"stockSuggestion":null}`
	in := agent.ModelInput{GoalSummary: "Add my own desk tray; Black M SKU BM USD 10 stock 0; Black L SKU BL CNY 20; White M SKU WM EUR 12"}
	ready := prefix + "[" + row1 + "," + row2 + "," + row3 + "]" + suffix
	a, e := commerceActionForSchema(ready, in, ai.CommerceDecisionSchemaV2)
	require.NoError(t, e)
	var r goalresult.Result
	require.NoError(t, json.Unmarshal(a.DomainProposal.Payload, &r))
	require.NotNil(t, r.Preparation)
	var rows struct{ Rows []map[string]any }
	require.NoError(t, json.Unmarshal(r.Preparation.Args, &rows))
	require.Len(t, rows.Rows, 3)
	require.Equal(t, "BM", rows.Rows[0]["sku"])
	require.Equal(t, "BL", rows.Rows[1]["sku"])
	require.Equal(t, "WM", rows.Rows[2]["sku"])
	require.NotContains(t, string(r.Preparation.Args), "White L")
	for _, bad := range []string{
		prefix + "[" + row1 + "," + row1 + "]" + suffix,
		strings.Replace(ready, `"variants":[`, `"variant":[`, 1),
		prefix + "null" + suffix,
		strings.Replace(ready, `"stockSuggestion":null`, `"stockSuggestion":{"quantity":0,"evidence":"not given"}`, 1),
	} {
		_, e = commerceActionForSchema(bad, in, ai.CommerceDecisionSchemaV2)
		require.Error(t, e, bad)
	}
	partial1 := `{"attributes":[],"evidence":"SKU BM","sku":"BM","priceSuggestion":null,"stockSuggestion":null}`
	partial2 := `{"attributes":[],"evidence":"SKU BL","sku":"BL","priceSuggestion":null,"stockSuggestion":null}`
	a, e = commerceActionForSchema(prefix+"["+partial1+","+partial2+"]"+suffix, in, ai.CommerceDecisionSchemaV2)
	require.NoError(t, e)
	require.NoError(t, json.Unmarshal(a.DomainProposal.Payload, &r))
	require.NoError(t, json.Unmarshal(r.Preparation.Args, &rows))
	require.Len(t, rows.Rows, 2)
	_, e = commerceActionForSchema(prefix+"["+partial1+","+strings.Replace(partial2, `"sku":"BL"`, `"sku":""`, 1)+"]"+suffix, in, ai.CommerceDecisionSchemaV2)
	require.Error(t, e)
}

func TestLongReplyPolicyDoesNotExpandStructuredAction(t *testing.T) {
	in := agent.ModelInput{PolicyVersion: goalresult.LongReplyPolicy}
	text := strings.Repeat("a", 20<<10)
	raw, err := json.Marshal(map[string]any{"action": map[string]any{"kind": "propose", "text": text, "sources": []string{}}})
	require.NoError(t, err)
	action, err := commerceActionForSchema(string(raw), in, ai.CommerceDecisionSchema)
	require.NoError(t, err)
	require.NotNil(t, action.DomainProposal)
	legacy := in
	legacy.PolicyVersion = "commerce-goal-v1"
	_, err = commerceActionForSchema(string(raw), legacy, ai.CommerceDecisionSchema)
	require.Error(t, err)
	escaped := strings.Repeat("<", 12<<10)
	raw, err = json.Marshal(map[string]any{"action": map[string]any{"kind": "propose", "text": escaped, "sources": []string{}}})
	require.NoError(t, err)
	_, err = commerceActionForSchema(string(raw), in, ai.CommerceDecisionSchema)
	require.Error(t, err)
	raw = []byte(`{"action":{"kind":"interrupt","reason":"clarify"}}` + strings.Repeat(" ", 16<<10))
	_, err = commerceActionForSchema(string(raw), in, ai.CommerceDecisionSchema)
	require.Error(t, err)
}
