package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

type goalImageRoot struct {
	chat, message      string
	scope              aiworkbench.Scope
	owner              collection.Scope
	facts              messageListingItemFacts
	goal               workstore.ListingGoal
	apply, publication string
}

func (a *aiWorkbenchApplication) imageRoot(ctx context.Context, scope aiworkbench.Scope, chat, msg string, write bool) (context.Context, goalImageRoot, error) {
	var r goalImageRoot
	cp, lp, ip := authz.PermissionWorkbenchChatRead, authz.PermissionWorkbenchListingRead, authz.PermissionImageAgentRead
	if write {
		cp, lp, ip = authz.PermissionWorkbenchChatUse, authz.PermissionWorkbenchListingManage, authz.PermissionImageAgentWrite
	}
	ctx, member, err := a.goalAccess(ctx, scope, chat, cp, lp, !write)
	if err != nil {
		return ctx, r, err
	}
	ctx, err = a.scopeIdentity(ctx, scope, ip)
	if err != nil {
		return ctx, r, err
	}
	selected, ok, err := a.store.ListingGoal(ctx, scope, chat, msg, member)
	if err != nil {
		return ctx, r, err
	}
	if !ok {
		return ctx, r, aiworkbench.ErrNotFound
	}
	origin, _, err := a.protectedListingEligibility(ctx, scope, chat, msg, member)
	if err != nil {
		return ctx, r, err
	}
	if !origin.acceptsItemID(selected.ItemID) {
		return ctx, r, aiworkbench.ErrNotFound
	}
	r = goalImageRoot{chat: chat, message: msg, scope: scope, owner: collection.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: member}, goal: selected}
	r.facts, err = a.currentMessageListingItem(ctx, scope, r.owner, selected.ItemID, selected.StoreID)
	if err != nil {
		return ctx, r, err
	}
	item := r.facts.item.Item
	if !origin.acceptsItem(item) {
		return ctx, r, aiworkbench.ErrNotFound
	}
	rr := a.messageListings.supply.Products.(listingapp.EffectiveProductReader)
	original, err := rr.Snapshots.GetSnapshot(ctx, catalog.SnapshotIdentity{TenantID: scope.OrganizationID, ProductKey: item.Source.ProductKey}, item.Source.Version)
	if err != nil || original.PublicationID != item.Source.PublicationID {
		return ctx, r, aiworkbench.ErrProposalStale
	}
	adopted, err := rr.AdoptedContent(ctx, r.owner, original)
	if err != nil {
		return ctx, r, err
	}
	r.publication = original.PublicationID
	if adopted != nil {
		if adopted.Version != r.facts.version {
			return ctx, r, aiworkbench.ErrProposalStale
		}
		r.apply, r.publication = adopted.ApplyReceiptID, adopted.PublicationID
	} else if original.Version != r.facts.version {
		return ctx, r, aiworkbench.ErrProposalStale
	}
	return ctx, r, nil
}
func (r goalImageRoot) exec(id string) imageagent.ExecutionIdentity {
	return imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, TenantID: r.scope.OrganizationID, UserID: r.scope.ActorID, MemberID: r.owner.MemberID, BusinessTaskID: id}
}
func (r goalImageRoot) source(ctx context.Context, reader imageapp.ImageSetSourceReader, kind imageagent.ImageSourceContextKind, id string) (imageagent.ImageSetPreparation, error) {
	p, err := reader.ReadImageSetSource(ctx, r.exec(id), imageagent.PrepareImageSetInput{ContextKind: kind, ContextID: id, EffectiveCatalogVersion: r.facts.version, OriginalCatalogVersion: r.facts.item.Item.Source.Version, ApplyReceiptID: r.apply, Target: imageagent.ImageTargetSelection{Platform: "product"}, DescribeOriginalSource: true, ListManagedOriginals: true})
	b, s := p.Source, r.facts.item.Item.Source
	if err != nil {
		return p, err
	}
	if p.HistoricalSource || p.GeneratedArtwork || !p.OwnProduct || b.ContextKind != kind || b.OperationID != id || b.ProductID != s.ProductKey || b.OriginalPublicationID != s.PublicationID || b.OriginalVersion != s.Version || b.EffectiveVersion != r.facts.version || b.ApplyReceiptID != r.apply || p.EffectivePublicationID != r.publication {
		return p, aiworkbench.ErrProposalStale
	}
	return p, nil
}

type goalImagePrepare struct {
	ItemVersion uint64 `json:"itemVersion"`
	OriginalID  string `json:"originalId"`
	OptionID    string `json:"optionId"`
}
type goalImageOption struct {
	Template                         agentconfig.TemplateRef
	Task, ModeRevision, AgentVersion string
	Route                            imageagent.ImageRouteSelection
	Label                            string `json:"-"`
}
type goalImageTransfer struct {
	Transfer                           preparation.TransferInput
	TransferKey                        string
	ItemRevision                       int64
	StoreVersion                       uint64
	Original                           collection.Source
	Apply, Publication, OriginalDigest string
}

type goalImageFrozen struct {
	goalImageTransfer
	Pick     goalImagePrepare
	Option   goalImageOption
	ImageKey string
}

func goalImageMainTask(t *agentconfig.SetTemplate) string {
	if t == nil {
		return ""
	}
	id := ""
	for _, task := range t.Carousel {
		if task.Purpose == "product_identity" {
			if id != "" {
				return ""
			}
			id = task.ID
		}
	}
	return id
}

var (
	errGoalImageTemplate = fmt.Errorf("main image template: %w", imageagent.ErrCommandBlocked)
	errGoalImageBudget   = fmt.Errorf("main image exceeds run ceiling: %w", imageagent.ErrCommandBlocked)
	errGoalImageMode     = fmt.Errorf("main image mode: %w", imageagent.ErrCommandBlocked)
)

func (r goalImageRoot) options(ctx context.Context, img *fullImageApplication) ([]goalImageOption, error) {
	if img.memberConfiguration == nil || img.memberSettingsAccess == nil || img.memberSettingsAccess(ctx, r.owner) != nil {
		return nil, aiworkbench.ErrNotFound
	}
	s := agent.Scope{OrganizationID: r.scope.OrganizationID, ActorID: r.scope.ActorID}
	cfg, err := img.memberConfiguration.ReadAgent(ctx, s, agentconfig.ImageAgentID)
	if err != nil {
		return nil, err
	}
	if cfg.Activation != "ENABLED" || cfg.DefaultTemplate == nil {
		return nil, errGoalImageTemplate
	}
	ref := *cfg.DefaultTemplate
	ver, err := agentconfig.ParseModeRevision(ref.Revision)
	if err != nil || ver == 0 {
		return nil, errGoalImageTemplate
	}
	t, err := img.memberConfiguration.ReadTemplate(ctx, s, agentconfig.ImageAgentID, ref.TemplateID, ver)
	if err != nil || t.Lifecycle != "ACTIVE" || t.TemplateID != ref.TemplateID || t.Revision != ref.Revision || t.TargetPlatform != "product" || !t.TemplateInput.Valid() {
		return nil, errGoalImageTemplate
	}
	task := goalImageMainTask(t.Image)
	if task == "" {
		return nil, errGoalImageTemplate
	}
	mode, err := img.memberConfiguration.ReadExecutionMode(ctx, agent.ExecutionIdentity{OrganizationID: r.scope.OrganizationID, ActorID: r.scope.ActorID, MemberID: r.owner.MemberID}, agentconfig.ResolvedModeSubject{Subject: agentconfig.ModeSubject{Kind: agentconfig.RegisteredAgentSubject, ID: agentconfig.ImageAgentID}, Definition: commercetool.AgentRef{ID: agentconfig.ImageAgentID, Version: agentconfig.ImageAgentVersion}})
	if err != nil {
		return nil, err
	}
	if mode.Subject.Kind != agentconfig.RegisteredAgentSubject || mode.Subject.ID != agentconfig.ImageAgentID || !mode.Mode.Valid() || mode.Mode == agent.ModeReadOnly || mode.Revision == "" {
		return nil, errGoalImageMode
	}
	reader, ok := img.quotes.(imageagent.ImageGenerationOptionsReader)
	if !ok {
		return nil, imageagent.ErrBudgetQuoteUnavailable
	}
	rows, err := reader.ReadImageGenerationOptions(ctx, r.exec(r.goal.ItemID))
	if err != nil {
		return nil, err
	}
	var out []goalImageOption
	var unpriced, overBudget bool
	for _, row := range rows {
		if row.Route == nil || !row.Route.Valid() || row.Ability == "generation" {
			continue
		}
		if row.UnitVersion != "ai-micropoint-v1" || row.Points <= 0 {
			unpriced = true
			continue
		}
		q, err := img.quotes.ReadImageGenerationQuote(ctx, r.exec(r.goal.ItemID), row.Route)
		if err != nil || !q.Valid() || q.UsesProviderUsage() || q.Points != row.Points {
			unpriced = true
			continue
		}
		if !q.AllowsProductImageSlotReferences() {
			continue
		}
		if !img.service.ImageQuoteFitsRunCeiling(row.UnitVersion, 1, q.Points) {
			overBudget = true
			continue
		}
		channel := row.ChannelName
		if channel == "" {
			channel = row.Provider
		}
		label := t.Name + " · " + row.Model
		if channel != "" {
			label = t.Name + " · " + channel + " / " + row.Model
		}
		out = append(out, goalImageOption{Template: ref, Task: task, ModeRevision: mode.Revision, AgentVersion: agentconfig.ImageAgentVersion, Route: *row.Route, Label: label})
	}
	if len(out) == 0 && overBudget {
		return nil, errGoalImageBudget
	}
	if len(out) == 0 && unpriced {
		return nil, imageagent.ErrBudgetQuoteUnavailable
	}
	return out, nil
}

// Both human adoption and editing use the same recorded transfer action.
func (a *aiWorkbenchApplication) transferChosenOriginal(ctx context.Context, r goalImageRoot, f goalImageTransfer, originalID string, reader imageapp.ImageSetSourceReader) (string, error) {
	if e := a.checkImageBeforeWrite(ctx, r); e != nil {
		return "", e
	}
	supply := a.messageListings.supply.Preparations
	if _, e := supply.Transfer(ctx, f.TransferKey, f.Transfer); e != nil {
		return "", e
	}
	sid, e := f.transferSource(ctx, supply)
	if e != nil {
		return "", e
	}
	src, e := r.source(ctx, reader, imageagent.ImageSourceListing, sid)
	if e != nil {
		return "", e
	}
	ref, ok := originalRef(src, originalID)
	if !ok || goalOriginalDigest(ref) != f.OriginalDigest {
		return "", aiworkbench.ErrProposalStale
	}
	if e = a.checkImageBeforeWrite(ctx, r); e != nil {
		return "", e
	}
	return sid, nil
}
func (r goalImageRoot) lookup(ctx context.Context, a *aiWorkbenchApplication, stage string) (workstore.GoalImageAction, bool, error) {
	return a.store.GoalImageAction(ctx, r.scope, r.chat, r.message, r.owner.MemberID, r.facts.version, stage)
}
func (r goalImageRoot) claim(ctx context.Context, a *aiWorkbenchApplication, stage, key string, value any) (bool, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return false, err
	}
	return a.store.ClaimGoalImageAction(ctx, r.scope, r.chat, r.message, r.owner.MemberID, r.facts.version, workstore.GoalImageAction{Stage: stage, RequestKey: key, Input: string(raw)})
}
func (f goalImageFrozen) matches(r goalImageRoot) bool {
	item := r.facts.item.Item
	return f.Pick.ItemVersion == r.facts.version && f.Pick.OptionID == collection.Digest(f.Option) &&
		f.ItemRevision == item.Revision && f.Original == item.Source && f.StoreVersion == r.facts.store.Version &&
		f.Apply == r.apply && f.Publication == r.publication && f.OriginalDigest != "" &&
		f.Transfer.Validate() == nil && f.Transfer.BatchID == item.BatchID && len(f.Transfer.ItemIDs) == 1 &&
		f.Transfer.ItemIDs[0] == item.ID && acquisitionHTTPUUID(f.TransferKey) && acquisitionHTTPUUID(f.ImageKey)
}
func (f goalImageFrozen) imageInput(id string) imageagent.PrepareImageSetInput {
	return imageagent.PrepareImageSetInput{ContextKind: imageagent.ImageSourceListing, ContextID: id, RequestID: f.ImageKey, EffectiveCatalogVersion: f.Pick.ItemVersion, ApplyReceiptID: f.Apply, Template: &f.Option.Template, ExpectedModeRevision: f.Option.ModeRevision, Route: &f.Option.Route, Target: imageagent.ImageTargetSelection{Platform: "product"}, Text: &imageagent.ImageTextSelection{Mode: "none"}, SelectedTaskIDs: []string{f.Option.Task}, PerSlot: &imageagent.ImageSetSlotReferences{Selections: []imageagent.ImageSetSlotOriginal{{TaskID: f.Option.Task, OriginalID: f.Pick.OriginalID}}}}
}
func (f goalImageTransfer) transferSource(ctx context.Context, s *preparation.Service) (string, error) {
	receipt, err := s.ReadTransfer(ctx, f.TransferKey, f.Transfer)
	if err != nil {
		return "", err
	}
	p := receipt.Preparation
	if p.SourceBatchID != f.Transfer.BatchID || p.SourceRevision != f.Transfer.ExpectedRevision || p.Count != 1 {
		return "", aiworkbench.ErrProposalStale
	}
	found, err := s.ListSources(ctx, p.ID, preparation.Query{Limit: 2})
	if err != nil {
		return "", err
	}
	if found.Total != 1 || len(found.Items) != 1 {
		return "", aiworkbench.ErrProposalStale
	}
	row := found.Items[0]
	if row.Source != f.Original || row.Source.Kind != "own" || row.CollectionRevision != f.ItemRevision || row.PreparationID != p.ID || row.CollectionItemID != f.Transfer.ItemIDs[0] || !acquisitionHTTPUUID(row.ID) {
		return "", aiworkbench.ErrProposalStale
	}
	return row.ID, nil
}
func originalRef(src imageagent.ImageSetPreparation, id string) (imageagent.AuthorizedAsset, bool) {
	for _, o := range src.Catalog.Assets {
		if o.ID == id && o.Type == imageagent.AuthorizedAssetSource {
			return o, true
		}
	}
	return imageagent.AuthorizedAsset{}, false
}
func (r goalImageRoot) freeze(ctx context.Context, a *aiWorkbenchApplication, img *fullImageApplication, in goalImagePrepare) (goalImageFrozen, error) {
	var f goalImageFrozen
	if in.ItemVersion != r.facts.version {
		return f, aiworkbench.ErrProposalStale
	}
	src, err := r.source(ctx, img.readSources, imageagent.ImageSourceOwnProduct, r.goal.ItemID)
	if err != nil {
		return f, err
	}
	o, ok := originalRef(src, in.OriginalID)
	if !ok {
		return f, aiworkbench.ErrNotFound
	}
	opts, err := r.options(ctx, img)
	if err != nil {
		return f, err
	}
	var match goalImageOption
	for _, op := range opts {
		if collection.Digest(op) == in.OptionID {
			match = op
			break
		}
	}
	if match.Task == "" {
		return f, aiworkbench.ErrProposalStale
	}
	f.goalImageTransfer, err = r.freezeTransfer(ctx, a, o)
	if err != nil {
		return f, err
	}
	f.Pick, f.Option, f.ImageKey = in, match, uuid.NewString()
	return f, nil
}
func (r goalImageRoot) freezeTransfer(ctx context.Context, a *aiWorkbenchApplication, o imageagent.AuthorizedAsset) (goalImageTransfer, error) {
	t, err := r.originalTransferInput(ctx, a)
	if err != nil {
		return goalImageTransfer{}, err
	}
	return r.newTransfer(t, o), nil
}
func (r goalImageRoot) originalTransferInput(ctx context.Context, a *aiWorkbenchApplication) (preparation.TransferInput, error) {
	item := r.facts.item.Item
	batch, err := a.messageListings.items.ReadBatch(ctx, item.BatchID)
	if err != nil || batch.ArchivedAt != nil || batch.ID != item.BatchID || batch.Revision < 1 || batch.Kind != "own" {
		return preparation.TransferInput{}, aiworkbench.ErrProposalStale
	}
	return preparation.TransferInput{BatchID: batch.ID, ExpectedRevision: batch.Revision, ItemIDs: []string{item.ID}}, nil
}
func (r goalImageRoot) newTransfer(t preparation.TransferInput, o imageagent.AuthorizedAsset) goalImageTransfer {
	item := r.facts.item.Item
	return goalImageTransfer{Original: item.Source, OriginalDigest: goalOriginalDigest(o), Transfer: t, TransferKey: uuid.NewString(), ItemRevision: item.Revision, StoreVersion: r.facts.store.Version, Apply: r.apply, Publication: r.publication}
}
func goalOriginalDigest(o imageagent.AuthorizedAsset) string {
	return collection.Digest([]string{o.ID, o.URL, o.SourceURL, o.ManagedProductOriginalDigest()})
}
func goalImageWriteError(err error) error {
	switch {
	case errors.Is(err, imageagent.ErrIdentityRequired), errors.Is(err, imageagent.ErrRunNotFound):
		return aiworkbench.ErrNotFound
	case errors.Is(err, imageagent.ErrValidation):
		return aiworkbench.ErrInvalid
	case errors.Is(err, asset.ErrUploadedOriginalsChanged), errors.Is(err, imageagent.ErrRevisionConflict), errors.Is(err, imageagent.ErrCommandBlocked), errors.Is(err, imageagent.ErrBudgetQuoteUnavailable):
		return aiworkbench.ErrProposalStale
	default:
		return messageListingError(err)
	}
}
func (r goalImageRoot) verifiedRun(ctx context.Context, img *fullImageApplication, f goalImageFrozen, sourceID string) (imageagent.RunProjection, error) {
	src, err := r.source(ctx, img.readSources, imageagent.ImageSourceListing, sourceID)
	if err != nil {
		return imageagent.RunProjection{}, err
	}
	o, ok := originalRef(src, f.Pick.OriginalID)
	if !ok || goalOriginalDigest(o) != f.OriginalDigest {
		return imageagent.RunProjection{}, aiworkbench.ErrProposalStale
	}
	p, err := img.runs().GetPreparedImageSet(ctx, imageagent.ImageSourceListing, sourceID, f.ImageKey)
	if err != nil {
		return p, err
	}
	identity, _ := authidentity.AuthenticatedIdentityFromContext(ctx)
	if err = validateFullImageRun(identity, imageagent.ImageSourceListing, sourceID, p.Run.ID, p); err != nil {
		return p, err
	}
	s := p.Plan.Set
	b := s.Source
	if !b.OwnProduct || b.ProductID != f.Original.ProductKey || b.OriginalPublicationID != f.Original.PublicationID ||
		b.OriginalVersion != f.Original.Version || b.ApplyReceiptID != f.Apply || b.EffectiveVersion != f.Pick.ItemVersion {
		return p, aiworkbench.ErrProposalStale
	}
	if s.Autonomous != nil || s.Gallery != nil || s.ColorImages != nil || s.Regeneration != nil || !s.PerSlotReferences ||
		s.Target.Platform != "product" || s.Text == nil || s.Text.Mode != "none" || s.Route == nil || *s.Route != f.Option.Route ||
		p.Run.Mode != imageagent.RunModeManual || p.Run.IdempotencyKey != f.ImageKey || len(p.Plan.Slots) != 1 {
		return p, aiworkbench.ErrProposalStale
	}
	slot := p.Plan.Slots[0]
	if slot.ID != f.Option.Task || slot.Role != imageagent.SlotRoleMain || slot.Recipe == nil || slot.Recipe.Purpose != "product_identity" ||
		len(slot.SourceAssetIDs) != 1 || slot.SourceAssetIDs[0] != o.ID || len(slot.Recipe.References) != 1 || slot.Recipe.References[0].AssetID != o.ID || slot.Recipe.References[0].SHA256 == "" {
		return p, aiworkbench.ErrProposalStale
	}
	return p, nil
}

// After the FINAL item/store binding, project only the exact already committed
// transfer from this root. There is nothing to dispatch or claim in the supply
// owner. GET remains read-only, including after losing the binding response.
func (a *aiWorkbenchApplication) inheritGoalImageTransfer(ctx context.Context, scope aiworkbench.Scope, chat, member string, b aiworkbench.MessageListingBinding, beforeBind *messageListingItemFacts) (aiworkbench.MessageListingBinding, error) {
	if !a.messageListings.goals || b.Selection.SourceID != "" {
		return b, nil
	}
	g, ok, e := a.store.ListingGoal(ctx, scope, chat, b.MessageID, member)
	if e != nil || !ok {
		return b, e
	}
	act, ok, e := a.store.GoalImageAction(ctx, scope, chat, b.MessageID, member, b.Selection.ItemVersion, "prepare")
	if e != nil || !ok {
		return b, e
	}
	var f struct {
		goalImageTransfer
		Kind string
		Pick struct{ ItemVersion uint64 }
	}
	if json.Unmarshal([]byte(act.Input), &f) != nil || f.Kind != "" && f.Kind != "original" || f.Pick.ItemVersion != b.Selection.ItemVersion || g.ItemID != b.Selection.ItemID || g.StoreID != b.Selection.StoreID || f.StoreVersion != b.Selection.StoreVersion || len(f.Transfer.ItemIDs) != 1 || f.Transfer.ItemIDs[0] != g.ItemID || f.Transfer.Validate() != nil {
		return b, aiworkbench.ErrProposalStale
	}
	if beforeBind != nil {
		item := beforeBind.item.Item
		if f.Original != item.Source || item.ID != g.ItemID || item.BatchID != f.Transfer.BatchID || item.Revision != f.ItemRevision || beforeBind.version != f.Pick.ItemVersion {
			return b, aiworkbench.ErrProposalStale
		}
	}
	if beforeBind != nil && f.Kind == "original" {
		ctx, r, err := a.imageRoot(ctx, scope, chat, b.MessageID, true)
		if err != nil {
			return b, err
		}
		status, err := a.readOriginalClaim(ctx, r, act)
		if err != nil {
			return b, err
		}
		if status["state"] != "approved" {
			return b, aiworkbench.ErrProposalStale
		}
	}
	_, e = f.transferSource(ctx, a.messageListings.supply.Preparations)
	if e != nil {
		return b, e
	}
	s, e := aiworkbench.NewMessageListingStage(aiworkbench.MessageListingTransfer, f.TransferKey, f.Transfer)
	if e != nil {
		return b, e
	}
	if old := messageListingStage(b, s.Kind); old.Key != "" {
		if old != s {
			return b, aiworkbench.ErrIdempotencyConflict
		}
		return b, nil
	}
	b.Stages = append(b.Stages, s)
	return b, nil
}
