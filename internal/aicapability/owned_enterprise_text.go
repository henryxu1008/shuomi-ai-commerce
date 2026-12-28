package aicapability

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
)

func (p ModelProfile) hasOwnedTextBinding() bool {
	return p.OwnedTextEvidence != "" || p.OwnedTextSnapshot != "" || p.OwnedInferenceDigest != ""
}

// The adapter and usage mapper are shared. Proof of ownership and the
// provider-issued model snapshot are independent of every platform tariff.
func (p ModelProfile) ownedTextShape() bool {
	if p.BillingMode != ModelUsageOnly || !validTextFact(p.OwnedTextEvidence, 128) ||
		!IsScopedCommandID("uc-", p.ConnectionID) || !IsScopedCommandID("um-", p.ClientName) ||
		!ValidRegisteredPlatformTextModel(p.ModelID) || p.ImagePromptTokenEstimate != 0 || p.ThinkingMode != "" ||
		p.RegisteredResponsesEvidence != "" || p.RegisteredResponsesReasoning != "" ||
		p.PlatformTextLimits != (TextPurposeSpendLimits{}) || p.MaximumCompletionTokens < 16 || p.MaximumCompletionTokens > 4096 {
		return false
	}
	exactEndpoint := func(base string) bool {
		digest := sha256.Sum256([]byte(base))
		return p.EndpointIdentityDigest == hex.EncodeToString(digest[:])
	}
	switch p.AdapterPolicyVersion {
	case PlatformOpenAITextPolicy:
		return p.ProviderID == "openai" && p.AdapterKind == "openai-responses" && p.UsageMappingVersion == "openai-text-v1" &&
			exactEndpoint(OfficialOpenAITextEndpoint) && p.OwnedInferenceDigest == "" && ValidRegisteredPlatformTextModel(p.OwnedTextSnapshot) &&
			TextTestLimit("openai", p.OwnedTextSnapshot) == TextTestLimit("openai", p.ModelID)
	case PlatformBailianTextPolicy:
		return p.ProviderID == "bailian" && p.AdapterKind == "openai-compatible" && p.UsageMappingVersion == ReferenceTextTotalsV1 &&
			p.OwnedTextSnapshot == "" && validTextDigest(p.EndpointIdentityDigest) && validTextDigest(p.OwnedInferenceDigest) &&
			p.EndpointIdentityDigest != p.OwnedInferenceDigest && p.MaximumCompletionTokens > BailianPlainChatVerificationOutputTolerance
	case PlatformPresetTextPolicy:
		desc, ok := providerpreset.PlatformTextService(p.ProviderID)
		return ok && (!desc.Broker || p.ProviderID == "openrouter") && p.AdapterKind == desc.Protocol &&
			p.UsageMappingVersion == ReferenceTextTotalsV1 && exactEndpoint(desc.BaseURL()) &&
			(p.AdapterKind != "google-generate-content" || !strings.ContainsAny(p.ModelID, "/:")) &&
			p.OwnedTextSnapshot == "" && p.OwnedInferenceDigest == ""
	}
	return false
}

// OwnedEnterpriseText checks the frozen profile. Only the shared catalog
// can authorize a credential, successful proof and purpose for dispatch.
func (p ModelProfile) OwnedEnterpriseText() bool {
	return p.PlatformTextPolicy() && p.BillingMode == ModelUsageOnly && p.Validate() == nil
}

// UnifiedEnterpriseText selects the common wire contract, never the payer.
func (p ModelProfile) UnifiedEnterpriseText() bool {
	return p.PlatformEnterpriseText() || p.OwnedEnterpriseText()
}

type ownedTextClaimKey struct{}

// WithOwnedTextClaim marks a successfully acquired usage-only claim for the
// executor's own send-time route reads. No request field carries this value.
func WithOwnedTextClaim(ctx context.Context, f InvocationRecord) context.Context {
	if f.BillingMode != ModelUsageOnly || f.Outcome != InvocationDispatched || f.UsageKnown || f.InvocationID == "" || f.InputHash == "" || !IsScopedCommandID("um-", f.RoutingKey) || (f.Operation != OperationAIWorkbenchChatPlan && f.Operation != OperationProductContentDecision) {
		return ctx
	}
	return context.WithValue(ctx, ownedTextClaimKey{}, f)
}

func OwnedTextClaim(ctx context.Context) (InvocationRecord, bool) {
	f, ok := ctx.Value(ownedTextClaimKey{}).(InvocationRecord)
	return f, ok
}
