package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einorouter"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/knowledge"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/skill"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func (f *descriptionPilotFixture) Credential(ctx context.Context, org, id string) (d.Credential, error) {
	meta, err := f.Metadata(ctx, org, id)
	if err != nil {
		return d.Credential{}, d.ErrNotFound
	}
	return d.Credential{OrganizationID: org, ConnectionID: id, Provider: meta.Provider, Channel: meta.Channel,
		Region: meta.Region, EndpointDigest: meta.EndpointDigest, Reference: meta.Reference, Enabled: meta.Enabled, KeyPresent: meta.KeyPresent}, nil
}

const directContentFixtureMessage = "Prepare the selected saved product content for review."

func directContentFixtureCandidate(t *testing.T, input string) string {
	t.Helper()
	if strings.Contains(input, nextCopyRequest) {
		require.NotContains(t, input, otherCopyRequest)
		require.Equal(t, 1, strings.Count(input, priorCopyRequest))
		require.Equal(t, 1, strings.Count(input, nextCopyRequest))
		require.Less(t, strings.Index(input, priorCopyRequest), strings.Index(input, nextCopyRequest))
	}
	var prompt struct {
		Input struct {
			ContentSelection reviewproposal.ContentSelection
		}
	}
	require.NoError(t, json.Unmarshal([]byte(input), &prompt))
	selection := prompt.Input.ContentSelection
	revising := strings.Contains(input, afterApplyText)
	if revising {
		require.NotContains(t, input, directContentFixtureMessage)
		require.NotContains(t, input, priorCopyRequest)
		require.NotContains(t, input, nextCopyRequest)
	}
	body, err := json.Marshal(map[string]any{"messages": []map[string]string{{"content": input}}})
	require.NoError(t, err)
	request := &http.Request{Body: io.NopCloser(strings.NewReader(string(body)))}
	require.True(t, selection.ReadyForDirectGeneration())
	var action agent.Action
	require.NoError(t, json.Unmarshal([]byte(ownContentFixtureProposal(t, request, selection.Fields()...)), &action))
	for i := range action.Candidate.Changes {
		change := &action.Candidate.Changes[i]
		switch change.Field {
		case "title":
			switch selection.TargetLanguage {
			case "ja-JP":
				change.Value = "ステンレス製ボトル 600 mL"
			case "de-DE":
				change.Value = "Edelstahlflasche, 600 ml"
			}
		case "description":
			if selection.TargetLanguage == "de-DE" {
				change.Value = "Flasche aus Edelstahl mit 600 ml Fassungsvermögen."
			}
		case "selling_points":
			points := []string{"600 mL capacity", "Stainless steel material", "Black option", "White option", "Available in size M"}
			switch selection.TargetLanguage {
			case "ja-JP":
				points = []string{"容量600 mL", "ステンレス製"}
			case "de-DE":
				points = []string{"600 ml Fassungsvermögen", "Aus Edelstahl", "Als Flasche geformt"}
			}
			if revising {
				if selection.SellingPointPosition == 2 && selection.TargetLanguage == "de-DE" {
					require.Contains(t, input, "Volumen von 600 ml")
					points[1] = "Korpus aus Edelstahl"
				} else {
					require.Contains(t, input, points[0])
				}
				points[0] = "Capacity of 600 mL"
				if selection.SellingPointsOnly() && selection.SellingPointsCount == 2 {
					require.Contains(t, input, `"sellingPointPosition":2`)
					points[1] = "Made with stainless steel."
				}
				if selection.TargetLanguage == "de-DE" {
					points[0] = "Volumen von 600 ml"
				}
			}
			require.LessOrEqual(t, selection.SellingPointsCount, len(points))
			value, err := json.Marshal(points[:selection.SellingPointsCount])
			require.NoError(t, err)
			change.Value = string(value)
		}
		if revising && change.Field != "selling_points" {
			if strings.Contains(input, "THIRD_TITLE") {
				require.Equal(t, "title", change.Field)
				require.Equal(t, 1, strings.Count(input, afterApplyText))
				require.Contains(t, input, "Flasche mit 600 ml")
				change.Value = "600-ml-Edelstahlflasche"
				continue
			}
			require.Contains(t, input, change.Value)
			if change.Field == "title" {
				change.Value = "600 mL bottle"
				if selection.TargetLanguage == "de-DE" {
					change.Value = "Flasche mit 600 ml"
				}
			} else {
				change.Value = "Stainless steel bottle with a 600 mL capacity."
				if selection.TargetLanguage == "de-DE" {
					change.Value = "Edelstahlflasche mit 600 ml Inhalt."
				}
			}
		}
	}
	result, err := json.Marshal(action)
	require.NoError(t, err)
	return string(result)
}

// This fixture has only one publication and no platform channel index.
// Keep the real qualification, selection, CAS and execution path.
type singlePublishedPurposeFixture struct {
	*qualified.SharedCatalog
	ref d.ModelBindingReference
}

func (f singlePublishedPurposeFixture) TextOptions(context.Context, string) ([]d.ModelOption, error) {
	return []d.ModelOption{{Category: d.ModelCategoryText, Reference: f.ref}}, nil
}

func configureBailianDailyFixture(t *testing.T, settings *ProductAgentDependencies, db *gorm.DB, calls *atomic.Int32, withScript, withIndependentSource, sharedPlanning, dynamicBudget, estimatedBudget bool) {
	t.Helper()
	ctx := context.Background()
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(4)
	f := newBailianWorkbenchFixture(t, settings.ChannelCredentials)
	meta := f.meta
	channel := f.revisions[d.PlatformChannelScope(meta.ConnectionID)].Payload.PlatformChannel
	organizations := []string{"B"}
	qaOrg, qaActor := os.Getenv("SHUOMI_TITLE_QA_ORG"), os.Getenv("SHUOMI_TITLE_QA_ACTOR")
	qa := os.Getenv("SHUOMI_TITLE_QA_READY") != "" && t.Name() == "TestShopTitleReceiptsBrowser"
	if qa {
		require.NotEmpty(t, qaOrg)
		require.NotEmpty(t, qaActor)
		organizations = append(organizations, qaOrg)
	}
	if usesDualTenantPlatformTextFixture(t) {
		organizations = append(organizations, "A")
	}
	require.NoError(t, channel.SetTextModel(d.PlatformTextModelInput{
		Model: credential.BailianResponsesModel, PriceID: "fixture-price", Organizations: organizations,
	}, "daily-release"))
	require.NoError(t, routestore.InstallSchema(ctx, db))
	repo, err := routestore.New(db)
	require.NoError(t, err)
	planning := settings.ContentTextPolicies["B"]
	planning.Profile.PromptVersion, planning.Profile.OutputSchemaVersion = "ai-workbench-chat-plan-v4", "ai-workbench-plan-decision-v1"
	authoring := planning
	strictShared := strings.HasPrefix(t.Name(), "TestBailianStrictSharedPlanningOutgrowsRetiredProfile")
	if strictShared {
		planning.Profile.MaximumPromptTokens, planning.Profile.MaximumCompletionTokens = 2400, 400
	}
	authoring.Profile.PromptVersion, authoring.Profile.OutputSchemaVersion = "ai-workbench-skill-authoring-v2", "personal-title-skill-draft-v2"
	var definitions []qualified.Definition
	var limits []qualified.BailianTextPurposeLimit
	var purposes []aicapability.Operation
	for _, candidate := range []struct {
		limit  qualified.BailianTextPurposeLimit
		policy aicapability.ModelProfile
		points int64
	}{
		{qualified.BailianTextPurposeLimit{Operation: aicapability.OperationAIWorkbenchChatPlan, MaximumPromptTokens: 2400, MaximumCompletionTokens: 400}, planning.Profile, 3_612_189},
		{qualified.BailianTextPurposeLimit{Operation: aicapability.OperationAIWorkbenchChatIntent, MaximumPromptTokens: 8192, MaximumCompletionTokens: 256}, fixtureChatIntentPolicy(planning).Profile, 30_000_000},
		{qualified.BailianTextPurposeLimit{Operation: aicapability.OperationAIWorkbenchSkillAuthoring, MaximumPromptTokens: 8192, MaximumCompletionTokens: 2048}, authoring.Profile, 30_000_000},
		{qualified.BailianTextPurposeLimit{Operation: aicapability.OperationProductContentDecision, MaximumPromptTokens: 8000, MaximumCompletionTokens: 500}, settings.ContentTextPolicies["B"].Profile, 9_611_001},
	} {
		policy := planning
		policy.Profile = candidate.policy
		if usesFormalAcquisitionTitleFixture(t) && candidate.limit.Operation == aicapability.OperationProductContentDecision {
			// This round includes route resolution and live checks on both sides
			// of the independently bounded 3s payer transaction. The generic
			// fixture's 3s round deadline can expire before the last check.
			policy.Profile.DeadlineBound = 15 * time.Second
		}
		purposes = append(purposes, candidate.limit.Operation)
		limits = append(limits, candidate.limit)
		definitions = append(definitions, qualified.Definition{
			Scope: d.Scope{OrganizationID: "B", Capability: string(candidate.limit.Operation)},
			Text:  &policy, MaximumCostMicros: 300_000, MaximumMicropoints: candidate.points,
		})
	}
	if strictShared {
		limits[0].MaximumPromptTokens, limits[0].MaximumCompletionTokens = 5000, 720
		definitions[0].MaximumMicropoints = 20_000_000
	}
	if qa {
		for _, def := range definitions {
			if def.Scope.Capability == string(aicapability.OperationProductContentDecision) || def.Scope.Capability == string(aicapability.OperationAIWorkbenchChatPlan) {
				def.Scope.OrganizationID = qaOrg
				definitions = append(definitions, def)
			}
		}
	}
	catalog, err := qualified.NewCatalog(definitions)
	require.NoError(t, err)
	shared := &qualified.SharedCatalog{Catalog: catalog, Credentials: f, Prices: &d.PlatformPricesService{Repository: f},
		Managed: &qualified.ManagedDefinitions{Catalog: catalog, Bindings: repo, Registrations: f, Metadata: f}}
	platform := &qualified.PlatformChannels{Reader: f, Catalog: shared, BailianTextEvidence: []qualified.BailianTextEvidence{{
		StandardResponsesTextEvidence: qualified.StandardResponsesTextEvidence{
			ConnectionID: meta.ConnectionID, CredentialReference: meta.Reference, Model: credential.BailianResponsesModel,
			ServiceTier: "default", Version: "daily-fixture", Purposes: purposes, MaximumPromptTokens: 8192, MaximumCompletionTokens: 2048,
		},
		EndpointDigest: meta.EndpointDigest, PurposeLimits: limits,
	}}}
	if sharedPlanning {
		platform.BailianTextEvidence[0].ProductPlanningContract = aicapability.ProductPlanningSchemaVersion
		channel.TextModels[0].ProductPlanningContract = aicapability.ProductPlanningSchemaVersion
	}
	shared.Platform = platform
	service := &d.SharedModelService{Repository: repo, Catalog: shared}
	ref := channel.TextModels[0].Reference(meta.ConnectionID)
	shortBusiness := !withScript
	if shortBusiness {
		const receiptID = "daily-short-verification"
		platform.BailianResponsesRegistration, platform.VerificationSecrets = true, f
		platform.BailianTextEvidence[0].ShortTaskVerificationRevision = receiptID
		unqualified, e := shared.QualifyModel(ctx, "B", d.ModelCategoryText, ref)
		require.NoError(t, e)
		require.False(t, unqualified.Ready, "a standard-mode receipt cannot authorize either non-thinking use")

		standard := f.revisions[d.BailianVerificationScope(meta.ConnectionID, meta.Reference)]
		verified := *standard.Payload.BailianVerification
		verified.Mode = d.BailianShortTaskVerificationMode
		scope := d.BailianShortTaskVerificationScope(meta.ConnectionID, meta.Reference)
		f.revisions[scope] = d.Revision{ID: "replaced-receipt", Scope: scope, Payload: d.Payload{BailianVerification: &verified}}
		unqualified, e = shared.QualifyModel(ctx, "B", d.ModelCategoryText, ref)
		require.NoError(t, e)
		require.False(t, unqualified.Ready, "the current verification version must match the evidence")
		f.revisions[scope] = d.Revision{ID: receiptID, Scope: scope, Payload: d.Payload{BailianVerification: &verified}}
		priceVersion := verified.PriceVersion
		verified.PriceVersion = "old-price"
		unqualified, e = shared.QualifyModel(ctx, "B", d.ModelCategoryText, ref)
		require.NoError(t, e)
		require.False(t, unqualified.Ready, "the same short-task receipt must still cover the current price version")
		verified.PriceVersion = priceVersion
	}
	qualifiedModel, err := shared.QualifyModel(ctx, "B", d.ModelCategoryText, ref)
	require.NoError(t, err)
	require.True(t, qualifiedModel.Ready, qualifiedModel.Reason)
	useContentDefault := t.Name() == contentDefaultFixture
	if !useContentDefault {
		quote, err := qualifiedModel.TextChoiceToken()
		require.NoError(t, err)
		_, err = service.ChooseText(ctx, "B", "admin", uuid.NewString(), d.TextChoiceInput{ExpectedRevision: d.NoRevision, Reference: ref, Quote: quote})
		require.NoError(t, err)

	}
	if qa {
		shared.PurposeEnabled = func(org string, op aicapability.Operation) bool {
			return org == qaOrg && op == aicapability.OperationProductContentDecision
		}
		service.Catalog = singlePublishedPurposeFixture{shared, ref}
		view, e := service.ModelPurposes(ctx, qaOrg, aicapability.ContentTitle)
		require.NoError(t, e)
		require.Len(t, view.Options, 1, "isolated title purpose only")
		_, e = service.ChooseModelPurpose(ctx, qaOrg, qaActor, uuid.NewString(), d.ModelPurposeInput{ExpectedRevision: view.Revision, Purpose: aicapability.ContentTitle, Reference: &ref, Quote: view.Options[0].Quote}, func(context.Context) error { return nil })
		require.NoError(t, e)
	}
	settings.PlatformChannels = platform
	settings.ChannelCredentials = f
	current := qualified.SharedTextReader{Service: service}
	settings.CurrentTextPolicies = current
	if dynamicBudget {
		platform.BailianTextEvidence[0].TextCapacity = aicapability.TextCapacityEvidence{
			Version: "fixture-qwen-dynamic-v1", PriceVersion: qualifiedModel.Price.PriceVersion,
			EndpointDigest: meta.EndpointDigest, ValidUntil: time.Now().Add(time.Hour).Unix(),
			ContextTokens: 12000, InputTokens: 10000, OutputTokens: 280, WireBytes: 32 << 10,
			ContextFraming: 48, BillingFraming: 72, OutputIncludesReasoning: true,
		}
	}
	if strictShared {
		platform.BailianTextEvidence[0].TextCapacity.OutputTokens = 720
	}
	riskPolicy := aicapability.TextEstimatePolicy{Version: "fixture-risk-v1", Scope: "fixture-qwen-route", HoldMicropoints: 2_000_000, InputMarginBPS: 1000}
	if estimatedBudget {
		evidence := &platform.BailianTextEvidence[0].TextCapacity
		evidence.BillingFraming = 0
		evidence.EstimatePolicy = riskPolicy
	}
	if shortBusiness {
		for i := range platform.BailianTextEvidence[0].PurposeLimits {
			limit := &platform.BailianTextEvidence[0].PurposeLimits[i]
			if limit.Operation != aicapability.OperationAIWorkbenchChatIntent && limit.Operation != aicapability.OperationAIWorkbenchSkillAuthoring {
				continue
			}
			limit.SkillCapacity = aicapability.TextCapacityEvidence{
				Version: "fixture-skill:" + string(limit.Operation), PriceVersion: qualifiedModel.Price.PriceVersion,
				EndpointDigest: meta.EndpointDigest, ValidUntil: time.Now().Add(time.Hour).Unix(),
				ContextTokens: 12000, InputTokens: limit.MaximumPromptTokens, OutputTokens: limit.MaximumCompletionTokens,
				WireBytes: 32 << 10, ContextFraming: 48, OutputIncludesReasoning: true, EstimatePolicy: riskPolicy,
			}
		}
	}
	if useContentDefault {
		// All enabled content purposes inherit the content agent default.
		// Leave the enterprise text default unset to catch a missing purpose.
		service.Catalog = singlePublishedPurposeFixture{shared, ref}
		shared.PurposeEnabled = func(string, aicapability.Operation) bool { return true }
		for _, op := range purposes {
			purpose := string(op)
			if op == aicapability.OperationProductContentDecision {
				// Combined is an execution purpose, not an independent model setting.
				_, e := service.ModelPurposes(ctx, "B", aicapability.ContentCombined)
				require.ErrorIs(t, e, d.ErrNotFound)
				purpose = d.ContentAgentDefault
			}
			view, e := service.ModelPurposes(ctx, "B", purpose)
			require.NoError(t, e)
			require.Len(t, view.Options, 1, purpose)
			_, e = service.ChooseModelPurpose(ctx, "B", "admin", uuid.NewString(), d.ModelPurposeInput{ExpectedRevision: view.Revision, Purpose: purpose, Reference: &ref, Quote: view.Options[0].Quote}, func(context.Context) error { return nil })
			require.NoError(t, e)
		}
		_, _, err = service.ReadCategory(ctx, "B", d.ModelCategoryText)
		require.ErrorIs(t, err, d.ErrNotFound)
	}
	if estimatedBudget || shortBusiness {
		require.NoError(t, db.Exec(`INSERT INTO saas_model_text_risk_controls
			(id,policy_version,scope,hold_micropoints,platform_limit,scope_limit,window_seconds,enabled)
			VALUES ('responses-estimated-text',?,?,2000000,20000000,20000000,86400,true)`, riskPolicy.Version, riskPolicy.Scope).Error)
	}
	if shortBusiness {
		resolver, e := governed.NewManagedOrganizationRouteResolver(f, current)
		require.NoError(t, e)
		plan := aicapability.TextInputIdentity{OrganizationID: "B", Operation: aicapability.OperationAIWorkbenchChatPlan}
		route, e := resolver.Resolve(ctx, plan)
		require.NoError(t, e)
		require.Equal(t, governed.BailianShortBusinessPolicy, route.Profile.AdapterPolicyVersion)
		plan.ChatTextSkill = true
		personal, e := resolver.Resolve(ctx, plan)
		require.NoError(t, e)
		require.Equal(t, governed.BailianResponsesPolicy, personal.Profile.AdapterPolicyVersion)
		require.Equal(t, route.Profile.RoutingPolicyVersion, personal.Profile.RoutingPolicyVersion)
		plan.ChatTextSkill = false
		plan.ChatProjectStep = true
		project, e := resolver.Resolve(ctx, plan)
		require.NoError(t, e)
		require.Equal(t, aicapability.BailianBriefProjectStepPolicy, project.Profile.AdapterPolicyVersion)
		oldProfile := project.Profile
		oldProfile.AdapterPolicyVersion = aicapability.BailianProjectStepStructuredPolicy
		plan.Profile = oldProfile
		oldRoute, e := resolver.Resolve(ctx, plan)
		require.NoError(t, e)
		require.Equal(t, oldProfile, oldRoute.Profile)
		require.Equal(t, route.Profile.RoutingPolicyVersion, project.Profile.RoutingPolicyVersion)
		require.Equal(t, route.Profile.MaximumPromptTokens, project.Profile.MaximumPromptTokens)
		require.Equal(t, route.Profile.MaximumCompletionTokens, project.Profile.MaximumCompletionTokens)

		require.True(t, governed.SupportsBailianGeneralProductPlanning(route.Profile))
		wide := route.Profile
		wide.MaximumPromptTokens, wide.MaximumCompletionTokens = 2500, 300
		require.True(t, governed.ValidRouteShape(wide, aicapability.OperationAIWorkbenchChatPlan))
		require.False(t, governed.SupportsBailianGeneralProductPlanning(wide))
		generalInput := plan
		generalInput.ChatProjectStep = false
		generalInput.ChatGeneralProduct = true
		general, e := resolver.Resolve(ctx, generalInput)
		require.NoError(t, e)
		require.Equal(t, aicapability.BailianBriefGeneralProductPolicy, general.Profile.AdapterPolicyVersion)
		frozenGeneral := general.Profile
		frozenGeneral.AdapterPolicyVersion = aicapability.BailianGeneralProductStructuredPolicy
		generalInput.Profile = frozenGeneral
		legacyGeneral, e := resolver.Resolve(ctx, generalInput)
		require.NoError(t, e)
		require.Equal(t, frozenGeneral, legacyGeneral.Profile, "a pending ordinary command keeps its three-field format")

		factsInput := generalInput
		factsInput.ChatGeneralProductFacts = true
		_, e = resolver.Resolve(ctx, factsInput)
		require.ErrorIs(t, e, governed.ErrNotDispatched)
		factsInput.Profile = aicapability.ModelProfile{}
		factsRoute, e := resolver.Resolve(ctx, factsInput)
		require.NoError(t, e)
		exactFacts := general.Profile
		exactFacts.AdapterPolicyVersion = aicapability.BailianGeneralProductFactsPolicy
		require.Equal(t, exactFacts, factsRoute.Profile)
		factsInput.Profile = exactFacts
		replayedFacts, e := resolver.Resolve(ctx, factsInput)
		require.NoError(t, e)
		require.Equal(t, exactFacts, replayedFacts.Profile)
		factsInput.ChatGeneralProductFacts = false
		_, e = resolver.Resolve(ctx, factsInput)
		require.ErrorIs(t, e, governed.ErrNotDispatched)

		skillInput := aicapability.TextInputIdentity{OrganizationID: "B", Operation: aicapability.OperationAIWorkbenchSkillAuthoring}
		skillRoute, e := resolver.Resolve(ctx, skillInput)
		require.NoError(t, e)
		require.Equal(t, aicapability.BailianSkillAuthoringJSONPolicy, skillRoute.Profile.AdapterPolicyVersion)
		require.EqualValues(t, 8192, skillRoute.Profile.MaximumPromptTokens)
		require.EqualValues(t, 2048, skillRoute.Profile.MaximumCompletionTokens)
		require.Equal(t, route.Profile.CredentialVersion, skillRoute.Profile.CredentialVersion)
		require.Equal(t, route.Profile.CostPricingVersion, skillRoute.Profile.CostPricingVersion)
		originalProfile := general.Profile
		originalProfile.AdapterPolicyVersion = governed.BailianShortBusinessPolicy
		require.Equal(t, route.Profile, originalProfile, "the output protocol cannot change the original price, credential or limits")
		ambiguous := generalInput
		ambiguous.ChatProjectStep = true
		_, e = resolver.Resolve(ctx, ambiguous)
		require.ErrorIs(t, e, governed.ErrNotDispatched)
		ambiguous.ChatProjectStep, ambiguous.ChatTextSkill = false, true
		_, e = resolver.Resolve(ctx, ambiguous)
		require.ErrorIs(t, e, governed.ErrNotDispatched)

		scope := d.BailianShortTaskVerificationScope(meta.ConnectionID, meta.Reference)
		verified := f.revisions[scope]
		replaced := verified
		replaced.ID = "subsequent-verification"
		f.revisions[scope] = replaced
		plan.Profile = project.Profile
		_, e = resolver.Resolve(ctx, plan)
		require.ErrorIs(t, e, governed.ErrNotDispatched)
		generalInput.Profile = general.Profile
		_, e = resolver.Resolve(ctx, generalInput)
		require.ErrorIs(t, e, governed.ErrNotDispatched)
		require.Zero(t, calls.Load(), "an outdated receipt must stop before calling the supplier")
		f.revisions[scope] = verified
	}
	settings.Limits.ModelCalls = 2
	if withIndependentSource {
		// The separate provenance read already requires a third model decision.
		// Exercise that existing path without increasing the two-call trial limit.
		settings.Limits.ModelCalls = 3
	}
	settings.TextTransport = acquisitionHTTPTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, meta.BaseURL+"/responses", r.URL.String())
		var wire struct {
			Input, Instructions string
			MaxOutput           int `json:"max_output_tokens"`
			Store               *bool
			Background          *bool
			Reasoning           struct{ Effort string }
			Text                json.RawMessage
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&wire))
		if strings.Contains(t.Name(), "/normal-confirmed-v9") && strings.Contains(wire.Input, directContentFixtureMessage) {
			require.Equal(t, "none", wire.Reasoning.Effort)
			require.GreaterOrEqual(t, wire.MaxOutput, 16)
			if strings.Contains(t.Name(), "-controlled") {
				require.LessOrEqual(t, wire.MaxOutput, 500)
			} else {
				require.LessOrEqual(t, wire.MaxOutput, 260)
			}
			require.Empty(t, wire.Text)
			for _, forbidden := range []string{"SUPPLY-1292", "Synthetic Example", "合成试用", "合成测试", "示例批次", "SYNTHETIC-1292", "不代表真实库存"} {
				require.NotContains(t, wire.Input, forbidden)
			}
			calls.Add(1)
			if strings.HasSuffix(t.Name(), "-unknown") {
				return nil, io.ErrUnexpectedEOF
			}
			answer := confirmedChatV9FixtureResponse(t, wire.Input)
			result := fmt.Sprintf(`{"id":"daily-confirmed-chat","model":"qwen4-max","service_tier":"default","status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":180,"output_tokens":45,"total_tokens":225,"output_tokens_details":{"reasoning_tokens":0}}}`, answer)
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(result))}, nil
		}
		strictFixtureRequest := strictShared && (strings.Contains(wire.Input, "Draft the saved garment description.") ||
			strings.Contains(wire.Input, "Draft the saved garment title."))
		if strictFixtureRequest && len(wire.Text) != 0 {
			require.GreaterOrEqual(t, wire.MaxOutput, 16)
			require.LessOrEqual(t, wire.MaxOutput, 720)
			require.JSONEq(t, aicapability.ProductPlanningTextFormat, string(wire.Text))
			require.Equal(t, "none", wire.Reasoning.Effort)
			if strings.Contains(wire.Input, "Draft the saved garment description.") {
				for _, sku := range []string{"fixture-black-m", "fixture-black-l", "fixture-white-m"} {
					require.Contains(t, wire.Input, sku)
				}
			}
			n := calls.Add(1)
			answer := `{"mode":"READY","text":"Draft the saved garment title."}`
			if strings.Contains(wire.Input, "Draft the saved garment description.") {
				answer = `{"mode":"READY","text":"Draft the saved garment description."}`
			}
			result := fmt.Sprintf(`{"id":"daily-plan-%d","model":"qwen4-max","service_tier":"default","status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":180,"output_tokens":45,"total_tokens":225}}`, n, answer)
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(result))}, nil
		}
		// A generation prompt can also quote the original planning question.
		// Only planning sends the structured response format in this pair.
		if dynamicBudget && len(wire.Text) != 0 && (strings.Contains(wire.Input, "Plan an English description for the saved crew neck shirt.") || strings.Contains(wire.Input, "Plan an English title for the saved crew neck shirt.")) {
			require.Equal(t, 280, wire.MaxOutput)
			wire.MaxOutput = 400 // Reuse the existing planning fixture response.
		}
		if dynamicBudget && len(wire.Text) == 0 && (strings.Contains(wire.Input, "按已保存规格拟写英文描述") ||
			strings.Contains(wire.Input, "根据已选资料拟写英文标题") && strings.Contains(wire.Input, "Saved crew neck shirt")) {
			require.Equal(t, 280, wire.MaxOutput)
			wire.MaxOutput = 500 // Reuse the existing content fixture response.
		}
		contentVerification := strings.Contains(t.Name(), "BoundedVerification/one-shot") &&
			wire.Reasoning.Effort == "none" && strings.Contains(wire.Input, directContentFixtureMessage)
		expectedEffort := "medium"
		if shortBusiness && (wire.MaxOutput == 2048 || wire.MaxOutput == 400 && !strings.Contains(wire.Input, `"contract":"chat-text-skill-v2"`)) {
			expectedEffort = "none"
		}
		if wire.MaxOutput == 500 && len(wire.Text) != 0 && !strings.Contains(wire.Input, "核验历史英文卖点方案") {
			expectedEffort = "none"
		}
		if contentVerification {
			expectedEffort = "none"
		}
		require.Equal(t, expectedEffort, wire.Reasoning.Effort)
		require.NotNil(t, wire.Store)
		require.NotNil(t, wire.Background)
		require.False(t, *wire.Store)
		require.False(t, *wire.Background)
		n := calls.Add(1)
		var answer string
		if contentVerification {
			require.Empty(t, wire.Text)
			require.Greater(t, wire.MaxOutput, 280)
			require.LessOrEqual(t, wire.MaxOutput, governed.ResponsesTextMaximumOutputTokens)
			if strings.HasSuffix(t.Name(), "one-shot-unknown") {
				return nil, io.ErrUnexpectedEOF
			}
			wire.MaxOutput = 280
		}
		switch wire.MaxOutput {
		case 280:
			if !strings.Contains(wire.Input, directContentFixtureMessage) && !strings.Contains(wire.Input, afterApplyText) {
				return nil, fmt.Errorf("unexpected daily Qwen output cap: %d", wire.MaxOutput)
			}
			require.Empty(t, wire.Text)
			answer = directContentFixtureCandidate(t, wire.Input)
			if strings.Contains(t.Name(), "BoundedVerification/one-shot") && !contentVerification {
				answer = "Synthetic malformed text from the original generation."
			}
			if contentVerification && strings.Contains(t.Name(), "one-shot-copy-") {
				answer = buyerCopyFixtureAction(t, t.Name(), wire.Input, wire.Instructions, answer)
			}
		case 256:
			require.Empty(t, wire.Text)
			answer = `{"kind":"CREATE_TITLE_SKILL","status":""}`
		case 2048:
			if shortBusiness {
				require.JSONEq(t, aicapability.BailianSkillAuthoringJSONFormat, string(wire.Text))
				require.Contains(t, wire.Instructions, "JSON")
			} else {
				require.Empty(t, wire.Text)
			}
			answer = `{"name":"fixture-title","displayName":"商品标题技能","description":"保留商品事实","instructions":"保留核实后的商品型号。"}`
			if strings.Contains(wire.Input, "检验技能草稿非法格式") {
				answer = "Draft follows: " + answer
			}
		case 400:
			if sharedPlanning {
				require.JSONEq(t, aicapability.ProductPlanningTextFormat, string(wire.Text))
				require.Contains(t, wire.Input, `"title":true`)
				require.Contains(t, wire.Input, "Saved own product")
				answer = `{"mode":"READY","text":"根据已选资料拟写英文标题"}`
				if sharedPlanningFixtureLatestMessage(t, wire.Input) == "Ask which verified title fact to use" {
					answer = `{"mode":"CLARIFY","text":"需要突出哪项已核实规格？"}`
				}
				break
			}
			if strings.Contains(wire.Input, `"contract":"chat-text-skill-v2"`) {
				require.Empty(t, wire.Text, "saved text skills keep their display-text contract")
				require.Contains(t, wire.Input, "Return actions.")
				require.Contains(t, wire.Input, "Prepare the sales notes.")
				answer = "- Prepare the sales notes."
				break
			}
			countedPlan := strings.Contains(wire.Instructions, "count is 1 or 2 only if requested explicitly")
			if strings.Contains(wire.Instructions, "never draft product copy") || countedPlan {
				format := aicapability.BailianBriefProjectStepTextFormat
				if countedPlan {
					format = aicapability.BailianSellingPointsProjectStepTextFormat
				}
				require.JSONEq(t, format, string(wire.Text))
				var input struct{ History [][2]string }
				require.NoError(t, json.Unmarshal([]byte(wire.Input), &input))
				switch input.History[len(input.History)-1][1] {
				case "请为已选商品规划一条英文标题":
					limited := fmt.Sprintf(`{"id":"daily-fixture-%d","model":"qwen4-max","service_tier":"default","status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"usage":{"input_tokens":396,"output_tokens":400,"total_tokens":796}}`, n)
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(limited))}, nil
				case "只写英文标题，供我审核":
					require.Equal(t, [][2]string{
						{"USER", "请为已选商品规划一条英文标题"},
						{"USER", "先讨论这件商品"},
						{"ASSISTANT", "需要突出现有标题的哪项商品信息？"},
						{"USER", "只写英文标题，供我审核"},
					}, input.History)
				}
				if strings.Contains(wire.Input, `"sellingPoints":true`) {
					require.Contains(t, wire.Input, `"targetLanguage":"en-US"`)
					count := 0
					switch input.History[len(input.History)-1][1] {
					case "核验历史英文卖点方案":
						answer = `{"mode":"READY","text":"核验历史英文卖点方案"}`
					case "核验卖点回执待定":
						require.True(t, countedPlan)
						count = 2
						answer = `{"mode":"READY","text":"核验卖点回执待定"}`
					case "确认使用近期对话生成两条英文卖点":
						require.Equal(t, [][2]string{
							{"USER", "用商品资料写卖点"},
							{"ASSISTANT", "是否只用已核实资料？"},
							{"USER", "确认使用近期对话生成两条英文卖点"},
						}, input.History)
						count = 2
						answer = `{"mode":"READY","text":"生成两条英文卖点供审核，核验来源保护"}`
					case "生成一条英文卖点供审核":
						require.True(t, countedPlan)
						count = 1
						answer = `{"mode":"READY","text":"生成一条英文卖点供审核"}`
					case "重新生成两条英文卖点供审核":
						require.True(t, countedPlan)
						count = 2
						answer = `{"mode":"READY","text":"重新生成两条英文卖点供审核"}`
					default:
						answer = `{"mode":"READY","text":"生成英文卖点供审核"}`
					}
					if countedPlan {
						answer = strings.TrimSuffix(answer, "}") + fmt.Sprintf(`,"count":%d}`, count)
					}
					break
				}
				require.Contains(t, wire.Input, `"title":true`)
				require.Contains(t, wire.Input, `"targetLanguage":"en-US"`)
				if input.History[len(input.History)-1][1] == "生成英文标题，先询问资料用法" {
					answer = `{"mode":"READY","text":"拟写英文标题前确认资料用法"}`
				} else if strings.Contains(wire.Input, "只写英文标题，供我审核") {
					answer = `{"mode":"READY","text":"根据已选资料拟写英文标题"}`
				} else {
					answer = `{"mode":"CLARIFY","text":"需要突出现有标题的哪项商品信息？"}`
				}
				break
			}
			if shortBusiness {
				require.JSONEq(t, aicapability.BailianBriefProjectStepTextFormat, string(wire.Text))
				var input struct{ History [][2]string }
				require.NoError(t, json.Unmarshal([]byte(wire.Input), &input))
				require.NotEmpty(t, input.History)
				if strings.Contains(wire.Input, "Plan an English description for the saved crew neck shirt.") {
					if estimatedBudget {
						require.Contains(t, input.History[len(input.History)-1][1], "保留所有已保存规格")
					} else {
						require.Equal(t, [][2]string{{"USER", "Plan an English description for the saved crew neck shirt."}}, input.History)
					}
					require.Contains(t, wire.Input, `"task_selection":{"targetLanguage":"en-US","description":true}`)
					require.Contains(t, wire.Input, `"description":"Cotton jersey with a \"ribbed\" crew neck. Saved care: machine wash cold."`)
					for _, sku := range []string{"black-m", "black-l", "white-m"} {
						require.Contains(t, wire.Input, `"sku":"`+sku+`"`)
					}
					require.NotContains(t, wire.Input, "white-l")
					answer = `{"mode":"READY","text":"按已保存规格拟写英文描述"}`
				} else if strings.Contains(wire.Input, "Plan an English title for the saved crew neck shirt.") {
					answer = "{\"mode\":\"READY\",\"text\":\"根据已选资料拟写英文标题\"}"
				} else if strings.Contains(wire.Input, "检验无效规划回执") {
					answer = `{"mode":"READY","text":"草拟描述","tool_calls":[]}`
				} else if strings.Contains(wire.Input, "整理成英文商品描述和卖点") {
					require.Contains(t, wire.Input, "请补充", "the earlier message must reach the next planning input")
					goal := "整理英文描述和卖点"
					if strings.Contains(wire.Input, "处理这件采集商品") {
						goal = "整理采集商品的英文描述和卖点"
					}
					answer = fmt.Sprintf(`{"mode":"READY","text":%q}`, goal)
				} else {
					answer = `{"mode":"CLARIFY","text":"请补充描述要求"}`
				}
				break
			}
			require.Contains(t, wire.Instructions, "CLARIFY")
			if !strings.Contains(wire.Input, "整理成英文商品描述和卖点") {
				answer = `{"mode":"CLARIFY","assistant_text":"请补充描述要求","goal_summary":""}`
			} else {
				require.Contains(t, wire.Input, "请补充", "the first turn must reach the next planning input")
				if strings.Contains(wire.Input, "处理这件采集商品") {
					answer = `{"mode":"READY","assistant_text":"请确认采集商品内容方案","goal_summary":"整理采集商品的英文描述和卖点"}`
				} else {
					answer = `{"mode":"READY","assistant_text":"请确认商品内容方案","goal_summary":"整理英文描述和卖点"}`
				}
			}
		case 500:
			if strictFixtureRequest {
				field := "description"
				if strings.Contains(wire.Input, "Draft the saved garment title.") {
					field = "title"
				}
				body, err := json.Marshal(map[string]any{"messages": []map[string]string{{"content": wire.Input}}})
				require.NoError(t, err)
				answer = ownContentFixtureProposal(t, &http.Request{Body: io.NopCloser(strings.NewReader(string(body)))}, field)
				break
			}
			require.Contains(t, wire.Input, "RemainingDecisions")
			if len(wire.Text) != 0 {
				onePoint := strings.Contains(wire.Input, "生成一条英文卖点供审核")
				unobserved := strings.Contains(wire.Input, "核验来源保护")
				countedOutput := unobserved || strings.Contains(wire.Input, "重新生成两条英文卖点供审核")
				expectedFormat := aicapability.BailianProjectSellingPointsTextFormat
				if countedOutput {
					expectedFormat = aicapability.BailianSellingPointsFormat(aicapability.BailianProjectTwoSingleSourceSellingPointsPolicy)
					require.Contains(t, wire.Instructions, `set evidence_ids to ["S1"]`)
				} else if onePoint {
					expectedFormat = aicapability.BailianSellingPointsFormat(aicapability.BailianProjectOneShortSellingPointPolicy)
				} else if strings.Contains(wire.Input, "核验卖点回执待定") {
					expectedFormat = aicapability.BailianSellingPointsFormat(aicapability.BailianProjectTwoShortSellingPointsPolicy)
				}
				require.JSONEq(t, expectedFormat, string(wire.Text))
				require.Contains(t, wire.Input, "Reviewed own product title")
				require.Contains(t, wire.Input, "Capacity: 600 mL. Material: stainless steel.")
				require.Contains(t, wire.Input, "product.canonical.inspect")
				require.NotContains(t, wire.Input, "images.example.org")
				if strings.Contains(wire.Input, "核验卖点回执待定") {
					return nil, io.ErrUnexpectedEOF
				}
				if unobserved {
					answer = `{"mode":"PROPOSE","selling_points":["600 mL capacity","Stainless steel construction"],"evidence_ids":["unobserved-source"],"unresolved":[]}`
					break
				}
				if onePoint {
					body, err := json.Marshal(map[string]any{"messages": []map[string]string{{"content": wire.Input}}})
					require.NoError(t, err)
					var candidate agent.Action
					require.NoError(t, json.Unmarshal([]byte(ownContentFixtureProposal(t, &http.Request{Body: io.NopCloser(strings.NewReader(string(body)))}, "selling_points")), &candidate))
					source, err := json.Marshal(candidate.Candidate.Changes[0].EvidenceIDs)
					require.NoError(t, err)
					answer = fmt.Sprintf(`{"mode":"PROPOSE","selling_points":["600 mL capacity"],"evidence_ids":%s,"unresolved":[]}`, source)
					break
				}
				if !countedOutput {
					answer = `{"mode":"PROPOSE","selling_points":"incorrect type","evidence_ids":[],"unresolved":[]}`
					break
				}
				answer = `{"mode":"PROPOSE","selling_points":["600 mL capacity","Stainless steel construction"],"evidence_ids":["S1"],"unresolved":[]}`
			} else if strings.Contains(wire.Input, "按已保存规格拟写英文描述") {
				require.Contains(t, wire.Input, "Cotton jersey")
				body, err := json.Marshal(map[string]any{"messages": []map[string]string{{"content": wire.Input}}})
				require.NoError(t, err)
				answer = ownContentFixtureProposal(t, &http.Request{Body: io.NopCloser(strings.NewReader(string(body)))}, "description")
			} else if strings.Contains(wire.Input, "拟写英文标题前确认资料用法") && !strings.Contains(wire.Input, "Use only recorded title facts.") {
				require.Contains(t, wire.Input, "product.canonical.inspect")
				answer = `{"Kind":"interrupt","Unresolved":["请确认只使用已保存商品资料。"]}`
			} else if strings.Contains(wire.Input, "根据已选资料拟写英文标题") || strings.Contains(wire.Input, "Use only recorded title facts.") {
				body, err := json.Marshal(map[string]any{"messages": []map[string]string{{"content": wire.Input}}})
				require.NoError(t, err)
				answer = ownContentFixtureProposal(t, &http.Request{Body: io.NopCloser(strings.NewReader(string(body)))}, "title")
			} else if withScript {
				require.Contains(t, wire.Input, "Normalize exact saved facts")
				require.Contains(t, wire.Input, "references/style.md")
				require.NotContains(t, wire.Input, "SCRIPT_PRIVATE_MARKER")
				switch {
				case strings.Contains(wire.Input, `"History":null`):
					answer = `{"Kind":"tool","Tool":{"ID":"product.canonical.inspect","Version":"v2.0.0"}}`
				case withIndependentSource && !strings.Contains(wire.Input, `"source_identity"`):
					require.Contains(t, wire.Input, "981645030344")
					answer = `{"Kind":"tool","Tool":{"ID":"product.source-evidence.inspect","Version":"v2.0.0"}}`
				default:
					require.Contains(t, wire.Input, "981645030344")
					if withIndependentSource {
						require.Contains(t, wire.Input, `"source_identity"`, "the independent owner projection must reach the final decision")
					}
					answer = `{"Kind":"propose","Candidate":{"Changes":[{"Field":"title","Value":"Localized bottle title","EvidenceIDs":["981645030344"]}]}}`
				}
			} else if strings.Contains(wire.Input, "整理采集商品的英文描述和卖点") {
				if strings.Contains(wire.Input, `"History":null`) {
					answer = `{"Kind":"tool","Tool":{"ID":"product.canonical.inspect","Version":"v2.0.0"}}`
				} else {
					require.Contains(t, wire.Input, "981645030344")
					answer = `{"Kind":"propose","Candidate":{"Changes":[{"Field":"description","Value":"Public fixture bottle.","EvidenceIDs":["981645030344"]},{"Field":"selling_points","Value":"[\"Bottle\"]","EvidenceIDs":["981645030344"]}]}}`
				}
			} else if !strings.Contains(wire.Input, "Use only recorded facts.") {
				require.Contains(t, wire.Input, "Saved own product description", "the canonical read is available before the first paid content decision")
				require.NotContains(t, wire.Input, "images.example.org")
				answer = `{"Kind":"interrupt","Unresolved":["请确认只使用已有事实。"]}`
			} else {
				body, err := json.Marshal(map[string]any{"messages": []map[string]string{{"content": wire.Input}}})
				require.NoError(t, err)
				answer = ownContentFixtureProposal(t, &http.Request{Body: io.NopCloser(strings.NewReader(string(body)))}, "description", "selling_points")
				var prompt struct{ Knowledge *knowledge.ContextBundle }
				require.NoError(t, json.Unmarshal([]byte(wire.Input), &prompt))
				require.NotNil(t, prompt.Knowledge)
				require.Len(t, prompt.Knowledge.Entries, 1)
				require.Equal(t, "Frozen brand text", prompt.Knowledge.Entries[0].Text)
				answer = strings.TrimSuffix(answer, "}") + fmt.Sprintf(`,"ContextCitationIDs":[%q]}`, prompt.Knowledge.Entries[0].Citation.ID)
			}
		default:
			return nil, fmt.Errorf("unexpected daily Qwen output cap: %d", wire.MaxOutput)
		}
		reasoningTokens := 10
		if expectedEffort == "none" {
			reasoningTokens = 0
		}
		if wire.MaxOutput == 256 && strings.Contains(wire.Input, bailianIntentUnknown) {
			result := fmt.Sprintf(`{"id":"daily-unknown-%d","model":"qwen4-max","status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}]}`, n, answer)
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(result))}, nil
		}
		inputTokens := 180
		if wire.MaxOutput == 256 && strings.Contains(wire.Input, bailianIntentOverBudget) {
			inputTokens = 3601
		}
		result := fmt.Sprintf(`{"id":"daily-fixture-%d","model":"qwen4-max","service_tier":"default","store":false,"background":false,"status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":%d,"output_tokens":45,"total_tokens":%d,"output_tokens_details":{"reasoning_tokens":%d}}}`, n, answer, inputTokens, inputTokens+45, reasoningTokens)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(result))}, nil
	})
}

const (
	bailianIntentOverBudget = "创建标题技能，核对意图实耗超过任务预算"
	bailianIntentUnknown    = "创建标题技能，核对意图用量回执缺失"
)

// Existing proposals can still hit the shared size error during preparation,
// including the model envelope limit on a task without any Knowledge input.
type workbenchOversizePreparation struct{ aiworkbench.ExecutionPort }

func (workbenchOversizePreparation) Prepare(context.Context, aiworkbench.ExecutionProposal, string) (aiworkbench.PreparedTask, error) {
	return aiworkbench.PreparedTask{}, knowledge.ErrContextTooLarge
}

func testBailianDailyWorkbench(t *testing.T, actor context.Context, server *httptest.Server, app *aiWorkbenchApplication, selected, acquired aiworkbench.TaskSelection, template agentconfig.Receipt, kf *consumerKnowledgeFixture, calls *atomic.Int32) func() {
	t.Helper()
	request := func(method, path, key string, body any) []byte {
		var input string
		if body != nil {
			raw, err := json.Marshal(body)
			require.NoError(t, err)
			input = string(raw)
		}
		code, raw, err := acquisitionHTTPRequest(server, method, path, "admin", "B", key, input)
		require.NoError(t, err)
		require.Equal(t, 200, code, string(raw))
		return raw
	}
	newConversation := func() string {
		var conversation struct{ Conversation aiworkbench.Conversation }
		body := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
		code, raw, err := acquisitionHTTPRequest(server, "POST", workbenchChatBase, "admin", "B", uuid.NewString(), body)
		require.NoError(t, err)
		require.Equal(t, 200, code, string(raw))
		require.NoError(t, json.Unmarshal(raw, &conversation))
		return workbenchChatBase + "/" + conversation.Conversation.ID
	}
	router := app.storeRoute.Gateway.(*workbenchStoreRouter)
	for _, operation := range []aicapability.Operation{aicapability.OperationAIWorkbenchChatIntent, aicapability.OperationAIWorkbenchSkillAuthoring} {
		route, err := router.routes.Resolve(context.Background(), aicapability.TextInputIdentity{OrganizationID: "B", Operation: operation})
		require.NoError(t, err, string(operation))
		require.NotEmpty(t, workbenchSkillEstimateDigest(route, operation), "%s: adapter policy %s, capacity %+v and spending limits %+v", operation, route.Profile.AdapterPolicyVersion, route.TextCapacity, route.TextPurposeSpendLimits)
	}
	t.Run("three skill entries reject a one token budget", func(t *testing.T) {
		original := app.agent.config.Limits.Tokens
		app.agent.config.Limits.Tokens = 1
		t.Cleanup(func() { app.agent.config.Limits.Tokens = original })
		var catalog struct {
			TitleSkill aiworkbench.ChatSkillReference
		}
		require.NoError(t, json.Unmarshal(request("GET", workbenchChatBase+"/skill-authoring", "", nil), &catalog))
		require.NotZero(t, catalog.TitleSkill.Version)
		require.NotEmpty(t, catalog.TitleSkill.Digest)
		const requirement = "创建标题技能，保留核实后的型号"
		for _, entry := range []struct {
			name string
			path string
			key  string
			body any
		}{
			{"intent", newConversation() + "/turns", uuid.NewString(), aiworkbench.ChatTurnInput{Content: requirement, CreatorOnly: true}},
			{"explicit", newConversation() + "/turns", uuid.NewString(), aiworkbench.ChatTurnInput{Content: requirement, Skill: &catalog.TitleSkill}},
			{"standalone", newConversation() + "/skill-authoring", uuid.NewString(), authoringStartInput{Requirement: requirement, SkillVersion: catalog.TitleSkill.Version, SkillDigest: catalog.TitleSkill.Digest}},
		} {
			t.Run(entry.name, func(t *testing.T) {
				path := entry.path
				if entry.name == "standalone" {
					path += "/" + entry.key + "/start"
				}
				body, err := json.Marshal(entry.body)
				require.NoError(t, err)
				before := calls.Load()
				status, raw, err := acquisitionHTTPRequest(server, "POST", path, "admin", "B", entry.key, string(body))
				require.NoError(t, err)
				switch entry.name {
				case "intent", "explicit":
					require.Equal(t, 200, status, string(raw))
					require.Contains(t, string(raw), `"state":"NOT_STARTED"`)
				case "standalone":
					require.Equal(t, 200, status, string(raw))
					require.Contains(t, string(raw), `"state":"FAILED"`)
				}
				require.Equal(t, before, calls.Load(), "no provider call may use a one-token task budget")
			})
		}
	})
	if t.Failed() {
		return nil
	}
	authoring := request("POST", newConversation()+"/turns", uuid.NewString(), aiworkbench.ChatTurnInput{Content: "创建标题技能，保留核实后的型号", CreatorOnly: true})
	require.Contains(t, string(authoring), `"state":"COMPLETE"`, "the skill draft must be produced, not merely settled")
	require.Contains(t, string(authoring), `"fixture-title"`)
	require.Contains(t, string(authoring), `"billing":"committed"`)
	require.EqualValues(t, 2, calls.Load())

	// The Knowledge owner accepts this whole document. The smaller content
	// envelope must reject it before claiming a run or sending another request.
	ctx := context.Background()
	largeGuide, err := kf.service.Mutate(ctx, knowledge.Command{Scope: knowledge.Scope{OrganizationID: "B", ActorID: "operator"}, Kind: "base_create", Key: uuid.NewString(), Name: "Long guide"})
	require.NoError(t, err)
	kf.addSource(largeGuide.Base.ID, strings.Repeat("Full saved wording. ", 650), "")
	directKey := uuid.NewString()
	directBody, err := json.Marshal(map[string]any{
		"expectedModeRevision": "0", "targetPlatform": "product", "contentSelection": selected.Parameters,
		"ownSource":          map[string]string{"catalogVersion": selected.Subject.CatalogVersion, "publicationId": selected.Subject.PublicationID},
		"knowledgeSelection": map[string]string{"knowledgeBaseId": largeGuide.Base.ID},
	})
	require.NoError(t, err)
	directPath := "/api/v1/workbench/collections/items/" + selected.Subject.ID + "/content-agent/runs"
	code, raw, err := acquisitionHTTPRequest(server, "POST", directPath, "admin", "B", directKey, previewAgentStart(t, server, directPath, string(directBody)))
	require.NoError(t, err)
	require.Equal(t, 409, code, string(raw))
	require.JSONEq(t, `{"code":"CONTENT_INPUT_TOO_LARGE"}`, string(raw))
	_, found, err := app.agent.store.LookupContext(ctx, agent.Scope{OrganizationID: "B", ActorID: "admin"}, selected.Subject.Kind, selected.Subject.ID, directKey)
	require.NoError(t, err)
	require.False(t, found)
	require.EqualValues(t, 2, calls.Load())

	base := newConversation()
	title := selected
	title.Parameters = reviewproposal.ContentSelection{Title: true, TargetLanguage: "en-US"}
	assertRejected := func(t *testing.T, conversation string, input workbenchMessageBody, wantCode string) {
		t.Helper()
		before, key := calls.Load(), uuid.NewString()
		body, err := json.Marshal(input)
		require.NoError(t, err)
		code, raw, err := acquisitionHTTPRequest(server, "POST", conversation+"/messages", "admin", "B", key, string(body))
		require.NoError(t, err)
		require.Equal(t, http.StatusConflict, code, string(raw))
		require.JSONEq(t, fmt.Sprintf(`{"code":%q,"messageAccepted":false}`, wantCode), string(raw))
		_, err = app.store.GetCommand(ctx, aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}, key)
		require.ErrorIs(t, err, aiworkbench.ErrNotFound)
		require.Equal(t, before, calls.Load())
	}
	t.Run("knowledge size is checked before planning", func(t *testing.T) {
		makeGuide := func(texts ...string) string {
			t.Helper()
			result, err := kf.service.Mutate(ctx, knowledge.Command{Scope: knowledge.Scope{OrganizationID: "B", ActorID: "operator"},
				Kind: "base_create", Key: uuid.NewString(), Name: "Size fixture"})
			require.NoError(t, err)
			for _, text := range texts {
				kf.addSource(result.Base.ID, text, "")
			}
			return result.Base.ID
		}
		exact := strings.Repeat("x", 16<<10)
		single := makeGuide(strings.Repeat("x", 17<<10))
		aggregate := makeGuide(exact, exact, exact, "y")
		escaped := makeGuide(strings.Repeat("<", 16<<10))
		description, acquiredTitle := selected, acquired
		description.Parameters = reviewproposal.ContentSelection{Description: true, TargetLanguage: "en-US"}
		acquiredTitle.Parameters = title.Parameters
		message := func(id string) workbenchMessageBody {
			return workbenchMessageBody{Content: "请补充，整理成英文商品描述和卖点", TaskSelection: &selected,
				BudgetVersion: aicapability.AuthorizedTextBudgetVersion, KnowledgeBaseID: id}
		}
		ledger := snapshotOwnedChannelPointLedger(t, app.agent.config.RunDB)
		for _, tc := range []struct {
			name, guide string
			subject     *aiworkbench.TaskSelection
			template    bool
		}{
			{"own title", single, &title, false}, {"own description", single, &description, false},
			{"acquisition title", single, &acquiredTitle, false}, {"own content", single, &selected, false},
			{"own template", single, &selected, true}, {"aggregate", aggregate, &selected, false},
			{"encoded", escaped, &selected, false},
		} {
			t.Run(tc.name, func(t *testing.T) {
				input := message(tc.guide)
				input.TaskSelection = tc.subject
				if tc.template {
					input.TemplateID, input.TemplateRevision, input.BudgetVersion = template.TemplateID, template.Version, ""
				}
				assertRejected(t, newConversation(), input, "KNOWLEDGE_CONTEXT_TOO_LARGE")
			})
		}
		if !t.Failed() {
			require.Equal(t, ledger, snapshotOwnedChannelPointLedger(t, app.agent.config.RunDB))
		}
	})
	if t.Failed() {
		return nil
	}
	t.Run("disabled content agent rejects a direct message before acceptance", func(t *testing.T) {
		scope := agent.Scope{OrganizationID: "B", ActorID: "admin"}
		setActivation := func(operation string) {
			t.Helper()
			current, err := app.agent.configuration.ReadAgent(ctx, scope, agentconfig.ContentAgentID)
			require.NoError(t, err)
			version, err := strconv.ParseUint(current.Revision, 10, 64)
			require.NoError(t, err)
			_, err = app.agent.configuration.Execute(ctx, agentconfig.Command{Scope: scope, AgentID: agentconfig.ContentAgentID,
				Operation: operation, Expected: version, Key: uuid.NewString()})
			require.NoError(t, err)
		}
		setActivation("disable")
		t.Cleanup(func() { setActivation("enable") })
		assertRejected(t, base, workbenchMessageBody{Content: "根据已保存资料生成标题", TaskSelection: &title,
			BudgetVersion: aicapability.AuthorizedTextBudgetVersion, PrepareProductContent: true}, "PROPOSAL_STALE")
	})
	ownMessage := func(content string) workbenchMessageBody {
		return workbenchMessageBody{Content: content, TaskSelection: &selected, TemplateID: template.TemplateID,
			TemplateRevision: template.Version, KnowledgeBaseID: kf.base.ID}
	}
	guide, err := kf.service.Mutate(ctx, knowledge.Command{Scope: knowledge.Scope{OrganizationID: "B", ActorID: "operator"},
		Kind: "base_create", Key: uuid.NewString(), Name: "Retired guide"})
	require.NoError(t, err)
	kf.addSource(guide.Base.ID, "Original wording", "")
	firstKey, firstBody := uuid.NewString(), ownMessage("请补充")
	firstBody.KnowledgeBaseID = guide.Base.ID
	first := request("POST", base+"/messages", firstKey, firstBody)
	require.Contains(t, string(first), `"state":"COMPLETE"`)
	require.Contains(t, string(first), `"proposalId":""`)
	t.Run("stale knowledge leaves the product conversation editable", func(t *testing.T) {
		before := calls.Load()
		kf.addSource(guide.Base.ID, strings.Repeat("x", 17<<10), "")
		require.JSONEq(t, string(first), string(request("POST", base+"/messages", firstKey, firstBody)))
		assertRejected(t, base, firstBody, "KNOWLEDGE_CONTEXT_TOO_LARGE")
		_, err := kf.service.Mutate(ctx, knowledge.Command{Scope: knowledge.Scope{OrganizationID: "B", ActorID: "operator"},
			Kind: "base_disable", BaseID: guide.Base.ID, Version: guide.Base.Version, Key: uuid.NewString()})
		require.NoError(t, err)
		require.JSONEq(t, string(first), string(request("POST", base+"/messages", firstKey, firstBody)))
		changed, err := json.Marshal(ownMessage(firstBody.Content))
		require.NoError(t, err)
		code, raw, err := acquisitionHTTPRequest(server, "POST", base+"/messages", "admin", "B", firstKey, string(changed))
		require.NoError(t, err)
		require.Equal(t, http.StatusConflict, code, string(raw))
		require.JSONEq(t, `{"code":"IDEMPOTENCY_CONFLICT"}`, string(raw))
		for _, id := range []string{guide.Base.ID, uuid.NewString()} {
			assertRejected(t, base, workbenchMessageBody{Content: "请补充", TaskSelection: &title,
				BudgetVersion: aicapability.AuthorizedTextBudgetVersion, KnowledgeBaseID: id}, "PROPOSAL_STALE")
		}
		require.Equal(t, before, calls.Load())
	})
	var plan struct{ ProposalID string }
	require.NoError(t, json.Unmarshal(request("POST", base+"/messages", uuid.NewString(), ownMessage("整理成英文商品描述和卖点")), &plan))
	require.NotEmpty(t, plan.ProposalID)
	proposal, err := app.store.GetProposal(context.Background(), aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}, plan.ProposalID)
	require.NoError(t, err)
	require.Equal(t, template.TemplateID, proposal.TemplateID)
	require.Equal(t, template.Version, proposal.TemplateRevision)
	require.Equal(t, kf.base.ID, proposal.KnowledgeBaseID)
	require.NotEmpty(t, proposal.KnowledgeRevisionSetDigest)
	require.Equal(t, "整理英文描述和卖点", proposal.GoalSummary)
	require.EqualValues(t, 4, calls.Load())
	var result struct{ Task aiworkbench.BusinessTask }
	checkLimit := func(t *testing.T, path, key string, wantStatus int, wantBody string) {
		t.Helper()
		original := app.service.Execute
		app.service.Execute = workbenchOversizePreparation{original}
		defer func() { app.service.Execute = original }()
		before := calls.Load()
		for range 2 {
			status, raw, err := acquisitionHTTPRequest(server, "POST", path, "admin", "B", key, "")
			require.NoError(t, err)
			require.Equal(t, wantStatus, status, string(raw))
			require.JSONEq(t, wantBody, string(raw))
		}
		require.Equal(t, before, calls.Load())
	}
	confirm := base + "/proposals/" + plan.ProposalID + "/confirm"
	confirmKey := uuid.NewString()
	t.Run("oversized confirmation with knowledge", func(t *testing.T) {
		checkLimit(t, confirm, confirmKey, http.StatusConflict, `{"code":"KNOWLEDGE_CONTEXT_TOO_LARGE"}`)
	})
	require.NoError(t, json.Unmarshal(request("POST", confirm, confirmKey, nil), &result))
	taskPath := workbenchTaskBase + "/" + result.Task.ID
	detail := func() workbenchTaskView {
		var current struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(request("GET", taskPath, "", nil), &current))
		return current.Task
	}
	paused := detail()
	require.True(t, paused.CanResume, "%+v", paused)
	require.EqualValues(t, 5, calls.Load())
	var resumed struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(request("POST", taskPath+"/resume", uuid.NewString(), map[string]string{
		"revision": paused.AgentRevision, "feedback": "Use only recorded facts.",
	}), &resumed))
	require.True(t, resumed.Task.CanReview)
	require.Equal(t, paused.AgentRunID, resumed.Task.AgentRunID)
	knowledgeView := detail().Knowledge
	require.NotNil(t, knowledgeView)
	require.Equal(t, "available", knowledgeView.Status)
	require.Len(t, knowledgeView.Citations, 1)
	require.Equal(t, kf.source.CurrentReadableRevision.ID, knowledgeView.Citations[0].RevisionID)
	require.EqualValues(t, 6, calls.Load())
	request("POST", confirm, confirmKey, nil)
	var reviewed struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(request("POST", taskPath+"/review", uuid.NewString(), nil), &reviewed))
	require.NotEmpty(t, reviewed.Task.ReviewID)
	require.EqualValues(t, 6, calls.Load())

	source := newConversation()
	request("POST", source+"/messages", uuid.NewString(), map[string]any{"content": "请补充", "taskSelection": acquired})
	plan.ProposalID = ""
	require.NoError(t, json.Unmarshal(request("POST", source+"/messages", uuid.NewString(), map[string]any{
		"content": "处理这件采集商品，整理成英文商品描述和卖点", "taskSelection": acquired,
	}), &plan))
	require.NotEmpty(t, plan.ProposalID)
	sourceConfirm, sourceKey := source+"/proposals/"+plan.ProposalID+"/confirm", uuid.NewString()
	t.Run("oversized confirmation without knowledge", func(t *testing.T) {
		checkLimit(t, sourceConfirm, sourceKey, http.StatusRequestEntityTooLarge, `{"code":"CONTENT_INPUT_TOO_LARGE"}`)
	})
	require.NoError(t, json.Unmarshal(request("POST", sourceConfirm, sourceKey, nil), &result))
	var sourceReview struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(request("POST", workbenchTaskBase+"/"+result.Task.ID+"/review", uuid.NewString(), nil), &sourceReview))
	require.NotEmpty(t, sourceReview.Task.ReviewID)
	require.EqualValues(t, 10, calls.Load(), "acquisition keeps the ordinary canonical tool decision")

	pkg, err := skill.ValidatePackage([]skill.File{{Path: "SKILL.md", Text: "---\nname: handoff-notes\ndescription: Organize notes.\nmetadata:\n  listingkit-method-v1: chat-text\n---\nReturn actions.\n"}})
	require.NoError(t, err)
	principal := skill.Principal{UserID: "admin", OrganizationID: "B"}
	saved, err := app.authoring.repo.Execute(context.Background(), skill.Command{
		Principal: principal, Owner: skill.Owner{Kind: skill.UserOwner, ID: principal.UserID},
		Operation: skill.CreateChatText, Key: uuid.NewString(), Package: pkg,
	}, func(context.Context) (skill.Principal, error) { return principal, nil })
	require.NoError(t, err)
	skillConversation := newConversation()
	skillKey := uuid.NewString()
	skillMessage := map[string]any{"content": "Prepare the sales notes.", "textSkill": aiworkbench.TextSkillSelection{
		ID: saved.ID, Version: saved.Version, Digest: pkg.Digest,
	}}
	skillResult := request("POST", skillConversation+"/messages", skillKey, skillMessage)
	require.Contains(t, string(skillResult), `"state":"COMPLETE"`)
	require.EqualValues(t, 11, calls.Load(), string(skillResult))
	request("POST", skillConversation+"/messages", skillKey, skillMessage)
	require.EqualValues(t, 11, calls.Load(), "a private text skill shares the planning bound and reuses the original invocation")

	invalidPath := newConversation() + "/messages"
	invalidKey := uuid.NewString()
	invalidMessage := workbenchMessageBody{Content: "检验无效规划回执", TaskSelection: &selected}
	invalid := request("POST", invalidPath, invalidKey, invalidMessage)
	require.Contains(t, string(invalid), `"state":"PLANNER_INVALID_OUTPUT"`)
	require.Contains(t, string(invalid), `"proposalId":""`)
	require.Contains(t, string(invalid), `"reason":"output_format"`)
	require.Contains(t, string(invalid), `"pointsStatus":"charged"`)
	require.Contains(t, string(invalid), `"micropoints":"315000"`)
	conversation := request("GET", strings.TrimSuffix(invalidPath, "/messages"), "", nil)
	require.Contains(t, string(conversation), `"latestFailure":`)
	require.Contains(t, string(conversation), `"reason":"output_format"`)
	require.Contains(t, string(conversation), `"pointsStatus":"charged"`)
	require.EqualValues(t, 12, calls.Load())
	request("POST", invalidPath, invalidKey, invalidMessage)
	require.EqualValues(t, 12, calls.Load(), "the rejected reply must not trigger another billed request")

	var catalog struct {
		Skill struct {
			Version uint64
			Digest  string
		}
	}
	require.NoError(t, json.Unmarshal(request("GET", workbenchChatBase+"/skill-authoring", "", nil), &catalog))
	require.EqualValues(t, skill.GeneralAuthoringVersion, catalog.Skill.Version)
	directSkill := newConversation() + "/skill-authoring"
	for _, example := range []struct{ requirement, state string }{
		{"写一份按已有事实整理英文商品标题的个人文字技能", "COMPLETE"},
		{"检验技能草稿非法格式", "INVALID"},
	} {
		input := authoringStartInput{Requirement: example.requirement, SkillVersion: catalog.Skill.Version, SkillDigest: catalog.Skill.Digest}
		key := uuid.NewString()
		callCount := calls.Load()
		startPath := directSkill + "/" + key + "/start"
		result := request("POST", startPath, key, input)
		require.Contains(t, string(result), `"state":"`+example.state+`"`)
		if example.state == "COMPLETE" {
			require.Contains(t, string(result), `"purpose":"chat-text"`)
			require.Contains(t, string(result), `"fixture-title"`)
		}
		require.Contains(t, string(result), `"billing":"committed"`)
		request("POST", startPath, key, input)
		request("POST", directSkill+"/"+key+"/recover-generation", "", nil)
		conflict, err := json.Marshal(authoringStartInput{Requirement: input.Requirement + " changed", SkillVersion: input.SkillVersion, SkillDigest: input.SkillDigest})
		require.NoError(t, err)
		status, raw, err := acquisitionHTTPRequest(server, "POST", startPath, "admin", "B", key, string(conflict))
		require.NoError(t, err)
		require.Equal(t, 409, status, string(raw))
		require.Equal(t, callCount+1, calls.Load(), "replaying or altering the original skill request cannot dispatch again")
	}
	for _, path := range []string{"/quote", "/preview", "/" + uuid.NewString() + "/confirm", "/" + uuid.NewString() + "/generate"} {
		status, raw, err := acquisitionHTTPRequest(server, "POST", directSkill+path, "admin", "B", uuid.NewString(), "{}")
		require.NoError(t, err)
		require.Equal(t, 404, status, string(raw))
	}
	var bucket struct{ Consumed, Reserved int64 }
	require.NoError(t, app.agent.config.RunDB.Raw(`SELECT consumed, reserved FROM saas_organization_resource_buckets WHERE organization_id='B' AND resource_type='ai_point'`).Scan(&bucket).Error)
	require.EqualValues(t, 14*(180*1000+45*3000), bucket.Consumed)
	require.Zero(t, bucket.Reserved)

	// Force the original member limit, keeping the enterprise balance available.
	const member = "member-B-admin"
	db := app.agent.config.RunDB
	var originalLimit int64
	require.NoError(t, db.Raw("SELECT monthly_limit FROM saas_member_ai_point_limits WHERE organization_id='B' AND member_id=?", member).Scan(&originalLimit).Error)
	require.Greater(t, originalLimit, bucket.Consumed)
	require.NoError(t, db.Exec("UPDATE saas_member_ai_point_limits SET monthly_limit=? WHERE organization_id='B' AND member_id=?", bucket.Consumed, member).Error)
	deniedConversation := newConversation()
	denied := request("POST", deniedConversation+"/messages", uuid.NewString(), invalidMessage)
	require.Contains(t, string(denied), `"state":"FAILED_BEFORE_DISPATCH"`)
	require.Contains(t, string(denied), `"reason":"member_points"`)
	require.Contains(t, string(denied), `"pointsStatus":"not_charged"`)
	require.Contains(t, string(request("GET", deniedConversation, "", nil)), `"reason":"member_points"`)
	require.EqualValues(t, 14, calls.Load(), "the quota rejection did not reach the provider")
	require.NoError(t, db.Exec("UPDATE saas_member_ai_point_limits SET monthly_limit=? WHERE organization_id='B' AND member_id=?", originalLimit, member).Error)

	t.Run("knowledge grows after message acceptance", func(t *testing.T) {
		current, err := kf.service.Mutate(ctx, knowledge.Command{Scope: knowledge.Scope{OrganizationID: "B", ActorID: "operator"},
			Kind: "base_create", Key: uuid.NewString(), Name: "Growing guide"})
		require.NoError(t, err)
		kf.addSource(current.Base.ID, "First revision", "")
		body := ownMessage("请补充，整理成英文商品描述和卖点")
		body.KnowledgeBaseID = current.Base.ID
		path, key := newConversation(), uuid.NewString()
		scope := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
		id := strings.TrimPrefix(path, workbenchChatBase+"/")
		prepare, err := app.plan.Admission(actor, scope, id, body.input())
		require.NoError(t, err)
		command, replay, err := app.store.AppendUser(actor, scope, id, key, body.input(), prepare)
		require.NoError(t, err)
		require.False(t, replay)
		require.Equal(t, aiworkbench.PlanningReadyToDispatch, command.State)
		kf.addSource(current.Base.ID, strings.Repeat("x", 17<<10), "")
		before := calls.Load()
		reply := request("POST", path+"/messages", key, body)
		require.Contains(t, string(reply), `"state":"COMPLETE"`)
		require.Contains(t, string(reply), `"proposalId":""`)
		require.Contains(t, string(request("GET", path, "", nil)), "移除或更换知识库")
		require.JSONEq(t, string(reply), string(request("POST", path+"/messages", key, body)))
		require.Equal(t, before+1, calls.Load())
		usage, err := app.agent.config.Ledger.ReadModelInvocation(ctx, "B", command.PlannerInvocationID)
		require.NoError(t, err)
		require.True(t, usage.UsageKnown)
		require.EqualValues(t, 225, usage.TotalTokens)
	})

	return func() {
		t.Run("estimated title skill sends once from explicit and standalone entries", func(t *testing.T) {
			var choices struct {
				TitleSkill aiworkbench.ChatSkillReference
			}
			require.NoError(t, json.Unmarshal(request("GET", workbenchChatBase+"/skill-authoring", "", nil), &choices))
			const requirement = "按核实的商品型号编写英文标题技能"
			explicit := aiworkbench.ChatTurnInput{Content: requirement, Skill: &choices.TitleSkill}
			path, key, before := newConversation()+"/turns", uuid.NewString(), calls.Load()
			require.Contains(t, string(request("POST", path, key, explicit)), `"state":"COMPLETE"`)
			request("POST", path, key, explicit)
			require.Equal(t, before+1, calls.Load())
			key, before = uuid.NewString(), calls.Load()
			path = newConversation() + "/skill-authoring/" + key + "/start"
			standalone := authoringStartInput{Requirement: requirement, SkillVersion: choices.TitleSkill.Version, SkillDigest: choices.TitleSkill.Digest}
			require.Contains(t, string(request("POST", path, key, standalone)), `"state":"COMPLETE"`)
			request("POST", path, key, standalone)
			require.Equal(t, before+1, calls.Load())
		})
		t.Run("frozen V1 turn never sends after the cut", func(t *testing.T) {
			path, key := newConversation(), uuid.NewString()
			conversation := strings.TrimPrefix(path, workbenchChatBase+"/")
			owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
			profileRoute, err := router.routes.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: "B", Operation: aicapability.OperationAIWorkbenchChatIntent})
			require.NoError(t, err)
			input := aiworkbench.ChatTurnInput{Content: "创建保留已核实规格的标题技能", CreatorOnly: true}
			oldTurn := aiworkbench.ChatTurnEnvelope{Version: 1, Input: input, GeneralScope: true}
			frozen, reused, err := app.store.BeginChatTurn(ctx, owner, conversation, key, oldTurn,
				aiworkbench.StoreRouteRequest{Content: input.Content, MemberID: member, Prepare: func(invocation string) (aiworkbench.StoreRoutePrepared, error) {
					prepared, err := einorouter.PrepareChat(owner, member, invocation, oldTurn, profileRoute.Profile, aicapability.TextBudgetRequest{})
					if err != nil {
						return aiworkbench.StoreRoutePrepared{}, err
					}
					snapshot := aicapability.TextProfileSnapshot{Profile: profileRoute.Profile}
					wire, err := snapshot.Encode()
					return aiworkbench.StoreRoutePrepared{InputHash: prepared.Quote.InputHash, ModelProfile: wire, ModelTimeout: profileRoute.Profile.DeadlineBound}, err
				}})
			require.NoError(t, err)
			require.False(t, reused)
			before := calls.Load()
			wire, err := json.Marshal(input)
			require.NoError(t, err)
			_, raw, err := acquisitionHTTPRequest(server, "POST", path+"/turns", "admin", "B", key, string(wire))
			require.NoError(t, err)
			require.NotContains(t, string(raw), `"state":"COMPLETE"`)
			require.Equal(t, before, calls.Load())
			original, err := app.store.ReadChatTurn(ctx, owner, conversation, key, member)
			require.NoError(t, err)
			require.Equal(t, frozen.Route.InvocationID, original.Route.InvocationID)
			require.Equal(t, 1, original.Envelope.Version)
		})
		t.Run("fixed general draft preserves its purpose limits", func(t *testing.T) {
			original := app.authoring.executor.Resolve
			t.Cleanup(func() { app.authoring.executor.Resolve = original })
			route, err := original(ctx, aicapability.TextInputIdentity{OrganizationID: "B", Operation: authoringOperation})
			require.NoError(t, err)
			cost, err := route.Profile.MaximumCost()
			require.NoError(t, err)
			points, err := route.Profile.OfficialTariff.ReserveTextMicropoints(route.Profile.MaximumPromptTokens, route.Profile.MaximumCompletionTokens)
			require.NoError(t, err)
			for _, cap := range []aicapability.TextPurposeSpendLimits{
				{MaximumCostMicros: cost - 1, MaximumMicropoints: points},
				{MaximumCostMicros: cost, MaximumMicropoints: points - 1},
			} {
				app.authoring.executor.Resolve = func(ctx context.Context, input aicapability.TextInputIdentity) (governed.QualifiedRoute, error) {
					route, err := original(ctx, input)
					route.TextPurposeSpendLimits = cap
					return route, err
				}
				key, before := uuid.NewString(), calls.Load()
				input := authoringStartInput{Requirement: "按核实的商品事实写一份个人文字技能", SkillVersion: catalog.Skill.Version, SkillDigest: catalog.Skill.Digest}
				wire, err := json.Marshal(input)
				require.NoError(t, err)
				_, raw, err := acquisitionHTTPRequest(server, "POST", newConversation()+"/skill-authoring/"+key+"/start", "admin", "B", key, string(wire))
				require.NoError(t, err)
				require.NotContains(t, string(raw), `"state":"COMPLETE"`)
				require.Equal(t, before, calls.Load(), "the fixed draft cannot exceed the current purpose limits")
			}
		})
		t.Run("retired skill estimate qualifications are unavailable without fallback", func(t *testing.T) {
			evidence := app.agent.config.PlatformChannels.BailianTextEvidence[0].PurposeLimits
			original := append([]qualified.BailianTextPurposeLimit(nil), evidence...)
			t.Cleanup(func() { copy(evidence, original) })
			for i := range evidence {
				if evidence[i].SkillCapacity.UsesEstimate() {
					evidence[i].SkillCapacity.PriceVersion = "retired-price"
				}
			}
			m := aiWorkbenchModule{application: app}
			require.Equal(t, string(governed.RouteNeedsConfiguration), m.ChatIntentReadiness(context.Background(), "B"))
			raw := request("GET", workbenchChatBase+"/skill-authoring", "", nil)
			require.NotContains(t, string(raw), `"titleSkill"`)
			require.Contains(t, string(raw), `"ready":true`)
			before := calls.Load()
			input := aiworkbench.ChatTurnInput{Content: "创建保留商品型号的标题技能", CreatorOnly: true}
			require.Contains(t, string(request("POST", newConversation()+"/turns", uuid.NewString(), input)), `"state":"NOT_STARTED"`)
			require.Equal(t, before, calls.Load())
			key := uuid.NewString()
			general := authoringStartInput{Requirement: "整理已保存商品事实，生成个人文字技能", SkillVersion: catalog.Skill.Version, SkillDigest: catalog.Skill.Digest}
			require.Contains(t, string(request("POST", newConversation()+"/skill-authoring/"+key+"/start", key, general)), `"state":"COMPLETE"`)
			require.Equal(t, before+1, calls.Load(), "stale title evidence does not disable the still-qualified general draft")
		})
		t.Run("settled intent exhausts task while customer is capped", func(t *testing.T) {
			old := app.agent.config.Limits.Tokens
			app.agent.config.Limits.Tokens = 3600
			t.Cleanup(func() { app.agent.config.Limits.Tokens = old })
			before := calls.Load()
			path, key := newConversation(), uuid.NewString()
			input := aiworkbench.ChatTurnInput{Content: bailianIntentOverBudget, CreatorOnly: true}
			require.Contains(t, string(request("POST", path+"/turns", key, input)), `"state":"NOT_STARTED"`)
			var settlement struct {
				Points, Reference, Platform int64
			}
			require.NoError(t, db.Raw(`SELECT (immutable_result_snapshot::jsonb->>'Points')::bigint AS points,
			(immutable_result_snapshot::jsonb->'Estimate'->>'ReferenceMicropoints')::bigint AS reference,
			(immutable_result_snapshot::jsonb->'Estimate'->>'PlatformMicropoints')::bigint AS platform
			FROM saas_organization_resource_operations
			WHERE organization_id='B' AND operation_type='model_point_finalize'
			  AND immutable_result_snapshot::jsonb->'Estimate'->>'ReferenceMicropoints' = '3736000'`).Scan(&settlement).Error)
			require.Positive(t, settlement.Platform)
			require.EqualValues(t, 3_736_000, settlement.Reference)
			require.Positive(t, settlement.Points)
			require.Equal(t, settlement.Reference, settlement.Points+settlement.Platform)
			require.Contains(t, string(request("POST", path+"/turns", key, input)), `"state":"NOT_STARTED"`)
			require.Equal(t, before+1, calls.Load())
		})
		t.Run("unknown intent holds risk and never sends the second stage", func(t *testing.T) {
			before := calls.Load()
			path, key := newConversation()+"/turns", uuid.NewString()
			input := aiworkbench.ChatTurnInput{Content: bailianIntentUnknown, CreatorOnly: true}
			raw, err := json.Marshal(input)
			require.NoError(t, err)
			for _, step := range []struct{ path, key, body string }{
				{path, key, string(raw)},
				{path + "/" + key + "/recover", "", ""},
				{path, key, string(raw)},
			} {
				status, body, err := acquisitionHTTPRequest(server, "POST", step.path, "admin", "B", step.key, step.body)
				require.NoError(t, err)
				require.Equal(t, 503, status, string(body))
				require.Contains(t, string(request("GET", path+"/"+key, "", nil)), `"state":"PROCESSING"`)
			}
			another := aiworkbench.ChatTurnInput{Content: "新请求创建一份核实商品事实的标题技能", CreatorOnly: true}
			require.Contains(t, string(request("POST", newConversation()+"/turns", uuid.NewString(), another)), `"state":"NOT_STARTED"`)
			require.Equal(t, before+1, calls.Load())
			var active int64
			require.NoError(t, db.Raw("SELECT count(*) FROM saas_model_text_risk_holds WHERE closed_at IS NULL").Scan(&active).Error)
			require.EqualValues(t, 1, active)
		})
	}
}

func nativeBailianTitleFixtureTransport(t *testing.T, db *gorm.DB, calls *atomic.Int32, diagnose bool) http.RoundTripper {
	t.Helper()
	return acquisitionHTTPTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "https", r.URL.Scheme)
		require.Contains(t, r.URL.Host, ".cn-beijing.maas.aliyuncs.com")
		require.Equal(t, "/compatible-mode/v1/responses", r.URL.Path)
		var wire map[string]json.RawMessage
		require.NoError(t, json.NewDecoder(r.Body).Decode(&wire))
		require.Contains(t, string(wire["instructions"]), "Draft only the English title of the exact saved product")
		require.JSONEq(t, `"qwen4-max"`, string(wire["model"]))
		require.JSONEq(t, `{"effort":"none"}`, string(wire["reasoning"]))
		require.JSONEq(t, `false`, string(wire["store"]))
		require.JSONEq(t, `false`, string(wire["background"]))
		require.NotContains(t, wire, "previous_response_id")
		n := calls.Add(1)
		maxFixtureSends := int32(2)
		if diagnose && !strings.Contains(t.Name(), "/") {
			maxFixtureSends = 3
		}
		if isDualTenantAcquisitionTitleFixture(t) {
			maxFixtureSends = 3
		}
		require.LessOrEqual(t, n, maxFixtureSends, "same-key recovery or a blocked payer cannot redispatch")
		answer := `{"Candidate":{"Changes":[{"Field":"title","Value":"Synthetic Product B","EvidenceIDs":["981645030344"]}]}}`
		secondTenant := isDualTenantAcquisitionTitleFixture(t) && strings.Contains(string(wire["input"]), dualTenantTitleOffer)
		unknownTenant := isDualTenantAcquisitionTitleFixture(t) && strings.Contains(string(wire["input"]), dualTenantTitleUnknownMessage)
		if secondTenant {
			answer = `{"Candidate":{"Changes":[{"Field":"title","Value":"Synthetic Product A","EvidenceIDs":["981645030355"]}]}}`
		}
		const function = `{"type":"function_call","id":"fc_native_title","status":"completed","call_id":"call_native_title_source","name":"inspect_product_source","arguments":"{}"}`
		if diagnose {
			var held int64
			require.NoError(t, db.Table("saas_organization_resource_reservations").
				Where("organization_id = 'B' AND state = 'reserved' AND quantity > 0 AND settlement_operation_id IS NULL").Count(&held).Error)
			require.EqualValues(t, 1, held, "reserve this round before transport")
		}
		if diagnose && n == 1 {
			require.Contains(t, string(wire["tools"]), "inspect_product_source")
			require.NotContains(t, wire, "text")
			payload := `{"id":"native-bailian-1","model":"qwen4-max","service_tier":"default","status":"completed","output":[` + function + `],"usage":{"input_tokens":20,"output_tokens":10,"total_tokens":30}}`
			if strings.HasSuffix(t.Name(), "/invalid_tool") {
				payload = strings.Replace(payload, "inspect_product_source", "unexpected_source", 1)
			}
			if strings.HasSuffix(t.Name(), "/contradictory_usage") {
				payload = strings.Replace(payload, "total_tokens\":30", "total_tokens\":29", 1)
			}
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}},
				Body: io.NopCloser(strings.NewReader(payload)), Request: r}, nil
		}
		require.NotContains(t, wire, "tools")
		if diagnose {
			var items []json.RawMessage
			require.NoError(t, json.Unmarshal(wire["input"], &items))
			if n == 2 {
				require.Len(t, items, 3)
				answer = `{"Unresolved":["The source does not establish the material."]}`
			} else {
				require.Len(t, items, 5)
				require.Contains(t, string(items[3]), `"assistant"`)
				require.Contains(t, string(items[3]), "The source does not establish the material.")
				require.Contains(t, string(items[4]), `"user"`)
				require.Contains(t, string(items[4]), "Use only the saved product name.")
			}
			require.JSONEq(t, function, string(items[1]))
			var result struct {
				Type, Output string
				CallID       string `json:"call_id"`
			}
			require.NoError(t, json.Unmarshal(items[2], &result))
			require.Equal(t, "function_call_output", result.Type)
			require.Equal(t, "call_native_title_source", result.CallID)
			require.Contains(t, result.Output, "requested_reference")
			var finalized int64
			require.NoError(t, db.Table("saas_organization_resource_operations").
				Where("organization_id = 'B' AND operation_type = 'model_point_actual_finalize'").Count(&finalized).Error)
			require.EqualValues(t, n-1, finalized, "settle each prior round before the next send")
		}
		payload := fmt.Sprintf(`{"id":"native-bailian-%d","model":"qwen4-max","service_tier":"default","status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}]`, n, answer)
		switch {
		case !unknownTenant && secondTenant:
			payload += `,"usage":{"input_tokens":31,"output_tokens":8,"total_tokens":39}`
		case !unknownTenant && (n == 1 || n == 3):
			payload += `,"usage":{"input_tokens":20,"output_tokens":10,"total_tokens":30}`
		case diagnose:
			payload += `,"usage":{"input_tokens":31,"output_tokens":8,"total_tokens":39}`
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}},
			Body: io.NopCloser(strings.NewReader(payload + "}")), Request: r}, nil
	})
}
