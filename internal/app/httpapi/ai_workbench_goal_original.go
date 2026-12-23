package httpapi

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

type goalOriginalsDependencies struct {
	sources     imageapp.ImageSetSourceReader
	inventories asset.ImageSetInventoryReader
	restricted  string
}

func (a *aiWorkbenchApplication) attachGoalOriginals(sources imageapp.ImageSetSourceReader, restricted string) {
	if a.messageListings == nil || a.messageListings.supply == nil || sources == nil || a.messageListings.supply.Approvals == nil {
		return
	}
	inventories, ok := a.messageListings.supply.Assets.(asset.ImageSetInventoryReader)
	if ok {
		a.messageListings.originals = &goalOriginalsDependencies{sources, inventories, restricted}
	}
}

type goalOriginalPick struct {
	ItemVersion uint64 `json:"itemVersion"`
	OriginalID  string `json:"originalId"`
	Digest      string `json:"expectedSelectionDigest"`
}

// staleOriginalSelection identifies a rejected preview, not a general conflict.
type staleOriginalSelection struct{ requestKey string }

func (staleOriginalSelection) Error() string { return "original selection was stale before acceptance" }

type goalOriginalFrozen struct {
	goalImageTransfer
	Kind         string `json:"kind"`
	Pick         goalOriginalPick
	ExpectedHead asset.ImageInventoryHead
	ApprovalKey  string
	Managed      bool
}

func (r goalImageRoot) inventory(ctx context.Context, d *goalOriginalsDependencies) (asset.ImageSetInventory, error) {
	sc := asset.InventoryScope{TenantID: r.scope.OrganizationID, ProductKey: r.facts.item.Item.Source.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: r.facts.version}
	inv, e := d.inventories.ReadImageSetInventory(ctx, sc)
	if e == nil && inv.Scope != sc {
		e = aiworkbench.ErrProposalStale
	}
	return inv, e
}
func hasOriginalMain(inv asset.ImageSetInventory) bool {
	for _, v := range inv.Assets {
		if v.Role == asset.RoleMain && v.ID != "" {
			return true
		}
	}
	return false
}
func originalAlreadyUsed(o imageagent.AuthorizedAsset, inv asset.ImageSetInventory) bool {
	for _, im := range inv.Assets {
		if im.SourceApproval != nil && (im.SourceAssetID == o.ID || o.URL != "" && o.URL == im.URL || o.ManagedProductOriginalDigest() != "" && asset.ReferenceHash(o.ID, im.URL) == o.ManagedProductOriginalDigest()) {
			return true
		}
	}
	return false
}
func (r goalImageRoot) originalDigest(t preparation.TransferInput, o imageagent.AuthorizedAsset, inv asset.ImageSetInventory) string {
	// A comparison of the exact view, not a credential. Never use it instead of owner reads.
	return collection.Digest([]any{r.owner, r.chat, r.goal, r.apply, r.publication, r.facts.item.Item.Source, r.facts.item.Item.Revision, r.facts.version, r.facts.store.Version, t, goalOriginalDigest(o), inv.Head, inv.ApprovalActionID})
}
func (r goalImageRoot) originalOptions(src imageagent.ImageSetPreparation, t preparation.TransferInput, inv asset.ImageSetInventory) gin.H {
	n := 0
	rows := goalImageOriginalRows(src, func(o imageagent.AuthorizedAsset, row gin.H) bool {
		n++
		if originalAlreadyUsed(o, inv) {
			return false
		}
		row["selectionDigest"] = r.originalDigest(t, o, inv)
		return true
	})
	if n == 0 {
		return goalImageBlocked("该商品还没有可选择的授权原图。")
	}
	return gin.H{"state": "originals", "originals": rows}
}
func (f goalOriginalFrozen) matches(r goalImageRoot) bool {
	item := r.facts.item.Item
	return f.Kind == "original" && f.Pick.ItemVersion == r.facts.version && f.ItemRevision == item.Revision && f.Original == item.Source && f.StoreVersion == r.facts.store.Version && f.Apply == r.apply && f.Publication == r.publication && f.OriginalDigest != "" && f.Transfer.Validate() == nil && f.Transfer.BatchID == item.BatchID && len(f.Transfer.ItemIDs) == 1 && f.Transfer.ItemIDs[0] == item.ID && acquisitionHTTPUUID(f.TransferKey) && acquisitionHTTPUUID(f.ApprovalKey)
}
func (f goalOriginalFrozen) command(sid string) asset.AdoptMissingMainCommand {
	return asset.AdoptMissingMainCommand{ActionID: f.ApprovalKey, Selection: asset.SourceSelectionRequest{ContextKind: asset.ImageDeliverySupplySource, ItemID: sid, OriginalPublicationID: f.Original.PublicationID, OriginalSnapshotVersion: f.Original.Version, EffectiveCatalogVersion: f.Pick.ItemVersion, ApplyReceiptID: f.Apply, TargetPlatform: "product"}, OriginalID: f.Pick.OriginalID, ExpectedHead: f.ExpectedHead, Managed: f.Managed}
}
func (a *aiWorkbenchApplication) readOriginalClaim(ctx context.Context, r goalImageRoot, act workstore.GoalImageAction) (gin.H, error) {
	deps := a.messageListings.originals
	if deps == nil || deps.restricted != "" && deps.restricted != r.scope.OrganizationID {
		return nil, aiworkbench.ErrNotFound
	}
	var f goalOriginalFrozen
	if json.Unmarshal([]byte(act.Input), &f) != nil || !f.matches(r) {
		return nil, aiworkbench.ErrProposalStale
	}
	sid, e := f.transferSource(ctx, a.messageListings.supply.Preparations)
	if errors.Is(e, preparation.ErrNotFound) {
		return goalImageUnknown(act.RequestKey), nil
	}
	if e != nil {
		return nil, e
	}
	receipt, e := a.messageListings.supply.Approvals.ReadMissingMainAdoption(ctx, f.command(sid))
	if errors.Is(e, asset.ErrApprovedAssetsNotReady) {
		return goalImageUnknown(act.RequestKey), nil
	}
	if e != nil {
		return nil, e
	}
	inv, e := r.inventory(ctx, deps)
	if e != nil {
		return nil, e
	}
	if receipt.ActionID != f.ApprovalKey || inv.ApprovalActionID != receipt.ActionID || !hasOriginalMain(inv) {
		return nil, aiworkbench.ErrProposalStale
	}
	return gin.H{"state": "approved", "requestKey": act.RequestKey}, nil
}

func goalImageActionKind(act workstore.GoalImageAction) (string, error) {
	var marker struct{ Kind string }
	if json.Unmarshal([]byte(act.Input), &marker) != nil || marker.Kind != "" && marker.Kind != "edit" && marker.Kind != "original" {
		return "", aiworkbench.ErrProposalStale
	}
	return marker.Kind, nil
}
func (a *aiWorkbenchApplication) originalPrior(ctx context.Context, r goalImageRoot, act workstore.GoalImageAction, key string, in goalOriginalPick) (gin.H, error) {
	kind, e := goalImageActionKind(act)
	if e != nil {
		return nil, e
	}
	switch kind {
	case "", "edit":
		var previous goalImageFrozen
		if json.Unmarshal([]byte(act.Input), &previous) != nil || !previous.matches(r) {
			return nil, aiworkbench.ErrProposalStale
		}
		if key != "" {
			return nil, aiworkbench.ErrIdempotencyConflict
		}
		return gin.H{"state": "editing"}, nil
	case "original":
		var f goalOriginalFrozen
		if json.Unmarshal([]byte(act.Input), &f) != nil || !f.matches(r) {
			return nil, aiworkbench.ErrProposalStale
		}
		if key != "" && (key != act.RequestKey || f.Pick != in) {
			return nil, aiworkbench.ErrIdempotencyConflict
		}
		return a.readOriginalClaim(ctx, r, act)
	default:
		return nil, aiworkbench.ErrProposalStale
	}
}

func (a *aiWorkbenchApplication) goalOriginalRequest(c *gin.Context, ctx context.Context, r goalImageRoot, action string) (gin.H, error) {
	var in goalOriginalPick
	var key string
	var err error
	if action == "adopt-original" {
		key, err = workbenchKey(c)
		if err != nil || workbenchJSONLimit(c, &in, 1024) != nil || in.ItemVersion == 0 || !acquisitionHTTPUUID(in.OriginalID) || len(in.Digest) != 64 || in.Digest != strings.ToLower(in.Digest) {
			return nil, aiworkbench.ErrInvalid
		}
		if _, e := hex.DecodeString(in.Digest); e != nil {
			return nil, aiworkbench.ErrInvalid
		}
		if in.ItemVersion != r.facts.version {
			return nil, aiworkbench.ErrProposalStale
		}
	}
	d := a.messageListings.originals
	if d != nil && d.restricted != "" && d.restricted != r.scope.OrganizationID {
		return nil, aiworkbench.ErrNotFound
	}
	prior, found, e := r.lookup(ctx, a, "prepare")
	if e != nil {
		return nil, e
	}
	if found {
		return a.originalPrior(ctx, r, prior, key, in)
	}
	var inv asset.ImageSetInventory
	enabled := a.messageListings.goalImages && d != nil
	if key == "" {
		var approved, full bool
		if enabled {
			inv, e = r.inventory(ctx, d)
			approved, full = hasOriginalMain(inv), len(inv.Assets) >= asset.MaxApprovedImages
		} else {
			approved, full, e = a.goalMainImageInventory(ctx, r.owner, r.facts)
		}
		if e != nil {
			return nil, e
		}
		if approved {
			// A winning direct action may have committed after the first lookup.
			prior, found, e = r.lookup(ctx, a, "prepare")
			if e != nil {
				return nil, e
			}
			if found {
				return a.originalPrior(ctx, r, prior, key, in)
			}
			return gin.H{"state": "approved"}, nil
		}
		if full {
			return goalImageBlocked(fmt.Sprintf("已有 %d 张已采用的图片，没有主图空位。", asset.MaxApprovedImages)), nil
		}
		if !enabled {
			return goalImageBlocked("原图采用工具尚未配置。"), nil
		}
	} else if !enabled {
		return nil, aiworkbench.ErrUnavailable
	}
	t, e := r.originalTransferInput(ctx, a)
	if e != nil {
		return nil, e
	}
	src, e := r.source(ctx, d.sources, imageagent.ImageSourceOwnProduct, r.goal.ItemID)
	if e != nil {
		return nil, e
	}
	if key == "" {
		return r.originalOptions(src, t, inv), nil
	}
	o, ok := originalRef(src, in.OriginalID)
	if !ok {
		return nil, aiworkbench.ErrProposalStale
	}
	// One admission decision for every asset-head change: recheck the
	// writable root and the authorized inventory immediately before claiming.
	ctx, current, e := a.imageRoot(ctx, r.scope, r.chat, r.message, true)
	if e != nil {
		return nil, e
	}
	if !r.current(current) {
		return nil, aiworkbench.ErrProposalStale
	}
	inv, e = r.inventory(ctx, d)
	if e != nil {
		return nil, e
	}
	if hasOriginalMain(inv) || len(inv.Assets) >= asset.MaxApprovedImages ||
		originalAlreadyUsed(o, inv) || r.originalDigest(t, o, inv) != in.Digest {
		// Only this pre-claim branch can prove rejection. Never convert a
		// claim/transfer/approval failure or a missing receipt into retry permission.
		prior, found, e := r.lookup(ctx, a, "prepare")
		if e != nil {
			return nil, e
		}
		if found {
			return a.originalPrior(ctx, r, prior, key, in)
		}
		return nil, staleOriginalSelection{requestKey: key}
	}
	f := goalOriginalFrozen{goalImageTransfer: r.newTransfer(t, o), Kind: "original", Pick: in, ExpectedHead: inv.Head, ApprovalKey: uuid.NewString(), Managed: o.ManagedProductOriginalDigest() != ""}
	first, e := r.claim(ctx, a, "prepare", key, f)
	if e != nil && !errors.Is(e, aiworkbench.ErrIdempotencyConflict) {
		return nil, e
	}
	if first {
		if e = a.startOriginal(ctx, r, f); e != nil {
			return nil, e
		}
	}
	prior, found, e = r.lookup(ctx, a, "prepare")
	if e != nil {
		return nil, e
	}
	if !found {
		return nil, aiworkbench.ErrIdempotencyConflict
	}
	return a.originalPrior(ctx, r, prior, key, in)
}

func (a *aiWorkbenchApplication) startOriginal(ctx context.Context, r goalImageRoot, f goalOriginalFrozen) error {
	if e := a.checkImageBeforeWrite(ctx, r); e != nil {
		return e
	}
	d := a.messageListings.originals
	inv, e := r.inventory(ctx, d)
	if e != nil {
		return e
	}
	if inv.Head != f.ExpectedHead {
		return aiworkbench.ErrProposalStale
	}
	sid, e := a.transferChosenOriginal(ctx, r, f.goalImageTransfer, f.Pick.OriginalID, d.sources)
	if e != nil {
		return e
	}
	_, e = a.messageListings.supply.Approvals.AdoptMissingMain(ctx, f.command(sid))
	return e
}
