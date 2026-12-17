package listingapp

import (
	"context"
	"errors"
	"time"

	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/copydraft"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/walmart"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

type WalmartLocalRuleStore interface {
	LocalWalmartDraftStore
	FullSpecVersion() string
}

func (s OfficialWalmartRuleStore) FullSpecVersion() string {
	if s.Access == nil {
		return ""
	}
	return s.Access.WalmartFullSpecVersion()
}

type WalmartRuleHistoryReader interface {
	ListWalmartRuleRecordIDs(context.Context, collection.Scope, recordstore.WalmartRuleHistoryQuery) ([]string, error)
	ReadTargetRecord(context.Context, collection.Scope, string) (record.TargetRecord, error)
}

type RetainedWalmartRules struct {
	Store    WalmartLocalRuleStore
	Records  WalmartRuleHistoryReader
	Captured copydraft.RuleCaptureRepository
}

type savedWalmartRule struct {
	ref            copydraft.RuleRef
	snapshot       walmart.RuleSnapshot
	store          storecenter.ProductMerchantBinding
	captureBinding string
}

func (r RetainedWalmartRules) binding(ctx context.Context, t copydraft.Target) (storecenter.ProductMerchantBinding, string, error) {
	if r.Store == nil || r.Records == nil || !t.Valid() {
		return storecenter.ProductMerchantBinding{}, "", preparation.ErrUnavailable
	}
	s, e := r.Store.ReadWalmartDraftBinding(ctx, t.Scope, t.StoreID)
	if e != nil || s.OrganizationID != t.Scope.OrganizationID || s.StoreID != t.StoreID || !s.ValidWalmartApplication() {
		return storecenter.ProductMerchantBinding{}, "", preparation.ErrForbidden
	}
	version := r.Store.FullSpecVersion()
	if version == "" || len(version) > 128 {
		return s, "", preparation.ErrNotFound
	}
	return s, version, nil
}
func (r RetainedWalmartRules) retained(ctx context.Context, t copydraft.Target, store storecenter.ProductMerchantBinding, version, id string, now time.Time) (savedWalmartRule, error) {
	var out savedWalmartRule
	row, e := r.Records.ReadTargetRecord(ctx, t.Scope, id)
	if e != nil || row.ID != id || row.Input.StoreID != t.StoreID || !record.PublicationReady(row) || row.WalmartRuleSnapshot == nil ||
		!submission.WalmartCompatibleBinding(row.Merchant, store) || row.Merchant.ApplicationID != store.ApplicationID ||
		row.Merchant.ApplicationRevision != store.ApplicationRevision || row.Merchant.Walmart.GrantID != store.Walmart.GrantID ||
		row.Merchant.Walmart.GrantVersion != store.Walmart.GrantVersion || row.Merchant.Walmart.Generation != store.Walmart.Generation {
		return out, preparation.ErrNotFound
	}
	s := *row.WalmartRuleSnapshot
	ref := copydraft.RuleRef{ID: id, ProductType: s.Selection.ProductType, Version: s.Selection.Version, ObservedAt: s.ObservedAt.UTC(), Hash: s.Hash()}
	if s.Partial || s.Selection.FeedType != walmart.FullFeed || s.Selection.Version != version || s.Header.Locale != "en" ||
		(s.Header.BusinessUnit != "" && s.Header.BusinessUnit != "WALMART_US") || row.RulesHash != ref.Hash || !ref.Fresh(now) ||
		s.ObservedAt.After(row.CreatedAt.Add(time.Second)) {
		return out, preparation.ErrNotFound
	}
	return savedWalmartRule{ref: ref, snapshot: s, store: store}, nil
}
func walmartRuleBindingHash(s storecenter.ProductMerchantBinding, version string) string {
	return collection.Digest(struct {
		Org, Store, Merchant, App, AppRev, Env, Grant, Spec string
		GrantVersion, Generation                            uint64
	}{s.OrganizationID, s.StoreID, s.SupplierIdentityHash, s.ApplicationID, s.ApplicationRevision, s.Walmart.Environment, s.Walmart.GrantID, version, uint64(s.Walmart.GrantVersion), uint64(s.Walmart.Generation)})
}

func (w savedWalmartRule) bindingHash() string {
	if w.captureBinding != "" {
		return w.captureBinding
	}
	return walmartRuleBindingHash(w.store, w.ref.Version)
}
func (r RetainedWalmartRules) currentCapture(current copydraft.CapturedRuleRef, store storecenter.ProductMerchantBinding, version string, now time.Time) bool {
	return current.DBFresh && current.Rule.Version == version && current.Rule.Fresh(now) && current.BindingHash == captureBindingHash(store, version)
}

func (r RetainedWalmartRules) List(ctx context.Context, draft copydraft.Revision, now time.Time) ([]copydraft.RuleRef, error) {
	t := draft.Target
	s, version, err := r.binding(ctx, t)
	if err != nil {
		return nil, err
	}
	refs := []copydraft.RuleRef{}
	if r.Captured != nil {
		attached, e := r.Captured.LatestCapturedRules(ctx, draft.RuleSlot())
		if e != nil {
			return nil, e
		}
		for _, v := range attached {
			if r.currentCapture(v, s, version, now) {
				refs = append(refs, v.Rule)
			}
		}
	}
	if len(refs) >= 24 {
		return refs[:24], nil
	}
	ids, err := r.Records.ListWalmartRuleRecordIDs(ctx, t.Scope, recordstore.WalmartRuleHistoryQuery{StoreID: t.StoreID, Version: version, NotBefore: now.Add(-copydraft.RuleUseWindow)})
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		v, e := r.retained(ctx, t, s, version, id, now)
		if e != nil {
			continue
		}
		if r.Captured != nil {
			if _, x := r.Captured.LatestCapturedRuleType(ctx, draft.RuleSlot(), v.ref.ProductType); !errors.Is(x, preparation.ErrNotFound) {
				if x != nil {
					return nil, x
				}
				continue
			}
		}
		refs = append(refs, v.ref)
		if len(refs) == 24 {
			break
		}
	}
	return refs, nil
}

func (r RetainedWalmartRules) Read(ctx context.Context, draft copydraft.Revision, id string, now time.Time) (savedWalmartRule, error) {
	t := draft.Target
	s, version, err := r.binding(ctx, t)
	if err != nil {
		return savedWalmartRule{}, err
	}
	if r.Captured != nil {
		cap, e := r.Captured.CapturedRule(ctx, draft.RuleSlot(), id)
		if e == nil {
			last, x := r.Captured.LatestCapturedRuleType(ctx, draft.RuleSlot(), cap.Ref.ProductType)
			if x != nil {
				return savedWalmartRule{}, x
			}
			if last.Rule != cap.Ref || last.BindingHash != cap.BindingHash || !r.currentCapture(last, s, version, now) {
				return savedWalmartRule{}, preparation.ErrConflict
			}
			return savedWalmartRule{ref: cap.Ref, snapshot: cap.Snapshot, store: s, captureBinding: cap.BindingHash}, nil
		}
		if !errors.Is(e, preparation.ErrNotFound) {
			return savedWalmartRule{}, e
		}
	}
	v, err := r.retained(ctx, t, s, version, id, now)
	if err != nil {
		return savedWalmartRule{}, err
	}
	if r.Captured != nil {
		if _, x := r.Captured.LatestCapturedRuleType(ctx, draft.RuleSlot(), v.ref.ProductType); !errors.Is(x, preparation.ErrNotFound) {
			if x != nil {
				return savedWalmartRule{}, x
			}
			return savedWalmartRule{}, preparation.ErrConflict
		}
	}
	ids, err := r.Records.ListWalmartRuleRecordIDs(ctx, t.Scope, recordstore.WalmartRuleHistoryQuery{StoreID: t.StoreID, Version: version, ProductType: v.ref.ProductType, NotBefore: now.Add(-copydraft.RuleUseWindow)})
	if err != nil {
		return savedWalmartRule{}, err
	}
	if len(ids) != 1 || ids[0] != id {
		return savedWalmartRule{}, preparation.ErrConflict
	}
	return v, nil
}
