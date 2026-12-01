package temporal

import (
	"context"
	"errors"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
)

type imageSetProofKind string
type imageSetProofStatus string

const (
	imageSetProofOutput   imageSetProofKind = "output"
	imageSetProofCapacity imageSetProofKind = "capacity"

	imageSetProofValidOutput    imageSetProofStatus = "valid_output"
	imageSetProofInvalidOutput  imageSetProofStatus = "invalid_output"
	imageSetProofUnavailable    imageSetProofStatus = "unavailable"
	imageSetProofCapacityClosed imageSetProofStatus = "capacity_closed"
)

var errImageSetProofRequired = errors.New("image set slot needs original effect verification")

type imageSetSlotProof struct {
	Kind        imageSetProofKind
	Fingerprint string
	Status      imageSetProofStatus
}

type localImageSetSlotInput struct {
	Slot                            PersistSlotResultV3ActivityInput
	Proofs                          []imageSetSlotProof
	VerificationFinished            bool
	CloseUnclaimedAfterCancellation bool
}

type localImageSetSlotResult struct {
	Slot       imageagent.SlotProjection
	NeedsProof bool
}

type imageSetSlotVerification struct {
	canReadOutput                   bool
	canCloseCapacity                bool
	verifyOnly                      bool
	closeUnclaimedAfterCancellation bool
	resolve                         func(context.Context, imageSetProofKind, PersistSlotResultV3ActivityInput, imageagent.SlotExecutionInput, imageagent.GenerationFact, imageagent.SlotEffectV3Attempt) (imageSetProofStatus, error)
}

type localImageSetSlotProjection struct {
	activities       *Activities
	canReadOutput    bool
	canCloseCapacity bool
}

func (p localImageSetSlotProjection) persist(ctx context.Context, input localImageSetSlotInput) (localImageSetSlotResult, error) {
	verification := imageSetSlotVerification{
		canReadOutput: p.canReadOutput, canCloseCapacity: p.canCloseCapacity,
		closeUnclaimedAfterCancellation: input.CloseUnclaimedAfterCancellation,
		resolve: func(_ context.Context, kind imageSetProofKind, _ PersistSlotResultV3ActivityInput, _ imageagent.SlotExecutionInput, fact imageagent.GenerationFact, effect imageagent.SlotEffectV3Attempt) (imageSetProofStatus, error) {
			fingerprint, err := imageSetVerificationFingerprint(kind, fact, effect)
			if err != nil {
				return "", err
			}
			for _, proof := range input.Proofs {
				if proof.Kind == kind && proof.Fingerprint == fingerprint {
					return proof.Status, nil
				}
			}
			if input.VerificationFinished {
				return imageSetProofUnavailable, nil
			}
			return "", errImageSetProofRequired
		},
	}
	err := p.activities.persistSlotResultV3(ctx, input.Slot, &verification)
	if errors.Is(err, errImageSetProofRequired) {
		return localImageSetSlotResult{NeedsProof: true}, nil
	}
	if err != nil {
		return localImageSetSlotResult{}, err
	}
	slot, err := p.activities.readPersistedImageSetSlot(ctx, input.Slot)
	return localImageSetSlotResult{Slot: slot}, err
}

func (a *Activities) verifyImageSetSlotProof(ctx context.Context, input PersistSlotResultV3ActivityInput) ([]imageSetSlotProof, error) {
	var proofs []imageSetSlotProof
	verification := imageSetSlotVerification{
		canReadOutput: a.generationOutputRecovery != nil, canCloseCapacity: a.generationRecovery != nil, verifyOnly: true,
		resolve: func(ctx context.Context, kind imageSetProofKind, input PersistSlotResultV3ActivityInput, execution imageagent.SlotExecutionInput, fact imageagent.GenerationFact, effect imageagent.SlotEffectV3Attempt) (imageSetProofStatus, error) {
			fingerprint, err := imageSetVerificationFingerprint(kind, fact, effect)
			if err != nil {
				return "", err
			}
			var status imageSetProofStatus
			switch kind {
			case imageSetProofOutput:
				if err := a.validateOrganizationCatalog(ctx, input.Identity, input.RunID, execution.AssetCatalog); err != nil {
					return "", err
				}
				_, err := a.generationOutputRecovery(ctx, execution, fact)
				switch {
				case errors.Is(err, imageagent.ErrInvalidGeneratedOutput):
					status = imageSetProofInvalidOutput
				case err != nil:
					status = imageSetProofUnavailable
				default:
					status = imageSetProofValidOutput
				}
			case imageSetProofCapacity:
				status, err = a.verifyImageSetCapacityClosure(ctx, fact)
				if err != nil {
					return "", err
				}
			}
			proofs = append(proofs, imageSetSlotProof{Kind: kind, Fingerprint: fingerprint, Status: status})
			return status, nil
		},
	}
	if err := a.persistSlotResultV3(ctx, input, &verification); err != nil {
		return nil, err
	}
	return proofs, nil
}

func imageSetVerificationFingerprint(kind imageSetProofKind, fact imageagent.GenerationFact, effect imageagent.SlotEffectV3Attempt) (string, error) {
	return updateFingerprint("image_set_slot_verification", struct {
		Kind     imageSetProofKind
		IntentID string
		Proof    string
		Effect   imageagent.SlotEffectV3Attempt
	}{kind, fact.IntentID, fact.TerminalProofDigest(), effect})
}

func (a *Activities) verifyImageSetCapacityClosure(ctx context.Context, expected imageagent.GenerationFact) (imageSetProofStatus, error) {
	facts, ok := a.repository.(imageagent.GenerationFactRepository)
	if !ok {
		return "", imageagent.ErrValidation
	}
	current, err := facts.ReadGenerationFact(ctx, expected.Intent.Identity)
	if errors.Is(err, imageagent.ErrRunNotFound) {
		return imageSetProofUnavailable, nil
	}
	if err != nil {
		return "", err
	}
	if current.Validate() != nil || current.IntentID != expected.IntentID ||
		current.TerminalProofDigest() == "" || current.TerminalProofDigest() != expected.TerminalProofDigest() {
		return imageSetProofUnavailable, nil
	}
	// A successful reconciliation without an eligible closure does not prove
	// that the original capacity is free.
	if current.State != imageagent.GenerationNoEffect && current.State != imageagent.GenerationSupplierFailed &&
		!(current.State == imageagent.GenerationSucceeded && (current.ProviderOutputInvalid || current.Success.ResultUnavailable == "invalid_result")) {
		return imageSetProofUnavailable, nil
	}
	state, err := a.generationRecovery.ReconcileExistingGeneration(ctx, current.Intent.Identity)
	if err != nil {
		return "", err
	}
	if state != current.State {
		return imageSetProofUnavailable, nil
	}
	return imageSetProofCapacityClosed, nil
}
