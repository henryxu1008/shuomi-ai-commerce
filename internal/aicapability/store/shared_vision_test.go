package store

import (
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestSharedChatVisionRequiresScopedChargeOrOwnUsage(t *testing.T) {
	r := ai.InvocationRecord{Operation: ai.OperationAIWorkbenchChatImages, Capability: ai.CapabilityAIWorkbenchChatPlanning,
		ProviderID: "openai", ModelID: "future", RoutingKey: ai.ScopedCommandID("um-vision-", "test", "org", "conn", "model"),
		BillingMode: ai.ModelUsageOnly, CredentialReference: "cred", ConfigurationVersion: "current", PolicyVersion: "openai-text-v1",
		PromptVersion: ai.ChatImagePromptVersion, PromptKey: ai.ChatImageAnswerVersion,
		StartedAt: time.Now(), MaximumPromptTokens: 4096, MaximumCompletionTokens: 256, Outcome: ai.InvocationDispatched}
	require.NoError(t, validateUsage(r))
	other := r
	other.Operation = ai.OperationOwnProductIntake
	require.Error(t, validateUsage(other))
	other = r
	other.PromptKey = ai.IntakeProposalOutput
	require.Error(t, validateUsage(other))
	r.OfficialTariff = ai.OfficialModelTariff{UnitVersion: ai.AIPointMicrounitV1, PriceVersion: "published", FXVersion: "fx", Currency: "USD", CNYMicrosPerCurrencyUnit: 7000000, Model: "future", Channel: "openai-direct", UsageVersion: "openai-text-v1", Rates: ai.OfficialModelRates{InputText: 100000, OutputText: 200000}}
	require.Error(t, validateUsage(r))
	r.BillingMode = ai.ModelPlatformPoints
	require.Error(t, validateUsage(r))
	r.RoutingKey = ai.ScopedCommandID("vision-", "test", "org", "conn", "model")
	require.NoError(t, validateUsage(r))
	r.ProviderID = "bailian"
	require.Error(t, validateUsage(r))
}
