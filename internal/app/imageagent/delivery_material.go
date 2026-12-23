package imageagentapp

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
)

type DeliveryMaterials struct {
	Sources           asset.SourceSelectionReader
	WriteSources      asset.SourceSelectionReader
	Publications      sourcing.PublicationReadStore
	IdentifyOriginals func(catalog.PublishedSnapshot) []asset.SourceImage
	Approvals         asset.ApprovalCommitReader
	Inventory         asset.ImageSetInventoryReader
	Candidates        asset.ImageCandidateSelectionReader
	MethodUse         asset.ImageSelectionUseGuard
	RunAdmission      asset.ImageSetMutationAdmission
	LocalAdmission    func(context.Context, asset.SourceSelection) error
	OwnedSource       func(context.Context, string, string, int64) ([]byte, bool, error)
	OwnedReference    func(context.Context, string, string) bool
	ExternalSource    SourceByteReader
	Generated         GeneratedMaterialByteReader
	TaskExisting      func(context.Context, asset.SourceSelection, string) ([]byte, error)
}

func (r DeliveryMaterials) ReadDeliverySource(ctx context.Context, input asset.SourceSelectionRequest) (asset.SourceSelection, error) {
	if !asset.ValidImageDeliverySource(input.ContextKind) || input.TargetPlatform != "product" {
		return asset.SourceSelection{}, asset.ErrSourceApprovalForbidden
	}
	source, err := r.Sources.ReadSourceSelection(ctx, input)
	if err != nil {
		return asset.SourceSelection{}, err
	}
	if !source.OwnProduct || source.GeneratedArtwork {
		return asset.SourceSelection{}, asset.ErrSourceApprovalForbidden
	}
	return source, nil
}

func deliveryRunCommand(selection asset.DeliverySelection) asset.ImageSetCommand {
	command := asset.ImageSetCommand{Source: selection.Source}
	for _, slot := range selection.Slots {
		if c := slot.Material.Candidate; c != nil {
			command.Choices = append(command.Choices, *c)
			command.ApprovingResult = asset.ImageSetResultBinding{RunID: c.RunID, PlanRevision: c.PlanRevision, ResultDigest: c.ResultDigest}
		}
	}
	return command
}

func (r DeliveryMaterials) VerifyDeliveryControl(ctx context.Context, source asset.SourceSelection, selection asset.DeliverySelection) error {
	if r.LocalAdmission == nil || r.WriteSources == nil {
		return asset.ErrSourceApprovalForbidden
	}
	current, err := r.WriteSources.ReadSourceSelection(ctx, selection.Source)
	if err != nil {
		return err
	}
	if !current.OwnProduct || current.ActorID != source.ActorID || current.MemberID != source.MemberID || current.ProductKey != source.ProductKey || current.TenantID != source.TenantID {
		return asset.ErrSourceApprovalForbidden
	}
	return r.LocalAdmission(ctx, source)
}

func (r DeliveryMaterials) VerifyDeliveryWrite(ctx context.Context, source asset.SourceSelection, selection asset.DeliverySelection) error {
	if err := r.VerifyDeliveryControl(ctx, source, selection); err != nil {
		return err
	}
	command := deliveryRunCommand(selection)
	if len(command.Choices) == 0 {
		return nil
	}
	if r.RunAdmission == nil {
		return asset.ErrSourceApprovalForbidden
	}
	return r.RunAdmission(ctx, source, command)
}

func (r DeliveryMaterials) AcquireDeliveryWrite(ctx context.Context, source asset.SourceSelection, selection asset.DeliverySelection) (func(), error) {
	if err := r.VerifyDeliveryWrite(ctx, source, selection); err != nil {
		return nil, err
	}
	command := deliveryRunCommand(selection)
	if len(command.Choices) == 0 {
		return func() {}, nil
	}
	if r.MethodUse == nil {
		return nil, asset.ErrSourceApprovalForbidden
	}
	return r.MethodUse.AcquireImageSetSelection(ctx, source, command)
}

func (r DeliveryMaterials) ReadReusableDeliveryMaterials(ctx context.Context, source asset.SourceSelection, basis asset.DeliveryReuseSource) ([]asset.DeliveryMaterial, error) {
	switch basis {
	case asset.DeliveryReuseOriginals:
		return r.reusableOriginals(ctx, source)
	case asset.DeliveryReuseApproved:
		return r.reusableApproved(ctx, source)
	default:
		return nil, asset.ErrDeliveryInput
	}
}

// productPlanningOriginals preserves the full published order. A photo that
// cannot be retrieved must stop this vision request instead of becoming
// evidence that a new image is needed.
func (r DeliveryMaterials) productPlanningOriginals(ctx context.Context, source asset.SourceSelection) ([]asset.SourceImage, error) {
	if r.Publications == nil || r.IdentifyOriginals == nil {
		return nil, asset.ErrRepositoryUnavailable
	}
	return readOwnPublishedOriginals(ctx, r.Publications, func(published catalog.PublishedSnapshot) []asset.SourceImage {
		published.Snapshot.Variants = nil
		return r.IdentifyOriginals(published)
	}, source)
}

func (r DeliveryMaterials) reusableOriginals(ctx context.Context, source asset.SourceSelection) ([]asset.DeliveryMaterial, error) {
	shared, err := r.productPlanningOriginals(ctx, source)
	if err != nil {
		return nil, err
	}
	external := make(map[string]string, len(source.Images))
	for _, image := range source.Images {
		external[image.ID] = image.URL
	}
	var materials []asset.DeliveryMaterial
	for _, image := range shared {
		if (r.OwnedReference != nil && r.OwnedReference(ctx, source.ActorID, image.URL)) ||
			(r.ExternalSource != nil && external[image.ID] == image.URL) {
			materials = append(materials, asset.DeliveryMaterial{SourceID: image.ID})
		}
	}
	return materials, nil
}

func (r DeliveryMaterials) reusableApproved(ctx context.Context, source asset.SourceSelection) ([]asset.DeliveryMaterial, error) {
	if r.Inventory == nil || r.Approvals == nil || r.Generated == nil {
		return nil, asset.ErrRepositoryUnavailable
	}
	scope := asset.InventoryScope{TenantID: source.TenantID, ProductKey: source.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: source.EffectiveCatalogVersion}
	inventory, err := r.Inventory.ReadImageSetInventory(ctx, scope)
	if err != nil {
		return nil, err
	}
	if inventory.Scope != scope {
		return nil, asset.ErrSourceApprovalForbidden
	}
	if inventory.ApprovalActionID == "" {
		return nil, nil
	}
	images, err := ReadApprovedDeliveryImages(ctx, r.Approvals, source, inventory.ApprovalActionID)
	if err != nil {
		return nil, err
	}
	var materials []asset.DeliveryMaterial
	for _, image := range images {
		if image.Presentation != nil && (image.Presentation.Color != "" || image.Presentation.VariantID != "") {
			continue
		}
		materials = append(materials, asset.DeliveryMaterial{ApprovalActionID: inventory.ApprovalActionID, AssetID: image.ID})
	}
	return materials, nil
}

func (r DeliveryMaterials) ReadDeliveryMaterial(ctx context.Context, source asset.SourceSelection, material asset.DeliveryMaterial) ([]byte, error) {
	if material.ExistingTaskID != "" {
		if r.TaskExisting == nil {
			return nil, asset.ErrSourceApprovalForbidden
		}
		return r.TaskExisting(ctx, source, material.ExistingTaskID)
	}
	if material.SourceID != "" {
		return r.original(ctx, source, material.SourceID)
	}
	if r.Generated == nil {
		return nil, asset.ErrRepositoryUnavailable
	}
	if c := material.Candidate; c != nil {
		if r.Candidates == nil {
			return nil, asset.ErrRepositoryUnavailable
		}
		binding := asset.ImageSetResultBinding{RunID: c.RunID, PlanRevision: c.PlanRevision, ResultDigest: c.ResultDigest}
		result, err := r.Candidates.ReadImageSetCandidate(ctx, source, binding, *c)
		if err != nil {
			return nil, err
		}
		return r.Generated(ctx, source, result.Asset, asset.ImageDeliveryInputLimit)
	}
	approved, err := ReadApprovedDeliveryImages(ctx, r.Approvals, source, material.ApprovalActionID)
	if err != nil {
		return nil, err
	}
	for _, image := range approved {
		if image.ID == material.AssetID {
			return r.Generated(ctx, source, image, asset.ImageDeliveryInputLimit)
		}
	}
	return nil, asset.ErrSourceApprovalForbidden
}

func ReadApprovedDeliveryImages(ctx context.Context, approvals asset.ApprovalCommitReader, source asset.SourceSelection, actionID string) ([]asset.ApprovedAsset, error) {
	commit, err := readProductSelectionReceipt(ctx, approvals, source, actionID)
	if err != nil {
		return nil, err
	}
	// An original-main adoption records a selection, not a generation or
	// delivery approval. Never use that receipt to resolve protected bytes.
	if commit.ImageSet == nil {
		return nil, asset.ErrSourceApprovalForbidden
	}
	var generated []asset.ApprovedAsset
	for _, image := range commit.Assets {
		if image.GenerationEvidence != nil {
			generated = append(generated, image)
		}
	}
	return generated, nil
}

func readProductSelectionReceipt(ctx context.Context, approvals asset.ApprovalCommitReader, source asset.SourceSelection, actionID string) (asset.ApprovalCommit, error) {
	commit, err := approvals.ReadApprovalCommit(ctx, source.TenantID, actionID)
	if err != nil {
		return asset.ApprovalCommit{}, err
	}
	var selected asset.SourceSelectionRequest
	switch {
	case commit.ImageSet != nil && commit.MissingMain == nil:
		selected = commit.ImageSet.Source
	case commit.MissingMain != nil && commit.ImageSet == nil:
		selected = commit.MissingMain.Selection
	default:
		return asset.ApprovalCommit{}, asset.ErrSourceApprovalForbidden
	}
	expected := asset.SourceSelectionRequest{ContextKind: source.ContextKind, ItemID: source.ItemID,
		OriginalPublicationID: source.OriginalPublicationID, OriginalSnapshotVersion: source.OriginalSnapshotVersion,
		EffectiveCatalogVersion: source.EffectiveCatalogVersion, ApplyReceiptID: source.ApplyReceiptID, TargetPlatform: "product"}
	if commit.TenantID != source.TenantID || commit.ProductKey != source.ProductKey || commit.ActionID != actionID ||
		commit.TargetPlatform != "product" || commit.SourceSnapshotVersion != source.EffectiveCatalogVersion ||
		!matchesApprovedDeliverySource(selected, expected) {
		return asset.ApprovalCommit{}, asset.ErrSourceApprovalForbidden
	}
	return commit, nil
}

func matchesApprovedDeliverySource(approved, current asset.SourceSelectionRequest) bool {
	if approved == current {
		return true
	}
	// A live Collection source may use an asset already approved for this
	// exact product publication through a retained Listing source.
	if approved.ContextKind != asset.ImageDeliverySupplySource || current.ContextKind != asset.ImageDeliveryCollectionSource ||
		!collection.ValidID(approved.ItemID) || !collection.ValidID(current.ItemID) {
		return false
	}
	approved.ContextKind, approved.ItemID = current.ContextKind, current.ItemID
	return approved == current
}

func (r DeliveryMaterials) publishedOriginals(ctx context.Context, source asset.SourceSelection) ([]asset.SourceImage, error) {
	return readOwnPublishedOriginals(ctx, r.Publications, r.IdentifyOriginals, source)
}

func readOwnPublishedOriginals(ctx context.Context, publications sourcing.PublicationReadStore, identify func(catalog.PublishedSnapshot) []asset.SourceImage, source asset.SourceSelection) ([]asset.SourceImage, error) {
	fact, err := publications.Read(ctx, source.TenantID, source.OriginalPublicationID)
	if err != nil {
		return nil, err
	}
	receipt := fact.Receipt
	if receipt.ActorID != source.ActorID || receipt.OrganizationID != source.TenantID || receipt.ProductKey != source.ProductKey ||
		receipt.CatalogPublicationID != source.OriginalPublicationID || receipt.CatalogVersion != source.OriginalSnapshotVersion ||
		receipt.Producer != (sourcing.ProducerDescriptor{Kind: "own_product", Version: "v1"}) {
		return nil, asset.ErrSourceApprovalForbidden
	}
	published := catalog.PublishedSnapshot{Identity: catalog.SnapshotIdentity{TenantID: receipt.OrganizationID, ProductKey: receipt.ProductKey},
		Version: receipt.CatalogVersion, PublicationID: receipt.CatalogPublicationID, Snapshot: fact.Snapshot}
	return identify(published), nil
}

func (r DeliveryMaterials) ManagedOriginals(ctx context.Context, source asset.SourceSelection) ([]asset.SourceImage, error) {
	if r.OwnedReference == nil {
		return nil, nil
	}
	originals, err := r.publishedOriginals(ctx, source)
	if err != nil {
		return nil, err
	}
	var managed []asset.SourceImage
	for _, original := range originals {
		if r.OwnedReference(ctx, source.ActorID, original.URL) {
			managed = append(managed, original)
		}
	}
	return managed, nil
}

func (r DeliveryMaterials) original(ctx context.Context, source asset.SourceSelection, id string) ([]byte, error) {
	originals, err := r.publishedOriginals(ctx, source)
	if err != nil {
		return nil, err
	}
	for _, original := range originals {
		if original.ID != id {
			continue
		}
		if r.OwnedSource != nil {
			raw, handled, err := r.OwnedSource(ctx, source.ActorID, original.URL, collection.MaxMediaBytes)
			if handled || err != nil {
				return raw, err
			}
		}
		for _, external := range source.Images {
			if r.ExternalSource != nil && external.ID == original.ID && external.URL == original.URL {
				return r.ExternalSource(ctx, imageagent.AuthorizedAsset{ID: original.ID, URL: original.URL}, asset.ImageDeliveryInputLimit)
			}
		}
		break
	}
	return nil, asset.ErrSourceApprovalForbidden
}
