package store

import (
	"testing"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestSharedVisionIdentityRequiresMatchingProviderAndOperation(t *testing.T) {
	r := ai.InvocationRecord{
		BillingMode: ai.ModelPlatformPoints, RoutingKey: ai.ScopedCommandID("vision-", "chat", "org", "acct", "future"),
		ProviderID: "google", ModelID: "future", MaximumCompletionTokens: 64, CredentialReference: "cred", ConfigurationVersion: "rev", AgentRunID: "run",
		Operation: ai.OperationProductImageAnalysis, Capability: ai.CapabilityProductImageAnalysis, PromptVersion: "product-image-analysis-v1", PromptKey: "image-analysis-result-v1",
		OfficialTariff: ai.OfficialModelTariff{Channel: "google-gemini-content-v1", Currency: "USD", UsageVersion: ai.ReferenceTextTotalsV1, Model: "future"},
	}
	require.True(t, validPricedTextOperationIdentity(r))
	r.ProviderID = "anthropic"
	require.False(t, validPricedTextOperationIdentity(r))
	r.ProviderID = "google"
	r.Operation = ai.OperationOwnProductIntake
	require.False(t, validPricedTextOperationIdentity(r))
	r.Capability = ai.CapabilityProductEnrichText
	r.PromptVersion, r.PromptKey = "own-product-intake-prompt-v3", "own-product-intake-candidate-v3"
	require.True(t, validPricedTextOperationIdentity(r))
	r.RoutingKey = ai.ScopedCommandID("um-vision-", "chat", "org", "acct", "future")
	r.BillingMode, r.PolicyVersion, r.OfficialTariff = ai.ModelUsageOnly, ai.ReferenceTextTotalsV1, ai.OfficialModelTariff{}
	require.True(t, validPricedTextOperationIdentity(r))
	r.Operation, r.Capability, r.PromptVersion, r.PromptKey = ai.OperationProductImageAnalysis, ai.CapabilityProductImageAnalysis, ai.ImageAnalysisPrompt, ai.ImageAnalysisResult
	require.True(t, validPricedTextOperationIdentity(r))
	r.AgentRunID = ""
	require.False(t, validPricedTextOperationIdentity(r))
	r.AgentRunID = "run"
	r.Operation, r.Capability, r.PromptVersion, r.PromptKey = ai.OperationAIWorkbenchChatImages, ai.CapabilityAIWorkbenchChatPlanning, ai.ChatImagePromptVersion, ai.ChatImageAnswerVersion
	require.False(t, validPricedTextOperationIdentity(r))
	r.AgentRunID = ""
	require.True(t, validPricedTextOperationIdentity(r))
	r.ProviderID = "custom"
	require.False(t, validPricedTextOperationIdentity(r))
}
