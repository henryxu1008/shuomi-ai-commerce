package aicapability

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
	"time"
)

// This is an ordinary enterprise-owned Chat contract. It carries no model
// shortlist, published pricing, tools, or authority to invoke another purpose.
const (
	RegisteredPlainChatPolicy       = "registered-plain-chat-completions-v1"
	RegisteredPlainResponsesPolicy  = "registered-plain-openai-responses-v1"
	RegisteredPlainChatPrompt       = "registered-plain-roles-v2"
	RegisteredPlainChatOutput       = "registered-plain-text-v1"
	RegisteredPlainChatAllocationV1 = "registered-plain-chat-tokens-v1"
	RegisteredPlainChatInputCap     = 16384
	RegisteredPlainChatOutputCap    = 1024
	RegisteredPlainChatWireCap      = 32 << 10
	RegisteredPlainChatResponseCap  = 64 << 10
	RegisteredPlainChatDeadline     = 20 * time.Second
)

const (
	RegisteredResponsesReasoningOmit = "omit"
	RegisteredResponsesReasoningNone = "none"
)

func ValidRegisteredResponsesReasoning(mode string) bool {
	return mode == RegisteredResponsesReasoningOmit || mode == RegisteredResponsesReasoningNone
}

func validRegisteredResponsesEvidence(digest string) bool {
	_, err := hex.DecodeString(digest)
	return len(digest) == 64 && err == nil
}

var registeredPlainModelID = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$")

// Only the syntax of the ID is constrained. Adapter, exact endpoint, original
// enterprise owner and current selection are separately validated at send time.
func ValidRegisteredPlainChatModel(model string) bool {
	return registeredPlainModelID.MatchString(model)
}

func (p ModelProfile) RegisteredPlainChatProfile() bool {
	return p.PromptVersion == RegisteredPlainChatPrompt && p.registeredPlainChatSnapshot()
}

// Frozen receipts can be inspected after a prompt update. Only the current
// profile is eligible for a new quote, dispatch or conversation window.
func (p ModelProfile) registeredPlainChatSnapshot() bool {
	if p.PromptVersion != RegisteredPlainChatPrompt && p.PromptVersion != "registered-plain-roles-v1" {
		return false
	}
	const secretPrefix = "channel-credential-v1:"
	_, digestErr := hex.DecodeString(p.EndpointIdentityDigest)
	ref, ok := strings.CutPrefix(p.CredentialVersion, secretPrefix)
	_, refErr := hex.DecodeString(ref)
	protocolOK := p.AdapterPolicyVersion == RegisteredPlainChatPolicy
	if p.AdapterPolicyVersion == RegisteredPlainResponsesPolicy {
		protocolOK = p.hasRegisteredOfficialEndpoint()
	}
	return protocolOK && p.OutputSchemaVersion == RegisteredPlainChatOutput &&
		p.AdapterKind == "openai-compatible" && (p.hasRegisteredOfficialEndpoint() || p.ProviderID == "openai-compatible") &&
		p.BillingMode == ModelUsageOnly && p.UsageMappingVersion == ReferenceTextTotalsV1 &&
		IsScopedCommandID("um-", p.ClientName) && IsScopedCommandID("uc-", p.ConnectionID) && ValidRegisteredPlainChatModel(p.ModelID) &&
		ok && len(ref) == 64 && refErr == nil && len(p.EndpointIdentityDigest) == 64 && digestErr == nil &&
		p.MaximumPromptTokens == RegisteredPlainChatInputCap && p.MaximumCompletionTokens == RegisteredPlainChatOutputCap &&
		p.MaximumInputBytes == RegisteredPlainChatWireCap && p.MaximumOutputBytes == RegisteredPlainChatResponseCap && p.DeadlineBound == RegisteredPlainChatDeadline &&
		p.Validate() == nil
}

func (p ModelProfile) hasRegisteredOfficialEndpoint() bool {
	digest := sha256.Sum256([]byte(OfficialOpenAITextEndpoint))
	return p.ProviderID == "openai" && p.EndpointIdentityDigest == hex.EncodeToString(digest[:])
}

func RegisteredPlainReplyPolicy(policy string) bool {
	return policy == RegisteredPlainChatPolicy || policy == RegisteredPlainResponsesPolicy
}

func (p ModelProfile) RegisteredPlainResponsesProfile() bool {
	return p.AdapterPolicyVersion == RegisteredPlainResponsesPolicy && p.RegisteredPlainChatProfile()
}

// Only consecutive authenticated local replies with the same connection,
// credential generation, protocol and model may enter the next provider call.
func (p ModelProfile) RegisteredPlainChatHistoryKey() string {
	// A v2 owned Mini cannot inherit legacy unscoped history (empty key), or
	// a different owner's model, endpoint, credential generation or protocol.
	if !p.RegisteredPlainChatProfile() {
		return ""
	}
	return ScopedCommandID("ph-", "plain-account-model-v1", p.ConnectionID, p.CredentialVersion,
		strings.Join([]string{p.EndpointIdentityDigest, p.ProviderID, p.AdapterPolicyVersion, p.ModelID}, "\n"))
}

func RegisteredPlainChatBudget(tokens int64) TextBudgetRequest {
	return TextBudgetRequest{AllocationVersion: RegisteredPlainChatAllocationV1, TokensRemaining: tokens, ModelCallsRemaining: 1}
}

// Keep only exact registered owner, model and credential history across an explicit protocol change.
func (p ModelProfile) AcceptsPlainReplyHistory(prior ModelProfile) bool {
	// A retired registered profile must never match a Mini's empty history key.
	if RegisteredPlainReplyPolicy(prior.AdapterPolicyVersion) && !prior.RegisteredPlainChatProfile() ||
		RegisteredPlainReplyPolicy(p.AdapterPolicyVersion) && !p.RegisteredPlainChatProfile() {
		return false
	}
	if p.hasOwnedTextBinding() || prior.hasOwnedTextBinding() {
		return p.OwnedEnterpriseText() && p == prior
	}
	if p.BillingMode == ModelPlatformPoints || prior.BillingMode == ModelPlatformPoints || p.PlatformTextPolicy() || prior.PlatformTextPolicy() {
		return (p.PlatformMiniUSD() || p.PlatformEnterpriseText()) && p == prior
	}
	if p.RegisteredPlainResponsesProfile() || prior.RegisteredPlainResponsesProfile() {
		if p.RegisteredPlainResponsesProfile() && prior.RegisteredPlainResponsesProfile() &&
			(p.RegisteredResponsesEvidence != prior.RegisteredResponsesEvidence || p.RegisteredResponsesReasoning != prior.RegisteredResponsesReasoning) {
			return false
		}
		normalize := func(profile ModelProfile) string {
			if !profile.RegisteredPlainChatProfile() || !profile.hasRegisteredOfficialEndpoint() {
				return ""
			}
			profile.AdapterPolicyVersion = RegisteredPlainChatPolicy
			profile.RegisteredResponsesEvidence, profile.RegisteredResponsesReasoning = "", ""
			return profile.RegisteredPlainChatHistoryKey()
		}
		key := normalize(p)
		return key != "" && key == normalize(prior)
	}
	return p.RegisteredPlainChatHistoryKey() == prior.RegisteredPlainChatHistoryKey()
}
