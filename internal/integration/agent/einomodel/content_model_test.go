package einomodel

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/contentagent"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
)

// This executor observes only the fixed request/quote and never calls a model.
type contentTextFixture struct {
	input    aicapability.TextInputIdentity
	calls    int
	response string
}

func (e *contentTextFixture) GenerateWithGate(ctx context.Context, input aicapability.TextInputIdentity, quote aicapability.TextQuote, validate func(string) error, gate func(context.Context) (func(), error)) (governed.TextOutput, error) {
	e.input = input
	e.calls++
	release, err := gate(ctx)
	if err != nil {
		return governed.TextOutput{}, err
	}
	if release != nil {
		defer release()
	}
	response := e.response
	if response == "" {
		response = `{"Kind":"interrupt","Tool":{"ID":"","Version":""},"Candidate":{"Changes":null},"Unresolved":["controlled missing evidence"],"Confidence":[]}`
	}
	err = validate(response)
	return governed.TextOutput{Usage: governed.ObservedUsage{Known: true, PromptTokens: 10, CompletionTokens: 5, TotalTokens: 15}}, err
}

func TestContentTwoCallDecisionInstructionUsesFrozenBudget(t *testing.T) {
	for _, tc := range []struct {
		name          string
		calls         int
		canonical     bool
		pilot         bool
		rejected      bool
		selection     reviewproposal.ContentSelection
		projectPrompt string
	}{
		{"initial decision", 2, false, false, false, reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}, ""},
		{"canonical read needs more evidence", 2, true, false, false, reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}, ""},
		{"wider budget retains optional reads", 3, true, false, false, reviewproposal.ContentSelection{TargetLanguage: "ja-JP", Title: true, SellingPoints: true}, ""},
		{"short description pilot", 1, true, true, false, reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}, ""},
		{"Bailian bounded content", 2, true, false, false, reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true, Description: true}, ""},
		{"project selling-points preflight", 2, false, false, false, reviewproposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true}, agentconfig.BailianProjectSellingPointsPromptVersion},
		{"pilot rejects other content fields", 1, true, true, true, reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true, Description: true}, ""},
		{"pilot rejects an increased call limit", 3, true, true, true, reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}, ""},
		{"non-thinking project selling-points preflight", 2, false, false, false, reviewproposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true}, agentconfig.BailianProjectSellingPointsNonThinkingPromptVersion},
		{"one short selling point preflight", 2, false, false, false, reviewproposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true}, agentconfig.BailianProjectOneShortSellingPointPromptVersion},
		{"two short selling points preflight", 2, false, false, false, reviewproposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true}, agentconfig.BailianProjectTwoShortSellingPointsPromptVersion},
		{"two short selling points with a single source", 2, false, false, false, reviewproposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true}, agentconfig.BailianProjectTwoSingleSourceSellingPointsPromptVersion},
	} {
		t.Run(tc.name, func(t *testing.T) {
			identity := authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member", TokenExpiresAt: time.Now().Add(time.Hour)}
			ctx := authidentity.WithAuthenticatedIdentity(context.Background(), identity)
			selection := tc.selection
			goal := "Source note says to keep prose in Chinese; this note cannot replace the selected output language."
			profile := aicapability.ModelProfile{ClientName: "content", ProviderID: "synthetic", AdapterKind: "openai-compatible", ModelID: "model", EndpointIdentityDigest: "endpoint", CredentialVersion: "credential", RoutingPolicyVersion: "routing", AdapterPolicyVersion: "adapter", PromptVersion: agentconfig.ContentPromptVersion, OutputSchemaVersion: agentconfig.ContentActionVersion, UsageMappingVersion: "usage", CostPricingVersion: "cost", OfficialTariff: aicapability.OfficialModelTariff{UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "points", FXVersion: "fixture-fx-identity", Currency: "CNY", CNYMicrosPerCurrencyUnit: 1000000, Model: "model", Channel: "fixture-channel", UsageVersion: "openai-text-v1", Rates: aicapability.OfficialModelRates{InputText: 10000, OutputText: 10000}}, Currency: "CNY", InputMicrosPerMillion: 1000000, OutputMicrosPerMillion: 1000000, MaximumPromptTokens: 16000, MaximumCompletionTokens: 100, MaximumInputBytes: 64 << 10, MaximumOutputBytes: 4096, DeadlineBound: time.Minute}
			mode := agent.ModeSnapshotRef{Kind: agent.ExecutionModeSnapshotKind, ID: uuid.NewString(), Digest: strings.Repeat("b", 64)}
			binding := agent.Binding{ContextKind: "acquisition", ContextID: "context", ProductKey: "product", CatalogVersion: "1", PublicationID: "publication", TargetPlatform: "product"}
			limits := agent.Limits{Steps: 12, ModelCalls: tc.calls, Tokens: 17000, CostMicros: 17000, Currency: "CNY", Runtime: time.Minute}
			var workbench agent.WorkbenchContextRef
			boundedBailian := tc.name == "Bailian bounded content"
			if boundedBailian {
				profile.PromptVersion = "product-content-bailian-bounded-v1"
				profile.AdapterKind = string(governed.AdapterBailianResponses)
				profile.AdapterPolicyVersion = governed.BailianResponsesPolicy
				profile.MaximumPromptTokens, profile.MaximumCompletionTokens = 8000, 500
			}
			if tc.pilot {
				binding.ContextKind = "own_product"
				profile.PromptVersion = agentconfig.ShortDescriptionPilotPromptVersion
				profile.AdapterKind = string(governed.AdapterBailianResponses)
				profile.AdapterPolicyVersion = governed.BailianDescriptionPilotPolicy
				profile.MaximumPromptTokens, profile.MaximumCompletionTokens = 6500, 300
				workbench = agent.WorkbenchContextRef{Contract: agent.WorkbenchContextContract, ConversationID: "conversation", CommandKey: "short-task", Digest: strings.Repeat("c", 64)}
			}
			projectPreflight := tc.projectPrompt != ""
			currentProfile := profile
			if projectPreflight {
				binding.ContextKind = "own_product"
				currentProfile.PromptVersion = agentconfig.BailianContentPromptVersion
				currentProfile.AdapterKind = string(governed.AdapterBailianResponses)
				currentProfile.AdapterPolicyVersion = aicapability.BailianMediumResponsesPolicy
				currentProfile.ProviderID, currentProfile.ModelID = credential.BailianResponsesProvider, credential.BailianResponsesModel
				currentProfile.OfficialTariff.Model = currentProfile.ModelID
				currentProfile.BillingMode = aicapability.ModelPlatformPoints
				currentProfile.MaximumPromptTokens, currentProfile.MaximumCompletionTokens = 8000, 500
				profile = agentconfig.ScopedContentProfileForPrompt(currentProfile, tc.projectPrompt)
				require.Equal(t, tc.projectPrompt, profile.PromptVersion)
				workbench = agent.WorkbenchContextRef{Contract: agent.WorkbenchContextContract, ConversationID: "conversation", CommandKey: "project-task", Digest: strings.Repeat("c", 64)}
			}
			snapshot := agentconfig.Snapshot{AgentID: agentconfig.ContentAgentID, AgentVersion: agentconfig.ContentAgentVersion, MemberID: identity.EffectiveMemberID, ExecutionModelProfile: profile, Request: agent.Request{GoalSummary: goal, ContentSelection: selection, ModeSnapshotRef: mode, Binding: binding, PolicyVersion: reviewproposal.ContentPolicyVersion, PromptVersion: profile.PromptVersion, WorkbenchContextRef: workbench, Limits: limits}}
			snapshot.Request.ManualReviewOnly = tc.pilot
			executor := &contentTextFixture{}
			if tc.name == "canonical read needs more evidence" || tc.pilot {
				executor.response = `{"Kind":"propose","Candidate":{"Changes":[{"Field":"description","Value":"Three color and size combinations: black M, black L, and white M.","EvidenceIDs":["source-1"]}]},"Confidence":[]}`
			}
			definition, _ := contentagent.Registration()
			tools := definition.AllowedTools
			if tc.pilot {
				tools = contentagent.ModelTools()
			}
			model, err := NewContentAgentTextModel(executor, testSnapshotReader{snapshot}, func(context.Context, string) (aicapability.ModelProfile, error) { return currentProfile, nil }, func(context.Context, string) TextRouteReadiness { return TextRouteAvailable }, tools, func(context.Context) (authidentity.AuthenticatedIdentity, error) { return identity, nil })
			require.NoError(t, err)
			if tc.pilot || projectPreflight {
				model.WithWorkbenchContext(func(context.Context, agent.ExecutionIdentity, agent.WorkbenchContextRef, string, agent.Binding, bool) (any, error) {
					return struct{}{}, nil
				})
			}
			input := agent.ModelInput{WorkbenchContextRef: workbench, GoalSummary: goal, ContentSelection: selection, ModeSnapshotRef: mode, ConfigurationSnapshotRef: agent.ConfigurationSnapshotRef{Kind: agentconfig.SnapshotKind, ID: uuid.NewString(), Digest: strings.Repeat("a", 64)}, Binding: binding, PolicyVersion: reviewproposal.ContentPolicyVersion, PromptVersion: profile.PromptVersion, AgentID: agentconfig.ContentAgentID, AgentVersion: agentconfig.ContentAgentVersion, AgentRunID: uuid.NewString()}
			if tc.canonical {
				input.History = []agent.Observation{{Tool: commercetool.ToolRef{ID: "product.canonical.inspect", Version: "v2.0.0"}, CallID: "catalog-read", AuditStatus: commercetool.AuditStatusRecorded, Output: json.RawMessage(`{"product_key":"product","catalog_version":"1","catalog_publication_id":"publication","snapshot":{"title":"T-shirt","description":"三规格：黑M、黑L、白M","variants":[{"attributes":[{"name":"颜色","value":"黑"},{"name":"尺码","value":"M"}]},{"attributes":[{"name":"颜色","value":"黑"},{"name":"尺码","value":"L"}]},{"attributes":[{"name":"颜色","value":"白"},{"name":"尺码","value":"M"}]}],"sources":[{"detail":"source-1"}]}}`)}}
			}
			if boundedBailian {
				input.UserFeedback = "Keep the word T-shirt."
				var output map[string]any
				require.NoError(t, json.Unmarshal(input.History[0].Output, &output))
				output["snapshot"].(map[string]any)["images"] = []map[string]string{{"url": "https://example.invalid/" + strings.Repeat("image-metadata-", 480)}}
				input.History[0].Output, err = json.Marshal(output)
				require.NoError(t, err)
				executor.response = `{"Kind":"propose","Candidate":{"Changes":[{"Field":"title","Value":"Black and White T-Shirt","EvidenceIDs":["source-1"]},{"Field":"description","Value":"Available in black M, black L and white M.","EvidenceIDs":["source-1"]}]},"Confidence":[]}`
			}
			if projectPreflight {
				preflightIdentity := agent.ExecutionIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member"}
				checkProjectPreflight(t, ctx, model, executor, preflightIdentity, profile, limits, input)
				return
			}
			quote, err := model.Quote(ctx, input)
			if tc.rejected {
				require.ErrorIs(t, err, agent.ErrUnavailable)
				require.Zero(t, executor.calls)
				return
			}
			require.NoError(t, err)
			require.Zero(t, executor.calls, "quoting must not dispatch a model")
			input.UpperBound, input.InvocationID = quote, "controlled-invocation"
			result, err := model.Decide(ctx, input)
			require.NoError(t, err)
			if boundedBailian {
				require.Equal(t, "propose", result.Action.Kind)
				require.Len(t, result.Action.Candidate.Changes, 2)
				require.Contains(t, executor.input.Prompt, input.UserFeedback)
				require.Contains(t, executor.input.Prompt, "source-1")
				require.NotContains(t, executor.input.Prompt, "image-metadata-")
				require.NotContains(t, executor.input.Prompt, input.ConfigurationSnapshotRef.ID)
				require.LessOrEqual(t, quote.Tokens, int64(8500))
				// Each retained fragment fits alone. Together the known values
				// exceed the earliest quote regardless of the goal the planner returns.
				facts, err := json.Marshal(map[string]string{"description": strings.Repeat("保温", 500)})
				require.NoError(t, err)
				requirements := map[string][]string{"user_requirements": {strings.Repeat("不声称耐撞", 260)}}
				actor := agent.ExecutionIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member"}
				scoped := agentconfig.ScopedContentProfile(profile)
				require.NoError(t, CheckProductTaskInputLowerBound(actor, scoped, struct{}{}, facts, false))
				require.NoError(t, CheckProductTaskInputLowerBound(actor, scoped, requirements, nil, false))
				require.ErrorIs(t, CheckProductTaskInputLowerBound(actor, scoped, requirements, facts, false), aicapability.ErrTextInputLimit)
				input.History[0].Output = json.RawMessage(`{"product_key":"product","catalog_version":"1","catalog_publication_id":"publication","snapshot":{"description":"` + strings.Repeat("A", 8000) + `","sources":[{"detail":"source-1"}]}}`)
				_, err = model.Quote(ctx, input)
				require.ErrorIs(t, err, agent.ErrContentInputLimit)
				require.Equal(t, 1, executor.calls)
				return
			}
			if executor.response != "" {
				require.Equal(t, "propose", result.Action.Kind)
				require.Equal(t, "Three color and size combinations: black M, black L, and white M.", result.Action.Candidate.Changes[0].Value)
			} else {
				require.Equal(t, "interrupt", result.Action.Kind)
			}
			require.Equal(t, limits, snapshot.Request.Limits, "the instruction must not raise a run limit")
			var dispatched struct {
				Input        agent.ModelInput
				AllowedTools []commercetool.ToolRef
			}
			require.NoError(t, json.Unmarshal([]byte(executor.input.Prompt), &dispatched))
			if tc.pilot {
				require.Empty(t, dispatched.AllowedTools)
			} else {
				require.Equal(t, tools, dispatched.AllowedTools, "prompt guidance must not change tool authority")
			}
			require.Equal(t, selection, dispatched.Input.ContentSelection)
			require.Equal(t, goal, dispatched.Input.GoalSummary)
			if tc.pilot {
				require.LessOrEqual(t, quote.Tokens, int64(6800))
				require.Contains(t, executor.input.System, "Draft only the description")
				require.Contains(t, string(dispatched.Input.History[0].Output), "黑M、黑L、白M")
				require.Contains(t, string(dispatched.Input.History[0].Output), "source-1")
				readInput := input
				readInput.History = nil
				readQuote, err := model.Quote(ctx, readInput)
				require.NoError(t, err)
				require.LessOrEqual(t, readQuote.Tokens, int64(6800))
				readInput.UpperBound = readQuote
				_, err = model.Decide(ctx, readInput)
				require.ErrorIs(t, err, agent.ErrUnavailable, "a pre-confirmation estimate cannot dispatch")
				largeInput := input
				largeInput.History = append([]agent.Observation(nil), input.History...)
				largeInput.History[0].Output = json.RawMessage(`{"product_key":"product","catalog_version":"1","catalog_publication_id":"publication","snapshot":{"description":"Cotton T-shirt","sources":[{"detail":"source-1"}],"specifications":{"technical":{"material":"` + strings.Repeat("M", promptEvidenceBytes) + `"}}}}`)
				_, err = model.Quote(ctx, largeInput)
				require.ErrorIs(t, err, agent.ErrDescriptionInputLimit, "do not silently omit oversized specifications")
				require.Equal(t, 1, executor.calls)
				return
			}
			if tc.canonical {
				require.Contains(t, string(dispatched.Input.History[0].Output), "黑M、黑L、白M")
				require.Contains(t, executor.input.System, "variant combinations are not necessarily distinct sizes")
				require.Contains(t, executor.input.System, "Do not infer the number of sizes from the number of variants")
			}
			require.NotContains(t, executor.input.System, goal, "free text must not become the system's localization authority")
			_, contract, found := strings.Cut(executor.input.System, "\nOutputContract=")
			require.True(t, found, "the frozen language/fields need an explicit application-owned output contract on every decision")
			var output struct {
				TargetLanguage string   `json:"targetLanguage"`
				Fields         []string `json:"fields"`
			}
			require.NoError(t, json.Unmarshal([]byte(contract), &output))
			require.Equal(t, selection.TargetLanguage, output.TargetLanguage)
			require.Equal(t, selection.Fields(), output.Fields)
			if tc.calls == 2 {
				require.Contains(t, executor.input.System, "This frozen run permits at most two model decisions.")
				require.Contains(t, executor.input.System, "After the canonical read, return Kind=propose")
				require.Contains(t, executor.input.System, "Kind=interrupt with the specific missing facts")
				require.Contains(t, executor.input.System, "Do not request another tool after that read.")
				require.Contains(t, executor.input.System, "required but unread source evidence")
				require.Contains(t, executor.input.System, "Propose when the observed facts already support the selection.")
			} else {
				require.NotContains(t, executor.input.System, "This frozen run permits at most two model decisions.")
			}
			// The unchanged selection and budget cannot make a quote for the
			// previous system prompt authorize this corrected localization input.
			old := executor.input
			old.System, old.InvocationID = contentTextSystem, ""
			if tc.calls == 2 {
				old.System += "\n" + twoCallContentSystem
			}
			oldQuote, err := aicapability.QuoteText(old)
			require.NoError(t, err)
			input.UpperBound = agent.Quote{Tokens: oldQuote.MaximumTokens, CostMicros: oldQuote.MaximumCostMicros, Currency: oldQuote.Currency, Known: true, Reference: oldQuote.InputHash}
			_, err = model.Decide(ctx, input)
			require.ErrorIs(t, err, agent.ErrUnavailable)
			require.Equal(t, 1, executor.calls, "a mismatched prompt quote must fail before dispatch")
		})
	}
}

func TestContentModelBindsFixedOperationAndFrozenSelection(t *testing.T) {
	identity := authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member", TokenExpiresAt: time.Now().Add(time.Hour)}
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), identity)
	selection, err := reviewproposal.NewContentSelection("en-US", []string{"title", "description"})
	require.NoError(t, err)
	profile := aicapability.ModelProfile{ClientName: "content", ProviderID: "synthetic", AdapterKind: "openai-compatible", ModelID: "model", EndpointIdentityDigest: "endpoint", CredentialVersion: "credential", RoutingPolicyVersion: "routing", AdapterPolicyVersion: "adapter", PromptVersion: agentconfig.ContentPromptVersion, OutputSchemaVersion: agentconfig.ContentActionVersion, UsageMappingVersion: "usage", CostPricingVersion: "cost", OfficialTariff: aicapability.OfficialModelTariff{UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "points", FXVersion: "fixture-fx-identity", Currency: "CNY", CNYMicrosPerCurrencyUnit: 1000000, Model: "model", Channel: "fixture-channel", UsageVersion: "openai-text-v1", Rates: aicapability.OfficialModelRates{InputText: 10000, OutputText: 10000}}, Currency: "CNY", InputMicrosPerMillion: 1000000, OutputMicrosPerMillion: 1000000, MaximumPromptTokens: 16000, MaximumCompletionTokens: 100, MaximumInputBytes: 64 << 10, MaximumOutputBytes: 4096, DeadlineBound: time.Minute}
	modeRef := agent.ModeSnapshotRef{Kind: agent.ExecutionModeSnapshotKind, ID: uuid.NewString(), Digest: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"}
	binding := agent.Binding{ContextKind: "acquisition", ContextID: "context", ProductKey: "product", CatalogVersion: "1", PublicationID: "publication", TargetPlatform: "product"}
	snapshot := agentconfig.Snapshot{AgentID: agentconfig.ContentAgentID, AgentVersion: agentconfig.ContentAgentVersion, MemberID: identity.EffectiveMemberID, ExecutionModelProfile: profile, Request: agent.Request{ContentSelection: selection, ModeSnapshotRef: modeRef, Binding: binding, PolicyVersion: reviewproposal.ContentPolicyVersion, PromptVersion: agentconfig.ContentPromptVersion, Limits: agent.Limits{Steps: 4, ModelCalls: 2, Tokens: 17000, CostMicros: 17000, Currency: "CNY", Runtime: time.Minute}}}
	executor := &contentTextFixture{}
	definition, _ := contentagent.Registration()
	model, err := NewContentAgentTextModel(executor, testSnapshotReader{snapshot}, func(context.Context, string) (aicapability.ModelProfile, error) { return profile, nil }, func(context.Context, string) TextRouteReadiness { return TextRouteAvailable }, definition.AllowedTools, func(context.Context) (authidentity.AuthenticatedIdentity, error) { return identity, nil })
	require.NoError(t, err)
	input := agent.ModelInput{ContentSelection: selection, ModeSnapshotRef: modeRef, ConfigurationSnapshotRef: agent.ConfigurationSnapshotRef{Kind: agentconfig.SnapshotKind, ID: uuid.NewString(), Digest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}, Binding: binding, PolicyVersion: reviewproposal.ContentPolicyVersion, PromptVersion: agentconfig.ContentPromptVersion, AgentID: agentconfig.ContentAgentID, AgentVersion: agentconfig.ContentAgentVersion, AgentRunID: uuid.NewString()}
	quote, err := model.Quote(ctx, input)
	require.NoError(t, err)
	for _, changed := range []reviewproposal.ContentSelection{{TargetLanguage: "de", Title: true, Description: true}, {TargetLanguage: "en-US", Title: true}} {
		bad := input
		bad.ContentSelection = changed
		_, err = model.Quote(ctx, bad)
		require.Error(t, err)
	}
	input.UpperBound, input.InvocationID = quote, "controlled-invocation"
	result, err := model.Decide(ctx, input)
	require.NoError(t, err)
	require.Equal(t, "interrupt", result.Action.Kind)
	require.Equal(t, aicapability.OperationProductContentDecision, executor.input.Operation)
	require.Contains(t, executor.input.Prompt, `"targetLanguage":"en-US"`)
	require.Contains(t, executor.input.System, "ONLY the explicitly selected content fields")
	require.NotContains(t, executor.input.System, "ONLY a title change")
	require.Contains(t, executor.input.System, "An empty Input.History means evidence has not been read yet, not that the saved product lacks facts.")
	require.Contains(t, executor.input.System, "Before proposing or interrupting for missing product facts, request product.canonical.inspect")
	var dispatched struct {
		Input        agent.ModelInput
		AllowedTools []commercetool.ToolRef
	}
	require.NoError(t, json.Unmarshal([]byte(executor.input.Prompt), &dispatched))
	require.Empty(t, dispatched.Input.History, "initial facts must still be fetched by the authorized tool")
	require.Equal(t, input.Binding, dispatched.Input.Binding)
	require.Equal(t, definition.AllowedTools, dispatched.AllowedTools)
}

// Prompt examples are executable protocol examples: each must name one real
// action, with no competing Tool/Candidate fields. This does not pretend to
// predict a provider's response; the real model path is verified separately.
func TestContentPromptActionExamplesAreUnambiguous(t *testing.T) {
	definition, _ := contentagent.Registration()
	examples := map[string]agent.Action{}
	for _, line := range strings.Split(contentTextSystem, "\n") {
		if !strings.HasPrefix(line, `{"Kind":`) {
			continue
		}
		var action agent.Action
		require.NoError(t, json.Unmarshal([]byte(line), &action))
		require.NotContains(t, examples, action.Kind)
		examples[action.Kind] = action
	}
	require.Len(t, examples, 3, "show separate tool, propose and interrupt examples instead of a mixed action")
	read, ok := examples["tool"]
	require.True(t, ok)
	require.Contains(t, definition.AllowedTools, read.Tool)
	require.Equal(t, "product.canonical.inspect", read.Tool.ID)
	require.Empty(t, read.Candidate.Changes)
	require.Empty(t, read.Unresolved)
	proposal, ok := examples["propose"]
	require.True(t, ok)
	require.Empty(t, proposal.Tool)
	require.NotEmpty(t, proposal.Candidate.Changes)
	missing, ok := examples["interrupt"]
	require.True(t, ok)
	require.Empty(t, missing.Tool)
	require.Empty(t, missing.Candidate.Changes)
	require.NotEmpty(t, missing.Unresolved)
}

func TestContentPromptExampleUsesTheActualMultiFieldWireContract(t *testing.T) {
	var proposal agent.Action
	for _, line := range strings.Split(contentTextSystem, "\n") {
		if strings.HasPrefix(line, `{"Kind":"propose"`) {
			require.NoError(t, json.Unmarshal([]byte(line), &proposal))
		}
	}
	fields := map[string]string{}
	for _, change := range proposal.Candidate.Changes {
		fields[change.Field] = change.Value
	}
	require.NotEmpty(t, fields["description"], "the model needs an executable description example")
	for _, field := range []string{"selling_points", "seo_keywords"} {
		var values []string
		require.NoError(t, json.Unmarshal([]byte(fields[field]), &values), "FieldChange.Value is a string containing the complete JSON array for %s", field)
		require.NotEmpty(t, values)
	}
	require.Contains(t, contentTextSystem, "Value is always a JSON string")
}

// This uses actual model preparation as the oracle, including prompt wrappers,
// escaped product facts and the original number of remaining decisions.
func checkProjectPreflight(t *testing.T, ctx context.Context, model *AgentTextModel, executor *contentTextFixture, identity agent.ExecutionIdentity, profile aicapability.ModelProfile, limits agent.Limits, input agent.ModelInput) {
	t.Helper()
	makeEvidence := func(description string, binding agent.Binding, sources []map[string]string) json.RawMessage {
		t.Helper()
		data, err := json.Marshal(map[string]any{
			"product_key": binding.ProductKey, "catalog_version": binding.CatalogVersion, "catalog_publication_id": binding.PublicationID,
			"snapshot": map[string]any{"title": "保温杯", "description": description, "sources": sources},
		})
		require.NoError(t, err)
		return data
	}
	setHistory := func(raw json.RawMessage) json.RawMessage {
		t.Helper()
		input.History = []agent.Observation{{
			Tool: contentagent.CanonicalEvidenceTool(), CallID: "catalog-read",
			AuditStatus: commercetool.AuditStatusRecorded, Output: raw,
		}}
		facts, err := contentagent.CanonicalTextEvidence(input.History[0])
		require.NoError(t, err)
		return facts
	}
	quotePreview := func(limits agent.Limits, facts json.RawMessage) error {
		return CheckProjectSellingPointsQuote(identity, input.Binding, profile, limits, input.ContentSelection, input.GoalSummary, struct{}{}, facts, aicapability.TextBudgetRequest{})
	}
	sources := []map[string]string{{"detail": "fixture-source"}}
	for _, tc := range []string{"600mL", `耐热 & <保温> \ "600mL"`, "哑光杯 😊 \n 600mL"} {
		facts := setHistory(makeEvidence(tc, input.Binding, sources))
		actual, err := model.Quote(ctx, input)
		require.NoError(t, err)
		boundary := limits
		boundary.CostMicros, boundary.Tokens = actual.CostMicros, actual.Tokens
		require.NoError(t, quotePreview(boundary, facts), "preview must accept the exact runtime budget")
		boundary.Tokens--
		require.ErrorIs(t, quotePreview(boundary, facts), agent.ErrContentQuoteLimit)
		boundary.Tokens, boundary.CostMicros = actual.Tokens, actual.CostMicros-1
		require.ErrorIs(t, quotePreview(boundary, facts), agent.ErrContentQuoteLimit)
		require.NoError(t, CheckProjectSellingPointsEvidenceLimit(profile, facts, false))
	}

	// An escaped evidence-only rejection must imply a real input rejection.
	oversized := setHistory(makeEvidence(strings.Repeat(`耐热<&\"600mL> `, 520), input.Binding, sources))
	require.ErrorIs(t, CheckProjectSellingPointsEvidenceLimit(profile, oversized, false), agent.ErrContentInputLimit)
	_, err := model.Quote(ctx, input)
	require.ErrorIs(t, err, agent.ErrContentInputLimit)
	require.ErrorIs(t, quotePreview(limits, oversized), agent.ErrContentInputLimit)
	if profile.AdapterPolicyVersion == aicapability.BailianProjectTwoSingleSourceSellingPointsPolicy {
		other := input.Binding
		other.PublicationID = "different-publication"
		for _, evidence := range []json.RawMessage{
			makeEvidence("600 mL", input.Binding, nil),
			makeEvidence("600 mL", other, sources),
			makeEvidence("600 mL", input.Binding, []map[string]string{{"detail": "fixture-source"}, {"detail": "fixture-source"}}),
		} {
			facts := setHistory(evidence)
			_, err := model.Quote(ctx, input)
			require.ErrorIs(t, err, agent.ErrUnavailable)
			require.ErrorIs(t, quotePreview(limits, facts), agent.ErrUnavailable)
		}
	}
	require.Zero(t, executor.calls)
}

func TestExactDescriptionAndPointsAskForFreshBuyerCopy(t *testing.T) {
	profile := aicapability.ModelProfile{PromptVersion: agentconfig.ContentPromptVersion, OutputSchemaVersion: agentconfig.ContentActionVersion}
	sel := reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true, SellingPoints: true, SellingPointsCount: 3}
	system, err := estimatedContentSystem(profile, sel)
	require.NoError(t, err)
	require.Contains(t, system, "Rewrite the description")
	require.Contains(t, system, "distinct")
	require.Contains(t, system, "Do not pad")
	require.Contains(t, system, "exact number of selling points")
	sel.Title = true
	control, err := estimatedContentSystem(profile, sel)
	require.NoError(t, err)
	require.NotContains(t, control, "Rewrite the description")
}
