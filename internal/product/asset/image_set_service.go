package asset

import (
	"context"
	"errors"
	"fmt"
	"time"
)

type ImageSetChoice struct {
	ManualMedia       *ManualImageReference   `json:"manual_media,omitempty"`
	GenericHead       *ImageInventoryHead     `json:"generic_head,omitempty"`
	Kind              string                  `json:"kind"`
	SourceID          string                  `json:"source_id,omitempty"`
	ApprovalActionID  string                  `json:"approval_action_id,omitempty"`
	AssetID           string                  `json:"asset_id,omitempty"`
	RunID             string                  `json:"run_id,omitempty"`
	PlanRevision      int64                   `json:"plan_revision,omitempty"`
	SlotID            string                  `json:"slot_id,omitempty"`
	Attempt           int                     `json:"attempt,omitempty"`
	ResultDigest      string                  `json:"result_digest,omitempty"`
	Presentation      ImagePresentation       `json:"presentation"`
	OfficialPlacement *ImageOfficialPlacement `json:"official_placement,omitempty"`
}

type ManualImageReference struct {
	Hash  string `json:"hash"`
	Bytes int64  `json:"bytes"`
}

func (m ManualImageReference) Valid() bool {
	return imageSetDigest(m.Hash) && m.Bytes > 0 && m.Bytes <= 3<<20
}

type ManualImageReader interface {
	ReadManualImage(context.Context, ManualImageReference) (SourceImage, error)
}

type ImageSetCommand struct {
	PolicyAdoption       *ImageSetPolicyProvenance `json:"policy_adoption,omitempty"`
	ApprovingResult      ImageSetResultBinding     `json:"approving_result"`
	ActionID             string                    `json:"action_id"`
	Source               SourceSelectionRequest    `json:"source"`
	Target               *ImageSetTarget           `json:"target,omitempty"`
	ExpectedHead         ImageInventoryHead        `json:"expected_head"`
	Choices              []ImageSetChoice          `json:"choices"`
	SelectionDigest      string                    `json:"selection_digest"`
	ReplacedColorAssetID string                    `json:"replaced_color_asset_id,omitempty"`
}

type ImageSetCandidate struct {
	Asset  ApprovedAsset
	Result ImageSetResultBinding
}
type ImageCandidateSelectionReader interface {
	ReadImageSetCandidate(context.Context, SourceSelection, ImageSetResultBinding, ImageSetChoice) (ImageSetCandidate, error)
}

// Implemented by the current generated-candidate adapter. The caller retains
// the availability fence until the original Asset transaction returns.
type ImageSelectionUseGuard interface {
	AcquireImageSetSelection(context.Context, SourceSelection, ImageSetCommand) (func(), error)
}

type ImageSetTargetResolution struct {
	Target            *ImageSetTarget
	RequirementDigest string
	Placements        []*ImageOfficialPlacement
}
type ImageSetTargetResolver interface {
	ResolveImageSetTarget(context.Context, SourceSelection, *ImageSetTarget, []ApprovedAsset) (ImageSetTargetResolution, error)
}

type ImageSetPreview struct {
	Digest string             `json:"digest"`
	Head   ImageInventoryHead `json:"head"`
	Assets []ApprovedAsset    `json:"assets"`
}

type ImageSetService struct {
	executionPolicy ImageSetMutationAdmission
	previewCapacity func(context.Context) (func(), error)
	manual          ManualImageReader
	sources         SourceSelectionReader
	repository      Repository
	inventories     ImageSetInventoryReader
	approvals       ApprovalCommitReader
	candidates      ImageCandidateSelectionReader
	targets         ImageSetTargetResolver
}

func NewImageSetService(sources SourceSelectionReader, repository Repository, inventories ImageSetInventoryReader, approvals ApprovalCommitReader, candidates ImageCandidateSelectionReader, targets ImageSetTargetResolver) (*ImageSetService, error) {
	if sources == nil || repository == nil || inventories == nil || approvals == nil || candidates == nil || targets == nil {
		return nil, ErrRepositoryUnavailable
	}
	return &ImageSetService{sources: sources, repository: repository, inventories: inventories, approvals: approvals, candidates: candidates, targets: targets}, nil
}

func (s *ImageSetService) WithManualImages(reader ManualImageReader) *ImageSetService {
	s.manual = reader
	return s
}

// WithPreviewCapacity admits a new preview after the existing receipt lookup.
// A caller that already reserved capacity should not install a second gate.
func (s *ImageSetService) WithPreviewCapacity(acquire func(context.Context) (func(), error)) {
	s.previewCapacity = acquire
}

func (s *ImageSetService) Preview(ctx context.Context, input ImageSetCommand) (ImageSetPreview, error) {
	commit, _, err := s.prepare(ctx, input, false, nil)
	if err != nil {
		return ImageSetPreview{}, err
	}
	return ImageSetPreview{Digest: commit.ImageSet.Digest, Head: commit.ImageSet.ExpectedHead, Assets: commit.Assets}, nil
}

func (s *ImageSetService) Select(ctx context.Context, input ImageSetCommand) (ApprovalReceipt, error) {
	if ctx == nil || !imageSetDigest(input.SelectionDigest) {
		return ApprovalReceipt{}, ErrInvalidApproval
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	release := func() {}
	defer func() { release() }()
	commit, replay, err := s.prepare(ctx, input, true, func(held func()) { release = held })
	if err != nil {
		return ApprovalReceipt{}, err
	}
	if commit.ImageSet.Digest != input.SelectionDigest {
		return ApprovalReceipt{}, ErrApprovalConflict
	}
	if replay {
		receipt := ApprovalReceipt{ActionID: commit.ActionID, AssetIDs: make([]string, len(commit.Assets))}
		for i, approved := range commit.Assets {
			receipt.AssetIDs[i] = approved.ID
		}
		return receipt, nil
	}
	return s.repository.CommitApproval(ctx, commit)
}

// ImageSetRequestDigest binds the original ordered command independently of
// its computed selection digest, including an exact approving Run/result.
func ImageSetRequestDigest(input ImageSetCommand) string {
	input.SelectionDigest = ""
	return approvalDigest(input)
}

func (s *ImageSetService) selectionSource(ctx context.Context, request SourceSelectionRequest) (SourceSelection, error) {
	source, err := s.sources.ReadSourceSelection(ctx, request)
	if err != nil {
		return SourceSelection{}, err
	}
	if source.ContextKind != request.ContextKind || source.ItemID != request.ItemID ||
		source.OriginalPublicationID != request.OriginalPublicationID || source.OriginalSnapshotVersion != request.OriginalSnapshotVersion ||
		source.EffectiveCatalogVersion != request.EffectiveCatalogVersion || source.ApplyReceiptID != request.ApplyReceiptID || source.TargetPlatform != request.TargetPlatform {
		return SourceSelection{}, ErrApprovalConflict
	}
	if !validIdentityPart(source.TenantID) || !validIdentityPart(source.ActorID) || !validIdentityPart(source.MemberID) || !validIdentityPart(source.ProductKey) {
		return SourceSelection{}, ErrSourceApprovalForbidden
	}
	return source, nil
}

func (s *ImageSetService) prepare(ctx context.Context, input ImageSetCommand, mutate bool, keepFence func(func())) (ApprovalCommit, bool, error) {
	if ctx == nil || !validIdentityPart(input.ActionID) || len(input.Choices) < 1 || len(input.Choices) > MaxApprovedImages || !input.ExpectedHead.Valid() {
		return ApprovalCommit{}, false, ErrInvalidApproval
	}
	// Leave the bounded material reader its window within the request budget.
	// A shorter caller deadline still takes precedence.
	fenceContext := ctx
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	source, err := s.selectionSource(ctx, input.Source)
	if err != nil {
		return ApprovalCommit{}, false, err
	}
	requestDigest := ImageSetRequestDigest(input)
	readReceipt := func(recheckAccess bool) (ApprovalCommit, bool, error) {
		existing, err := s.approvals.ReadApprovalCommit(ctx, source.TenantID, input.ActionID)
		if errors.Is(err, ErrApprovedAssetsNotReady) {
			return ApprovalCommit{}, false, nil
		}
		if err != nil {
			return ApprovalCommit{}, false, err
		}
		if existing.TenantID != source.TenantID || existing.ActionID != input.ActionID || existing.ProductKey != source.ProductKey ||
			existing.TargetPlatform != source.TargetPlatform || existing.SourceSnapshotVersion != source.EffectiveCatalogVersion ||
			existing.ImageSet == nil || existing.ImageSet.RequestDigest != requestDigest ||
			existing.ImageSet.Source != input.Source || existing.ImageSet.ExpectedHead != input.ExpectedHead {
			return ApprovalCommit{}, false, ErrApprovalConflict
		}
		if recheckAccess {
			current, err := s.selectionSource(ctx, input.Source)
			if err != nil {
				return ApprovalCommit{}, false, err
			}
			if current.TenantID != source.TenantID || current.ActorID != source.ActorID || current.MemberID != source.MemberID {
				return ApprovalCommit{}, false, ErrSourceApprovalForbidden
			}
			if current.ProductKey != source.ProductKey {
				return ApprovalCommit{}, false, ErrApprovalConflict
			}
		}
		return existing, true, nil
	}
	if existing, found, err := readReceipt(false); err != nil || found {
		return existing, found, err
	}
	if !input.PolicyAdoption.Valid() {
		return ApprovalCommit{}, false, ErrInvalidApproval
	}
	if !mutate && s.previewCapacity != nil {
		release, err := s.previewCapacity(ctx)
		if err != nil {
			return ApprovalCommit{}, false, err
		}
		defer release()
	}
	if mutate && s.executionPolicy != nil {
		if err := s.executionPolicy(ctx, source, input); err != nil {
			return ApprovalCommit{}, false, err
		}
	}
	commit, prepareErr := s.prepareNewSelection(ctx, source, input, requestDigest)
	// A concurrent selection can advance the head or finish the approving
	// Run between any two reads. Neither is evidence that this action failed.
	if prepareErr != nil {
		if existing, found, err := readReceipt(true); err != nil || found {
			return existing, found, err
		}
	}
	// Keep the use gate authoritative for new actions even when the pure
	// preparation detects stale inventory or invalid candidate data.
	if guard, ok := s.candidates.(ImageSelectionUseGuard); ok {
		release, err := guard.AcquireImageSetSelection(fenceContext, source, input)
		if err != nil {
			// The guard also reads the Run and current method availability.
			// Do not hold a use fence during the read-only receipt check.
			if release != nil {
				release()
			}
			if existing, found, lookupErr := readReceipt(true); lookupErr != nil || found {
				return existing, found, lookupErr
			}
			return ApprovalCommit{}, false, err
		}
		if release == nil {
			return ApprovalCommit{}, false, ErrRepositoryUnavailable
		}
		if keepFence == nil || prepareErr != nil {
			release()
		} else {
			keepFence(release)
		}
	}
	return commit, false, prepareErr
}

func (s *ImageSetService) prepareNewSelection(ctx context.Context, source SourceSelection, input ImageSetCommand, requestDigest string) (ApprovalCommit, error) {
	inventory, err := s.inventories.ReadImageSetInventory(ctx, InventoryScope{TenantID: source.TenantID, ProductKey: source.ProductKey, TargetPlatform: source.TargetPlatform, SourceSnapshotVersion: source.EffectiveCatalogVersion})
	if err != nil {
		return ApprovalCommit{}, err
	}
	if inventory.Head != input.ExpectedHead {
		return ApprovalCommit{}, ErrApprovalConflict
	}
	if input.ReplacedColorAssetID != "" && !validColorReworkSelection(input, inventory) {
		return ApprovalCommit{}, ErrApprovalConflict
	}
	commit := ApprovalCommit{TenantID: source.TenantID, ProductKey: source.ProductKey, TargetPlatform: source.TargetPlatform, ActionID: input.ActionID, SourceSnapshotVersion: source.EffectiveCatalogVersion, ImageSet: &ImageSetSelection{Schema: ImageSetSelectionSchema, Source: input.Source, ExpectedHead: input.ExpectedHead, RequestDigest: requestDigest}}
	if input.PolicyAdoption != nil {
		proof := *input.PolicyAdoption
		commit.ImageSet.PolicyAdoption = &proof
	}
	seenResults := map[string]string{}
	for index, choice := range input.Choices {
		asset, result, err := s.resolveChoice(ctx, source, inventory, input.ApprovingResult, choice)
		if err != nil {
			return ApprovalCommit{}, err
		}
		asset.ID = "selected-" + approvalDigest([]any{source.TenantID, input.ActionID, index, choice})
		position := choice.Presentation
		if position.Color != "" || asset.Presentation != nil && asset.Presentation.Color != "" {
			if asset.Presentation == nil || *asset.Presentation != position {
				return ApprovalCommit{}, ErrInvalidApproval
			}
		}
		asset.Presentation = &position
		asset.OfficialPlacement = nil
		if choice.OfficialPlacement != nil {
			if source.TargetPlatform == "product" {
				return ApprovalCommit{}, ErrInvalidApproval
			}
			requested := *choice.OfficialPlacement
			asset.OfficialPlacement = &requested
		}
		commit.Assets = append(commit.Assets, asset)
		if result.RunID != "" {
			key := fmt.Sprintf("%s/%d", result.RunID, result.PlanRevision)
			if original := seenResults[key]; original != "" && original != result.ResultDigest {
				return ApprovalCommit{}, ErrApprovalConflict
			}
			if seenResults[key] == "" {
				commit.ImageSet.Results = append(commit.ImageSet.Results, result)
				seenResults[key] = result.ResultDigest
			}
		}
	}
	if source.TargetPlatform == "product" {
		if input.Target != nil {
			return ApprovalCommit{}, ErrInvalidApproval
		}
		resolved, err := s.targets.ResolveImageSetTarget(ctx, source, nil, commit.Assets)
		if err != nil {
			return ApprovalCommit{}, err
		}
		if resolved.Target != nil || resolved.RequirementDigest != "" || len(resolved.Placements) != 0 {
			return ApprovalCommit{}, ErrRepositoryStateInvalid
		}
	} else {
		if s.targets == nil || input.Target == nil {
			return ApprovalCommit{}, ErrApprovedAssetsNotReady
		}
		resolved, err := s.targets.ResolveImageSetTarget(ctx, source, input.Target, commit.Assets)
		if err != nil {
			return ApprovalCommit{}, err
		}
		if resolved.Target == nil || !imageSetDigest(resolved.RequirementDigest) || len(resolved.Placements) != len(commit.Assets) {
			return ApprovalCommit{}, ErrRepositoryStateInvalid
		}
		commit.ImageSet.Target = resolved.Target
		commit.ImageSet.RequirementDigest = resolved.RequirementDigest
		for i, position := range resolved.Placements {
			commit.Assets[i].OfficialPlacement = position
		}
	}
	commit.ImageSet.Digest = ImageSetSelectionDigest(commit)
	if err := ValidateApprovalCommit(commit); err != nil {
		return ApprovalCommit{}, err
	}
	return commit, nil
}

func validColorReworkSelection(input ImageSetCommand, inventory ImageSetInventory) bool {
	if input.Source.TargetPlatform != "product" || input.Target != nil || input.PolicyAdoption != nil ||
		inventory.ApprovalActionID == "" || inventory.ApprovalActionID != input.ExpectedHead.ActionID ||
		len(input.Choices) != len(inventory.Assets) {
		return false
	}
	replaced := false
	for i, previous := range inventory.Assets {
		choice := input.Choices[i]
		if previous.Presentation == nil || choice.Presentation != *previous.Presentation ||
			choice.Presentation.Color == "" || choice.GenericHead != nil || choice.OfficialPlacement != nil {
			return false
		}
		if previous.ID == input.ReplacedColorAssetID {
			if replaced || choice.Kind != "generated" || choice.RunID != input.ApprovingResult.RunID ||
				choice.PlanRevision != input.ApprovingResult.PlanRevision || choice.ResultDigest != input.ApprovingResult.ResultDigest ||
				choice.SlotID != previous.SlotID {
				return false
			}
			replaced = true
		} else if choice.Kind != "approved" || choice.ApprovalActionID != inventory.ApprovalActionID || choice.AssetID != previous.ID {
			return false
		}
	}
	return replaced
}

func (s *ImageSetService) resolveChoice(ctx context.Context, source SourceSelection, inventory ImageSetInventory, approving ImageSetResultBinding, choice ImageSetChoice) (ApprovedAsset, ImageSetResultBinding, error) {
	bad := func() (ApprovedAsset, ImageSetResultBinding, error) {
		return ApprovedAsset{}, ImageSetResultBinding{}, ErrInvalidApproval
	}
	if choice.Kind == "manual" {
		if choice.ManualMedia == nil || !choice.ManualMedia.Valid() || choice.SourceID != "" || choice.AssetID != "" || choice.RunID != "" || choice.ApprovalActionID != "" || choice.PlanRevision != 0 || choice.Attempt != 0 || choice.SlotID != "" || choice.ResultDigest != "" || choice.GenericHead != nil {
			return bad()
		}
		if s.manual == nil {
			return ApprovedAsset{}, ImageSetResultBinding{}, ErrApprovedAssetsNotReady
		}
		image, err := s.manual.ReadManualImage(ctx, *choice.ManualMedia)
		if err != nil {
			return ApprovedAsset{}, ImageSetResultBinding{}, err
		}
		if image.ID != "source-media-"+choice.ManualMedia.Hash || image.ReferenceHash != ReferenceHash(image.ID, image.URL) || image.Width < 1 || image.Height < 1 {
			return bad()
		}
		media := *choice.ManualMedia
		return ApprovedAsset{Role: RoleGallery, URL: image.URL, SourceAssetID: image.ID, Width: image.Width, Height: image.Height, SourceApproval: &SourceApprovalProvenance{ManualMedia: &media, OriginalPublicationID: source.OriginalPublicationID, OriginalSnapshotVersion: source.OriginalSnapshotVersion, ActorID: source.ActorID, MemberID: source.MemberID, ReferenceHash: image.ReferenceHash}}, ImageSetResultBinding{}, nil
	}
	if choice.ManualMedia != nil {
		return bad()
	}
	if choice.GenericHead != nil && (choice.Kind != "approved" || !choice.GenericHead.Valid() || *choice.GenericHead == (ImageInventoryHead{})) {
		return bad()
	}
	if choice.Kind == "source" {
		if !validIdentityPart(choice.SourceID) || choice.AssetID != "" || choice.RunID != "" || choice.ApprovalActionID != "" || choice.PlanRevision != 0 || choice.Attempt != 0 || choice.SlotID != "" || choice.ResultDigest != "" {
			return bad()
		}
		for _, image := range source.Images {
			if image.ID == choice.SourceID && image.ReferenceHash == ReferenceHash(image.ID, image.URL) {
				return ApprovedAsset{Role: RoleGallery, URL: image.URL, SourceAssetID: image.ID, Width: image.Width, Height: image.Height, SourceApproval: &SourceApprovalProvenance{OriginalPublicationID: source.OriginalPublicationID, OriginalSnapshotVersion: source.OriginalSnapshotVersion, ActorID: source.ActorID, MemberID: source.MemberID, ReferenceHash: image.ReferenceHash}}, ImageSetResultBinding{}, nil
			}
		}
		return bad()
	}
	if choice.Kind == "approved" {
		if !validIdentityPart(choice.ApprovalActionID) || !validIdentityPart(choice.AssetID) || choice.SourceID != "" || choice.RunID != "" || choice.PlanRevision != 0 || choice.Attempt != 0 || choice.SlotID != "" || choice.ResultDigest != "" {
			return bad()
		}
		approved, err := s.approvals.ReadApprovalCommit(ctx, source.TenantID, choice.ApprovalActionID)
		if err != nil {
			return ApprovedAsset{}, ImageSetResultBinding{}, err
		}
		if approved.TenantID != source.TenantID || approved.ProductKey != source.ProductKey || approved.SourceSnapshotVersion != source.EffectiveCatalogVersion {
			return ApprovedAsset{}, ImageSetResultBinding{}, ErrApprovalConflict
		}
		if choice.GenericHead != nil {
			if source.TargetPlatform == "product" || approved.TargetPlatform != "product" || approved.ImageSet == nil || approved.ImageSet.Source.OriginalPublicationID != source.OriginalPublicationID || approved.ImageSet.Source.OriginalSnapshotVersion != source.OriginalSnapshotVersion || approved.ImageSet.Source.EffectiveCatalogVersion != source.EffectiveCatalogVersion || approved.ImageSet.Source.ApplyReceiptID != source.ApplyReceiptID {
				return ApprovedAsset{}, ImageSetResultBinding{}, ErrApprovalConflict
			}
			generic, err := s.inventories.ReadImageSetInventory(ctx, InventoryScope{TenantID: source.TenantID, ProductKey: source.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: source.EffectiveCatalogVersion})
			if err != nil {
				return ApprovedAsset{}, ImageSetResultBinding{}, err
			}
			if generic.Head != *choice.GenericHead {
				return ApprovedAsset{}, ImageSetResultBinding{}, ErrApprovalConflict
			}
			inventory = generic
		} else if approved.TargetPlatform != source.TargetPlatform {
			return ApprovedAsset{}, ImageSetResultBinding{}, ErrApprovalConflict
		}
		for _, asset := range approved.Assets {
			if asset.ID == choice.AssetID {
				for _, current := range inventory.Assets {
					if current.ID == asset.ID || current.SelectionReceipt != nil && current.SelectionReceipt.ActionID == choice.ApprovalActionID && current.SelectionReceipt.AssetID == asset.ID {
						if current.ApprovalIdentity() != asset.ApprovalIdentity() || current.URL != asset.URL {
							return ApprovedAsset{}, ImageSetResultBinding{}, ErrApprovalConflict
						}
						copy := CloneApprovalCommit(ApprovalCommit{Assets: []ApprovedAsset{asset}}).Assets[0]
						if copy.SourceApproval == nil {
							copy.SelectionReceipt = &SelectionReceipt{ActionID: choice.ApprovalActionID, AssetID: choice.AssetID}
						}
						return copy, ImageSetResultBinding{}, nil
					}
				}
			}
		}
		return ApprovedAsset{}, ImageSetResultBinding{}, ErrApprovalConflict
	}
	if choice.Kind != "generated" || choice.SourceID != "" || choice.ApprovalActionID != "" || !validIdentityPart(choice.AssetID) || !validIdentityPart(choice.RunID) || !validIdentityPart(choice.SlotID) || choice.PlanRevision < 1 || choice.Attempt < 1 || !imageSetDigest(choice.ResultDigest) {
		return bad()
	}
	if !validIdentityPart(approving.RunID) || approving.PlanRevision < 1 || !imageSetDigest(approving.ResultDigest) {
		return bad()
	}
	resolved, err := s.candidates.ReadImageSetCandidate(ctx, source, approving, choice)
	if err != nil {
		return ApprovedAsset{}, ImageSetResultBinding{}, err
	}
	a := resolved.Asset
	if a.SourceApproval != nil || a.SelectionReceipt != nil || a.ID != choice.AssetID || a.RunID != choice.RunID || a.SlotID != choice.SlotID || a.PlanRevision != choice.PlanRevision || a.Attempt != choice.Attempt || resolved.Result.RunID != choice.RunID || resolved.Result.PlanRevision != choice.PlanRevision || resolved.Result.ResultDigest != choice.ResultDigest {
		return ApprovedAsset{}, ImageSetResultBinding{}, ErrApprovalConflict
	}
	return CloneApprovalCommit(ApprovalCommit{Assets: []ApprovedAsset{a}}).Assets[0], resolved.Result, nil
}
