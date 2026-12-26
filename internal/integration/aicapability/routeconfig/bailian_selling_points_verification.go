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
	VerificationVersion        int    `json:"verificationVersion,omitempty"`
}

type BailianSellingPointsPreviousAttempt struct {
	VerificationReference string `json:"verificationReference"`
	Status                string `json:"status"`
}

func sellerVerificationSchemaDigest(operation aicapability.Operation) string {
	digest := sha256.Sum256([]byte(aicapability.ProjectSellingPointsFormat(operation)))
	return hex.EncodeToString(digest[:])
}

func sellerVerificationScope(target bailianVerificationTarget, mode string) d.Scope {
	op, version := d.BailianSellingPointsProbe(mode)
	return sellerVerificationVersionScope(target, op, version)
}

func sellerVerificationVersionScope(target bailianVerificationTarget, op aicapability.Operation, version string) d.Scope {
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

func (s *PlatformChannels) sellingPointsPreviousAttempt(ctx context.Context, target bailianVerificationTarget) (*BailianSellingPointsPreviousAttempt, error) {
	const mode = d.BailianSellingPointsContentVerificationMode
	operation, version := d.BailianSellingPointsProbe(mode)
	scope := sellerVerificationScope(target, mode)
	revision, err := s.Reader.Current(ctx, scope)
	if errors.Is(err, d.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !matchesSellingPointsRevision(revision, target, mode, operation, version) {
		return nil, nil
	}
	record := revision.Payload.BailianVerification
	if record.Status != "unconfirmed" || record.Normal == nil || !record.Normal.Sent || record.Normal.UsageKnown {
		return nil, nil
	}
	return &BailianSellingPointsPreviousAttempt{VerificationReference: scope.Capability, Status: record.Status}, nil
}

// Legacy RouteConfig receipts predate the shared Invocation gate. Do not
// infer that one of these attempts is clear merely because the ledger is empty.
func (s *PlatformChannels) checkLegacyBailianContentHold(ctx context.Context, target bailianVerificationTarget) error {
	const mode = d.BailianSellingPointsContentVerificationMode
	operation, version := d.BailianSellingPointsProbe(mode)
	scope := sellerVerificationScope(target, mode)
	revision, err := s.Reader.Current(ctx, scope)
	if errors.Is(err, d.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if !matchesSellingPointsRevision(revision, target, mode, operation, version) {
		return d.ErrUnavailable
	}
	record := revision.Payload.BailianVerification
	if record.SharedAttempt == nil && (record.Status == "checking" || record.Status == "unconfirmed") {
		return aicapability.ErrSharedPlatformSendStopped
	}
	return nil
}

func (s *PlatformChannels) BailianSellingPointsVerification(ctx context.Context, connection, mode, reference string, generationV2 bool) (BailianVerificationView, error) {
	if operation, _ := d.BailianSellingPointsProbe(mode); operation == "" || !credential.IsRegisteredConnection(connection) {
		return BailianVerificationView{}, d.ErrInvalid
	}
	if reference != "" {
		scope, ok := d.BailianVerificationReferenceScope(reference)
		if !ok {
			return BailianVerificationView{}, d.ErrInvalid
		}
		return s.sellingPointsVerificationView(ctx, connection, mode, scope, nil, generationV2)
	}
	target, err := s.bailianSellingPointsTarget(ctx, connection)
	if err != nil {
		return BailianVerificationView{}, err
	}
	scope := sellerVerificationScope(target, mode)
	if generationV2 && mode == d.BailianSellingPointsContentVerificationMode {
		previous, readErr := s.sellingPointsPreviousAttempt(ctx, target)
		if readErr != nil {
			return BailianVerificationView{}, readErr
		}
		if previous != nil {
			followUp := sellerVerificationVersionScope(target, aicapability.OperationProductContentDecision, d.BailianSellingPointsContentFollowUpVersion)
			if s.SharedBailianVerification == nil {
				scope = followUp
			} else if _, err := s.Reader.Current(ctx, followUp); err == nil {
				scope = followUp
			} else if !errors.Is(err, d.ErrNotFound) {
				return BailianVerificationView{}, err
			}
		}
	}
	return s.sellingPointsVerificationView(ctx, connection, mode, scope, &target, generationV2)
}

func (s *PlatformChannels) VerifyBailianSellingPoints(ctx context.Context, connection, actor, mode, reference string, credentialRevision int64, generationV2 bool, intent BailianVerificationIntent, authorize func(context.Context) bool) (BailianVerificationView, error) {
	operation, _ := d.BailianSellingPointsProbe(mode)
	if _, ok := d.BailianVerificationReferenceScope(reference); operation == "" || !ok {
		return BailianVerificationView{}, d.ErrInvalid
	}
	return s.verifyBailianModeAtReference(ctx, connection, actor, credentialRevision, mode, reference, generationV2, intent, authorize, nil)
}

func (s *PlatformChannels) sellingPointsVerificationView(ctx context.Context, connection, mode string, scope d.Scope, target *bailianVerificationTarget, generationV2 bool) (BailianVerificationView, error) {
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
		if s.SharedBailianVerification != nil && sharedBailianSlot(record) != 0 && record.SharedAttempt.Pending != nil {
			view.RecoveryAvailable = true
			view.VerificationRevision = revision.ID
		}
	}
	view.VerificationReference = scope.Capability
	if target == nil {
		current, targetErr := s.bailianSellingPointsTarget(ctx, connection)
		if targetErr != nil {
			return view, nil
		}
		target = &current
	}
	operation, version := d.BailianSellingPointsProbe(mode)
	quote := &BailianSellingPointsVerificationQuote{PriceID: target.priceID, PriceVersion: target.tariff.PriceVersion,
		MaximumOutputTokens: governed.BailianSellingPointsProbeOutputCap(operation), MaximumReferenceCostMicros: sellingPointsSampleCost(*target, operation)}
	if scope == sellerVerificationScope(*target, mode) {
		view.Quote = quote
	} else if generationV2 && mode == d.BailianSellingPointsContentVerificationMode &&
		scope == sellerVerificationVersionScope(*target, operation, d.BailianSellingPointsContentFollowUpVersion) {
		version = d.BailianSellingPointsContentFollowUpVersion
		previous, readErr := s.sellingPointsPreviousAttempt(ctx, *target)
		if readErr != nil && view.Status == "not-started" {
			return BailianVerificationView{}, readErr
		}
		if previous != nil && s.SharedBailianVerification == nil {
			quote.VerificationVersion = 2
			view.Quote, view.PreviousAttempt = quote, previous
		} else if view.Status == "not-started" {
			return BailianVerificationView{}, d.ErrConflict
		}
	} else {
		return view, nil
	}
	if record := revision.Payload.BailianVerification; view.Quote != nil && s.SharedBailianVerification != nil &&
		record != nil && sharedBailianSlot(record) == 1 && record.SharedAttempt.Pending == nil &&
		sharedBailianTargetMatches(record, *target) {
		view.Continuation = "normal"
		view.VerificationRevision = revision.ID
		view.Status = "checking"
	}
	if verifiedSellingPointsRevision(revision, *target, mode, operation, version) {
		view.Evidence = &BailianProductPlanningEvidence{Revision: revision.ID, ProbeVersion: version, SchemaSHA256: sellerVerificationSchemaDigest(operation)}
	}
	return view, nil
}

func matchesSellingPointsRevision(revision d.Revision, target bailianVerificationTarget, mode string, operation aicapability.Operation, version string) bool {
	record := revision.Payload.BailianVerification
	return revision.ID != "" && revision.Scope == sellerVerificationVersionScope(target, operation, version) &&
		record != nil && record.Mode == mode && record.ProbeVersion == version &&
		record.SchemaSHA256 == sellerVerificationSchemaDigest(operation) && record.ConnectionID == target.meta.ConnectionID &&
		record.CredentialReference == target.meta.Reference && record.EndpointDigest == target.meta.EndpointDigest &&
		record.Model == credential.BailianResponsesModel && record.PriceID == target.priceID && record.PriceVersion == target.tariff.PriceVersion
}

func verifiedSellingPointsRevision(revision d.Revision, target bailianVerificationTarget, mode string, operation aicapability.Operation, version string) bool {
	record := revision.Payload.BailianVerification
	return matchesSellingPointsRevision(revision, target, mode, operation, version) && record.Status == "verified" &&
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
	const planMode, contentMode = d.BailianSellingPointsPlanVerificationMode, d.BailianSellingPointsContentVerificationMode
	planOp, planVersion := d.BailianSellingPointsProbe(planMode)
	plan, err := s.Reader.Current(ctx, sellerVerificationScope(target, planMode))
	if err != nil || plan.ID != refs.PlanningRevision ||
		!verifiedSellingPointsRevision(plan, target, planMode, planOp, planVersion) {
		return ""
	}
	contentOp, contentVersion := d.BailianSellingPointsProbe(contentMode)
	for _, version := range []string{contentVersion, d.BailianSellingPointsContentFollowUpVersion} {
		content, readErr := s.Reader.Current(ctx, sellerVerificationVersionScope(target, contentOp, version))
		if readErr == nil && content.ID == refs.ContentRevision && verifiedSellingPointsRevision(content, target, contentMode, contentOp, version) {
			digest := sha256.Sum256([]byte(plan.ID + "\x00" + content.ID))
			return hex.EncodeToString(digest[:])
		}
	}
	return ""
}
