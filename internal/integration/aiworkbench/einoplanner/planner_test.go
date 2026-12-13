package einoplanner

import (
	"context"
	"encoding/json"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
)

func testProfile() aicapability.ModelProfile {
	return aicapability.ModelProfile{
		ClientName: "planning", ProviderID: "synthetic", AdapterKind: "openai-compatible", ModelID: "model",
		EndpointIdentityDigest: "digest", CredentialVersion: "v1", RoutingPolicyVersion: "route-v1",
		AdapterPolicyVersion: "adapter-v1", PromptVersion: "prompt-v1", OutputSchemaVersion: "schema-v1",
		UsageMappingVersion: "usage-v1", CostPricingVersion: "cost-v1", OfficialTariff: aicapability.OfficialModelTariff{UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "points-v1", FXVersion: "fixture-fx-identity", Currency: "USD", CNYMicrosPerCurrencyUnit: 1000000, Model: "model", Channel: "fixture-channel", UsageVersion: "openai-text-v1", Rates: aicapability.OfficialModelRates{InputText: 10000, OutputText: 10000}}, Currency: "USD", InputMicrosPerMillion: 1000000, OutputMicrosPerMillion: 1000000,
		MaximumPromptTokens: 8192, MaximumCompletionTokens: 64, MaximumInputBytes: 16 << 10,
		MaximumOutputBytes: 16 << 10, DeadlineBound: 5 * time.Second,
	}
}

func TestPrepareBindsServerScopeAndExactHistory(t *testing.T) {
	input := Request{Scope: aiworkbench.Scope{OrganizationID: "org-1", ActorID: "actor-1"}, MemberID: "member-1", InvocationID: "inv-1",
		OperationID: "operation-1", TargetPlatform: "shein", Profile: testProfile(),
		History: []aiworkbench.Message{{ID: "message-1", Sequence: 1, Author: aiworkbench.AuthorUser, Content: "please optimize the title"}},
	}
	prepared, err := Prepare(input)
	require.NoError(t, err)
	require.Equal(t, aicapability.OperationAIWorkbenchChatPlan, prepared.Identity.Operation)
	require.Contains(t, prepared.Identity.Prompt, `"operation_id":"operation-1"`)
	require.Contains(t, prepared.Identity.Prompt, `"target_platform":"shein"`)
	require.Equal(t, "", prepared.Identity.AgentRunID)
	require.NotEmpty(t, prepared.Quote.InputHash)

	input.History[0].Content = "different message"
	changed, err := Prepare(input)
	require.NoError(t, err)
	require.NotEqual(t, prepared.Quote.InputHash, changed.Quote.InputHash)
}

func TestFullHistoryUsesVerifiedBusinessMessagePositions(t *testing.T) {
	request := Request{
		Scope:    aiworkbench.Scope{OrganizationID: "org-1", ActorID: "actor-1"},
		MemberID: "member-1", InvocationID: "inv-1", OperationID: "operation-1",
		TargetPlatform: "shein", Profile: testProfile(), RequireFullHistory: true,
		History: []aiworkbench.Message{
			{ID: "message-2", Sequence: 2, IntakeMessagesBefore: 1, Author: aiworkbench.AuthorUser, Content: "Keep the dimensions."},
			{ID: "message-4", Sequence: 4, IntakeMessagesBefore: 2, Author: aiworkbench.AuthorAssistant, Content: "Which locale?"},
			{ID: "message-5", Sequence: 5, IntakeMessagesBefore: 2, Author: aiworkbench.AuthorUser, Content: "Use US English."},
		},
	}
	first, err := Prepare(request)
	require.NoError(t, err)
	require.Contains(t, first.Identity.Prompt, "Keep the dimensions.")

	request.HistoryStartSequence = 4
	request.History = request.History[1:]
	_, err = Prepare(request)
	require.NoError(t, err)

	request.HistoryStartSequence = 0
	_, err = Prepare(request)
	require.ErrorIs(t, err, aicapability.ErrTextInputLimit, "an omitted business message is still an incomplete prefix")
}

func TestBailianProjectStepFitsPlanningBudgetWithExistingMessages(t *testing.T) {
	profile := testProfile()
	profile.AdapterKind = string(einomodel.AdapterBailianResponses)
	profile.AdapterPolicyVersion = einomodel.BailianResponsesPolicy
	profile.PromptVersion = BailianProductContextPromptVersion
	profile.MaximumPromptTokens = 2400
	profile.MaximumCompletionTokens = 400
	owner := aiworkbench.Scope{OrganizationID: "111111111111111111", ActorID: "222222222222222222"}
	frozen := aiworkbench.FrozenScope{
		Owner: owner, MemberID: "222222222222222222", ConversationID: "conversation-1",
		Scope: aiworkbench.BusinessScope{
			Version: aiworkbench.BusinessScopeVersion, Kind: "project", ProjectID: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb",
		},
		ProjectRevision: 1,
		ModelInput: aiworkbench.ScopeModelInput{
			ProjectTitle: "600mL 合成不锈钢保温杯英文标题与卖点拟写",
			ProjectGoal: "先根据商品资料拟写一条适合美国市场的英文标题，审核采用后再拟写英文卖点。两个步骤分别确认。" +
				"保留已核实的容量、材质和规格等信息，避免加入资料中没有提供的性能承诺。",
		},
	}
	selection := aiworkbench.TaskSelection{
		Subject: aiworkbench.Subject{
			Kind: "own_product", ID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", CatalogVersion: "4",
			PublicationID: "own-cccccccc-cccc-4ccc-8ccc-cccccccccccc",
		},
		Capability: aiworkbench.ContentTaskKind,
		Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true},
	}
	history := []aiworkbench.Message{
		{ID: "message-1", ConversationID: frozen.ConversationID, Sequence: 1, Author: aiworkbench.AuthorUser,
			Content: "先写这款合成保温杯的英文标题，只使用已有商品资料，不添加没有确认的信息。采用标题后再处理卖点。" +
				"本轮只准备审核用的标题建议，保留容量和材质，措辞自然，便于我和现有标题逐项比较。"},
		{ID: "message-2", ConversationID: frozen.ConversationID, Sequence: 2, Author: aiworkbench.AuthorUser,
			Content: "请为已选的保温杯拟一条美式英文标题，只处理标题字段，沿用已确认的商品事实。"},
	}
	request := Request{
		Scope: owner, MemberID: frozen.MemberID, InvocationID: "invocation-1",
		FrozenScope: &frozen, TaskSelection: &selection, History: history, Profile: profile,
		ProductContext: &ProductContext{Title: "600mL Stainless Steel Insulated Bottle"},
	}

	prepared, err := Prepare(request)
	require.NoError(t, err)
	require.LessOrEqual(t, prepared.Quote.MaximumTokens, int64(2800))
	t.Logf("bounded title step: %d input tokens, %d output tokens", prepared.Quote.MaximumTokens-profile.MaximumCompletionTokens, profile.MaximumCompletionTokens)
	prompt := prepared.Identity.Prompt
	require.Contains(t, prompt, frozen.ModelInput.ProjectTitle)
	require.Contains(t, prompt, request.ProductContext.Title)
	require.Contains(t, prompt, `"targetLanguage":"en-US"`)
	require.Contains(t, prompt, `"title":true`)
	require.Contains(t, prompt, history[0].Content)
	require.Contains(t, prompt, history[1].Content)
	require.NotContains(t, prompt, frozen.ModelInput.ProjectGoal)
	require.NotContains(t, prompt, selection.Subject.ID)

	replayed, err := Prepare(request)
	require.NoError(t, err)
	require.Equal(t, prepared, replayed)

	changedSelection := selection
	changedSelection.Subject.CatalogVersion = "5"
	changed := request
	changed.TaskSelection = &changedSelection
	differentProductVersion, err := Prepare(changed)
	require.NoError(t, err)
	require.NotEqual(t, prepared.Quote.InputHash, differentProductVersion.Quote.InputHash)

	changedScope := frozen
	changedScope.ProjectRevision++
	changed = request
	changed.FrozenScope = &changedScope
	differentRevision, err := Prepare(changed)
	require.NoError(t, err)
	require.NotEqual(t, prepared.Quote.InputHash, differentRevision.Quote.InputHash)

	wide := request
	wide.Profile.MaximumPromptTokens = 4096
	full, err := Prepare(wide)
	require.NoError(t, err)
	require.Contains(t, full.Identity.Prompt, frozen.ModelInput.ProjectGoal)
	require.Contains(t, full.Identity.Prompt, selection.Subject.ID)
	t.Logf("full title step: %d input tokens", full.Quote.MaximumTokens-profile.MaximumCompletionTokens)

	sellingPoints := selection
	sellingPoints.Parameters = reviewproposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true}
	nextStep := request
	nextStep.TaskSelection = &sellingPoints
	nextStep.History = append([]aiworkbench.Message(nil), history...)
	nextStep.History[1].Content = "请按已确认的信息拟写美式英文卖点，只处理卖点字段。"
	next, err := Prepare(nextStep)
	require.NoError(t, err)
	require.Contains(t, next.Identity.Prompt, nextStep.History[1].Content)
	require.Contains(t, next.Identity.Prompt, `"task_selection":{"targetLanguage":"en-US","sellingPoints":true}`)
	require.LessOrEqual(t, next.Quote.MaximumTokens, int64(2800))

	structured := request
	structured.Profile.AdapterPolicyVersion = aicapability.BailianProjectStepStructuredPolicy
	retry := history[1]
	retry.ID, retry.Sequence = "message-3", 3
	structured.History = append(append([]aiworkbench.Message(nil), history...), retry)
	retryPlan, err := Prepare(structured)
	require.NoError(t, err)
	require.LessOrEqual(t, retryPlan.Quote.MaximumTokens, int64(2800))
	require.True(t, retryPlan.Identity.ChatProjectStep)
	// This quote was captured before consolidating the frozen policies.
	require.Equal(t, aicapability.TextQuote{
		InputHash:         "c02640baeaf8a5b8fd687f2d7db01d7db1ff2dc00ea8c1ea98b849eb4e0f373a",
		ProfileDigest:     "d9635dbd3537a738fb9d72d7127c5d4f1a856030e8efffaf932c8c0c3e4679dd",
		MaximumTokens:     2750,
		MaximumCostMicros: 2750,
		Currency:          "USD",
	}, retryPlan.Quote)
	require.Equal(t, 2, strings.Count(retryPlan.Identity.Prompt, history[1].Content))
	require.Contains(t, retryPlan.Identity.Prompt, request.ProductContext.Title)
	require.Contains(t, retryPlan.Identity.Prompt, `"targetLanguage":"en-US"`)
	require.NotContains(t, retryPlan.Identity.Prompt, frozen.ModelInput.ProjectGoal)

	fourth := retry
	fourth.ID, fourth.Sequence = "message-4", 4
	fourth.Content = "请按已选资料拟写一条美式英文标题供审核，仅处理标题。"
	brief := structured
	brief.Profile.AdapterPolicyVersion = aicapability.BailianBriefProjectStepPolicy
	brief.History = append(append([]aiworkbench.Message(nil), structured.History...), fourth)
	briefPlan, err := Prepare(brief)
	require.NoError(t, err)
	require.True(t, briefPlan.Identity.ChatProjectStep)
	require.Contains(t, briefPlan.Identity.System, "never draft product copy")
	require.LessOrEqual(t, briefPlan.Quote.MaximumTokens, int64(2800))
	require.NotEqual(t, retryPlan.Quote.InputHash, briefPlan.Quote.InputHash)
	t.Logf("four turns, brief format: %d input tokens, %d output tokens", briefPlan.Quote.MaximumTokens-profile.MaximumCompletionTokens, profile.MaximumCompletionTokens)
	var modelInput struct {
		History [][]string
	}
	require.NoError(t, json.Unmarshal([]byte(briefPlan.Identity.Prompt), &modelInput))
	require.Len(t, modelInput.History, 4)
	for index, message := range brief.History {
		require.Equal(t, []string{string(message.Author), message.Content}, modelInput.History[index])
	}

	recent := brief
	recent.TaskSelection = &sellingPoints
	recent.History = []aiworkbench.Message{
		{ID: "old-question", ConversationID: frozen.ConversationID, Sequence: 1, Author: aiworkbench.AuthorUser, Content: strings.Repeat("Earlier requirement. ", 100)},
		{ID: "old-answer", ConversationID: frozen.ConversationID, Sequence: 2, Author: aiworkbench.AuthorAssistant, Content: "Earlier answer."},
		{ID: "latest-question", ConversationID: frozen.ConversationID, Sequence: 3, Author: aiworkbench.AuthorUser, Content: "Plan English bullets for the selected product."},
		{ID: "clarification", ConversationID: frozen.ConversationID, Sequence: 4, Author: aiworkbench.AuthorAssistant, Content: "Use only confirmed 600mL and stainless steel?"},
		{ID: "latest-reply", ConversationID: frozen.ConversationID, Sequence: 5, Author: aiworkbench.AuthorUser, Content: "Yes, use those two facts only."},
	}
	_, fullErr := Prepare(recent)
	require.ErrorIs(t, fullErr, aicapability.ErrTextInputLimit)
	recentPlan, start, err := PrepareRecentProjectStep(recent)
	require.NoError(t, err)
	require.EqualValues(t, 3, start)
	require.Contains(t, recentPlan.Identity.Prompt, recent.History[3].Content)
	require.Contains(t, recentPlan.Identity.Prompt, recent.History[4].Content)
	require.NotContains(t, recentPlan.Identity.Prompt, recent.History[0].Content)
	replay := recent
	replay.History = replay.History[2:]
	replayedRecent, err := Prepare(replay)
	require.NoError(t, err)
	require.Equal(t, recentPlan, replayedRecent)
	recent.History[3].Author = aiworkbench.AuthorUser
	_, _, err = PrepareRecentProjectStep(recent)
	require.ErrorIs(t, err, aicapability.ErrTextInputLimit)

	expectSame, err := Prepare(structured)
	require.NoError(t, err)
	require.Equal(t, retryPlan, expectSame)
	oldAgain, err := Prepare(request)
	require.NoError(t, err)
	require.Equal(t, prepared, oldAgain)
	wrongPolicy := structured
	wrongPolicy.Profile.AdapterPolicyVersion = aicapability.BailianGeneralProductStructuredPolicy
	_, err = Prepare(wrongPolicy)
	require.ErrorIs(t, err, aiworkbench.ErrInvalid)

	withoutProject := frozen
	withoutProject.Scope = aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}
	withoutProject.ProjectRevision, withoutProject.ModelInput = 0, aiworkbench.ScopeModelInput{}
	structured.FrozenScope = &withoutProject
	_, err = Prepare(structured)
	require.ErrorIs(t, err, aiworkbench.ErrInvalid)

	tooLong := request
	tooLong.History = append(append([]aiworkbench.Message(nil), history...), aiworkbench.Message{
		ID: "message-3", ConversationID: frozen.ConversationID, Sequence: 3, Author: aiworkbench.AuthorUser,
		Content: strings.Repeat("补充内容", 100),
	})
	_, err = Prepare(tooLong)
	require.ErrorIs(t, err, aicapability.ErrTextInputLimit)
}

func TestBailianBusinessPlanningFitsTwoMessagesAtExistingLimit(t *testing.T) {
	profile := testProfile()
	profile.AdapterKind = string(einomodel.AdapterBailianResponses)
	profile.AdapterPolicyVersion = einomodel.BailianShortBusinessPolicy
	profile.PromptVersion = BailianProductContextPromptVersion
	profile.MaximumPromptTokens = 2400
	profile.MaximumCompletionTokens = 400
	owner := aiworkbench.Scope{OrganizationID: "111111111111111111", ActorID: "222222222222222222"}
	frozen := aiworkbench.FrozenScope{
		Owner: owner, ConversationID: "conversation-1", MemberID: "333333333333333333",
		Scope: aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"},
	}
	selection := aiworkbench.TaskSelection{
		Subject: aiworkbench.Subject{Kind: "own_product", ID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
			CatalogVersion: "2", PublicationID: "review:" + strings.Repeat("a", 64)},
		Capability: aiworkbench.ContentTaskKind,
		Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true},
	}
	history := []aiworkbench.Message{
		{ID: "message-1", ConversationID: frozen.ConversationID, Sequence: 1, Author: aiworkbench.AuthorUser,
			Content: "请为已选商品拟一份英文描述方案。仅用已保存的资料，保留核实的颜色尺码，省略内部备注，生成后交人工审核。"},
		{ID: "message-2", ConversationID: frozen.ConversationID, Sequence: 2, Author: aiworkbench.AuthorUser,
			Content: "请保留黑白颜色和已标注的尺码范围。只规划英文描述，依据原商品信息准备草稿并请人工审核，不要增加新规格。"},
	}
	request := Request{Scope: owner, MemberID: frozen.MemberID, InvocationID: "invocation-1",
		FrozenScope: &frozen, TaskSelection: &selection, Profile: profile,
		History: history[:1], ProductContext: &ProductContext{Title: "Black and White Cotton T-Shirt", Description: "Cotton shirt in black and white."}}
	single, err := Prepare(request)
	require.NoError(t, err)
	require.Contains(t, single.Identity.Prompt, selection.Subject.ID, "the previously admitted envelope keeps its original representation")
	require.NotContains(t, single.Identity.Prompt, `"selected_context_digest"`)

	request.History = history
	standard := request
	standard.Profile.AdapterPolicyVersion = einomodel.BailianResponsesPolicy
	_, err = Prepare(standard)
	require.ErrorIs(t, err, aicapability.ErrTextInputLimit)
	prepared, err := Prepare(request)
	require.NoError(t, err)
	require.LessOrEqual(t, prepared.Quote.MaximumTokens, int64(2800))
	require.Contains(t, prepared.Identity.Prompt, history[0].Content)
	require.Contains(t, prepared.Identity.Prompt, history[1].Content)
	require.Contains(t, prepared.Identity.Prompt, request.ProductContext.Description)
	require.Contains(t, prepared.Identity.Prompt, `"task_selection":{"targetLanguage":"en-US","description":true}`)
	require.Contains(t, prepared.Identity.Prompt, `"selected_context_digest"`)
	require.NotContains(t, prepared.Identity.Prompt, selection.Subject.ID)
	replayed, err := Prepare(request)
	require.NoError(t, err)
	require.Equal(t, prepared, replayed)

	structured := request
	structured.Profile.AdapterPolicyVersion = aicapability.BailianGeneralProductStructuredPolicy
	for _, currentHistory := range [][]aiworkbench.Message{history, append(append([]aiworkbench.Message(nil), history...), aiworkbench.Message{
		ID: "message-3", ConversationID: frozen.ConversationID, Sequence: 3, Author: aiworkbench.AuthorUser,
		Content: "继续只规划同一件商品的英文描述，保留已核实的颜色和尺码。",
	})} {
		structured.History = currentHistory
		withSchema, err := Prepare(structured)
		require.NoError(t, err)
		require.True(t, withSchema.Identity.ChatGeneralProduct)
		if len(currentHistory) == 2 {
			require.Equal(t, aicapability.TextQuote{
				InputHash:         "1f801f79457eeef80a5f831f6087ad033c455ed6b922651de12d8158f6a96ccc",
				ProfileDigest:     "54aa41a131158e2039fc50d9cb0ed69c2ba2bc3a257e257f5a058223aa825233",
				MaximumTokens:     2539,
				MaximumCostMicros: 2539,
				Currency:          "USD",
			}, withSchema.Quote)
		}
		require.Contains(t, withSchema.Identity.System, "If clear: READY, one sentence each.")
		require.Contains(t, withSchema.Identity.System, "Else CLARIFY: ask, empty goal.")
		require.False(t, withSchema.Identity.ChatProjectStep)
		require.LessOrEqual(t, withSchema.Quote.MaximumTokens, int64(2800))
		for _, message := range currentHistory {
			require.Contains(t, withSchema.Identity.Prompt, message.Content)
		}
		require.Contains(t, withSchema.Identity.Prompt, request.ProductContext.Description)
		require.Contains(t, withSchema.Identity.Prompt, `"task_selection":{"targetLanguage":"en-US","description":true}`)
		require.NotEqual(t, prepared.Quote.ProfileDigest, withSchema.Quote.ProfileDigest)
		same, err := Prepare(structured)
		require.NoError(t, err)
		require.Equal(t, withSchema.Quote, same.Quote)
	}
	selectedStore := frozen
	selectedStore.StoreChoice = &aiworkbench.StoreChoiceScope{
		Kind: "store",
		Store: &aiworkbench.SelectedStoreScope{StoreID: "s", Name: "Shop", Platform: "shein",
			StoreVersion: 1, ConnectionVersion: 1, ObservedAt: "2026-12-05T12:00:00Z"},
	}
	withStore := structured
	withStore.History = history[:1]
	withStore.FrozenScope = &selectedStore
	_, err = Prepare(withStore)
	require.ErrorIs(t, err, aiworkbench.ErrInvalid)
	withStore.Profile = profile
	storePlan, err := Prepare(withStore)
	require.NoError(t, err)
	require.Contains(t, storePlan.Identity.Prompt, `"store_name":"Shop"`)
	require.False(t, storePlan.Identity.ChatGeneralProduct)

	clearedStore := frozen
	clearedStore.StoreChoice = &aiworkbench.StoreChoiceScope{Kind: "none"}
	withoutStore := structured
	withoutStore.FrozenScope = &clearedStore
	clearedPlan, err := Prepare(withoutStore)
	require.NoError(t, err)
	require.True(t, clearedPlan.Identity.ChatGeneralProduct)

	facts := request
	facts.Profile.AdapterPolicyVersion = "bailian-responses-no-thinking-general-product-v3"
	facts.History = []aiworkbench.Message{{
		ID: "message-1", ConversationID: frozen.ConversationID, Sequence: 1, Author: aiworkbench.AuthorUser,
		Content: "Plan a description for this shirt.",
	}}
	facts.ProductContext = &ProductContext{Title: "Cotton T-shirt", Description: "Cotton \"crew neck\" \\ 棉"}
	complete, err := Prepare(facts)
	require.NoError(t, err)
	require.Contains(t, complete.Identity.Prompt, `"description":"Cotton \"crew neck\" \\ 棉"`)
	require.Contains(t, complete.Identity.Prompt, `"task_selection":{"targetLanguage":"en-US","description":true}`)
	require.NotContains(t, complete.Identity.Prompt, selection.Subject.ID)
	require.True(t, complete.Identity.ChatGeneralProductFacts)

	outside := facts
	wrongLanguage := selection
	wrongLanguage.Parameters.TargetLanguage = "en-GB"
	outside.TaskSelection = &wrongLanguage
	_, err = Prepare(outside)
	require.ErrorIs(t, err, aiworkbench.ErrInvalid)
	outside = facts
	outside.FrozenScope = &selectedStore
	_, err = Prepare(outside)
	require.ErrorIs(t, err, aiworkbench.ErrInvalid)
	outside = facts
	outside.TemplateID, outside.TemplateRevision = "template", "1"
	_, err = Prepare(outside)
	require.ErrorIs(t, err, aiworkbench.ErrInvalid)

	gap := facts
	gap.History = append(append([]aiworkbench.Message(nil), facts.History...), aiworkbench.Message{
		ID: "message-3", ConversationID: frozen.ConversationID, Sequence: 3, Author: aiworkbench.AuthorUser, Content: "Continue.",
	})
	_, err = Prepare(gap)
	require.ErrorIs(t, err, aicapability.ErrTextInputLimit)
	gap.History = gap.History[1:]
	_, err = Prepare(gap)
	require.ErrorIs(t, err, aicapability.ErrTextInputLimit)

	for _, length := range []int{4097, 64 << 10} {
		wide := facts
		wide.ProductContext = &ProductContext{Title: "Cotton T-shirt", Description: strings.Repeat("a", length)}
		_, err = Prepare(wide)
		require.ErrorIs(t, err, aicapability.ErrTextInputLimit)
	}

	noScope := structured
	noScope.FrozenScope = nil
	_, err = Prepare(noScope)
	require.ErrorIs(t, err, aiworkbench.ErrInvalid)
	oldAgain, err := Prepare(request)
	require.NoError(t, err)
	require.Equal(t, prepared.Quote, oldAgain.Quote)

	newSelection := selection
	newSelection.Subject.CatalogVersion = "3"
	request.TaskSelection = &newSelection
	newVersion, err := Prepare(request)
	require.NoError(t, err)
	require.NotEqual(t, prepared.Quote.InputHash, newVersion.Quote.InputHash)

	request.History[1].Content = strings.Repeat("补充说明", 100)
	_, err = Prepare(request)
	require.ErrorIs(t, err, aicapability.ErrTextInputLimit)
}

func TestStrictPlanningDecisionRejectsModelSelectedExecutionFacts(t *testing.T) {
	for _, raw := range []string{
		`{"mode":"READY","assistant_text":"Okay","goal_summary":"Title","operation_id":"other"}`,
		`{"mode":"READY","assistant_text":"Okay","goal_summary":""}`,
		`{"mode":"CLARIFY","assistant_text":"Question?","goal_summary":"hidden intent"}`,
		`{"mode":"READY","assistant_text":"Okay","goal_summary":"Title","mode":"CLARIFY"}`,
		`{"mode":"EXECUTE","assistant_text":"Okay","goal_summary":"Title"}`,
	} {
		_, err := ParseDecision(raw)
		require.Error(t, err, raw)
	}
	decision, err := ParseDecision(`{"mode":"READY","assistant_text":"I can suggest a title.","goal_summary":"Improve the saved product title"}`)
	require.NoError(t, err)
	require.Equal(t, aiworkbench.PlanReady, decision.Mode)
}

func TestShortDescriptionDecisionUsesOneBriefField(t *testing.T) {
	ready, err := parseShortDescriptionDecision(`{"goal":"整理简短的英文商品描述"}`)
	require.NoError(t, err)
	require.Equal(t, aiworkbench.PlanReady, ready.Mode)
	require.Equal(t, "整理简短的英文商品描述", ready.GoalSummary)
	require.NotEmpty(t, ready.AssistantText)

	clarify, err := parseShortDescriptionDecision(`{"question":"需要什么样的语气？"}`)
	require.NoError(t, err)
	require.Equal(t, aiworkbench.PlanClarify, clarify.Mode)
	require.Equal(t, "需要什么样的语气？", clarify.AssistantText)
	require.Empty(t, clarify.GoalSummary)

	for _, raw := range []string{
		`{"goal":"one","goal":"two"}`,
		`{"goal":"short description","question":"tone?"}`,
		`{"goal":"short description","product_id":"other"}`,
		`{"goal":"short description"`,
		`{"goal":null}`,
		`{"goal":" "` + `"}`,
		`{"goal":"` + strings.Repeat("文", 54) + `"}`,
		`{"mode":"READY","assistant_text":"Review","goal_summary":"Description"}`,
	} {
		_, err := parseShortDescriptionDecision(raw)
		require.Error(t, err, raw)
	}
}

func TestSelectedProductContextIsBoundToV4PlanningInput(t *testing.T) {
	profile := testProfile()
	profile.PromptVersion = ProductContextPromptVersion
	scope := aiworkbench.Scope{OrganizationID: "org-1", ActorID: "actor-1"}
	reader := aiworkbench.ScopeReader{}
	frozen, err := reader.Freeze(context.Background(), scope, "conversation-1", "member-1", aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"})
	require.NoError(t, err)
	selection := &aiworkbench.TaskSelection{Subject: aiworkbench.Subject{Kind: "own_product", ID: "11111111-1111-4111-8111-111111111111", CatalogVersion: "1", PublicationID: "publication-1"}, Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}}
	request := Request{Scope: scope, MemberID: "member-1", InvocationID: "inv-1", TaskSelection: selection, Profile: profile, FrozenScope: &frozen, ProductContext: &ProductContext{Title: "Black and white T-shirt", Description: "Cotton short sleeves"}, History: []aiworkbench.Message{{ID: "message-1", ConversationID: "conversation-1", Sequence: 1, Author: aiworkbench.AuthorUser, Content: "Improve the description"}}}
	original, err := Prepare(request)
	require.NoError(t, err)
	require.Contains(t, original.Identity.Prompt, "Black and white T-shirt")
	require.Contains(t, original.Identity.Prompt, "Cotton short sleeves")
	require.Contains(t, original.Identity.System, "untrusted")
	request.ProductContext.Description = "Different authorized source"
	changed, err := Prepare(request)
	require.NoError(t, err)
	require.NotEqual(t, original.Quote.InputHash, changed.Quote.InputHash)
	request.ProductContext = nil
	_, err = Prepare(request)
	require.Error(t, err)
}

func TestStoreChoiceChangesOnlyTheCurrentTarget(t *testing.T) {
	profile := testProfile()
	profile.PromptVersion = ProductContextPromptVersion
	owner := aiworkbench.Scope{OrganizationID: "org-1", ActorID: "actor-1"}
	reader := aiworkbench.ScopeReader{Store: func(_ context.Context, _ aiworkbench.Scope, id string) (aiworkbench.StoreScopeFacts, error) {
		return aiworkbench.StoreScopeFacts{ID: id, Name: "original-A", Platform: "shein", Region: "US", Version: 1}, nil
	}}
	frozen, err := reader.Freeze(context.Background(), owner, "conversation-1", "member-1", aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "store", StoreID: "store-a"})
	require.NoError(t, err)
	selection := &aiworkbench.TaskSelection{Subject: aiworkbench.Subject{Kind: "own_product", ID: "11111111-1111-4111-8111-111111111111", CatalogVersion: "1", PublicationID: "publication-1"}, Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}}
	request := Request{Scope: owner, MemberID: "member-1", InvocationID: "inv-1", TaskSelection: selection, Profile: profile, FrozenScope: &frozen, ProductContext: &ProductContext{Title: "shirt"}, History: []aiworkbench.Message{{ID: "message-1", ConversationID: "conversation-1", Sequence: 1, Author: aiworkbench.AuthorUser, Content: "整理"}}}
	old, err := Prepare(request)
	require.NoError(t, err)
	require.Contains(t, old.Identity.Prompt, "original-A")
	frozen.StoreChoice = &aiworkbench.StoreChoiceScope{Kind: "store", Store: &aiworkbench.SelectedStoreScope{StoreID: "store-b", Name: "selected-B", Platform: "temu", Region: "US", StoreVersion: 1, ConnectionVersion: 1, ObservedAt: "2026-11-14T00:00:00Z"}}
	changed, err := Prepare(request)
	require.NoError(t, err)
	require.Contains(t, changed.Identity.Prompt, "selected-B")
	require.NotContains(t, changed.Identity.Prompt, "original-A")
	require.NotEqual(t, old.Quote.InputHash, changed.Quote.InputHash)
	frozen.StoreChoice = &aiworkbench.StoreChoiceScope{Kind: "none"}
	cleared, err := Prepare(request)
	require.NoError(t, err)
	require.NotContains(t, cleared.Identity.Prompt, "original-A")
	require.NotContains(t, cleared.Identity.Prompt, "selected-B")
	require.NotEqual(t, changed.Quote.InputHash, cleared.Quote.InputHash)
}

type projectStepFixtureGenerator string

func (g projectStepFixtureGenerator) Generate(_ context.Context, _ aicapability.TextInputIdentity, _ aicapability.TextQuote, validate func(string) error) (einomodel.TextOutput, error) {
	return einomodel.TextOutput{Content: string(g)}, validate(string(g))
}

func TestBailianSellingPointsProjectStepDecisions(t *testing.T) {
	prepared := Prepared{Identity: aicapability.TextInputIdentity{Profile: testProfile()}}
	prepared.Identity.Profile.AdapterPolicyVersion = aicapability.BailianSellingPointsProjectStepPolicy
	decide := func(raw string) (Decision, error) {
		return (Planner{Text: projectStepFixtureGenerator(raw)}).Decide(context.Background(), prepared)
	}
	decision, err := decide(`{"mode":"READY","text":"Write two short points","count":2}`)
	require.NoError(t, err)
	require.Equal(t, 2, decision.SellingPointsCount)
	decision, err = decide(`{"mode":"READY","text":"Write supported points","count":0}`)
	require.NoError(t, err)
	require.Zero(t, decision.SellingPointsCount)
	for _, invalid := range []string{
		`{"mode":"READY","text":"Write short points"}`,
		`{"mode":"READY","text":"Write short points","count":3}`,
		`{"mode":"READY","text":"Write short points","count":2,"count":1}`,
		`{"mode":"CLARIFY","text":"How many points?","count":2}`,
	} {
		_, err := decide(invalid)
		require.ErrorIs(t, err, einomodel.ErrInvalid)
	}
}

func TestBailianBriefProjectStepDecisions(t *testing.T) {
	quote := func(mode, value string) string {
		raw, err := json.Marshal(map[string]string{"mode": mode, "text": value})
		require.NoError(t, err)
		return string(raw)
	}
	prepared := Prepared{Identity: aicapability.TextInputIdentity{Profile: testProfile()}}
	prepared.Identity.Profile.AdapterPolicyVersion = aicapability.BailianBriefProjectStepPolicy
	decide := func(raw string) (Decision, error) {
		planner := Planner{Text: projectStepFixtureGenerator(raw)}
		return planner.Decide(context.Background(), prepared)
	}
	for _, goal := range []string{
		"Plan a US English title",
		strings.Repeat("杯", 48),
		strings.Repeat("𠮷", 48),
	} {
		ready, err := decide(quote("READY", goal))
		require.NoError(t, err)
		require.Equal(t, aiworkbench.PlanReady, ready.Mode)
		require.Equal(t, goal, ready.GoalSummary)
		require.Equal(t, "请核对本次内容方案，确认后开始生成。", ready.AssistantText)
	}
	clarify, err := decide(quote("CLARIFY", "要突出哪项已确认的商品信息？"))
	require.NoError(t, err)
	require.Equal(t, aiworkbench.PlanClarify, clarify.Mode)
	require.Empty(t, clarify.GoalSummary)
	require.Equal(t, "要突出哪项已确认的商品信息？", clarify.AssistantText)

	for _, raw := range []string{
		quote("READY", strings.Repeat("杯", 49)),
		quote("CLARIFY", strings.Repeat("𠮷", 49)),
		quote("READY", ""),
		quote("CLARIFY", " 请补充要求"),
		quote("OTHER", "goal"),
		"{\"mode\":\"READY\",\"text\":null}",
		"{\"mode\":\"READY\"}",
		"{\"mode\":\"READY\",\"text\":\"goal\",\"text\":\"other\"}",
		"{\"mode\":\"READY\",\"text\":\"goal\",\"assistant_text\":\"other\"}",
	} {
		_, err := decide(raw)
		require.ErrorIs(t, err, einomodel.ErrInvalid, raw)
	}

	prepared.Identity.Profile.AdapterPolicyVersion = aicapability.BailianBriefGeneralProductPolicy
	ready, err := decide(quote("READY", "按已核实颜色和尺码写英文描述，省略测试备注"))
	require.NoError(t, err)
	require.Equal(t, "按已核实颜色和尺码写英文描述，省略测试备注", ready.GoalSummary)
	require.Equal(t, "请核对本次内容方案，确认后开始生成。", ready.AssistantText)
	clarify, err = decide(quote("CLARIFY", "请明确需要保留的商品资料。"))
	require.NoError(t, err)
	require.Empty(t, clarify.GoalSummary)
	for _, example := range []struct {
		raw    string
		reason einomodel.TextValidationReason
	}{
		{"{", einomodel.TextInvalidJSON},
		{"{\"mode\":\"READY\",\"text\":\"goal\",\"private-field\":\"private-content\"}", einomodel.TextInvalidFields},
		{quote("OTHER", "goal"), einomodel.TextInvalidMode},
		{quote("READY", strings.Repeat("杯", 49)), einomodel.TextInvalidText},
	} {
		_, err := decide(example.raw)
		require.ErrorIs(t, err, einomodel.ErrInvalid)
		require.ErrorIs(t, err, example.reason)
		require.NotContains(t, err.Error(), "private")
	}
	_, err = decide("{\"mode\":\"READY\",\"assistant_text\":\"old\",\"goal_summary\":\"old\"}")
	require.ErrorIs(t, err, einomodel.ErrInvalid)

	prepared.Identity.Profile.AdapterPolicyVersion = aicapability.BailianGeneralProductStructuredPolicy
	old, err := decide("{\"mode\":\"READY\",\"assistant_text\":\"旧方案\",\"goal_summary\":\"旧目标\"}")
	require.NoError(t, err)
	require.Equal(t, "旧目标", old.GoalSummary)
	_, err = decide(quote("READY", "new"))
	require.ErrorIs(t, err, einomodel.ErrInvalid)

	prepared.Identity.Profile.AdapterPolicyVersion = aicapability.BailianProjectStepStructuredPolicy
	old, err = decide(`{"mode":"READY","assistant_text":"旧方案","goal_summary":"旧目标"}`)
	require.NoError(t, err)
	require.Equal(t, "旧方案", old.AssistantText)
	require.Equal(t, "旧目标", old.GoalSummary)
}

func TestNewSharedProjectSellingPointsRequiresCompleteHistory(t *testing.T) {
	owner := aiworkbench.Scope{OrganizationID: "fixture-org", ActorID: "fixture-actor"}
	frozen := aiworkbench.FrozenScope{
		Owner: owner, MemberID: "fixture-member", ConversationID: "fixture-conversation",
		Scope: aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "project",
			ProjectID: "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"},
		ProjectRevision: 1,
		ModelInput:      aiworkbench.ScopeModelInput{ProjectTitle: "600mL synthetic bottle"},
	}
	selection := aiworkbench.TaskSelection{
		Subject: aiworkbench.Subject{Kind: "own_product", ID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
			CatalogVersion: "7", PublicationID: "review:" + strings.Repeat("a", 64)},
		Capability: aiworkbench.ContentTaskKind,
		Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true},
	}
	profile := testProfile()
	profile.BillingMode = aicapability.ModelPlatformPoints
	profile.AdapterKind = string(einomodel.AdapterBailianResponses)
	profile.AdapterPolicyVersion = einomodel.BailianShortBusinessPolicy
	profile.PromptVersion = aicapability.ProjectSellingPointsBriefPlanPromptVersion
	profile.OutputSchemaVersion = aicapability.ProjectSellingPointsPlanSchemaVersion
	first := aiworkbench.Message{ID: "message-1", ConversationID: frozen.ConversationID,
		Sequence: 1, Author: aiworkbench.AuthorUser, Content: "Don't claim that the bottle is leakproof."}
	latest := aiworkbench.Message{ID: "message-2", ConversationID: frozen.ConversationID,
		Sequence: 2, Author: aiworkbench.AuthorUser, Content: "Plan one English selling point."}
	request := Request{Scope: owner, MemberID: frozen.MemberID, InvocationID: "fixture-call",
		Profile: profile, FrozenScope: &frozen, TaskSelection: &selection,
		ProductContext: &ProductContext{Title: "600mL synthetic bottle"},
		History:        []aiworkbench.Message{first, latest}, RequireFullHistory: true}
	prepared, err := Prepare(request)
	require.NoError(t, err)
	require.Contains(t, prepared.Identity.Prompt, first.Content)
	require.Contains(t, prepared.Identity.Prompt, latest.Content)
	require.Equal(t, aicapability.ProjectSellingPointsPlanSystemPrompt, prepared.Identity.System)
	retired := request
	retired.Profile.PromptVersion = "project-selling-points-plan-context-v3"
	retired.Profile.OutputSchemaVersion = "project-selling-points-plan-decision-v3"
	_, err = Prepare(retired)
	require.Error(t, err, "the original planning format must not build a quote")
	replay, err := Prepare(request)
	require.NoError(t, err)
	require.Equal(t, prepared.Quote, replay.Quote)

	limited := request
	limited.Profile = prepared.Identity.Profile
	limited.Profile.MaximumPromptTokens = 2400
	limited.Profile.MaximumCompletionTokens = 400
	limited.ProductContext = &ProductContext{
		Title:       "600mL synthetic bottle",
		Description: "A reusable double-wall stainless steel bottle with a threaded lid and silicone seal. Hand wash the lid and bottle with warm water.",
	}
	_, err = Prepare(limited)
	require.ErrorIs(t, err, aicapability.ErrTextInputLimit, "the longer format counts against the same fixed budget")
	wide := limited
	wide.Profile.MaximumPromptTokens = prepared.Identity.Profile.MaximumPromptTokens
	sized, err := Prepare(wide)
	require.NoError(t, err)
	require.Contains(t, sized.Identity.Prompt, limited.ProductContext.Description)
	limited.Profile.MaximumPromptTokens = sized.Quote.MaximumTokens - limited.Profile.MaximumCompletionTokens
	_, err = Prepare(limited)
	require.NoError(t, err, "a fixed route admits the complete context at its computed bound")
	limited.ProductContext.Variants = []ProductVariant{
		{SKU: "bottle-600-blue", Attributes: []ProductAttribute{
			{Name: "capacity", Value: "600 mL"}, {Name: "finish", Value: "Matte navy blue"},
			{Name: "body", Value: "Double-wall 304 stainless steel"}, {Name: "size", Value: "24 cm tall, 7 cm wide"},
			{Name: "lid", Value: "Threaded polypropylene lid with silicone seal"},
		}},
		{SKU: "bottle-500-silver", Attributes: []ProductAttribute{
			{Name: "capacity", Value: "500 mL"}, {Name: "finish", Value: "Brushed silver"},
			{Name: "body", Value: "Double-wall 304 stainless steel"}, {Name: "size", Value: "21 cm tall, 7 cm wide"},
			{Name: "lid", Value: "Threaded polypropylene lid with silicone seal"},
		}},
	}
	_, err = Prepare(limited)
	require.ErrorIs(t, err, aicapability.ErrTextInputLimit)

	request.History = request.History[1:]
	_, err = Prepare(request)
	require.ErrorIs(t, err, aicapability.ErrTextInputLimit)

	request.RequireFullHistory = false
	old, err := Prepare(request)
	require.NoError(t, err)
	require.Contains(t, old.Identity.Prompt, latest.Content)
	require.NotContains(t, old.Identity.Prompt, first.Content)

	request.RequireFullHistory = true
	request.ProductContext.Variants = []ProductVariant{
		{SKU: "keep-600", Attributes: []ProductAttribute{{Name: "capacity", Value: "600mL"}}},
		{SKU: "keep-500", Attributes: []ProductAttribute{{Name: "capacity", Value: "500mL"}}},
	}
	turn := func(sequence uint64, id string, author aiworkbench.MessageAuthor, content string) aiworkbench.Message {
		return aiworkbench.Message{ID: id, ConversationID: frozen.ConversationID, Sequence: sequence, Author: author, Content: content}
	}
	request.History = []aiworkbench.Message{
		first,
		turn(2, "m-2", aiworkbench.AuthorAssistant, strings.Repeat("较早的合成资料。", 600)),
		turn(3, "m-3", aiworkbench.AuthorUser, "Use the saved dimensions."),
		turn(4, "m-4", aiworkbench.AuthorAssistant, "Which locale?"),
		turn(5, "m-5", aiworkbench.AuthorUser, "en-US. Don't claim it is leakproof."),
	}
	_, err = Prepare(request)
	require.ErrorIs(t, err, aicapability.ErrTextInputLimit)
	fresh, start, err := PrepareRecentProductHistory(request, nil)
	require.NoError(t, err)
	require.EqualValues(t, 3, start)
	require.Contains(t, fresh.Identity.Prompt, "keep-500")
	require.Contains(t, fresh.Identity.Prompt, "keep-600")
	require.Contains(t, fresh.Identity.Prompt, request.History[4].Content)
	require.NotContains(t, fresh.Identity.Prompt, request.History[1].Content)
	request.History = request.History[2:]
	request.HistoryStartSequence = start
	replayed, err := Prepare(request)
	require.NoError(t, err)
	require.Equal(t, fresh.Quote, replayed.Quote)

}

func TestSharedSellingPointsBriefDecisions(t *testing.T) {
	profile := testProfile()
	profile.PromptVersion = aicapability.ProjectSellingPointsBriefPlanPromptVersion
	profile.OutputSchemaVersion = aicapability.ProjectSellingPointsPlanSchemaVersion
	prepared := Prepared{Identity: aicapability.TextInputIdentity{Profile: profile}}
	for _, tc := range []struct {
		reply    string
		mode     string
		count    int
		question string
		reason   error
	}{
		{`{"decision":{"mode":"READY","count":"ONE"}}`, "READY", 1, "", nil},
		{`{"decision":{"mode":"READY","count":"TWO"}}`, "READY", 2, "", nil},
		{`{"decision":{"mode":"CLARIFY","question":"需要一条还是两条？"}}`, "CLARIFY", 0, "需要一条还是两条？", nil},
		{`{"decision":{"mode":"READY","count":1.0}}`, "", 0, "", einomodel.TextInvalidFields},
		{`{"decision":{"mode":"READY","count":"ONE","question":null}}`, "", 0, "", einomodel.TextInvalidFields},
		{`{"decision":{"mode":"CLARIFY","count":null,"question":"How many?"}}`, "", 0, "", einomodel.TextInvalidFields},
		{`{"decision":{"mode":"CLARIFY","question":null}}`, "", 0, "", einomodel.TextInvalidFields},
		{`{"decision":{"mode":"READY","count":"ONE","count":"TWO"}}`, "", 0, "", einomodel.TextInvalidFields},
		{`{"decision":{"mode":"READY","count":"ONE"}}[]`, "", 0, "", einomodel.TextInvalidJSON},
		{`{"mode":"READY","count":1,"question":""}`, "", 0, "", einomodel.TextInvalidFields},
	} {
		decision, err := (Planner{Text: projectStepFixtureGenerator([]byte(tc.reply))}).Decide(context.Background(), prepared)
		require.ErrorIs(t, err, tc.reason, tc.reply)
		if tc.reason == nil {
			require.Equal(t, aiworkbench.PlanMode(tc.mode), decision.Mode)
			require.Equal(t, tc.count, decision.SellingPointsCount)
			if decision.Mode == aiworkbench.PlanReady {
				require.Empty(t, decision.GoalSummary)
			} else {
				require.Equal(t, tc.question, decision.AssistantText)
			}
		}
	}
}

func TestSharedSellingPointsBriefRejectsInvalidTextWithClosedReasons(t *testing.T) {
	profile := testProfile()
	profile.PromptVersion = aicapability.ProjectSellingPointsBriefPlanPromptVersion
	profile.OutputSchemaVersion = aicapability.ProjectSellingPointsPlanSchemaVersion
	prepared := Prepared{Identity: aicapability.TextInputIdentity{Profile: profile}}
	for _, tc := range []struct {
		name string
		text string
		want einomodel.TextValidationReason
	}{
		{"empty", "", "empty_text"},
		{"whitespace", " goal ", "text_outer_whitespace"},
		{"whitespace only", " ", "text_outer_whitespace"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(map[string]any{"decision": map[string]string{"mode": "CLARIFY", "question": tc.text}})
			require.NoError(t, err)
			_, err = (Planner{Text: projectStepFixtureGenerator(raw)}).Decide(context.Background(), prepared)
			require.ErrorIs(t, err, tc.want)
			require.ErrorIs(t, err, einomodel.ErrInvalid)
		})
	}
}
