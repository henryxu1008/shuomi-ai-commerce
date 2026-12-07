package routeconfiguration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

type BailianSellingPointsVerificationQuote struct {
	PriceID                    string `json:"priceId"`
	PriceVersion               string `json:"priceVersion"`
	MaximumOutputTokens        int    `json:"maximumOutputTokens"`
	MaximumReferenceCostMicros int64  `json:"maximumReferenceCostMicros"`
}

func sellerVerificationSchemaDigest(operation aicapability.Operation) string {
	digest := sha256.Sum256([]byte(aicapability.ProjectSellingPointsFormat(operation)))
	return hex.EncodeToString(digest[:])
}

func sellerVerificationScope(target bailianVerificationTarget, mode string) d.Scope {
	op, version := d.BailianSellingPointsProbe(mode)
	return d.BailianSellingPointsVerificationScope(target.meta.ConnectionID, target.meta.Reference, version,
		sellerVerificationSchemaDigest(op), target.priceID, target.tariff.PriceVersion)
}

func sellingPointsSampleCost(target bailianVerificationTarget, operation aicapability.Operation) int64 {
	return bailianReferenceMicros(target.tariff.Rates, governed.BailianVerificationInputBound,
		governed.BailianSellingPointsProbeOutputCap(operation))
}

func (s *PlatformChannels) bailianSellingPointsTarget(ctx context.Context, connection string) (bailianVerificationTarget, error) {
	target, err := s.bailianVerificationQuoteTarget(ctx, connection)
	if err != nil {
		return bailianVerificationTarget{}, err
	}
	if sellingPointsSampleCost(target, aicapability.OperationAIWorkbenchChatPlan)+
		sellingPointsSampleCost(target, aicapability.OperationProductContentDecision) > bailianVerificationCostLimitMicros {
		return bailianVerificationTarget{}, d.ErrNeedsConfiguration
	}
	target.shortVerificationRevision, err = s.matchingBailianVerificationRevision(ctx, target, true)
	return target, err
}

func (s *PlatformChannels) BailianSellingPointsVerification(ctx context.Context, connection, mode, reference string) (BailianVerificationView, error) {
	if operation, _ := d.BailianSellingPointsProbe(mode); operation == "" || !credential.IsRegisteredConnection(connection) {
		return BailianVerificationView{}, d.ErrInvalid
	}
	if reference != "" {
		scope, ok := d.BailianVerificationReferenceScope(reference)
		if !ok {
			return BailianVerificationView{}, d.ErrInvalid
		}
		return s.sellingPointsVerificationView(ctx, connection, mode, scope, nil)
	}
	target, err := s.bailianSellingPointsTarget(ctx, connection)
	if err != nil {
		return BailianVerificationView{}, err
	}
	return s.sellingPointsVerificationView(ctx, connection, mode, sellerVerificationScope(target, mode), &target)
}

func (s *PlatformChannels) VerifyBailianSellingPoints(ctx context.Context, connection, actor, mode, reference string, credentialRevision int64, authorize func(context.Context) bool) (BailianVerificationView, error) {
	operation, _ := d.BailianSellingPointsProbe(mode)
	if _, ok := d.BailianVerificationReferenceScope(reference); operation == "" || !ok {
		return BailianVerificationView{}, d.ErrInvalid
	}
	probe := func(active context.Context, endpoint, key string, _ bool, gate func(context.Context) error) governed.BailianVerificationObservation {
		return governed.VerifyBailianSellingPointsResponse(active, endpoint, key, operation, gate)
	}
	return s.verifyBailianModeAtReference(ctx, connection, actor, credentialRevision, mode, reference, authorize, probe)
}

func (s *PlatformChannels) sellingPointsVerificationView(ctx context.Context, connection, mode string, scope d.Scope, target *bailianVerificationTarget) (BailianVerificationView, error) {
	revision, err := s.Reader.Current(ctx, scope)
	view := BailianVerificationView{ConnectionID: connection, Mode: mode, Status: "not-started"}
	switch {
	case target != nil && errors.Is(err, d.ErrNotFound):
	case err != nil:
		return BailianVerificationView{}, err
	default:
		record := revision.Payload.BailianVerification
		if revision.Scope != scope || record == nil || record.ConnectionID != connection || record.Mode != mode ||
			record.Model != credential.BailianResponsesModel || scope != d.BailianSellingPointsVerificationScope(
			connection, record.CredentialReference, record.ProbeVersion, record.SchemaSHA256, record.PriceID, record.PriceVersion) {
			return BailianVerificationView{}, d.ErrNotFound
		}
		view = bailianVerificationView(revision)
	}
	view.VerificationReference = scope.Capability
	if target == nil {
		current, targetErr := s.bailianSellingPointsTarget(ctx, connection)
		if targetErr != nil || sellerVerificationScope(current, mode) != scope {
			return view, nil
		}
		target = &current
	}
	operation, version := d.BailianSellingPointsProbe(mode)
	view.Quote = &BailianSellingPointsVerificationQuote{PriceID: target.priceID, PriceVersion: target.tariff.PriceVersion,
		MaximumOutputTokens: governed.BailianSellingPointsProbeOutputCap(operation), MaximumReferenceCostMicros: sellingPointsSampleCost(*target, operation)}
	if verifiedSellingPointsRevision(revision, *target, mode) {
		view.Evidence = &BailianProductPlanningEvidence{Revision: revision.ID, ProbeVersion: version, SchemaSHA256: sellerVerificationSchemaDigest(operation)}
	}
	return view, nil
}

func verifiedSellingPointsRevision(revision d.Revision, target bailianVerificationTarget, mode string) bool {
	operation, version := d.BailianSellingPointsProbe(mode)
	record := revision.Payload.BailianVerification
	if operation == "" || revision.ID == "" || revision.Scope != sellerVerificationScope(target, mode) || record == nil {
		return false
	}
	return record.Status == "verified" && record.Mode == mode && record.ProbeVersion == version &&
		record.SchemaSHA256 == sellerVerificationSchemaDigest(operation) && record.ConnectionID == target.meta.ConnectionID &&
		record.CredentialReference == target.meta.Reference && record.EndpointDigest == target.meta.EndpointDigest &&
		record.Model == credential.BailianResponsesModel && record.PriceID == target.priceID && record.PriceVersion == target.tariff.PriceVersion &&
		record.Capped == nil && successfulPilotProbe(record.Normal) && record.Normal.RequestHash != "" &&
		record.Normal.InputTokens > 0 && record.Normal.InputTokens <= governed.BailianVerificationInputBound &&
		record.Normal.OutputTokens > 0 && record.Normal.OutputTokens <= governed.BailianSellingPointsProbeOutputCap(operation)
}

func (s *PlatformChannels) currentBailianSellingPointsProof(ctx context.Context, connection, priceID string, row BailianTextEvidence) string {
	refs := row.ProjectSellingPointsVerification
	if refs == nil || row.ShortTaskVerificationRevision == "" || !d.ValidFact(refs.PlanningRevision, 128) || !d.ValidFact(refs.ContentRevision, 128) {
		return ""
	}
	target, err := s.bailianSellingPointsTarget(ctx, connection)
	if err != nil || target.priceID != priceID || target.meta.Reference != row.CredentialReference ||
		target.meta.EndpointDigest != row.EndpointDigest || target.shortVerificationRevision != row.ShortTaskVerificationRevision {
		return ""
	}
	plan, err := s.Reader.Current(ctx, sellerVerificationScope(target, d.BailianSellingPointsPlanVerificationMode))
	if err != nil || plan.ID != refs.PlanningRevision ||
		!verifiedSellingPointsRevision(plan, target, d.BailianSellingPointsPlanVerificationMode) {
		return ""
	}
	content, err := s.Reader.Current(ctx, sellerVerificationScope(target, d.BailianSellingPointsContentVerificationMode))
	if err != nil || content.ID != refs.ContentRevision ||
		!verifiedSellingPointsRevision(content, target, d.BailianSellingPointsContentVerificationMode) {
		return ""
	}
	digest := sha256.Sum256([]byte(plan.ID + "\x00" + content.ID))
	return hex.EncodeToString(digest[:])
}
