package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

// FindPlatformVerificationInvocation reads a platform-owned probe by its
// original identity. Authorization to view the verification remains with its
// RouteConfig owner.
func (r *GormInvocationRecorder) FindPlatformVerificationInvocation(ctx context.Context, organization, member, invocation, wireHash string) (aicapability.InvocationRecord, bool, error) {
	fact, found, err := r.findInvocation(ctx, organization, member, invocation, wireHash, true)
	if err != nil || !found {
		return fact, found, err
	}
	if err := validatePlatformProbeUsage(fact); err != nil {
		return aicapability.InvocationRecord{}, false, err
	}
	return fact, true, nil
}

func validPlatformProbeIdentity(fact aicapability.InvocationRecord) bool {
	tariff := fact.OfficialTariff
	evidence := fact.PlatformVerification
	if evidence == nil {
		return false
	}
	if evidence.OpenAI != nil {
		return validOpenAITextProbeIdentity(fact)
	}
	if fact.InvocationID != aicapability.PlatformVerificationInvocationID(evidence.Reference, fact.ConfigurationVersion, fact.PromptVersion, fact.Attempt) ||
		!routeconfig.ValidFact(evidence.ClaimRevision, 128) || !routeconfig.ValidFact(evidence.Account, 128) ||
		!routeconfig.ValidFact(evidence.PriceID, 128) || !credential.IsRegisteredConnection(evidence.ConnectionID) ||
		!safeVerificationDigest(evidence.EndpointSHA) || evidence.SchemaSHA != "" && !safeVerificationDigest(evidence.SchemaSHA) {
		return false
	}
	if fact.BillingMode != aicapability.ModelPlatformVerification ||
		fact.Operation != aicapability.OperationPlatformModelVerification ||
		fact.Capability != aicapability.CapabilityPlatformModelVerification ||
		fact.ProviderID != credential.BailianResponsesProvider || fact.ModelID != credential.BailianResponsesModel ||
		fact.ConfigurationVersion == "" || fact.CredentialReference == "" || !safeVerificationDigest(fact.InputHash) ||
		fact.AgentRunID != "" || fact.BusinessTaskID != "" || fact.ParentInvocationID != "" || fact.FallbackIndex != 0 ||
		fact.SettlementVersion != "" || fact.TextEstimate != (aicapability.TextEstimate{}) || fact.ProviderRejectionProof != nil ||
		fact.StartedAt.IsZero() || !fact.ValidPointInvocationCapacity() || fact.EstimatedCostKnown || fact.EstimatedCostMicros != 0 ||
		fact.ImageCount != 0 || fact.UpstreamJobID != "" ||
		!tariff.IsReferenceEstimate() || !tariff.Valid() || !tariff.MatchesWireModel(fact.ModelID) ||
		tariff.Channel != credential.BailianResponsesChannel || tariff.Currency != "CNY" ||
		tariff.CNYMicrosPerCurrencyUnit != 1_000_000 || fact.Currency != tariff.Currency {
		return false
	}
	connection, reference := evidence.ConnectionID, fact.CredentialReference
	planOperation, sellingPlan := routeconfig.BailianSellingPointsProbe(routeconfig.BailianSellingPointsPlanVerificationMode)
	contentOperation, sellingContent := routeconfig.BailianSellingPointsProbe(routeconfig.BailianSellingPointsContentVerificationMode)
	var operation aicapability.Operation
	switch fact.PromptVersion {
	case routeconfig.BailianStandardProbeVersion:
		return evidence.SchemaSHA == "" && (fact.Attempt == 1 || fact.Attempt == 2) &&
			evidence.Reference == routeconfig.BailianVerificationScope(connection, reference).Capability
	case routeconfig.BailianShortTaskProbeVersion:
		return evidence.SchemaSHA == "" && (fact.Attempt == 1 || fact.Attempt == 2) &&
			evidence.Reference == routeconfig.BailianShortTaskVerificationScope(connection, reference).Capability
	case routeconfig.BailianProductPlanningProbeVersion:
		return fact.Attempt == 1 && evidence.SchemaSHA == verificationSchemaDigest(aicapability.ProductPlanningTextFormat) &&
			evidence.Reference == routeconfig.BailianProductPlanningVerificationScope(connection, reference).Capability
	case sellingPlan:
		operation = planOperation
	case sellingContent, routeconfig.BailianSellingPointsContentFollowUpVersion:
		operation = contentOperation
	default:
		return false
	}
	return fact.Attempt == 1 && evidence.SchemaSHA == verificationSchemaDigest(aicapability.ProjectSellingPointsFormat(operation)) &&
		evidence.Reference == routeconfig.BailianSellingPointsVerificationScope(connection, reference, fact.PromptVersion, evidence.SchemaSHA,
			evidence.PriceID, tariff.PriceVersion).Capability
}

func validatePlatformProbeUsage(fact aicapability.InvocationRecord) error {
	if fact.PlatformVerification != nil && fact.PlatformVerification.OpenAI != nil {
		return validateOpenAITextProbeUsage(fact)
	}
	if !validPlatformProbeIdentity(fact) || fact.OutputHash != "" && !safeVerificationDigest(fact.OutputHash) {
		return aicapability.ErrInvalidInvocationUsage
	}
	probe := fact.PlatformVerification
	if probe.Passed != (fact.Outcome == aicapability.InvocationSucceeded) || probe.Passed && !probe.Sent {
		return aicapability.ErrInvalidInvocationUsage
	}
	if fact.Outcome == aicapability.InvocationDispatched && probe.Sent {
		if fact.UsageKnown || fact.BillableUsage != nil || fact.PromptTokens != 0 || fact.CompletionTokens != 0 || fact.TotalTokens != 0 ||
			fact.ProviderRequestID != "" && !safeVerificationDigest(fact.ProviderRequestID) || fact.OutputHash != "" {
			return aicapability.ErrInvalidInvocationUsage
		}
		return nil
	}
	if probe.Sent != (fact.Outcome == aicapability.InvocationSucceeded || fact.Outcome == aicapability.InvocationUsageObservedFailed) {
		return aicapability.ErrInvalidInvocationUsage
	}
	switch fact.Outcome {
	case aicapability.InvocationDispatched, aicapability.InvocationFailed:
		if fact.UsageKnown || fact.BillableUsage != nil || fact.PromptTokens != 0 || fact.CompletionTokens != 0 || fact.TotalTokens != 0 ||
			fact.ProviderRequestID != "" || fact.OutputHash != "" {
			return aicapability.ErrInvalidInvocationUsage
		}
		if fact.Outcome == aicapability.InvocationFailed && (!fact.NotSent() || fact.ErrorCode != "rejected_before_dispatch" || fact.FinishedAt.Before(fact.StartedAt)) {
			return aicapability.ErrInvalidInvocationUsage
		}
	case aicapability.InvocationSucceeded, aicapability.InvocationUsageObservedFailed:
		u := fact.BillableUsage
		if !fact.UsageKnown || u == nil || u.Validate() != nil || u.MappingVersion != fact.OfficialTariff.UsageVersion ||
			u.InputImage != 0 || u.OutputImage != 0 || u.OutputImageItems != 0 ||
			u.InputText != int64(fact.PromptTokens) || u.OutputText != int64(fact.CompletionTokens) ||
			u.InputText+u.OutputText != int64(fact.TotalTokens) ||
			fact.ProviderRequestID != "" && !safeVerificationDigest(fact.ProviderRequestID) || fact.FinishedAt.Before(fact.StartedAt) {
			return aicapability.ErrInvalidInvocationUsage
		}
	default:
		return aicapability.ErrInvalidInvocationUsage
	}
	return nil
}

const platformVerificationPricingVersion = "bailian-platform-verification-v1"

type platformVerificationPricing struct {
	Version string                                    `json:"version"`
	Tariff  aicapability.OfficialModelTariff          `json:"tariff"`
	Probe   aicapability.PlatformVerificationEvidence `json:"probe"`
}

func decodePlatformVerificationPricing(raw []byte) (platformVerificationPricing, bool) {
	var price platformVerificationPricing
	if len(raw) > 8<<10 || json.Unmarshal(raw, &price) != nil ||
		price.Version != platformVerificationPricingVersion && price.Version != aicapability.OpenAITextProbeVersion ||
		(price.Version == aicapability.OpenAITextProbeVersion) != (price.Probe.OpenAI != nil) {
		return platformVerificationPricing{}, false
	}
	canonical, err := json.Marshal(price)
	return price, err == nil && bytes.Equal(raw, canonical)
}

func verificationSchemaDigest(schema string) string {
	digest := sha256.Sum256([]byte(schema))
	return hex.EncodeToString(digest[:])
}

func safeVerificationDigest(hash string) bool {
	if len(hash) != hex.EncodedLen(sha256.Size) {
		return false
	}
	var digest [sha256.Size]byte
	_, err := hex.Decode(digest[:], []byte(hash))
	return err == nil
}
