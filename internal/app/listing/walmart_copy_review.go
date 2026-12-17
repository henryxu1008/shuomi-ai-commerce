package listingapp

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/copydraft"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/walmart"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

var ErrLocalWalmartValidation = errors.New("listing details did not pass the saved Walmart rule")

type WalmartCopyReview struct {
	Drafts  *WalmartSavedDrafts
	Rules   RetainedWalmartRules
	Assets  asset.ApprovedInventoryReader
	Capture *WalmartCopyRuleCapture
	now     func() time.Time
}

type WalmartReviewImage struct {
	ID     string `json:"id"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}
type WalmartReviewOptions struct {
	ItemID               string                      `json:"itemId"`
	StoreID              string                      `json:"storeId"`
	DraftID              string                      `json:"draftId"`
	Revision             int64                       `json:"revision"`
	State                string                      `json:"state"`
	SourceSKU            string                      `json:"sourceSKU,omitempty"`
	Rules                []copydraft.RuleRef         `json:"rules"`
	RuleCaptureAvailable bool                        `json:"ruleCaptureAvailable,omitempty"`
	PendingRule          *copydraft.RuleCaptureState `json:"pendingRule,omitempty"`
	Images               []WalmartReviewImage        `json:"images"`
}
type WalmartReviewRequirements struct {
	ItemID           string                    `json:"itemId"`
	StoreID          string                    `json:"storeId"`
	DraftID          string                    `json:"draftId"`
	Rule             copydraft.RuleRef         `json:"rule"`
	Fields           []walmart.CompletionField `json:"fields"`
	ConditionChoices []string                  `json:"conditionChoices,omitempty"`
}
type WalmartReviewPreview struct {
	ItemID   string            `json:"itemId"`
	StoreID  string            `json:"storeId"`
	DraftID  string            `json:"draftId"`
	Revision int64             `json:"revision"`
	Rule     copydraft.RuleRef `json:"rule"`
	Digest   string            `json:"digest"`
}
type WalmartReviewView struct {
	State      string                `json:"state"`
	Input      copydraft.ReviewInput `json:"input"`
	Rule       copydraft.RuleRef     `json:"rule"`
	ReviewedAt time.Time             `json:"reviewedAt"`
}

type copyReviewSession struct {
	item   collection.Item
	target selectedCopyTarget
	source copyApproval
	draft  copydraft.Revision
}

func (s *WalmartCopyReview) time() time.Time {
	if s.now != nil {
		return s.now().UTC()
	}
	return time.Now().UTC()
}
func (s *WalmartCopyReview) load(ctx context.Context, itemID, storeID string, manage bool) (copyReviewSession, error) {
	var state copyReviewSession
	if s == nil || s.Drafts == nil || s.Drafts.Drafts == nil || s.Assets == nil || ctx == nil {
		return state, preparation.ErrUnavailable
	}
	scope, item, t, err := s.Drafts.context(ctx, itemID, storeID, manage)
	if err != nil {
		return state, err
	}
	row, err := s.Drafts.Drafts.Latest(ctx, t.Target)
	if err != nil {
		return state, err
	}
	if !row.Valid() || row.Target != t.Target || row.TargetProof != t.Proof() {
		return state, preparation.ErrForbidden
	}
	source, err := s.Drafts.Reuse.approvedCopy(ctx, scope, item, row.Origin.ReceiptID)
	if err != nil {
		return state, err
	}
	if source.origin != row.Origin {
		return state, preparation.ErrForbidden
	}
	return copyReviewSession{item: item, target: t, source: source, draft: row}, nil
}
func (s *WalmartCopyReview) recheck(ctx context.Context, state copyReviewSession, manage bool) error {
	if err := s.Drafts.Reuse.recheck(ctx, state.target.Scope, state.item, manage); err != nil {
		return err
	}
	return s.Drafts.checkAccess(ctx, state.target, state.source.store, manage)
}
func assetScope(r copydraft.Revision) asset.InventoryScope {
	return asset.InventoryScope{TenantID: r.Target.Scope.OrganizationID, ProductKey: r.Target.ProductKey,
		TargetPlatform: copydraft.Platform, SourceSnapshotVersion: r.Origin.ProductVersion}
}
func (s *WalmartCopyReview) inventory(ctx context.Context, r copydraft.Revision) (asset.ApprovedAssetInventory, error) {
	scope := assetScope(r)
	inv, err := s.Assets.GetApprovedInventory(ctx, scope)
	if errors.Is(err, asset.ErrApprovedAssetsNotReady) {
		return asset.ApprovedAssetInventory{Scope: scope, Assets: []asset.ApprovedAsset{}}, nil
	}
	if err != nil || inv.Scope != scope {
		return asset.ApprovedAssetInventory{}, preparation.ErrUnavailable
	}
	return inv, nil
}
func approvedMain(a asset.ApprovedAsset) bool {
	u, e := url.Parse(a.URL)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Fragment == "" && u.Opaque == "" &&
		authidentity.IsBoundedIdentifier(a.ID) && a.Role == asset.RoleMain && a.Width > 0 && a.Height > 0
}
func reviewImage(in asset.ApprovedAssetInventory, id string) (asset.ApprovedAsset, bool) {
	var out asset.ApprovedAsset
	hits := 0
	for _, a := range in.Assets {
		if a.ID == id {
			hits++
			out = a
		}
	}
	return out, hits == 1 && approvedMain(out)
}
func (s *WalmartCopyReview) Options(ctx context.Context, itemID, storeID string) (WalmartReviewOptions, error) {
	if ctx == nil {
		return WalmartReviewOptions{}, preparation.ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, preparation.Timeout)
	defer cancel()
	v, e := s.load(ctx, itemID, storeID, true)
	if e != nil {
		return WalmartReviewOptions{}, e
	}
	out := WalmartReviewOptions{ItemID: itemID, StoreID: storeID, DraftID: v.draft.ID, Revision: v.draft.Revision,
		Rules: []copydraft.RuleRef{}, Images: []WalmartReviewImage{}, State: "ready"}
	switch {
	case v.source.summary.State != "available":
		out.State = "outdated"
	case strings.TrimSpace(v.draft.Content.Title) == "" || strings.TrimSpace(v.draft.Content.Description) == "":
		out.State = "text_missing"
	case len(v.source.sourceSKUs) != 1 || strings.TrimSpace(v.source.sourceSKUs[0]) != v.source.sourceSKUs[0] || v.source.sourceSKUs[0] == "":
		out.State = "sku_required"
	default:
		out.SourceSKU = v.source.sourceSKUs[0]
		if s.RuleCaptureEnabled() {
			out.RuleCaptureAvailable = true
			queued, e := s.Capture.Repository.PendingRule(ctx, v.draft.RuleSlot())
			if e == nil && queued.DraftID == v.draft.ID && queued.Revision == v.draft.Revision {
				out.PendingRule = &queued
			}
			if e != nil && !errors.Is(e, preparation.ErrNotFound) {
				return WalmartReviewOptions{}, e
			}
		}
		rules, e := s.Rules.List(ctx, v.draft, s.time())
		if e != nil && !errors.Is(e, preparation.ErrNotFound) {
			return WalmartReviewOptions{}, e
		}
		if len(rules) == 0 {
			out.State = "rules_unavailable"
			break
		}
		out.Rules = rules
		inv, e := s.inventory(ctx, v.draft)
		if e != nil {
			return WalmartReviewOptions{}, e
		}
		ids := make(map[string]int, len(inv.Assets))
		for _, a := range inv.Assets {
			ids[a.ID]++
		}
		for _, a := range inv.Assets {
			if ids[a.ID] == 1 && approvedMain(a) {
				out.Images = append(out.Images, WalmartReviewImage{a.ID, a.Width, a.Height})
				if len(out.Images) == 40 {
					break
				}
			}
		}
		if len(out.Images) == 0 {
			out.State = "image_missing"
		}
	}
	if e = s.recheck(ctx, v, true); e != nil {
		return WalmartReviewOptions{}, e
	}
	return out, nil
}
func (s *WalmartCopyReview) Requirements(ctx context.Context, itemID, storeID, ruleID string) (WalmartReviewRequirements, error) {
	if ctx == nil || !collection.ValidID(ruleID) {
		return WalmartReviewRequirements{}, preparation.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, preparation.Timeout)
	defer cancel()
	v, e := s.load(ctx, itemID, storeID, true)
	if e != nil {
		return WalmartReviewRequirements{}, e
	}
	if v.source.summary.State != "available" {
		return WalmartReviewRequirements{}, preparation.ErrConflict
	}
	r, e := s.Rules.Read(ctx, v.draft, ruleID, s.time())
	if e != nil {
		return WalmartReviewRequirements{}, e
	}
	requirements, e := r.snapshot.CompletionRequirements()
	if e != nil {
		return WalmartReviewRequirements{}, e
	}
	if e = s.recheck(ctx, v, true); e != nil {
		return WalmartReviewRequirements{}, e
	}
	return WalmartReviewRequirements{ItemID: itemID, StoreID: storeID, DraftID: v.draft.ID, Rule: r.ref, Fields: requirements.Fields, ConditionChoices: requirements.ConditionChoices}, nil
}

func (s *WalmartCopyReview) validate(ctx context.Context, v copyReviewSession, in copydraft.ReviewInput) (copydraft.LocalReview, error) {
	if !in.Valid() {
		return copydraft.LocalReview{}, preparation.ErrInvalid
	}
	if v.source.summary.State != "available" || v.draft.ID != in.DraftID || v.draft.Revision != in.ExpectedRevision {
		return copydraft.LocalReview{}, preparation.ErrConflict
	}
	if len(v.source.sourceSKUs) != 1 || v.source.sourceSKUs[0] != in.SourceSKU ||
		strings.TrimSpace(v.draft.Content.Title) == "" || strings.TrimSpace(v.draft.Content.Description) == "" {
		return copydraft.LocalReview{}, ErrLocalWalmartValidation
	}
	r, e := s.Rules.Read(ctx, v.draft, in.RuleRecordID, s.time())
	if e != nil {
		return copydraft.LocalReview{}, e
	}
	fields, e := r.snapshot.CompletionFields()
	if e != nil {
		return copydraft.LocalReview{}, e
	}
	attributes, visible, e := walmart.CompletionValues(fields, in.Values)
	if e != nil {
		return copydraft.LocalReview{}, ErrLocalWalmartValidation
	}
	inv, e := s.inventory(ctx, v.draft)
	if e != nil {
		return copydraft.LocalReview{}, e
	}
	img, ok := reviewImage(inv, in.MainImageID)
	if !ok {
		return copydraft.LocalReview{}, preparation.ErrConflict
	}
	visible["productName"] = v.draft.Content.Title
	visible["shortDescription"] = v.draft.Content.Description
	visible["mainImageUrl"] = img.URL
	testSKU := walmart.SKUInput{SourceSKUKey: in.SourceSKU, Identifier: in.Identifier, Condition: in.Condition, Price: json.Number(in.Price),
		ShippingWeight: json.Number(in.ShippingWeight), Attributes: attributes, Visible: visible}
	// Build exact wire material only in memory. No Target, submission key,
	// remotely usable payload, or platform/asset call leaves this process.
	d, e := walmart.BuildDraft(walmart.DraftInput{Selection: r.snapshot.Selection, SKUs: []walmart.SKUInput{testSKU}}, r.snapshot,
		walmart.SKUNamespace(r.store.SupplierIdentityHash, r.store.Walmart.GrantID), v.target.ProductKey, v.source.sourceSKUs)
	if e != nil {
		return copydraft.LocalReview{}, ErrLocalWalmartValidation
	}
	out := copydraft.LocalReview{Input: in, Rule: r.ref, WireHash: d.WireHash, ImageHash: collection.Digest(img),
		RuleBindingHash: r.bindingHash()}
	out.Digest = collection.Digest(struct {
		Site, Language, Target, TargetProof, OriginProof, TextHash string
		Review                                                     copydraft.LocalReview
	}{copydraft.Market, copydraft.Language, v.target.ID(), v.target.Proof(), v.source.origin.Proof(v.target.Scope, v.item), collection.Digest(v.draft.Content), out})
	return out, nil
}

func (s *WalmartCopyReview) Prepare(ctx context.Context, itemID, storeID string, in copydraft.ReviewInput) (WalmartReviewPreview, error) {
	if ctx == nil || !in.Valid() {
		return WalmartReviewPreview{}, preparation.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, preparation.Timeout)
	defer cancel()
	v, e := s.load(ctx, itemID, storeID, true)
	if e != nil {
		return WalmartReviewPreview{}, e
	}
	out, e := s.validate(ctx, v, in)
	if e != nil {
		return WalmartReviewPreview{}, e
	}
	if e = s.recheck(ctx, v, true); e != nil {
		return WalmartReviewPreview{}, e
	}
	return WalmartReviewPreview{ItemID: itemID, StoreID: storeID, DraftID: v.draft.ID, Revision: v.draft.Revision, Rule: out.Rule, Digest: out.Digest}, nil
}
func (s *WalmartCopyReview) Confirm(ctx context.Context, itemID, storeID, key string, in copydraft.ReviewConfirm) (TargetCopyDraftView, error) {
	if ctx == nil || s == nil || s.Drafts == nil || s.Drafts.Drafts == nil || !in.Valid() || !collection.ValidID(key) {
		return TargetCopyDraftView{}, preparation.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, preparation.Timeout)
	defer cancel()
	scope, item, t, e := s.Drafts.context(ctx, itemID, storeID, true)
	if e != nil {
		return TargetCopyDraftView{}, e
	}
	prior, e := s.Drafts.Drafts.Command(ctx, scope, key)
	if e == nil {
		if prior.Target != t.Target || prior.CommandKey != key || prior.LocalReview == nil || prior.InputHash != t.ReviewHash(in) {
			return TargetCopyDraftView{}, preparation.ErrConflict
		}
		out, e := s.Drafts.view(ctx, item, t, prior)
		if e == nil {
			out.CommandKey = key
		}
		return out, e
	}
	if !errors.Is(e, preparation.ErrNotFound) {
		return TargetCopyDraftView{}, e
	}
	v, e := s.load(ctx, itemID, storeID, true)
	if e != nil {
		return TargetCopyDraftView{}, e
	}
	if v.target != t || v.item.Revision != item.Revision || v.item.Source != item.Source {
		return TargetCopyDraftView{}, preparation.ErrConflict
	}
	out, e := s.validate(ctx, v, in.ReviewInput)
	if e != nil {
		return TargetCopyDraftView{}, e
	}
	if out.Digest != in.Digest {
		return TargetCopyDraftView{}, preparation.ErrConflict
	}
	c := copydraft.Commit{Target: t.Target, Item: item, Origin: v.source.origin, Key: key,
		Input: copydraft.SaveInput{ReceiptID: v.draft.Origin.ReceiptID, OriginProof: v.source.origin.Proof(scope, item), TargetProof: t.Proof(),
			ExpectedRevision: v.draft.Revision, Content: v.draft.Content}, Review: &out,
		CheckAccess: func(c context.Context) error {
			if e := s.Drafts.checkAccess(c, t, v.source.store, true); e != nil {
				return e
			}
			binding, version, e := s.Rules.binding(c, t.Target)
			if e != nil {
				return e
			}
			currentHash := walmartRuleBindingHash(binding, version)
			if s.Rules.Captured != nil && captureBindingHash(binding, version) == out.RuleBindingHash {
				currentHash = out.RuleBindingHash
			}
			if !out.Rule.Fresh(s.time()) || currentHash != out.RuleBindingHash {
				return preparation.ErrConflict
			}
			items, e := s.inventory(c, v.draft)
			if e != nil {
				return e
			}
			img, ok := reviewImage(items, in.MainImageID)
			if !ok || collection.Digest(img) != out.ImageHash {
				return preparation.ErrConflict
			}
			return nil
		}}
	row, e := s.Drafts.Drafts.Append(ctx, c)
	if e != nil {
		return TargetCopyDraftView{}, e
	}
	if row.LocalReview == nil || row.LocalReview.Digest != out.Digest || row.CommandKey != key || row.InputHash != c.RequestHash() {
		return TargetCopyDraftView{}, copydraft.ErrUnknown
	}
	view, e := s.Drafts.view(ctx, item, t, row)
	if e != nil {
		if errors.Is(e, preparation.ErrForbidden) {
			return TargetCopyDraftView{}, e
		}
		return TargetCopyDraftView{}, copydraft.ErrUnknown
	}
	view.CommandKey = key
	return view, nil
}

func (s *WalmartCopyReview) current(ctx context.Context, row copydraft.Revision) (bool, error) {
	r := row.LocalReview
	if r == nil {
		return false, nil
	}
	latest, e := s.Drafts.Drafts.Latest(ctx, row.Target)
	if e != nil {
		return false, e
	}
	if latest.ID != row.ID {
		return false, nil
	}
	current, e := s.Rules.Read(ctx, row, r.Rule.ID, s.time())
	if errors.Is(e, preparation.ErrForbidden) {
		return false, e
	}
	if e != nil || current.ref != r.Rule || current.bindingHash() != r.RuleBindingHash {
		return false, nil
	}
	inv, e := s.inventory(ctx, row)
	if e != nil {
		return false, nil
	}
	img, ok := reviewImage(inv, r.Input.MainImageID)
	return ok && collection.Digest(img) == r.ImageHash, nil
}
