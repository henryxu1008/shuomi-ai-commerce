package aiworkbenchpersistence

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
	"time"
)

func TestContentMessageFingerprintStaysStableAcrossOwnerExtraction(t *testing.T) {
	input := aiworkbench.MessageInput{Content: "Localize", TaskSelection: &aiworkbench.TaskSelection{Subject: aiworkbench.Subject{Kind: "own_product", ID: "fa5a9456-c8cb-43bf-ad1c-57a3e9f5199a", CatalogVersion: "3", PublicationID: "current-pub"}, Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}}}
	require.True(t, validMessage(input))
	require.Equal(t, "d034f715f401089f760b245255e78377d26931bf9e13ba08fa9c58f7fbaf2506", messageFingerprint("conversation", input))
}

func TestMessageStoreChoiceBindsRetryFingerprint(t *testing.T) {
	input := aiworkbench.MessageInput{Content: "Localize", TaskSelection: &aiworkbench.TaskSelection{Subject: aiworkbench.Subject{Kind: "own_product", ID: "fa5a9456-c8cb-43bf-ad1c-57a3e9f5199a", CatalogVersion: "3", PublicationID: "current-pub"}, Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}}}
	legacy := messageFingerprint("conversation", input)
	input.StoreChoice = &aiworkbench.StoreChoiceInput{Kind: "none"}
	none := messageFingerprint("conversation", input)
	require.NotEqual(t, legacy, none)
	input.StoreChoice = &aiworkbench.StoreChoiceInput{Kind: "store", StoreID: "store-a", ScopeConfirmation: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ConnectionVersion: 1}
	a := messageFingerprint("conversation", input)
	require.NotEqual(t, none, a)
	input.StoreChoice.StoreID = "store-b"
	require.NotEqual(t, a, messageFingerprint("conversation", input))
}

func TestContentMessageFreezesSourceNeutralSelectionAndKeepsTitleFingerprint(t *testing.T) {
	input := aiworkbench.MessageInput{Content: "Localize", TaskSelection: &aiworkbench.TaskSelection{Subject: aiworkbench.Subject{Kind: "own_product", ID: "fa5a9456-c8cb-43bf-ad1c-57a3e9f5199a", CatalogVersion: "3", PublicationID: "current-pub"}, Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}}}
	require.True(t, validMessage(input))
	first := messageFingerprint("conversation", input)
	input.TaskSelection.Parameters.SellingPoints = true
	require.NotEqual(t, first, messageFingerprint("conversation", input))
	input.OperationID = "fake-acquisition"
	require.False(t, validMessage(input), "mixed contracts must be rejected")
	title := aiworkbench.MessageInput{Content: "Title", OperationID: "op", TargetPlatform: "shein"}
	expected := digest(struct {
		Operation      string
		ConversationID string
		Input          struct{ Content, OperationID, TargetPlatform, TemplateID, TemplateRevision, KnowledgeBaseID string }
	}{messageOperation, "conversation", struct{ Content, OperationID, TargetPlatform, TemplateID, TemplateRevision, KnowledgeBaseID string }{Content: "Title", OperationID: "op", TargetPlatform: "shein"}})
	require.Equal(t, expected, messageFingerprint("conversation", title), "current title command receipts keep their exact fingerprint")
	raw, _ := json.Marshal(input.WorkScope())
	require.LessOrEqual(t, len(raw), 1024)
}

func TestContentConfirmRejectsChangedLanguageFieldsOwnerAndLimits(t *testing.T) {
	selection := reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true, SellingPoints: true}
	limits := agent.Limits{Steps: 8, ModelCalls: 3, Tokens: 10000, CostMicros: 10000, Currency: "CNY", Runtime: time.Minute}
	kind := "own_product"
	row := proposalRow{Kind: aiworkbench.ContentTaskKind, Digest: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", ContextKind: &kind, ContentSelection: &selection, ExecutionLimits: &limits, GoalSummary: "Localize", OperationID: "fa5a9456-c8cb-43bf-ad1c-57a3e9f5199a", ProductKey: "product", CatalogVersion: "3", PublicationID: "current-pub", TargetPlatform: "product", AgentID: agentconfig.ContentAgentID, AgentVersion: agentconfig.ContentAgentVersion}
	config := agent.ConfigurationSnapshotRef{Kind: agentconfig.SnapshotKind, ID: row.OperationID, Digest: row.Digest}
	request := agent.Request{Key: row.OperationID, Binding: agent.Binding{ContextKind: kind, ContextID: row.OperationID, ProductKey: row.ProductKey, CatalogVersion: row.CatalogVersion, PublicationID: row.PublicationID, TargetPlatform: "product"}, ContentSelection: selection, Limits: limits, GoalSummary: row.GoalSummary, PolicyVersion: reviewproposal.ContentPolicyVersion, PromptVersion: agentconfig.ContentPromptVersion, ConfigurationSnapshotRef: config}
	prepared := func(r agent.Request) aiworkbench.PreparedTask {
		raw, err := json.Marshal(r)
		require.NoError(t, err)
		return aiworkbench.PreparedTask{ProposalDigest: row.Digest, ConfigurationSnapshotRef: config, ExecutionRequest: raw}
	}
	_, _, err := validatePreparedTask(prepared(request), row, request.Key)
	require.NoError(t, err)
	for name, change := range map[string]func(*agent.Request){"language": func(r *agent.Request) { r.ContentSelection.TargetLanguage = "de" }, "fields": func(r *agent.Request) { r.ContentSelection.Title = true }, "owner": func(r *agent.Request) { r.Binding.ContextKind = "acquisition" }, "budget": func(r *agent.Request) { r.Limits.CostMicros++ }, "policy": func(r *agent.Request) { r.PolicyVersion = "title-review-v1" }} {
		t.Run(name, func(t *testing.T) {
			bad := request
			change(&bad)
			_, _, e := validatePreparedTask(prepared(bad), row, request.Key)
			require.ErrorIs(t, e, aiworkbench.ErrInvalid)
		})
	}
}

func TestNativeTitleConfirmationKeepsBoundChatContextAndExecutionOnlyLimits(t *testing.T) {
	kind := "acquisition"
	selection := reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true}
	limits := agent.Limits{Steps: 8, Runtime: time.Minute}
	ref := agent.WorkbenchContextRef{Contract: agent.WorkbenchContextContract, ConversationID: "conversation", CommandKey: "command", Digest: strings.Repeat("b", 64)}
	row := proposalRow{Kind: aiworkbench.ContentTaskKind, Digest: strings.Repeat("a", 64), ContextKind: &kind,
		ConversationID: ref.ConversationID, WorkbenchContextRef: &ref, ContentSelection: &selection, ExecutionLimits: &limits,
		GoalSummary: "Draft the English title", OperationID: "fa5a9456-c8cb-43bf-ad1c-57a3e9f5199a", ProductKey: "product",
		CatalogVersion: "3", PublicationID: "current-pub", TargetPlatform: "product", AgentID: agentconfig.ContentAgentID,
		AgentVersion: agentconfig.ContentAgentVersion, ExecutionModelProfile: nativeContentExecutionProfile(t)}
	config := agent.ConfigurationSnapshotRef{Kind: agentconfig.SnapshotKind, ID: row.OperationID, Digest: row.Digest}
	request := agent.Request{Key: row.OperationID, Binding: agent.Binding{ContextKind: kind, ContextID: row.OperationID,
		ProductKey: row.ProductKey, CatalogVersion: row.CatalogVersion, PublicationID: row.PublicationID, TargetPlatform: "product"},
		ContentSelection: selection, Limits: limits, GoalSummary: row.GoalSummary, PolicyVersion: reviewproposal.ContentPolicyVersion,
		PromptVersion: agentconfig.ScopedContentPromptVersion, ConfigurationSnapshotRef: config, WorkbenchContextRef: ref,
		RuntimeVersion: agent.RuntimeADKNativeTitleV1, ManualReviewOnly: true}
	prepared := func(r agent.Request) aiworkbench.PreparedTask {
		raw, err := json.Marshal(r)
		require.NoError(t, err)
		return aiworkbench.PreparedTask{ProposalDigest: row.Digest, ConfigurationSnapshotRef: config, ExecutionRequest: raw}
	}
	_, _, err := validatePreparedTask(prepared(request), row, request.Key)
	require.NoError(t, err)
	task := taskRow{Kind: row.Kind, ConversationID: row.ConversationID, ProductKey: row.ProductKey, OperationID: row.OperationID,
		AgentID: row.AgentID, AgentVersion: row.AgentVersion, TargetPlatform: row.TargetPlatform, ExecutionRequestKey: request.Key}
	require.True(t, taskRequestMatchesRow(task, request, true))
	for name, change := range map[string]func(*agent.Request){
		"policy":   func(r *agent.Request) { r.PolicyVersion = "title-review-v1" },
		"runtime":  func(r *agent.Request) { r.RuntimeVersion = agent.RuntimeADKV2 },
		"money":    func(r *agent.Request) { r.Limits.CostMicros = 1 },
		"approval": func(r *agent.Request) { r.ManualReviewOnly = false },
		"context":  func(r *agent.Request) { r.WorkbenchContextRef.ConversationID = "other-conversation" },
	} {
		t.Run(name, func(t *testing.T) {
			bad := request
			change(&bad)
			_, _, err := validatePreparedTask(prepared(bad), row, request.Key)
			require.ErrorIs(t, err, aiworkbench.ErrInvalid)
			require.False(t, taskRequestMatchesRow(task, bad, true))
		})
	}
}

func nativeContentExecutionProfile(t *testing.T) []byte {
	t.Helper()
	endpoint := sha256.Sum256([]byte(aicapability.OfficialOpenAITextEndpoint))
	profile := aicapability.ModelProfile{
		ClientName: "content", ProviderID: "openai", ModelID: aicapability.SingleImageMiniModel, AdapterKind: "openai-compatible",
		AdapterPolicyVersion: aicapability.OpenAIMiniTextPolicy, EndpointIdentityDigest: hex.EncodeToString(endpoint[:]),
		CredentialVersion: "credential", RoutingPolicyVersion: "routing", PromptVersion: agentconfig.ScopedContentPromptVersion,
		OutputSchemaVersion: agentconfig.ContentActionVersion, UsageMappingVersion: "openai-text-v1", CostPricingVersion: "cost",
		BillingMode: aicapability.ModelPlatformPoints, Currency: "CNY", InputMicrosPerMillion: 1000000, OutputMicrosPerMillion: 1000000,
		OfficialTariff: aicapability.OfficialModelTariff{UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "cost",
			FXVersion: "fixture-fx", Currency: "USD", CNYMicrosPerCurrencyUnit: 6716800, Model: aicapability.SingleImageMiniModel,
			Channel: "openai-direct", UsageVersion: "openai-text-v1", Rates: aicapability.OfficialModelRates{InputText: 750000, OutputText: 4500000}},
		MaximumPromptTokens: 4096, MaximumCompletionTokens: 100, MaximumInputBytes: 4096, MaximumOutputBytes: 4096, DeadlineBound: time.Second,
	}
	profileJSON, err := (aicapability.TextProfileSnapshot{Profile: profile}).Encode()
	require.NoError(t, err)

	return profileJSON
}
