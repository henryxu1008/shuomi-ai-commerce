// Package shopifytrial is the isolated Workbench HTTP seam. The serving
// application does not register these routes and no real store is injected.
package shopifytrial

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	sigjson "sigs.k8s.io/json"
)

const route = "/api/v1/workbench/pod/designs/{operation}/shopify-draft"

type Review struct {
	StoreID  string `json:"storeId"`
	SKU      string `json:"sku"`
	Color    string `json:"color"`
	Size     string `json:"size"`
	Price    string `json:"price"`
	Currency string `json:"currency"`
}
type Confirmation struct {
	Review
	PreviewHash string `json:"previewHash"`
}
type Frozen struct {
	Scope                                                                               collection.Scope
	OperationID, FinishedDigest, OwnerPublicationID, CanonicalProductKey, MainImageHash string
	OwnerVersion                                                                        uint64
	Binding                                                                             storecenter.ProductMerchantBinding
	Review                                                                              Review
}
type Receipt struct {
	Key       string `json:"requestKey"`
	Status    string `json:"status"`
	ProductID string `json:"productId,omitempty"`
}
type Claim struct {
	Key, Target, InputHash string
	Frozen                 Frozen
}
type PreparedReceipt interface {
	// Inspect must use the original authorized POD finished evidence and store
	// authorization, without changing them or acquiring a write permission.
	Inspect(context.Context, collection.Scope, string, Review) (Frozen, error)
}
type Journal interface {
	// Begin atomically stores the target claim before any external effect. A
	// replay may return a receipt, but newAllowed MUST be false. Targets are
	// unique across actors, keys and store application revisions.
	Begin(context.Context, Claim) (receipt Receipt, newAllowed bool, err error)
	Get(context.Context, collection.Scope, string, string) (Receipt, error)
	Finish(context.Context, Claim, Receipt) error
}
type Work interface {
	// Adopt must revalidate the original version in the existing Own UoW. Send
	// must use the single guarded original Shopify draft path, never Publish.
	Adopt(context.Context, Frozen) (collection.Receipt, error)
	Send(context.Context, Claim, collection.Receipt) (string, error)
	// Verify reads the supplied product ID only and never acquires a permit.
	Verify(context.Context, Frozen, string) error
}
type Service struct {
	Authorize func(*http.Request) (collection.Scope, error)
	Source    PreparedReceipt
	Journal   Journal
	Work      Work
}

// IsolatedHandler returns an opt-in fixture handler. No serving factory or
// environment flag registers it. Nil dependencies close the route.
func IsolatedHandler(s Service) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST "+route+"/preview", s.preview)
	mux.HandleFunc("POST "+route+"/confirm", s.confirm)
	mux.HandleFunc("GET "+route+"/receipts/{key}", s.receipt)
	return mux
}
func (s Service) gate(w http.ResponseWriter, r *http.Request) (collection.Scope, bool) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if s.Authorize == nil || s.Source == nil || s.Journal == nil || s.Work == nil {
		write(w, 503, map[string]string{"status": "UNAVAILABLE"})
		return collection.Scope{}, false
	}
	v, e := s.Authorize(r)
	if e != nil || v.Validate() != nil {
		write(w, 403, map[string]string{"status": "FORBIDDEN"})
		return collection.Scope{}, false
	}
	if !collection.ValidID(r.PathValue("operation")) || r.URL.RawQuery != "" {
		write(w, 400, map[string]string{"status": "INVALID_REQUEST"})
		return collection.Scope{}, false
	}
	return v, true
}
func (s Service) inspect(r *http.Request, scope collection.Scope, review Review) (Frozen, error) {
	id := r.PathValue("operation")
	f, err := s.Source.Inspect(r.Context(), scope, id, review)
	if err != nil {
		return Frozen{}, err
	}
	if review.Currency != "USD" || !collection.ValidID(review.StoreID) || f.Scope != scope || f.OperationID != id || f.Review != review ||
		len(f.FinishedDigest) != 64 || !collection.ValidID(f.OwnerPublicationID) || f.OwnerVersion < 1 ||
		!collection.IsPODShopifyDraftProductKey(f.CanonicalProductKey) || len(f.MainImageHash) != 64 ||
		f.Binding.OrganizationID != scope.OrganizationID || f.Binding.StoreID != review.StoreID || f.Binding.Shopify.Currency != "USD" ||
		!f.Binding.ValidShopifyApplication() {
		return Frozen{}, pod.ErrConflict
	}
	return f, nil
}
func (s Service) preview(w http.ResponseWriter, r *http.Request) {
	scope, ok := s.gate(w, r)
	if !ok {
		return
	}
	var review Review
	if !body(r, &review) {
		write(w, 400, map[string]string{"status": "INVALID_REQUEST"})
		return
	}
	f, err := s.inspect(r, scope, review)
	if err != nil {
		write(w, 409, map[string]string{"status": "UNVERIFIED"})
		return
	}
	write(w, 200, struct {
		Status      string `json:"status"`
		PreviewHash string `json:"previewHash"`
	}{"READY_TO_CONFIRM", collection.Digest(f)})
}
func (s Service) confirm(w http.ResponseWriter, r *http.Request) {
	scope, ok := s.gate(w, r)
	if !ok {
		return
	}
	var req Confirmation
	keys := r.Header.Values("Idempotency-Key")
	if len(keys) != 1 || !collection.ValidID(keys[0]) || !body(r, &req) {
		write(w, 400, map[string]string{"status": "INVALID_REQUEST"})
		return
	}
	f, err := s.inspect(r, scope, req.Review)
	if err != nil || collection.Digest(f) != req.PreviewHash {
		write(w, 409, map[string]string{"status": "PREVIEW_CHANGED"})
		return
	}
	target, err := submission.ShopifyDraftTarget(f.Binding, f.CanonicalProductKey)
	if err != nil {
		write(w, 409, map[string]string{"status": "UNVERIFIED"})
		return
	}
	claim := Claim{Key: keys[0], Frozen: f, Target: target.SubjectID, InputHash: req.PreviewHash}
	prior, allowed, err := s.Journal.Begin(r.Context(), claim)
	if err != nil {
		write(w, 409, map[string]string{"status": "EXISTING_OR_UNVERIFIED"})
		return
	}
	if !allowed {
		write(w, 200, prior)
		return
	}

	// Until the original GID passes strict readback, do not return a draft ID nor
	// a state that can be treated as safe to resend. Begin remains the durable
	// uncertainty record if the connection/server goes away before Finish.
	result := Receipt{Key: claim.Key, Status: "OUTCOME_UNKNOWN"}
	owned, err := s.Work.Adopt(r.Context(), f)
	if err == nil && owned.OperationID != "" && owned.ItemID != "" && owned.Revision > 0 {
		id, e := s.Work.Send(r.Context(), claim, owned)
		if e == nil && id != "" && s.Work.Verify(r.Context(), f, id) == nil {
			result = Receipt{Key: claim.Key, Status: "DRAFT_VERIFIED", ProductID: id}
		}
	}
	if err = s.Journal.Finish(r.Context(), claim, result); err != nil {
		write(w, 202, Receipt{Key: claim.Key, Status: "OUTCOME_UNKNOWN"})
		return
	}
	status := 200
	if result.Status == "OUTCOME_UNKNOWN" {
		status = 202
	}
	write(w, status, result)
}
func (s Service) receipt(w http.ResponseWriter, r *http.Request) {
	scope, ok := s.gate(w, r)
	if !ok {
		return
	}
	key := r.PathValue("key")
	if !collection.ValidID(key) || r.ContentLength != 0 || len(r.TransferEncoding) > 0 {
		write(w, 400, map[string]string{"status": "INVALID_REQUEST"})
		return
	}
	value, err := s.Journal.Get(r.Context(), scope, r.PathValue("operation"), key)
	if err != nil || value.Key != key {
		write(w, 404, map[string]string{"status": "NOT_FOUND"})
		return
	}
	write(w, 200, value)
}
func body(r *http.Request, dst any) bool {
	media, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8") ||
		r.Body == nil || r.Header.Get("Content-Encoding") != "" {
		return false
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 4097))
	if err != nil || len(b) > 4096 {
		return false
	}
	strict, err := sigjson.UnmarshalStrict(b, dst, sigjson.DisallowDuplicateFields, sigjson.DisallowUnknownFields)
	return err == nil && len(strict) == 0
}
func write(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
