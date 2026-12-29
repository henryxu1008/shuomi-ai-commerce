package store

import (
	"strings"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

// Validate frozen evidence without consulting current credentials or prices.
// A rotation must not change what an old command proves.
func validTextTestIdentity(f ai.InvocationRecord) bool {
	p := f.PlatformVerification
	if p == nil || p.OpenAI != nil || p.BailianPlain != nil || p.TextTest == nil || p.SchemaSHA != "" ||
		f.Attempt != 1 || f.FallbackIndex != 0 ||
		f.TenantID == credential.PlatformOwner || f.StartedAt.IsZero() || !safeVerificationDigest(f.InputHash) ||
		!credential.IsRegisteredConnection(p.ConnectionID) || !safeVerificationDigest(p.EndpointSHA) ||
		!strings.HasPrefix(f.CredentialReference, "channel-credential-v1:") || !ai.ValidRegisteredPlatformTextModel(f.ModelID) ||
		f.AgentRunID != "" || f.BusinessTaskID != "" || f.ParentInvocationID != "" || f.SettlementVersion != "" || f.ImageCount != 0 ||
		f.UpstreamJobID != "" || f.TextEstimate != (ai.TextEstimate{}) || f.OfficialTariff != (ai.OfficialModelTariff{}) ||
		f.ProviderRejectionProof != nil || f.EstimatedCostKnown || f.EstimatedCostMicros != 0 || f.OutputHash != "" ||
		f.ProviderRequestID != "" && !safeVerificationDigest(f.ProviderRequestID) {
		return false
	}
	q := p.TextTest
	if q.TextSnapshot != "" && (q.Owned != nil || q.Ability != "" || f.ProviderID != "openai" ||
		!ai.ValidRegisteredPlatformTextModel(q.TextSnapshot) || ai.TextTestLimit(f.ProviderID, q.TextSnapshot) != ai.TextTestLimit(f.ProviderID, f.ModelID)) {
		return false
	}
	if e := q.PlatformCommerce; e != nil {
		if q.Owned != nil || q.Ability != ai.CommerceActionTestAbilityV2 ||
			f.PolicyVersion != ai.PlatformCommerceActionTestPolicy || f.ProviderID == "openai" && e.Template != "registered-text" ||
			e.InferenceSHA != p.EndpointSHA || !ai.ValidRegisteredPlatformTextModel(e.Snapshot) ||
			ai.TextTestLimit(f.ProviderID, e.Snapshot) != ai.TextTestLimit(f.ProviderID, f.ModelID) ||
			!validTestModelEvidence(f, e, ai.PlatformCommerceActionTestPolicy) {
			return false
		}
	}
	for _, v := range []string{f.TenantID, f.UserID, f.MemberID, f.ConfigurationVersion, f.PolicyVersion, f.CredentialReference, q.Project} {
		if !routeconfig.ValidFact(v, 128) {
			return false
		}
	}
	if q.Owned != nil {
		if !validOwnedTestIdentity(f, p, q) {
			return false
		}
	} else if f.Operation != ai.OperationPlatformModelVerification || f.Capability != ai.CapabilityPlatformModelVerification ||
		f.BillingMode != ai.ModelPlatformVerification || f.PromptVersion != ai.TextTestVersion ||
		f.InvocationID != ai.TextTestInvocationID(q.RequestKey) || p.Account != ai.TextTestAccount(f.ProviderID) {
		return false
	}
	if !ai.ValidOpenAIResponsesRequestKey(q.RequestKey) ||
		!ai.IsScopedCommandID("oaip-offer-", q.OfferID) || p.Reference != q.OfferID || p.PriceID != q.OfferID || p.ClaimRevision != q.OfferID ||
		q.CredentialRevision <= 0 || q.RegistrationRevision <= 0 ||
		!f.StartedAt.Before(q.Expires) || q.Expires.Sub(f.StartedAt) > time.Minute || q.InputCount < 0 || q.InputCount > f.MaximumPromptTokens ||
		q.InputMicros > 1_000_000_000_000 || q.OutputMicros > 1_000_000_000_000 {
		return false
	}
	if q.Ability == "vision" && f.ProviderID == "openai" {
		if !ai.ValidRegisteredPlatformTextModel(q.VisionSnapshot) || q.Owned != nil && q.Owned.Snapshot != q.VisionSnapshot {
			return false
		}
	} else if q.VisionSnapshot != "" {
		return false
	}
	limit := ai.TestAbilityLimit(f.ProviderID, f.ModelID, q.Ability)
	if q.PresetImage != (ai.PresetImage{}) || q.ImageTest() && ai.PresetImageProvider(f.ProviderID) {
		plan := q.PresetImage
		cost, ok := plan.Cost(plan.Bound)
		profile, known := providerpreset.PlatformTextService(f.ProviderID)
		base := profile.BaseURL()
		if f.ProviderID == "grsai" && q.Owned != nil {
			base = ai.GRSaiProductImageBaseURL
		}
		return q.ImageTest() && known && plan.Matches(f.ProviderID, f.ModelID, q.Ability) && ok && cost <= limit && q.WorstMicros == limit &&
			f.Currency == profile.Currency && p.EndpointSHA == verificationSchemaDigest(base) && q.ImageRates == (ai.OfficialModelRates{}) && q.ImageSnapshot == "" &&
			f.MaximumPromptTokens == 0 && f.MaximumCompletionTokens == 0 && q.InputCount == 0 && q.InputMicros == 0 && q.OutputMicros == 0 && q.CachedMicros == 0 && q.CachedTokens == 0 && q.ImageMicros == 0 && !q.ReplyOK
	}
	if q.ImageTest() && f.ProviderID == "openai" {
		estimate, ok := ai.OpenAIImageCost(q.ImageRates, ai.OpenAIImageEstimate(q.Ability == "editing"))
		return ok && estimate <= limit && q.WorstMicros == limit && f.Currency == "USD" &&
			p.EndpointSHA == verificationSchemaDigest(credential.OfficialOpenAIBaseURL) &&
			ai.ValidRegisteredPlatformTextModel(q.ImageSnapshot) && (q.Owned == nil || q.Owned.Snapshot == q.ImageSnapshot) &&
			f.MaximumPromptTokens == 0 && f.MaximumCompletionTokens == 0 && q.InputCount == 0 &&
			q.InputMicros == 0 && q.OutputMicros == 0 && q.CachedMicros == 0 && q.CachedTokens == 0 && q.ImageMicros == 0 && !q.ReplyOK
	}
	if q.ImageSnapshot != "" || q.ImageRates != (ai.OfficialModelRates{}) {
		return false
	}
	if q.ImageTest() {
		return f.ProviderID == "bailian" && f.Currency == "CNY" &&
			f.MaximumPromptTokens == 0 && f.MaximumCompletionTokens == 0 &&
			q.InputMicros == 0 && q.OutputMicros == 0 && q.CachedMicros == 0 && q.CachedTokens == 0 &&
			q.ImageMicros > 0 && q.ImageMicros == q.WorstMicros && q.WorstMicros <= limit && !q.ReplyOK
	}
	if q.ImageMicros != 0 {
		return false
	}
	worst, ok := ai.TextTestCost(f.MaximumPromptTokens, f.MaximumCompletionTokens, 0, q.InputMicros, q.OutputMicros, q.CachedMicros)
	if !ok || worst <= 0 || worst != q.WorstMicros || worst > limit {
		return false
	}
	if f.ProviderID != "openai" && ai.IsCommerceActionAbility(q.Ability) {
		return q.Ability == ai.CommerceActionTestAbilityV2 && (q.Owned != nil || q.PlatformCommerce != nil) &&
			f.MaximumPromptTokens == ai.CommerceActionTestInput && f.MaximumCompletionTokens == ai.CommerceActionTestOutput && q.InputCount == 0
	}
	switch f.ProviderID {
	case "openai":
		if f.Currency != "USD" || p.EndpointSHA != verificationSchemaDigest(credential.OfficialOpenAIBaseURL) || p.Sent && q.InputCount == 0 {
			return false
		}
		if q.Ability == "vision" {
			return f.MaximumPromptTokens > 0 && f.MaximumPromptTokens == ai.VisionProbeInput(f.ProviderID, q.InputMicros, q.OutputMicros) && f.MaximumCompletionTokens == 32
		}
		if protocol, ok := ai.CommerceProtocolForAbility(q.Ability); ok {
			return (q.PlatformCommerce != nil || q.Owned != nil && f.PolicyVersion == protocol.TestPolicy) &&
				f.MaximumPromptTokens == ai.CommerceActionTestInput && f.MaximumCompletionTokens == ai.CommerceActionTestOutput
		}
		return f.MaximumPromptTokens == 128 && f.MaximumCompletionTokens >= 16 && f.MaximumCompletionTokens <= 192 &&
			(limit == ai.TextTestLimit(f.ProviderID, "") || f.MaximumCompletionTokens <= ai.OpenAITextProbeMaximumOutput)
	case "bailian":
		return f.Currency == "CNY" && f.MaximumPromptTokens == 4096 && f.MaximumCompletionTokens == 32+ai.BailianPlainChatVerificationOutputTolerance && q.InputCount == 0
	}
	profile, known := providerpreset.PlatformTextService(f.ProviderID)
	if q.Ability == "vision" {
		return known && profile.SupportsVision() && f.Currency == profile.Currency && p.EndpointSHA == verificationSchemaDigest(profile.BaseURL()) &&
			f.MaximumPromptTokens == ai.VisionProbeInput(f.ProviderID, q.InputMicros, q.OutputMicros) && f.MaximumCompletionTokens == 32 && q.InputCount == 0
	}
	return known && f.Currency == profile.Currency && p.EndpointSHA == verificationSchemaDigest(profile.BaseURL()) &&
		f.MaximumPromptTokens == 1024 && f.MaximumCompletionTokens >= 16 && f.MaximumCompletionTokens <= 192 && q.InputCount == 0
}

func validateTextTestUsage(f ai.InvocationRecord) error {
	bad := ai.ErrInvalidInvocationUsage
	if !validTextTestIdentity(f) || !validProbeResponse(f) {
		return bad
	}
	p := f.PlatformVerification
	q := p.TextTest
	if p.Passed != (f.Outcome == ai.InvocationSucceeded) || q.ReplyOK && !p.Passed ||
		(q.Ability == "vision" || ai.IsCommerceActionAbility(q.Ability) || q.Owned != nil && q.Ability == "") && q.ReplyOK != p.Passed ||
		(q.Owned != nil || q.PlatformCommerce != nil) && f.ProviderID == "openai" && q.CachedTokens > 0 && q.CachedMicros == 0 {
		return bad
	}
	switch f.Outcome {
	case ai.InvocationFailed, ai.InvocationDispatched:
		if f.UsageKnown || f.BillableUsage != nil || f.PromptTokens != 0 || f.CompletionTokens != 0 || f.TotalTokens != 0 || q.CachedTokens != 0 {
			return bad
		}
		if f.Outcome == ai.InvocationFailed {
			if p.Sent || f.FinishedAt.Before(f.StartedAt) || f.ProviderRequestID != "" {
				return bad
			}
			if f.ErrorCode == "rejected_before_dispatch" {
				return nil
			}
			switch f.ErrorCode {
			case "input-count-failed", "input-count-rejected", "input-count-unknown", "input-count-exceeded", "input-count-authentication", "input-count-permission", "input-count-model-unavailable", "input-count-rate-limit":
				if f.ProviderID == "openai" && !q.ImageTest() && q.InputCount == 0 {
					return nil
				}
			}
			return bad
		}
		if !f.FinishedAt.IsZero() {
			return bad
		}
		if !p.Sent {
			// An OpenAI input count can be durable before generation starts.
			if f.ErrorCode != "" || f.ProviderRequestID != "" {
				return bad
			}
			return nil
		}
		switch f.ErrorCode {
		case "probe_usage_bound_exceeded":
			// Unpriced cached input leaves a sent text or vision probe unresolved.
			// The observed overrun must still stop all later tests.
			if f.ProviderID == "openai" && !q.ImageTest() && q.InputCount > 0 && q.CachedMicros == 0 {
				return nil
			}
		case "probe_unknown", "probe_authentication", "probe_permission", "probe_model_not_accessible", "probe_rate_limit", "probe_quota", "probe_invalid_request", "probe_provider_error", "probe_usage_unverified", "probe_reply_unverified", "probe_truncated":
			return nil
		}
	case ai.InvocationSucceeded, ai.InvocationUsageObservedFailed:
		cost, ok := ai.TestReceiptCost(f)
		if !ok || !p.Sent || f.FinishedAt.Before(f.StartedAt) || f.BillableUsage.Validate() != nil {
			return bad
		}
		if q.ImageTest() {
			if q.PresetImage.Valid() && p.Passed && !q.PresetImage.Deliverable(*f.BillableUsage) {
				return bad
			}
			if f.ProviderID == "openai" && p.Passed && (f.BillableUsage.InputText == 0 || f.BillableUsage.OutputImage == 0) {
				return bad
			}
			if cost > q.WorstMicros {
				if (f.ProviderID == "openai" || q.PresetImage.Valid()) && !p.Passed && f.ErrorCode == ai.OpenAIImageTestOverrun {
					return nil
				}
				return bad
			}
			if p.Passed && f.ErrorCode == "" || !p.Passed && f.ErrorCode == "probe_reply_unverified" {
				return nil
			}
			return bad
		}
		if f.PromptTokens <= 0 || f.CompletionTokens < 0 || f.TotalTokens <= 0 || f.TotalTokens != f.PromptTokens+f.CompletionTokens {
			return bad
		}
		over := int64(f.PromptTokens) > f.MaximumPromptTokens || int64(f.CompletionTokens) > f.MaximumCompletionTokens
		if p.Passed {
			if !over && f.CompletionTokens > 0 && f.ErrorCode == "" {
				return nil
			}
		} else if over && f.ErrorCode == "probe_usage_bound_exceeded" || !over && (f.ErrorCode == "probe_reply_unverified" || f.ErrorCode == "probe_truncated") {
			return nil
		}
	}
	return bad
}
