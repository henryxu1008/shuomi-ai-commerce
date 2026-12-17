package httpapi

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

type chatGalleryProofs struct {
	workbench  *aiWorkbenchApplication
	runs       imageRunHistory
	collection *collection.Service
	supply     *preparation.Service
	materials  imageapp.DeliveryMaterials
	restricted string
}

type galleryChatSource struct {
	ctx        context.Context
	record     *workstore.OwnIntakeRecord
	proof      collection.OwnCreateProof
	historical collection.OwnVersionDetail
	owner      workstore.OwnDraftCard
}

func (g chatGalleryProofs) readChatSource(ctx context.Context, scope asset.GalleryScope, write bool) (galleryChatSource, error) {
	owner := aiworkbench.Scope{OrganizationID: scope.TenantID, ActorID: scope.ActorID}
	if g.restricted != "" && g.restricted != scope.TenantID {
		return galleryChatSource{}, asset.ErrGalleryNotFound
	}
	permissions := []string{authz.PermissionWorkbenchChatRead, authz.PermissionWorkbenchCollectionRead, authz.PermissionImageAgentRead}
	if write {
		permissions = append(permissions, authz.PermissionWorkbenchChatUse, authz.PermissionWorkbenchCollectionManage, authz.PermissionImageAgentWrite)
	}
	for _, perm := range permissions {
		var err error
		ctx, err = g.workbench.scopeIdentity(ctx, owner, perm)
		if err != nil {
			return galleryChatSource{}, asset.ErrGalleryNotFound
		}
	}
	identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || identity.EffectiveMemberID != scope.MemberID {
		return galleryChatSource{}, asset.ErrGalleryNotFound
	}
	conversation, err := g.workbench.store.Get(ctx, owner, scope.ConversationID)
	if err != nil || conversation.Archived || !messageListingConversation(conversation) || conversation.BusinessScope.TrialQuoteOnly {
		return galleryChatSource{}, asset.ErrGalleryNotFound
	}
	if _, ok = g.workbench.authorizedConversation(ctx, owner, conversation); !ok {
		return galleryChatSource{}, asset.ErrGalleryNotFound
	}
	record, err := g.workbench.store.ReadOwnIntake(ctx, owner, scope.ConversationID, scope.MessageID, scope.MemberID)
	if err != nil || record == nil {
		return galleryChatSource{}, asset.ErrGalleryNotFound
	}
	proof, err := g.workbench.readOwnIntakeProof(ctx, *record)
	if err != nil {
		return galleryChatSource{}, asset.ErrGalleryNotFound
	}
	if write && proof.Item == nil {
		return galleryChatSource{}, asset.ErrGalleryChanged
	}
	historical, err := g.collection.ReadOwnVersion(ctx, proof.Receipt.ItemID, 1)
	if err != nil || historical.Item.ArchivedAt != nil || historical.Version.Version != 1 || historical.Version.PublicationID != proof.Receipt.OperationID ||
		historical.Item.ID != proof.Receipt.ItemID || historical.Item.Source.Kind != "own" || historical.Item.Source.ProductKey == "" {
		return galleryChatSource{}, asset.ErrGalleryNotFound
	}
	return galleryChatSource{ctx: ctx, record: record, proof: proof, historical: historical,
		owner: workstore.OwnDraftCard{Scope: owner, Conversation: scope.ConversationID, Message: scope.MessageID, Member: scope.MemberID}}, nil
}

func (g chatGalleryProofs) AuthorizeGalleryHistory(ctx context.Context, src asset.GallerySource) error {
	fact, err := g.readChatSource(ctx, src.Scope, false)
	if err != nil {
		return err
	}
	if fact.historical.Item.ID != src.ItemID || fact.historical.Item.Source.ProductKey != src.ProductKey || fact.historical.Version.PublicationID != src.PublicationID ||
		fact.historical.Version.Version != src.Version {
		return asset.ErrGalleryNotFound
	}
	if src.ContextKind == asset.ImageDeliveryCollectionSource {
		if src.ContextID != src.ItemID {
			return asset.ErrGalleryNotFound
		}
		return nil
	}
	if src.ContextKind != asset.ImageDeliverySupplySource || g.supply == nil {
		return asset.ErrGalleryNotFound
	}
	key := ownIntakeSceneKey(fact.owner, fact.record.Key, src.PublicationID, "transfer")
	transfer, err := g.supply.ReadByKey(fact.ctx, key)
	if err != nil {
		return asset.ErrGalleryNotFound
	}
	files, err := g.supply.ListSources(fact.ctx, transfer.Preparation.ID, preparation.Query{Limit: 2})
	if err != nil || files.Total != 1 || len(files.Items) != 1 || files.NextCursor != "" {
		return asset.ErrGalleryNotFound
	}
	one := files.Items[0]
	if one.ID != src.ContextID || one.PreparationID != transfer.Preparation.ID || one.CollectionItemID != src.ItemID ||
		one.Source.Kind != "own" || one.Source.ProductKey != src.ProductKey || one.Source.PublicationID != src.PublicationID || one.Source.Version != src.Version {
		return asset.ErrGalleryNotFound
	}
	return nil
}

type galleryPermissionCheck func(context.Context, aiworkbench.Scope, string) (context.Context, error)

func galleryRecoveryContext(ctx context.Context, scope asset.GalleryScope, check galleryPermissionCheck) (context.Context, error) {
	owner := aiworkbench.Scope{OrganizationID: scope.TenantID, ActorID: scope.ActorID}
	for _, permission := range []string{authz.PermissionWorkbenchChatUse, authz.PermissionWorkbenchCollectionManage, authz.PermissionImageAgentWrite} {
		var err error
		ctx, err = check(ctx, owner, permission)
		if err != nil {
			return nil, asset.ErrGalleryNotFound
		}
	}
	identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || identity.UserID != scope.ActorID || identity.EffectiveOrganizationID != scope.TenantID || identity.EffectiveMemberID != scope.MemberID {
		return nil, asset.ErrGalleryNotFound
	}
	return ctx, nil
}

func (g chatGalleryProofs) AuthorizeGalleryRecovery(ctx context.Context, src asset.GallerySource) error {
	work, err := galleryRecoveryContext(ctx, src.Scope, g.workbench.scopeIdentity)
	if err != nil {
		return err
	}
	// A later product revision forbids a new preview; it does not move this
	// original pending result to the new product. Keep history exact.
	return g.AuthorizeGalleryHistory(work, src)
}

func galleryDeliverySource(src asset.GallerySource) asset.SourceSelectionRequest {
	return asset.SourceSelectionRequest{ContextKind: src.ContextKind, ItemID: src.ContextID, OriginalPublicationID: src.PublicationID,
		OriginalSnapshotVersion: src.Version, EffectiveCatalogVersion: src.Version, TargetPlatform: "product"}
}
func (g chatGalleryProofs) readCurrentSelection(ctx context.Context, src asset.GallerySource) (asset.SourceSelection, error) {
	req := galleryDeliverySource(src)
	got, err := g.materials.ReadDeliverySource(ctx, req)
	if err != nil {
		return asset.SourceSelection{}, err
	}
	if got.HistoricalSource || got.TenantID != src.Scope.TenantID || got.ActorID != src.Scope.ActorID || got.MemberID != src.Scope.MemberID ||
		got.ProductKey != src.ProductKey || got.OriginalPublicationID != src.PublicationID || got.EffectiveCatalogVersion != src.Version ||
		got.ContextKind != src.ContextKind || got.ItemID != src.ContextID || got.ApplyReceiptID != "" {
		return asset.SourceSelection{}, asset.ErrGalleryChanged
	}
	if err = g.materials.VerifyDeliveryControl(ctx, got, asset.DeliverySelection{Source: req}); err != nil {
		return asset.SourceSelection{}, err
	}
	return got, nil
}
func galleryChoice(c asset.GalleryCandidate) asset.ImageSetChoice {
	return asset.ImageSetChoice{Kind: "generated", RunID: c.RunID, SlotID: c.SlotID, PlanRevision: c.PlanRevision, Attempt: c.Attempt, AssetID: c.AssetID, ResultDigest: c.ResultDigest}
}

func (g chatGalleryProofs) ReadGalleryMaterial(ctx context.Context, src asset.GallerySource, in asset.GalleryInput) ([]byte, error) {
	selection, err := g.readCurrentSelection(ctx, src)
	if err != nil {
		return nil, err
	}
	if in.Candidate != nil {
		c := galleryChoice(*in.Candidate)
		return g.materials.ReadDeliveryMaterial(ctx, selection, asset.DeliveryMaterial{Candidate: &c})
	}
	images, err := g.materials.ManagedOriginals(ctx, selection)
	if err != nil {
		return nil, err
	}
	for _, image := range images {
		if image.ID != in.OriginalID {
			continue
		}
		raw, ok, err := g.materials.OwnedSource(ctx, src.Scope.ActorID, image.URL, collection.MaxMediaBytes)
		if err != nil {
			return nil, err
		}
		if ok {
			return raw, nil
		}
	}
	return nil, asset.ErrGalleryChanged
}

// Both preparing generation and reading generated candidates use the same
// exact saved transfer, not another preparation with equal product facts.
func boundChatGalleryTransfer(ctx context.Context, supply *preparation.Service, key string, current collection.Item) (preparation.SourceItem, error) {
	if supply == nil {
		return preparation.SourceItem{}, preparation.ErrNotFound
	}
	transfer, err := supply.ReadByKey(ctx, key)
	if err != nil {
		return preparation.SourceItem{}, err
	}
	files, err := supply.ListSources(ctx, transfer.Preparation.ID, preparation.Query{Limit: 2})
	if err != nil || transfer.Preparation.SourceBatchID != current.BatchID || files.Total != 1 || len(files.Items) != 1 || files.NextCursor != "" {
		return preparation.SourceItem{}, asset.ErrGalleryChanged
	}
	one := files.Items[0]
	if one.PreparationID != transfer.Preparation.ID || one.CollectionItemID != current.ID || one.CollectionRevision != current.Revision || one.Source != current.Source {
		return preparation.SourceItem{}, asset.ErrGalleryChanged
	}
	return one, nil
}

func (g chatGalleryProofs) ResolveGallerySources(ctx context.Context, scope asset.GalleryScope) (asset.GalleryBasis, error) {
	fact, err := g.readChatSource(ctx, scope, true)
	if err != nil {
		return asset.GalleryBasis{}, err
	}
	current := fact.proof.Item
	src := asset.GallerySource{Scope: scope, ItemID: current.ID, ContextKind: asset.ImageDeliveryCollectionSource, ContextID: current.ID,
		ProductKey: current.Source.ProductKey, PublicationID: current.Source.PublicationID, Version: current.Source.Version}
	scene := g.workbench.savedSceneAdvice(fact.ctx, fact.owner, current.Source)
	if scene == nil || scene.Gallery == nil {
		return asset.GalleryBasis{}, asset.ErrGalleryChanged
	}
	_, photos, err := ownIntakeCommand(*fact.record)
	if err != nil {
		return asset.GalleryBasis{}, asset.ErrGalleryChanged
	}
	if g.supply != nil && slices.ContainsFunc(scene.Gallery.Shots, func(s savedShot) bool { return s.Decision == "recommend" }) {
		one, err := boundChatGalleryTransfer(fact.ctx, g.supply, scene.TransferKey, *current)
		if err == nil {
			src.ContextID, src.ContextKind = one.ID, asset.ImageDeliverySupplySource
		} else if !errors.Is(err, preparation.ErrNotFound) {
			return asset.GalleryBasis{}, err
		}
	}
	selection, err := g.readCurrentSelection(fact.ctx, src)
	if err != nil {
		return asset.GalleryBasis{}, err
	}
	managed, err := g.materials.ManagedOriginals(fact.ctx, selection)
	if err != nil {
		return asset.GalleryBasis{}, err
	}
	own := map[string]*asset.GalleryInput{}
	for _, photo := range photos {
		if !slices.Contains(scene.Gallery.Originals, photo.URL) {
			continue
		}
		id := collection.StableID(scope.TenantID, src.PublicationID, "source-image", photo.URL)
		if slices.ContainsFunc(managed, func(i asset.SourceImage) bool { return i.ID == id && i.URL == photo.URL }) {
			own[photo.URL] = &asset.GalleryInput{OriginalID: id, SHA256: photo.Hash}
		}
	}
	candidates := map[string]*asset.GalleryInput{}
	if src.ContextKind == asset.ImageDeliverySupplySource {
		candidates, err = g.readGalleryCandidates(fact.ctx, scope, scene, selection)
		if err != nil {
			return asset.GalleryBasis{}, err
		}
	}
	if story := scene.Gallery.Storyboard; story != nil {
		basis := galleryStoryboardBasis(src, story, own, candidates)
		if !g.workbench.galleryStoryboardEnabled {
			basis.DetailOriginals = nil
		}
		return basis, nil
	}
	basis := asset.GalleryBasis{Source: src}
	for _, role := range asset.GalleryRoles() {
		slot := asset.GalleryBasisSlot{Role: role}
		if role == asset.GallerySpecs {
			slot.Facts = confirmedGalleryFacts(fact.historical.Product)
			if len(slot.Facts) > 0 {
				slot.Input = own[scene.Image]
			}
		} else {
			purpose := galleryPurposeForRole(role)
			for _, shot := range scene.Gallery.Shots {
				if shot.Purpose != purpose {
					continue
				}
				if shot.Decision == "covered" {
					slot.Input = own[shot.Image]
				}
				if shot.Decision == "recommend" && own[shot.Image] != nil {
					c := candidates[purpose]
					if c != nil && c.OriginalID == own[shot.Image].OriginalID {
						slot.Input = c
					}
				}
			}
		}
		basis.Slots = append(basis.Slots, slot)
	}
	return basis, nil
}

func confirmedGalleryFacts(p catalog.ProductSnapshot) []asset.GalleryFact {
	var facts []asset.GalleryFact
	for _, def := range [][3]string{{"Color", "color", "colour"}, {"Material", "material", "material"}, {"Size", "size", "size"}} {
		value := ""
		inconsistent := false
		for _, attr := range p.Attributes {
			key := strings.ToLower(strings.TrimSpace(attr.Name))
			if key != def[1] && key != def[2] {
				continue
			}
			exact := strings.TrimSpace(attr.Value)
			if value != "" && exact != value {
				inconsistent = true
			}
			value = exact
		}
		if value != "" && !inconsistent && asset.ValidGalleryFact(asset.GalleryFact{Label: def[0], Value: value}) {
			facts = append(facts, asset.GalleryFact{Label: def[0], Value: value})
		}
	}
	return facts
}

func (g chatGalleryProofs) readGalleryCandidates(ctx context.Context, scope asset.GalleryScope, scene *savedScene, selection asset.SourceSelection) (map[string]*asset.GalleryInput, error) {
	admit := func(ctx context.Context, source asset.SourceSelection, bind asset.ImageSetResultBinding, choice asset.ImageSetChoice) error {
		return g.materials.RunAdmission(ctx, source, asset.ImageSetCommand{Source: asset.SourceSelectionRequest{ContextKind: source.ContextKind, ItemID: source.ItemID,
			OriginalPublicationID: source.OriginalPublicationID, OriginalSnapshotVersion: source.OriginalSnapshotVersion, EffectiveCatalogVersion: source.EffectiveCatalogVersion, TargetPlatform: "product"},
			ApprovingResult: bind, Choices: []asset.ImageSetChoice{choice}})
	}
	return g.readBoundGalleryCandidates(ctx, scope, scene, selection, "", admit)
}

type galleryCandidateAdmission func(context.Context, asset.SourceSelection, asset.ImageSetResultBinding, asset.ImageSetChoice) error

// Share the original first/remaining lineage and exact candidate reader.
// Selection uses an additional write admission; read-only source evidence
// neither needs it nor inspects unrelated candidates.
func (g chatGalleryProofs) readBoundGalleryCandidates(ctx context.Context, scope asset.GalleryScope, scene *savedScene, selection asset.SourceSelection, onlySlot string, admit galleryCandidateAdmission) (map[string]*asset.GalleryInput, error) {
	results := map[string]*asset.GalleryInput{}
	var first imageagent.RunProjection
	action := []string{scene.ConfirmKey, scene.Gallery.RemainingAction}
	keys := []string{scene.PlanKey, scene.Gallery.RemainingKey}
	for i, key := range keys {
		if i == 1 && (first.Run.Status != imageagent.RunStatusAwaitingFinalApproval || len(first.Plan.Set.Gallery.Shots) < 2) {
			return results, nil
		}
		p, err := g.runs.GetPreparedImageSet(ctx, imageagent.ImageSourceListing, selection.ItemID, key)
		if errors.Is(err, imageagent.ErrRunNotFound) {
			return results, nil
		}
		if err != nil {
			return nil, err
		}
		if p.Plan.Set == nil || p.Plan.Set.Gallery == nil || !scene.matchesGallery(scope.TenantID, p.Plan.Set.Gallery) ||
			p.Run.TenantID != scope.TenantID || p.Run.UserID != scope.ActorID || p.Run.MemberID != scope.MemberID || p.Run.BusinessTaskID != selection.ItemID ||
			p.Plan.Set.Source.ProductID != selection.ProductKey || p.Plan.Set.Source.ContextKind != imageagent.ImageSourceListing ||
			p.Plan.Set.Source.OperationID != selection.ItemID || p.Plan.Set.Source.EffectiveVersion != selection.EffectiveCatalogVersion ||
			p.Plan.Set.Source.OriginalVersion != selection.OriginalSnapshotVersion || p.Plan.Set.Source.OriginalPublicationID != selection.OriginalPublicationID ||
			p.Plan.Set.Source.ApplyReceiptID != "" || p.Plan.Set.Target.Platform != "product" || p.Plan.IdempotencyKey != key || p.Plan.Set.Method != nil ||
			(i == 0) != (p.Plan.Set.Gallery.Preview == nil) {
			return nil, asset.ErrGalleryChanged
		}
		if p.Run.Status != imageagent.RunStatusAwaitingFinalApproval || p.PendingCommand != nil || len(p.RecoverableEffects) > 0 {
			return results, nil
		}
		if p.Run.ImageAdmission == nil || p.Run.ImageAdmission.Command.ConfirmActionID != action[i] ||
			imageagent.ValidateImageSetAdmission(p.Run, p.Plan) != nil {
			return nil, asset.ErrGalleryChanged
		}
		if i == 0 {
			first = p
		} else if !matchesChatGalleryDeliveryStages(first, p) {
			return nil, asset.ErrGalleryChanged
		}
		slots := p.Plan.Set.Gallery.Shots
		if i == 0 {
			slots = slots[:1]
		} else {
			slots = slots[1:]
		}
		if len(p.Slots) != len(slots) {
			return nil, asset.ErrGalleryChanged
		}
		for j, s := range p.Slots {
			shot := slots[j]
			if s.Slot.Status != imageagent.SlotStatusAccepted || s.Attempt < 1 || len(s.Candidates) != 1 || s.Slot.ID != shot.TaskID ||
				!slices.Equal(s.Slot.SourceAssetIDs, []string{shot.OriginalID}) {
				return nil, asset.ErrGalleryChanged
			}
			if onlySlot != "" && s.Slot.ID != onlySlot {
				continue
			}
			c := asset.GalleryCandidate{RunID: p.Run.ID, SlotID: s.Slot.ID, PlanRevision: p.Plan.Revision, Attempt: s.Attempt, AssetID: s.Candidates[0].AssetID, ResultDigest: p.ResultDigest}
			bind := asset.ImageSetResultBinding{RunID: c.RunID, PlanRevision: c.PlanRevision, ResultDigest: c.ResultDigest}
			choice := galleryChoice(c)
			if admit != nil {
				if err = admit(ctx, selection, bind, choice); err != nil {
					return nil, err
				}
			}
			verified, err := g.materials.Candidates.ReadImageSetCandidate(ctx, selection, bind, choice)
			if err != nil {
				return nil, err
			}
			result := verified.Asset
			if verified.Result != bind || result.GenerationEvidence == nil || result.SourceAssetID != shot.OriginalID || result.ID != c.AssetID {
				return nil, asset.ErrGalleryChanged
			}
			results[shot.TaskID] = &asset.GalleryInput{OriginalID: shot.OriginalID, SHA256: result.GenerationEvidence.ArtifactHash, Candidate: &c}
			if onlySlot != "" {
				return results, nil
			}
		}
	}
	return results, nil
}

func matchesChatGalleryDeliveryStages(first, rest imageagent.RunProjection) bool {
	if first.Plan.Set == nil || rest.Plan.Set == nil || first.Plan.Set.Gallery == nil || rest.Plan.Set.Gallery == nil ||
		first.Plan.Set.Gallery.Preview != nil || rest.Plan.Set.Gallery.Preview == nil || len(first.Slots) != 1 || len(first.Slots[0].Candidates) != 1 ||
		!reflect.DeepEqual(first.Plan.Set.Route, rest.Plan.Set.Route) {
		return false
	}
	previous := *rest.Plan.Set.Gallery
	preview := *previous.Preview
	previous.Preview = nil
	plan, err := imageagent.ImageSetPlanDigest(first.Plan)
	s := first.Slots[0]
	return err == nil && reflect.DeepEqual(first.Plan.Set.Gallery, &previous) && preview == (imageagent.GalleryPreview{
		RunID: first.Run.ID, PlanRevision: first.Plan.Revision, PlanDigest: plan, ResultDigest: first.ResultDigest, SlotID: s.Slot.ID,
		Attempt: s.Attempt, AssetID: s.Candidates[0].AssetID,
	})
}
