package assetpublication

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	productasset "github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"reflect"
)

type ImageGenerationFactReader interface {
	ReadGenerationFact(context.Context, imageagent.SlotExternalEffectIdentity) (imageagent.GenerationFact, error)
}
type ImageMaterializationReader interface {
	GetSlotExternalEffectV3(context.Context, imageagent.SlotExternalEffectIdentity) (imageagent.SlotEffectV3Attempt, error)
}

type ImageSetCandidateReader struct {
	methods          imageagent.ImageMethodSelectionContext
	projections      ProjectionSource
	generations      ImageGenerationFactReader
	materializations ImageMaterializationReader
	publicURLs       imageagent.DurableAssetPublicURLResolver
	trialURLs        *imageagent.IsolatedTrialGeneratedURLPolicy
}

func (r *ImageSetCandidateReader) WithImageMethods(methods imageagent.ImageMethodSelectionContext) *ImageSetCandidateReader {
	r.methods = methods
	return r
}

func (r *ImageSetCandidateReader) AcquireImageSetSelection(ctx context.Context, source productasset.SourceSelection, input productasset.ImageSetCommand) (func(), error) {
	var uses []imageagent.ImageMethodUse
	for _, choice := range input.Choices {
		if choice.Kind != "generated" {
			continue
		}
		p, err := r.readApprovingLineage(ctx, source, input.ApprovingResult, choice)
		if err != nil {
			return nil, err
		}
		method := p.Plan.Set.Method
		if method == nil {
			continue
		}
		identity := imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, RunID: p.Run.ID, TenantID: source.TenantID, UserID: source.ActorID, MemberID: source.MemberID, BusinessTaskID: source.ItemID}
		uses = append(uses, imageagent.ImageMethodUse{Identity: identity, Binding: *method})
	}
	if len(uses) == 0 {
		return func() {}, nil
	}
	if r.methods == nil {
		return nil, imageagent.ErrCommandBlocked
	}
	return r.methods.AcquireImageMethods(ctx, uses)
}

func NewImageSetCandidateReader(projections ProjectionSource, generations ImageGenerationFactReader, materializations ImageMaterializationReader, publicURLs imageagent.DurableAssetPublicURLResolver, trial ...*imageagent.IsolatedTrialGeneratedURLPolicy) (*ImageSetCandidateReader, error) {
	if nilValue(projections) || nilValue(generations) || nilValue(materializations) || nilValue(publicURLs) || len(trial) > 1 {
		return nil, imageagent.ErrValidation
	}
	reader := &ImageSetCandidateReader{projections: projections, generations: generations, materializations: materializations, publicURLs: publicURLs}
	if len(trial) == 1 {
		reader.trialURLs = trial[0]
	}
	return reader, nil
}

func (r *ImageSetCandidateReader) ReadImageSetCandidate(ctx context.Context, source productasset.SourceSelection, approving productasset.ImageSetResultBinding, choice productasset.ImageSetChoice) (productasset.ImageSetCandidate, error) {
	bad := func() (productasset.ImageSetCandidate, error) {
		return productasset.ImageSetCandidate{}, imageagent.ErrRevisionConflict
	}
	if r == nil || ctx == nil || choice.Kind != "generated" || choice.PlanRevision <= 0 || choice.Attempt <= 0 || !canonical(choice.RunID) || !canonical(choice.SlotID) || !canonical(choice.AssetID) || !canonical(source.TenantID) || !canonical(source.ActorID) || !canonical(source.MemberID) {
		return bad()
	}
	projection, err := r.readApprovingLineage(ctx, source, approving, choice)
	if err != nil {
		return productasset.ImageSetCandidate{}, err
	}
	run := projection.Run
	if run.ID != choice.RunID || run.TenantID != source.TenantID || run.UserID != source.ActorID || run.MemberID != source.MemberID || run.TargetPlatform != source.TargetPlatform || run.BusinessTaskID != source.ItemID || run.ActivePlanRevision != choice.PlanRevision || projection.Plan.Revision != choice.PlanRevision || imageagent.ValidateImageSetAdmission(run, projection.Plan) != nil {
		return bad()
	}
	bound := projection.Plan.Set.Source
	if string(bound.ContextKind) != source.ContextKind || bound.ProductID != source.ProductKey || bound.OperationID != source.ItemID || bound.OriginalPublicationID != source.OriginalPublicationID || bound.OriginalVersion != source.OriginalSnapshotVersion || bound.EffectiveVersion != source.EffectiveCatalogVersion || bound.ApplyReceiptID != source.ApplyReceiptID || bound.CatalogHash != projection.AssetCatalog.Manifest.Hash || projection.AssetCatalog.ProductContext.ProductID != source.ProductKey {
		return bad()
	}
	digest, err := imageagent.ImageSetCandidateResultDigest(projection)
	if err != nil || digest != choice.ResultDigest {
		return bad()
	}
	execution, err := imageagent.ImageSetSlotExecutionInput(projection, choice.SlotID, choice.Attempt)
	if err != nil {
		return bad()
	}
	identity := imageagent.SlotExternalEffectIdentity{RunScope: imageagent.ScopeForRun(run), PlanRevision: choice.PlanRevision, SlotID: choice.SlotID, Attempt: choice.Attempt}
	fact, err := r.generations.ReadGenerationFact(ctx, identity)
	if err != nil {
		return productasset.ImageSetCandidate{}, err
	}
	inputDigest, err := imageagent.ImageSlotGenerationInputDigest(execution)
	if err != nil || fact.Validate() != nil || fact.State != imageagent.GenerationSucceeded || fact.ProviderOutputInvalid || fact.Success.ResultUnavailable != "" || fact.Intent.Identity != identity || fact.Intent.MemberID != source.MemberID || fact.Intent.CatalogHash != bound.CatalogHash || fact.Intent.InputProtocol != imageagent.ImageSetSchema || fact.Intent.InputDigest != inputDigest || fact.Intent.SourceDigest != imageagent.ImageSourceBundleDigest(execution.Slot.Recipe.References) || fact.Intent.PromptVersion != execution.Slot.Recipe.PromptVersion || !execution.Slot.Recipe.Quote.MatchesGenerationIntent(fact.Intent) {
		return bad()
	}
	closure, err := imageagent.ImageGenerationClosure(fact)
	if err != nil {
		return bad()
	}
	effect, err := r.materializations.GetSlotExternalEffectV3(ctx, identity)
	if err != nil {
		return productasset.ImageSetCandidate{}, err
	}
	if effect.Identity != identity || effect.Phase != imageagent.SlotEffectV3PublicationComplete || effect.InputFingerprint != imageagent.SlotExecutionFingerprint(execution) || effect.IdempotencyKey != execution.IdempotencyKey || imageagent.ValidateSlotEffectV3Completion(effect.Published, effect.FinalManifest, effect.ResultFingerprint) != nil || len(effect.Published.Candidates) != 1 || len(effect.FinalManifest.Assets) != 1 {
		return bad()
	}
	for _, slot := range projection.Slots {
		if slot.Slot.ID != choice.SlotID {
			continue
		}
		if slot.Slot.Status != imageagent.SlotStatusAccepted || slot.Attempt != choice.Attempt || len(slot.Candidates) != 1 || !reflect.DeepEqual(slot.Closure, closure) {
			return bad()
		}
		candidate := slot.Candidates[0]
		proof := closure.CandidateProof()
		if proof == nil || candidate.AssetID != choice.AssetID || candidate.SourceAssetID != execution.Slot.SourceAssetIDs[0] || candidate.Width != 1024 || candidate.Height != 1024 || !reflect.DeepEqual(candidate.Operations, []string{"render_source_edit"}) || !reflect.DeepEqual(candidate.GenerationProof, proof) {
			return bad()
		}
		published, err := imageagent.NewSlotEffectV3PublishedResult(imageagent.SlotExecutionResult{SlotID: choice.SlotID, Attempt: choice.Attempt, Candidates: []imageagent.AssetCandidate{candidate}})
		if err != nil || !reflect.DeepEqual(published, effect.Published) || imageagent.ValidatePublishedAssetRefForSlot(execution, effect.FinalManifest.Assets[0], 0) != nil {
			return bad()
		}
		// Flare's immutable bundle is keyed by the original response digest.
		// URL-based results retain the request ID used to publish the artifact.
		expectedReceipt := fact.Success.RequestID
		if fact.Success.ResultLocatorKind == "artifact_bundle" {
			expectedReceipt = fact.Success.ResultDigest
		}
		if effect.FinalManifest.Assets[0].ProviderReceiptID != expectedReceipt {
			return bad()
		}
		url, err := imageagent.ResolvePublishedAssetURL(execution, candidate.DurableAsset, 0, r.publicURLs, r.trialURLs)
		if err != nil {
			return productasset.ImageSetCandidate{}, err
		}
		role, err := approvedRole(execution.Slot.Role)
		if err != nil {
			return bad()
		}
		asset := productasset.ApprovedAsset{ID: candidate.AssetID, RunID: choice.RunID, PlanRevision: choice.PlanRevision, SlotID: choice.SlotID, Attempt: choice.Attempt, Role: role, URL: url, SourceAssetID: candidate.SourceAssetID, Width: candidate.Width, Height: candidate.Height, Operations: append([]string(nil), candidate.Operations...), GenerationEvidence: &productasset.GenerationEvidence{IntentID: fact.IntentID, Fingerprint: fact.Fingerprint, SettlementProofDigest: proof.SettlementProofDigest, ProviderUsageProofDigest: proof.ProviderUsageProofDigest, ArtifactHash: candidate.DurableAsset.SHA256}}
		if position := execution.Slot.Recipe.Placement; position.Color != "" {
			asset.Presentation = &productasset.ImagePresentation{Group: position.Group, Order: position.Order, Color: position.Color}
		}
		return productasset.ImageSetCandidate{Asset: asset, Result: productasset.ImageSetResultBinding{RunID: choice.RunID, PlanRevision: choice.PlanRevision, ResultDigest: digest}}, nil
	}
	return bad()
}

func (r *ImageSetCandidateReader) readApprovingLineage(ctx context.Context, source productasset.SourceSelection, approving productasset.ImageSetResultBinding, choice productasset.ImageSetChoice) (imageagent.RunProjection, error) {
	bad := func() (imageagent.RunProjection, error) {
		return imageagent.RunProjection{}, imageagent.ErrRevisionConflict
	}
	if !agentconfig.UUID(approving.RunID) || approving.PlanRevision <= 0 || !agentconfig.ImageDigest(approving.ResultDigest) {
		return bad()
	}
	current, err := r.projections.GetProjection(ctx, imageagent.RunScope{TenantID: source.TenantID, OwnerUserID: source.ActorID, RunID: approving.RunID})
	if err != nil {
		return imageagent.RunProjection{}, err
	}
	if current.Plan.Set == nil || current.Run.Status != imageagent.RunStatusAwaitingFinalApproval || current.Run.ID != approving.RunID || current.Plan.Revision != approving.PlanRevision || current.ResultDigest != approving.ResultDigest {
		return bad()
	}
	digest, err := imageagent.ImageSetCandidateResultDigest(current)
	if err != nil || digest != approving.ResultDigest {
		return bad()
	}
	origin := *current.Plan.Set
	visited := map[string]bool{}
	for {
		if err := ctx.Err(); err != nil {
			return imageagent.RunProjection{}, err
		}
		run, plan := current.Run, current.Plan
		if visited[run.ID] || plan.Set == nil || run.TenantID != source.TenantID || run.UserID != source.ActorID || run.MemberID != source.MemberID || run.BusinessTaskID != source.ItemID || run.TargetPlatform != source.TargetPlatform || run.ActivePlanRevision != plan.Revision || imageagent.ValidateImageSetAdmission(run, plan) != nil || !imageagent.SameImageSetRegenerationContext(origin.Source, plan.Set.Source, origin.Target, plan.Set.Target) {
			return bad()
		}
		visited[run.ID] = true
		if g := plan.Set.Gallery; g != nil {
			if g.Redo != nil || run.ID != approving.RunID {
				return bad()
			}
			parent := current
			if g.Preview != nil && g.Preview.SlotID == choice.SlotID {
				first, e := r.projections.GetProjection(ctx, imageagent.RunScope{TenantID: source.TenantID, OwnerUserID: source.ActorID, RunID: g.Preview.RunID})
				if e != nil {
					return imageagent.RunProjection{}, e
				}
				if !imageagent.GalleryFirstMatches(current, first) {
					return bad()
				}
				parent = first
			}
			if choice.RunID == parent.Run.ID {
				return parent, nil
			}
			if !agentconfig.UUID(choice.RunID) {
				return bad()
			}
			alternative, e := r.projections.GetProjection(ctx, imageagent.RunScope{TenantID: source.TenantID, OwnerUserID: source.ActorID, RunID: choice.RunID})
			if e != nil {
				return imageagent.RunProjection{}, e
			}
			if alternative.Run.ID != choice.RunID || !imageagent.GalleryAlternativeMatches(parent, alternative, choice.SlotID) {
				return bad()
			}
			return alternative, nil
		}
		if run.ID == choice.RunID {
			return current, nil
		}
		edge := plan.Set.Regeneration
		if edge == nil {
			return bad()
		}
		parent, err := r.projections.GetProjection(ctx, imageagent.RunScope{TenantID: source.TenantID, OwnerUserID: source.ActorID, RunID: edge.RunID})
		if err != nil {
			return imageagent.RunProjection{}, err
		}
		closed, err := imageagent.ImageSetClosedEffectsDigest(parent.Plan, parent.Slots, parent.RecoverableEffects)
		if err != nil || parent.Run.ID != edge.RunID || !imageagent.ImageSetClosedRunStatus(parent.Run.Status) || closed != edge.ClosedEffectsDigest || edge.ResultDigest != "" && edge.ResultDigest != closed {
			return bad()
		}
		current = parent
	}
}

var _ productasset.ImageCandidateSelectionReader = (*ImageSetCandidateReader)(nil)
