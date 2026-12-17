package listingapp

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/copydraft"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/walmart"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

// The isolated harness supplies the existing QueryRules port and its dedicated
// database explicitly. No current runtime or configuration sets this option.
type WalmartCopyRuleCapture struct {
	Query      func(context.Context, record.TargetInput) (TargetRules, error)
	Repository copydraft.RuleCaptureRepository
}

type WalmartCopyRuleCatalog struct {
	ItemID       string   `json:"itemId"`
	StoreID      string   `json:"storeId"`
	DraftID      string   `json:"draftId"`
	Revision     int64    `json:"revision"`
	Version      string   `json:"version"`
	ProductTypes []string `json:"productTypes"`
}

func (s *WalmartCopyReview) RuleCaptureEnabled() bool {
	return s != nil && s.Capture != nil && s.Capture.Query != nil && s.Capture.Repository != nil && s.Rules.Captured != nil
}
func captureBindingHash(b storecenter.ProductMerchantBinding, version string) string {
	// Rotation, re-pairing, entitlements and service access are not inherited.
	return collection.Digest(struct {
		Binding, Scopes           string
		ConfigVersion, Connection int64
	}{
		walmartRuleBindingHash(b, version), b.ScopesHash, b.StoreVersion, b.ConnectionRevision})
}
func captureEligible(v copyReviewSession) bool {
	return v.source.summary.State == "available" && strings.TrimSpace(v.draft.Content.Title) != "" &&
		strings.TrimSpace(v.draft.Content.Description) != "" && len(v.source.sourceSKUs) == 1 && v.source.sourceSKUs[0] != "" &&
		strings.TrimSpace(v.source.sourceSKUs[0]) == v.source.sourceSKUs[0]
}
func (s *WalmartCopyReview) queryForDraft(ctx context.Context, v copyReviewSession, selection walmart.RuleSelection) (TargetRules, error) {
	return s.Capture.Query(ctx, record.TargetInput{
		SourceID: v.draft.Origin.SourceID, StoreID: v.target.StoreID, EffectiveVersion: v.draft.Origin.ProductVersion,
		ApplyReceiptID: v.draft.Origin.ApplyReceiptID, WalmartRules: &selection})
}
func captureCategory(s string) bool {
	return s != "" && utf8.ValidString(s) && len(s) <= 200 && s == strings.TrimSpace(s) && strings.IndexFunc(s, unicode.IsControl) < 0
}
func (s *WalmartCopyReview) captureCatalog(ctx context.Context, v copyReviewSession, expected string, version string) (WalmartCopyRuleCatalog, error) {
	var out WalmartCopyRuleCatalog
	data, e := s.queryForDraft(ctx, v, walmart.RuleSelection{FeedType: walmart.FullFeed})
	if e != nil {
		return out, e
	}
	if data.WalmartCatalog == nil || data.WalmartCatalog.FeedType != walmart.FullFeed || data.WalmartCatalog.Version != version ||
		len(data.WalmartCatalog.ProductTypes) == 0 || len(data.WalmartCatalog.ProductTypes) > 10000 || captureBindingHash(data.Merchant, version) != expected {
		return out, preparation.ErrConflict
	}
	list := make([]string, 0, len(data.WalmartCatalog.ProductTypes))
	for _, kind := range data.WalmartCatalog.ProductTypes {
		if captureCategory(kind) {
			list = append(list, kind)
		}
	}
	if len(list) == 0 {
		return out, preparation.ErrNotFound
	}
	return WalmartCopyRuleCatalog{v.item.ID, v.target.StoreID, v.draft.ID, v.draft.Revision, version, list}, nil
}
func (s *WalmartCopyReview) captureAccess(ctx context.Context, v copyReviewSession, expected, version string) error {
	if e := s.Drafts.checkAccess(ctx, v.target, v.source.store, true); e != nil {
		return e
	}
	now, current, e := s.Rules.binding(ctx, v.target.Target)
	if e != nil {
		return e
	}
	if current != version || captureBindingHash(now, current) != expected {
		return preparation.ErrConflict
	}
	return nil
}
func (s *WalmartCopyReview) RuleCatalog(ctx context.Context, itemID, storeID string) (WalmartCopyRuleCatalog, error) {
	var out WalmartCopyRuleCatalog
	if !s.RuleCaptureEnabled() || ctx == nil {
		return out, preparation.ErrNotFound
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	v, e := s.load(ctx, itemID, storeID, true)
	if e != nil {
		return out, e
	}
	if !captureEligible(v) {
		return out, preparation.ErrConflict
	}
	b, version, e := s.Rules.binding(ctx, v.target.Target)
	if e != nil {
		return out, e
	}
	original := captureBindingHash(b, version)
	if e = s.recheck(ctx, v, true); e != nil {
		return out, e
	}
	out, e = s.captureCatalog(ctx, v, original, version)
	if e != nil {
		return WalmartCopyRuleCatalog{}, e
	}
	if e = s.recheck(ctx, v, true); e != nil {
		return WalmartCopyRuleCatalog{}, e
	}
	if e = s.captureAccess(ctx, v, original, version); e != nil {
		return WalmartCopyRuleCatalog{}, e
	}
	head, e := s.Drafts.Drafts.Latest(ctx, v.target.Target)
	if e != nil || head.ID != v.draft.ID {
		return WalmartCopyRuleCatalog{}, preparation.ErrConflict
	}
	return out, nil
}

func (s *WalmartCopyReview) CaptureRule(ctx context.Context, itemID, storeID, key string, in copydraft.RuleCaptureInput) (copydraft.RuleCaptureState, error) {
	var out copydraft.RuleCaptureState
	if !s.RuleCaptureEnabled() || ctx == nil {
		return out, preparation.ErrNotFound
	}
	if !collection.ValidID(key) || !in.Valid() {
		return out, preparation.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	v, e := s.load(ctx, itemID, storeID, true)
	if e != nil {
		return out, e
	}
	if !captureEligible(v) || in.DraftID != v.draft.ID || in.ExpectedRevision != v.draft.Revision {
		return out, preparation.ErrConflict
	}
	b, version, e := s.Rules.binding(ctx, v.target.Target)
	if e != nil {
		return out, e
	}
	if version != in.Version {
		return out, preparation.ErrConflict
	}
	hash := captureBindingHash(b, version)
	claim := copydraft.RuleCaptureClaim{Head: v.draft, Item: v.item, Input: in, BindingHash: hash, Key: key,
		CheckAccess: func(c context.Context) error { return s.captureAccess(c, v, hash, version) }}
	if e = s.recheck(ctx, v, true); e != nil {
		return out, e
	}
	existing, goAhead, e := s.Capture.Repository.ClaimRule(ctx, claim)
	if e != nil {
		return out, e
	}
	if !goAhead {
		if existing.Rule != nil {
			if _, e = s.Rules.Read(ctx, v.draft, existing.Rule.ID, s.time()); e != nil {
				return out, e
			}
		}
		return existing, nil
	}
	if e = s.captureAccess(ctx, v, hash, version); e != nil {
		return out, e
	}
	// Re-read the official catalogue as authoritatively as the spec, since
	// the earlier UI list is not a capability and a client can change its value.
	list, e := s.captureCatalog(ctx, v, hash, version)
	if e != nil || !slices.Contains(list.ProductTypes, in.ProductType) {
		if e == nil {
			e = preparation.ErrInvalid
		}
		return out, s.finishUnavailableCapture(ctx, claim, e)
	}
	if e = s.captureAccess(ctx, v, hash, version); e != nil {
		return out, e
	}
	data, e := s.queryForDraft(ctx, v, walmart.RuleSelection{FeedType: walmart.FullFeed, ProductType: in.ProductType, Version: version})
	if e != nil {
		return out, s.finishUnavailableCapture(ctx, claim, e)
	}
	if data.Walmart == nil || captureBindingHash(data.Merchant, version) != hash {
		return out, s.finishUnavailableCapture(ctx, claim, preparation.ErrConflict)
	}
	evidence, ok := copydraft.NewCapturedRule(claim, *data.Walmart)
	if !ok {
		return out, s.finishUnavailableCapture(ctx, claim, preparation.ErrUnavailable)
	}
	if e = s.recheck(ctx, v, true); e != nil {
		return out, e
	}
	saved, e := s.Capture.Repository.FinishRule(ctx, claim, &evidence)
	if e != nil {
		return out, e
	}
	if e = s.captureAccess(ctx, v, hash, version); e != nil {
		return out, e
	}
	return saved, nil
}
func (s *WalmartCopyReview) finishUnavailableCapture(ctx context.Context, claim copydraft.RuleCaptureClaim, cause error) error {
	// An interrupted/ambiguous call never retries automatically; status lives
	// on the original claim. Only a definitive response settles "not saved".
	if ctx.Err() != nil || errors.Is(cause, context.DeadlineExceeded) || errors.Is(cause, context.Canceled) {
		return copydraft.ErrUnknown
	}
	if _, e := s.Capture.Repository.FinishRule(ctx, claim, nil); e != nil {
		return e
	}
	return cause
}
func (s *WalmartCopyReview) RuleCaptureCommand(ctx context.Context, itemID, storeID, key string) (copydraft.RuleCaptureState, error) {
	var out copydraft.RuleCaptureState
	if !s.RuleCaptureEnabled() || ctx == nil {
		return out, preparation.ErrNotFound
	}
	if !collection.ValidID(key) {
		return out, preparation.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, preparation.Timeout)
	defer cancel()
	v, e := s.load(ctx, itemID, storeID, true)
	if e != nil {
		return out, e
	}
	if _, _, e = s.Rules.binding(ctx, v.target.Target); e != nil {
		return out, e
	}
	out, e = s.Capture.Repository.RuleCommand(ctx, v.draft.RuleSlot(), key)
	if e != nil {
		return out, e
	}
	if e = s.recheck(ctx, v, true); e != nil {
		return copydraft.RuleCaptureState{}, e
	}
	if out.Rule != nil {
		// A successful capture is retained but no longer reusable if the exact
		// observed rule/grant/spec is no longer current.
		if _, e = s.Rules.Read(ctx, v.draft, out.Rule.ID, s.time()); e != nil {
			return copydraft.RuleCaptureState{}, e
		}
	}
	return out, nil
}
