package listingapp

import (
	"context"
	"errors"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/copydraft"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

type LocalWalmartDraftStore interface {
	ReadWalmartDraftBinding(context.Context, collection.Scope, string) (storecenter.ProductMerchantBinding, error)
}

// A draft needs current Store authority, never provider credentials or live
// taxonomy. The full Target workflow still owns rules and submission.
func (s OfficialWalmartRuleStore) ReadWalmartDraftBinding(ctx context.Context, scope collection.Scope, id string) (storecenter.ProductMerchantBinding, error) {
	if s.Access == nil {
		return storecenter.ProductMerchantBinding{}, preparation.ErrUnavailable
	}
	return s.Access.ReadSavedWalmartFeedBinding(ctx, storecenter.ProductExecutionSubject{
		OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: scope.MemberID, Purpose: storecenter.ProductPurposeRules,
	}, id)
}

type WalmartSavedDrafts struct {
	Reuse  *ShopifyReuseService
	Stores LocalWalmartDraftStore
	Drafts copydraft.Repository
	Review *WalmartCopyReview
}

type TargetCopyDraftView struct {
	ItemID      string           `json:"itemId"`
	StoreID     string           `json:"storeId"`
	Market      string           `json:"market"`
	Language    string           `json:"language"`
	TargetProof string           `json:"targetProof"`
	Draft       *SavedTargetCopy `json:"draft,omitempty"`
	CommandKey  string           `json:"commandKey,omitempty"`
}

type SavedTargetCopy struct {
	ID             string             `json:"id"`
	Revision       int64              `json:"revision"`
	ReceiptID      string             `json:"receiptId"`
	SourceVersion  uint64             `json:"sourceVersion,string"`
	SourceLanguage string             `json:"sourceLanguage"`
	State          string             `json:"state"`
	Outdated       bool               `json:"outdated"`
	Content        copydraft.Text     `json:"content"`
	SavedAt        time.Time          `json:"savedAt"`
	LocalReview    *WalmartReviewView `json:"localReview,omitempty"`
}

type selectedCopyTarget struct {
	copydraft.Target
	token string
}

func (t selectedCopyTarget) Proof() string { return t.token }

func (s *WalmartSavedDrafts) token(ctx context.Context, t copydraft.Target) (string, error) {
	if ctx.Err() != nil {
		return "", preparation.ErrUnavailable
	}
	b, err := s.Stores.ReadWalmartDraftBinding(ctx, t.Scope, t.StoreID)
	if err != nil || b.OrganizationID != t.Scope.OrganizationID || b.StoreID != t.StoreID ||
		!b.ValidWalmartApplication() || !copydraft.ValidProof(b.SupplierIdentityHash) {
		return "", preparation.ErrForbidden
	}
	// A connection refresh does not replace the destination; re-pairing with
	// a different seller, application or environment does.
	return collection.Digest([]string{t.ID(), b.SupplierIdentityHash, b.ApplicationID, b.Walmart.Environment}), nil
}

func (s *WalmartSavedDrafts) context(ctx context.Context, itemID, storeID string, manage bool) (collection.Scope, collection.Item, selectedCopyTarget, error) {
	var out selectedCopyTarget
	if s == nil || s.Reuse == nil || s.Stores == nil || ctx == nil {
		return collection.Scope{}, collection.Item{}, out, preparation.ErrUnavailable
	}
	if !collection.ValidID(storeID) {
		return collection.Scope{}, collection.Item{}, out, preparation.ErrInvalid
	}
	scope, item, err := s.Reuse.item(ctx, itemID, manage)
	if err != nil {
		return scope, item, out, err
	}
	out.Target = copydraft.Target{Scope: scope, ItemID: item.ID, ProductKey: item.Source.ProductKey, StoreID: storeID}
	if !out.Target.Valid() {
		return scope, item, selectedCopyTarget{}, preparation.ErrForbidden
	}
	out.token, err = s.token(ctx, out.Target)
	return scope, item, out, err
}

func (s *WalmartSavedDrafts) checkAccess(ctx context.Context, target selectedCopyTarget, original storecenter.ProductMerchantBinding, manage bool) error {
	scope := target.Scope
	r := s.Reuse
	current, err := r.Authorization.Authorize(ctx, preparation.PermissionRead)
	if err != nil || current != scope {
		return preparation.ErrForbidden
	}
	if manage {
		current, err = r.Authorization.Authorize(ctx, preparation.PermissionManage)
		if err != nil || current != scope {
			return preparation.ErrForbidden
		}
	}
	a := r.Upload.dependencies.Authorization
	stores := r.Upload.dependencies.ShopifyStores
	if a == nil || stores == nil || a.AuthorizeExecution(ctx, scope, collection.PermissionRead) != nil ||
		a.AuthorizeExecution(ctx, scope, preparation.PermissionRead) != nil {
		return preparation.ErrForbidden
	}
	source, err := stores.Binding(ctx, scope, original.StoreID, storecenter.ProductPurposeShopifyDraftRead)
	if err != nil || source.OrganizationID != scope.OrganizationID || source.StoreID != original.StoreID ||
		source.Shopify.ShopKey != original.Shopify.ShopKey || source.ApplicationID != original.ApplicationID {
		return preparation.ErrForbidden
	}
	token, err := s.token(ctx, target.Target)
	if err != nil || token != target.Proof() || ctx.Err() != nil {
		return preparation.ErrForbidden
	}
	return nil
}

func copyDraftView(t selectedCopyTarget) TargetCopyDraftView {
	return TargetCopyDraftView{ItemID: t.ItemID, StoreID: t.StoreID, Market: copydraft.Market, Language: copydraft.Language, TargetProof: t.Proof()}
}

func (s *WalmartSavedDrafts) view(ctx context.Context, item collection.Item, target selectedCopyTarget, r copydraft.Revision) (TargetCopyDraftView, error) {
	if !r.Valid() || r.Target != target.Target || r.TargetProof != target.Proof() {
		return TargetCopyDraftView{}, preparation.ErrForbidden
	}
	source, err := s.Reuse.approvedCopy(ctx, target.Scope, item, r.Origin.ReceiptID)
	if err != nil {
		return TargetCopyDraftView{}, err
	}
	if source.origin != r.Origin || (source.summary.State != "available" && source.summary.State != "changed") {
		return TargetCopyDraftView{}, preparation.ErrForbidden
	}
	if err = s.Reuse.recheck(ctx, target.Scope, item, false); err != nil {
		return TargetCopyDraftView{}, err
	}
	if err = s.checkAccess(ctx, target, source.store, false); err != nil {
		return TargetCopyDraftView{}, err
	}
	result := copyDraftView(target)
	result.Draft = &SavedTargetCopy{ID: r.ID, Revision: r.Revision, ReceiptID: r.Origin.ReceiptID, SourceVersion: r.Origin.ProductVersion, SourceLanguage: r.Origin.Language,
		State: r.State(), Outdated: source.summary.State == "changed", Content: r.Content, SavedAt: r.CreatedAt}
	if review := r.LocalReview; review != nil {
		state := "needs_recheck"
		if !result.Draft.Outdated && s.Review != nil {
			current, readErr := s.Review.current(ctx, r)
			if errors.Is(readErr, preparation.ErrForbidden) {
				return TargetCopyDraftView{}, readErr
			}
			if readErr == nil && current {
				state = "confirmed"
			}
		}
		if err = s.checkAccess(ctx, target, source.store, false); err != nil {
			return TargetCopyDraftView{}, err
		}
		result.Draft.LocalReview = &WalmartReviewView{State: state, Input: review.Input, Rule: review.Rule, ReviewedAt: r.CreatedAt}
	}
	return result, nil
}

func (s *WalmartSavedDrafts) Read(ctx context.Context, itemID, storeID, key string) (TargetCopyDraftView, error) {
	if ctx == nil || s == nil || s.Drafts == nil {
		return TargetCopyDraftView{}, preparation.ErrUnavailable
	}
	if key != "" && !collection.ValidID(key) {
		return TargetCopyDraftView{}, preparation.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, preparation.Timeout)
	defer cancel()
	scope, item, t, err := s.context(ctx, itemID, storeID, false)
	if err != nil {
		return TargetCopyDraftView{}, err
	}
	var saved copydraft.Revision
	if key == "" {
		saved, err = s.Drafts.Latest(ctx, t.Target)
		if errors.Is(err, preparation.ErrNotFound) {
			if err = s.Reuse.recheck(ctx, scope, item, false); err != nil {
				return TargetCopyDraftView{}, err
			}
			token, e := s.token(ctx, t.Target)
			if e != nil || token != t.Proof() {
				return TargetCopyDraftView{}, preparation.ErrForbidden
			}
			return copyDraftView(t), nil
		}
	} else {
		saved, err = s.Drafts.Command(ctx, scope, key)
		if err == nil && (saved.Target != t.Target || saved.CommandKey != key) {
			return TargetCopyDraftView{}, preparation.ErrNotFound
		}
	}
	if err != nil {
		return TargetCopyDraftView{}, err
	}
	view, err := s.view(ctx, item, t, saved)
	if err == nil {
		view.CommandKey = key
	}
	return view, err
}

func (s *WalmartSavedDrafts) Save(ctx context.Context, itemID, storeID, key string, in copydraft.SaveInput) (TargetCopyDraftView, error) {
	if ctx == nil || s == nil || s.Drafts == nil {
		return TargetCopyDraftView{}, preparation.ErrUnavailable
	}
	if !collection.ValidID(key) || in.Validate() != nil {
		return TargetCopyDraftView{}, preparation.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, preparation.Timeout)
	defer cancel()
	scope, item, t, err := s.context(ctx, itemID, storeID, true)
	if err != nil {
		return TargetCopyDraftView{}, err
	}
	if t.Proof() != in.TargetProof {
		return TargetCopyDraftView{}, preparation.ErrConflict
	}
	// A committed retry is a read of that exact result under today's grants,
	// not a new write, even if the saved source now needs review.
	old, err := s.Drafts.Command(ctx, scope, key)
	if err == nil {
		if old.Target != t.Target || old.InputHash != t.RequestHash(in) || old.CommandKey != key {
			return TargetCopyDraftView{}, preparation.ErrConflict
		}
		view, err := s.view(ctx, item, t, old)
		if err == nil {
			view.CommandKey = key
		}
		return view, err
	}
	if !errors.Is(err, preparation.ErrNotFound) {
		return TargetCopyDraftView{}, err
	}
	source, err := s.Reuse.approvedCopy(ctx, scope, item, in.ReceiptID)
	if err != nil {
		return TargetCopyDraftView{}, err
	}
	if source.summary.State != "available" || !source.origin.Valid() || source.origin.Proof(scope, item) != in.OriginProof {
		return TargetCopyDraftView{}, preparation.ErrConflict
	}
	commit := copydraft.Commit{Target: t.Target, Item: item, Origin: source.origin, Key: key, Input: in, CheckAccess: func(c context.Context) error {
		return s.checkAccess(c, t, source.store, true)
	}}
	// The repository covers item and Catalog head in the same DB transaction.
	// A Store grant lives in its own DB and is re-read just before that commit.
	row, err := s.Drafts.Append(ctx, commit)
	if err != nil {
		return TargetCopyDraftView{}, err
	}
	if row.CommandKey != key || row.InputHash != t.RequestHash(in) || row.Content != in.Content {
		return TargetCopyDraftView{}, copydraft.ErrUnknown
	}
	reply, err := s.view(ctx, item, t, row)
	if errors.Is(err, preparation.ErrForbidden) {
		return TargetCopyDraftView{}, err
	}
	if err != nil {
		return TargetCopyDraftView{}, copydraft.ErrUnknown
	}
	reply.CommandKey = key
	return reply, nil
}
