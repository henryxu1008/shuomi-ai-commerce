package temporal

import (
	"context"
	"errors"
	"reflect"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
)

// The additive set activity returns the same slot fact committed by the
// existing projection transaction. It does not create a second result owner.
func (a *Activities) PersistImageSetSlotResult(ctx context.Context, input PersistSlotResultV3ActivityInput) (imageagent.SlotProjection, error) {
	if err := a.PersistSlotResultV3(ctx, input); err != nil {
		return imageagent.SlotProjection{}, err
	}
	return a.readPersistedImageSetSlot(ctx, input)
}

func (a *Activities) readPersistedImageSetSlot(ctx context.Context, input PersistSlotResultV3ActivityInput) (imageagent.SlotProjection, error) {
	projection, err := a.repository.GetProjection(ctx, imageagent.RunScope{TenantID: input.Identity.TenantID, OwnerUserID: input.Identity.UserID, RunID: input.RunID})
	if err != nil {
		return imageagent.SlotProjection{}, err
	}
	if projection.Plan.Set == nil && projection.Plan.Artwork == nil || projection.Plan.Revision != input.PlanRevision {
		return imageagent.SlotProjection{}, imageagent.ErrRevisionConflict
	}
	for _, slot := range projection.Slots {
		if slot.Slot.ID == input.Result.Published.SlotID {
			return slot, nil
		}
	}
	return imageagent.SlotProjection{}, imageagent.ErrRevisionConflict
}

func (a *Activities) deriveImageSetSlotProjection(ctx context.Context, current imageagent.RunProjection, input PersistSlotResultV3ActivityInput, result imageagent.SlotProjection, verification *imageSetSlotVerification) (imageagent.SlotProjection, error) {
	if current.Run.ScopeProtocol != imageagent.OrganizationScopeProtocol || current.Plan.Set == nil && current.Plan.Artwork == nil || current.Plan.Revision != input.PlanRevision || current.Run.ActivePlanRevision != input.PlanRevision {
		return result, imageagent.ErrRevisionConflict
	}
	declared := findSlot(current.Plan, result.Slot.ID)
	if declared.ID == "" || input.AttemptKey != slotAttemptKey(input.PlanRevision, declared, input.Result.Published.Attempt) {
		return result, imageagent.ErrRevisionConflict
	}
	execution := slotExecutionInputV3(ExecuteSlotV3ActivityInput{RunID: input.RunID, Identity: input.Identity, PlanRevision: input.PlanRevision, Slot: declared, Attempt: input.Result.Published.Attempt, IdempotencyKey: input.AttemptKey, TargetPlatform: current.Run.TargetPlatform, ImageSet: current.Plan.Set, Artwork: imageagent.CloneArtworkPlan(current.Plan.Artwork), AssetCatalog: current.AssetCatalog})
	reservation := slotEffectReservationV3(execution)
	effect, effectErr := a.slotEffectsV3.GetSlotExternalEffectV3(ctx, reservation.Identity)
	if effectErr != nil && !errors.Is(effectErr, imageagent.ErrRunNotFound) {
		return result, effectErr
	}
	if effectErr == nil && (validatePersistedSlotEffectV3(effect) != nil || effect.InputFingerprint != reservation.InputFingerprint || effect.IdempotencyKey != reservation.IdempotencyKey) {
		return result, imageagent.ErrRevisionConflict
	}
	if result.Slot.Status == imageagent.SlotStatusBlocked && input.Result.EffectPhase == imageagent.SlotEffectV3ProviderNotDispatched && effectErr == nil && effect.Phase != imageagent.SlotEffectV3ProviderNotDispatched {
		result.ErrorCode = imageSetExistingEffectBlockCode(effect)
	}
	facts, ok := a.repository.(imageagent.GenerationFactRepository)
	if !ok {
		return result, imageagent.ErrValidation
	}
	fact, err := facts.ReadGenerationFact(ctx, reservation.Identity)
	if errors.Is(err, imageagent.ErrRunNotFound) {
		// A saved cancellation fences new claims under the repository's Run
		// lock. An existing claim still owns the original outcome.
		cancelledWithoutClaim := verification != nil && verification.closeUnclaimedAfterCancellation &&
			current.StopsOwnProductImageDispatch(input.PlanRevision) && errors.Is(effectErr, imageagent.ErrRunNotFound)
		knownPreDispatch := input.Result.EffectPhase == imageagent.SlotEffectV3ProviderNotDispatched &&
			terminalEffectPhaseForErrorCode(result.ErrorCode) == imageagent.SlotEffectV3ProviderNotDispatched &&
			(errors.Is(effectErr, imageagent.ErrRunNotFound) || effect.Phase == imageagent.SlotEffectV3ProviderNotDispatched)
		if result.Slot.Status == imageagent.SlotStatusBlocked && (knownPreDispatch || cancelledWithoutClaim) {
			if !knownPreDispatch {
				result.ErrorCode = imageagent.SlotProviderNotDispatchedCode
			}
			result.Attempt = 0
			result.Closure = &imageagent.ImageSlotClosure{UnitVersion: "ai-micropoint-v1", Kind: "not_dispatched"}
			return result, nil
		}
		if result.Slot.Status == imageagent.SlotStatusAccepted {
			return result, imageagent.ErrRevisionConflict
		}
		return result, nil
	}
	if err != nil {
		return result, err
	}
	if current.Plan.Artwork != nil {
		if _, err := imageagent.NewArtworkProvenance(execution, fact); err != nil || fact.Intent.MemberID != input.Identity.MemberID {
			return result, imageagent.ErrRevisionConflict
		}
	} else {
		digest, err := imageagent.ImageSlotGenerationInputDigest(execution)
		if err != nil || fact.Validate() != nil || fact.Intent.Identity != reservation.Identity || fact.Intent.MemberID != input.Identity.MemberID || fact.Intent.CatalogHash != current.AssetCatalog.Manifest.Hash || fact.Intent.InputProtocol != imageagent.ImageSetSchema || fact.Intent.InputDigest != digest || fact.Intent.SourceDigest != imageagent.ImageSourceBundleDigest(declared.Recipe.References) || fact.Intent.PromptVersion != declared.Recipe.PromptVersion || !declared.Recipe.Quote.MatchesGenerationIntent(fact.Intent) {
			return result, imageagent.ErrRevisionConflict
		}
	}
	closure, err := imageagent.ImageGenerationClosure(fact)
	if err != nil {
		if errors.Is(err, imageagent.ErrCommandBlocked) && result.Slot.Status != imageagent.SlotStatusAccepted {
			if result.ErrorCode == imageagent.StorageLimitExceededCode {
				result.ErrorCode = imageagent.SlotProviderOutcomeUnknownCode
			}
			return result, nil
		}
		return result, err
	}
	if result.Slot.Status != imageagent.SlotStatusAccepted {
		// A late pre-dispatch denial cannot replace an already materialized
		// success. Revalidate its original fact and artifact through this owner.
		if input.Result.EffectPhase == imageagent.SlotEffectV3ProviderNotDispatched && effectErr == nil && effect.Phase == imageagent.SlotEffectV3PublicationComplete {
			for _, existing := range current.Slots {
				if existing.Slot.ID != result.Slot.ID || existing.Attempt != input.Result.Published.Attempt || existing.Slot.Status != imageagent.SlotStatusAccepted {
					continue
				}
				accepted := input
				accepted.Result = SlotWorkflowV3Result{Published: effect.Published, Status: imageagent.SlotStatusAccepted, EffectPhase: effect.Phase}
				verified, verifyErr := a.deriveImageSetSlotProjection(ctx, current, accepted, existing, verification)
				if verifyErr != nil || !reflect.DeepEqual(existing, verified) {
					return result, imageagent.ErrRevisionConflict
				}
				return existing, nil
			}
		}
		invalidOutput := fact.State == imageagent.GenerationSucceeded && (fact.Success.ResultUnavailable == "invalid_result" || fact.ProviderOutputInvalid)
		if fact.State == imageagent.GenerationSucceeded && !invalidOutput {
			invalidOutput = hasClosedInvalidImageSetOutput(current, execution, closure)
			canReadOutput := a.generationOutputRecovery != nil
			if verification != nil {
				canReadOutput = verification.canReadOutput
			}
			if !invalidOutput && canReadOutput && effectErr == nil {
				switch effect.Phase {
				case imageagent.SlotEffectV3ProviderClaimed, imageagent.SlotEffectV3ProviderUnknown, imageagent.SlotEffectV3StagingUnknown, imageagent.SlotEffectV3RecoveryBlocked:
					if verification == nil {
						if err := a.validateOrganizationCatalog(ctx, input.Identity, input.RunID, current.AssetCatalog); err != nil {
							return result, err
						}
						_, outputErr := a.generationOutputRecovery(ctx, execution, fact)
						invalidOutput = errors.Is(outputErr, imageagent.ErrInvalidGeneratedOutput)
					} else {
						status, err := verification.resolve(ctx, imageSetProofOutput, input, execution, fact, effect)
						if err != nil {
							return result, err
						}
						invalidOutput = status == imageSetProofInvalidOutput
					}
				}
			}
		}
		if fact.State == imageagent.GenerationNoEffect || fact.State == imageagent.GenerationSupplierFailed || invalidOutput {
			if fact.Intent.UsesProviderUsage() {
				// Close the original capacity reservation before removing the recovery entry.
				if verification == nil && a.generationRecovery != nil {
					if _, err := a.generationRecovery.ReconcileExistingGeneration(ctx, reservation.Identity); err != nil {
						return result, err
					}
				}
				if verification != nil && verification.canCloseCapacity {
					status, err := verification.resolve(ctx, imageSetProofCapacity, input, execution, fact, effect)
					if err != nil {
						return result, err
					}
					if status != imageSetProofCapacityClosed {
						result.ErrorCode = imageagent.SlotRecoveryBlockedCode
						return result, nil
					}
				}
			}
			result.Closure = closure
			if fact.State == imageagent.GenerationNoEffect {
				switch {
				case fact.NoEffectReason == imageagent.SlotPointsInsufficientCode && (fact.Settlement.State == "no_reservation" || fact.Intent.UsesDirectSettlement() && fact.Settlement.State == "no_charge"):
					result.ErrorCode = imageagent.SlotPointsInsufficientCode
				case result.ErrorCode != imageagent.StorageLimitExceededCode:
					result.ErrorCode = imageagent.SlotProviderNotDispatchedCode
				}
			}
			if fact.State == imageagent.GenerationSucceeded {
				result.ErrorCode = imageagent.InvalidGeneratedOutputCode
			}
			if fact.State == imageagent.GenerationSupplierFailed {
				result.ErrorCode = imageagent.ImageProviderFailedCode
			}
		}
		return result, nil
	}
	if fact.State != imageagent.GenerationSucceeded || effectErr != nil || effect.Phase != imageagent.SlotEffectV3PublicationComplete || !reflect.DeepEqual(effect.Published, input.Result.Published) || len(result.Candidates) != 1 {
		return result, imageagent.ErrRevisionConflict
	}
	candidate := &result.Candidates[0]
	if current.Plan.Artwork != nil {
		provenance, err := imageagent.NewArtworkProvenance(execution, fact)
		if err != nil || candidate.SourceAssetID != "" || !reflect.DeepEqual(candidate.Artwork, &provenance) || !reflect.DeepEqual(candidate.Operations, []string{"generate_artwork"}) || candidate.Width != 1024 || candidate.Height != 1024 {
			return result, imageagent.ErrRevisionConflict
		}
	} else if candidate.SourceAssetID != declared.SourceAssetIDs[0] || candidate.Width != 1024 || candidate.Height != 1024 || !reflect.DeepEqual(candidate.Operations, []string{"render_source_edit"}) {
		return result, imageagent.ErrRevisionConflict
	}
	result.Closure = closure
	candidate.GenerationProof = closure.CandidateProof()
	return result, nil
}

func imageSetExistingEffectBlockCode(effect imageagent.SlotEffectV3Attempt) string {
	if policy, err := imageagent.SlotEffectV3BlockedPolicyFor(effect.Phase, effect.BlockedCode); err == nil {
		return policy.Code
	}
	switch effect.Phase {
	case imageagent.SlotEffectV3ProviderClaimed:
		return imageagent.SlotProviderOutcomeUnknownCode
	case imageagent.SlotEffectV3StagingPrepared, imageagent.SlotEffectV3ArtifactStaged:
		return imageagent.SlotStagingOutcomeUnknownCode
	case imageagent.SlotEffectV3PublicationClaimed, imageagent.SlotEffectV3PublicationComplete:
		return imageagent.SlotPublicationOutcomeUnknownCode
	default:
		return imageagent.SlotRecoveryBlockedCode
	}
}

// The already-committed closure is the output decision. Its economic identity
// is always re-derived from the original settled generation fact.
func hasClosedInvalidImageSetOutput(current imageagent.RunProjection, input imageagent.SlotExecutionInput, closure *imageagent.ImageSlotClosure) bool {
	if current.Plan.Set == nil && current.Plan.Artwork == nil || current.Plan.Revision != input.PlanRevision || current.Run.ActivePlanRevision != input.PlanRevision {
		return false
	}
	for _, slot := range current.Slots {
		if slot.Slot.ID == input.Slot.ID && slot.Attempt == input.Attempt && slot.Slot.Status == imageagent.SlotStatusBlocked && slot.ErrorCode == imageagent.InvalidGeneratedOutputCode && reflect.DeepEqual(slot.Closure, closure) {
			return true
		}
	}
	return false
}
