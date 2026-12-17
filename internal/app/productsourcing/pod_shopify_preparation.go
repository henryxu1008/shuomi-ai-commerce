package productsourcing

import (
	"context"
	"errors"
	"strconv"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
)

// PODShopifyPreparation uses the existing authorized Collection Owner and
// transactional Own publisher. It has no Shopify Listing or send dependency.
type PODShopifyPreparation struct {
	Receiver     PODShopifyDraftReceiver
	Publications sourcing.PublicationReadStore
	Reads        interface {
		ReadOperation(context.Context, collection.Scope, string) (collection.Receipt, error)
		ReadItem(context.Context, collection.Scope, string) (collection.Item, error)
	}
}
type prepSnapshot struct {
	Preview    pod.ShopifyPreparationPreview
	Owner      collection.Scope
	RenderHash string
	Approval   *PODApprovedRenderReceipt
}

func (p *PODShopifyPreparation) scope(ctx context.Context) (collection.Scope, error) {
	if ctx == nil || p == nil || p.Reads == nil || p.Receiver.Authorization == nil || p.Receiver.Finished == nil || p.Receiver.Render == nil || p.Publications == nil {
		return collection.Scope{}, collection.ErrUnavailable
	}
	s, e := p.Receiver.Authorization.Authorize(ctx, collection.PermissionManage)
	if e != nil || s.Validate() != nil {
		return collection.Scope{}, collection.ErrForbidden
	}
	return s, nil
}
func (p *PODShopifyPreparation) preview(ctx context.Context, id string, input pod.ShopifyPreparationInput) (prepSnapshot, error) {
	scope, e := p.scope(ctx)
	if e != nil {
		return prepSnapshot{}, e
	}
	if !collection.ValidID(id) || !pod.ValidShopifyDraftReview(input.Review(), "USD") {
		return prepSnapshot{}, collection.ErrInvalid
	}
	o, q, e := p.Receiver.Finished.ReadShopifyDraftFinished(ctx, scope, id)
	if e != nil {
		return prepSnapshot{}, e
	}
	f := q.Reference()
	if o.Plan.Scope != scope || o.Plan.OperationID != id || f.OperationID != id || len(f.RenderURLs) == 0 {
		return prepSnapshot{}, collection.ErrConflict
	}
	media, _, approval, e := p.Receiver.readRender(ctx, scope, q)
	if e != nil {
		return prepSnapshot{}, e
	}
	return prepSnapshot{Owner: scope, RenderHash: media.Hash, Approval: approval, Preview: pod.ShopifyPreparationPreview{ID: id, Status: "READY_TO_CONFIRM", PreviewHash: collection.Digest(struct {
		Plan     pod.Plan
		Finished pod.FinishedReference
		Review   pod.ShopifyDraftReview
		Media    collection.MediaIdentity
		Approval *PODApprovedRenderReceipt `json:",omitempty"`
	}{o.Plan, f, input.Review(), media, approval})}}, nil
}
func (p *PODShopifyPreparation) Preview(ctx context.Context, id string, input pod.ShopifyPreparationInput) (pod.ShopifyPreparationPreview, error) {
	s, e := p.preview(ctx, id, input)
	return s.Preview, e
}
func (p *PODShopifyPreparation) Confirm(ctx context.Context, id, expectedHash string, input pod.ShopifyPreparationInput) (pod.ShopifyPreparedOwn, error) {
	s, e := p.preview(ctx, id, input)
	if e != nil {
		return pod.ShopifyPreparedOwn{}, e
	}
	if expectedHash == "" || s.Preview.PreviewHash != expectedHash {
		return pod.ShopifyPreparedOwn{}, collection.ErrConflict
	}
	if original, e := p.read(ctx, id, expectedHash); e == nil {
		return original, nil
	} else if !errors.Is(e, collection.ErrNotFound) {
		return pod.ShopifyPreparedOwn{}, e
	}
	if _, e = p.Receiver.adopt(ctx, s.Owner, id, input.Review(), s.RenderHash, s.Approval, expectedHash); e != nil {
		return pod.ShopifyPreparedOwn{}, e
	}
	saved, err := p.Read(ctx, id)
	if err != nil {
		return pod.ShopifyPreparedOwn{}, collection.ErrUnknown
	}
	return saved, nil
}
func (p *PODShopifyPreparation) Read(ctx context.Context, id string) (pod.ShopifyPreparedOwn, error) {
	return p.read(ctx, id, "")
}
func (p *PODShopifyPreparation) read(ctx context.Context, id, confirmationHash string) (pod.ShopifyPreparedOwn, error) {
	scope, e := p.scope(ctx)
	if e != nil {
		return pod.ShopifyPreparedOwn{}, e
	}
	if !collection.ValidID(id) {
		return pod.ShopifyPreparedOwn{}, collection.ErrInvalid
	}
	o, q, e := p.Receiver.Finished.ReadShopifyDraftFinished(ctx, scope, id)
	if e != nil {
		return pod.ShopifyPreparedOwn{}, e
	}
	if o.Plan.Scope != scope || o.Plan.OperationID != id || q.Reference().OperationID != id {
		return pod.ShopifyPreparedOwn{}, collection.ErrConflict
	}
	source, key, e := pod.CanonicalShopifyDraftIdentity(scope, q)
	if e != nil {
		return pod.ShopifyPreparedOwn{}, e
	}
	commandKey := collection.StableID("pod-shopify-adopt-v1", source)
	op := collection.StableID(scope.OrganizationID, scope.ActorID, commandKey)
	receipt, e := p.Reads.ReadOperation(ctx, scope, op)
	if e != nil {
		return pod.ShopifyPreparedOwn{}, e
	}
	item, e := p.Reads.ReadItem(ctx, scope, receipt.ItemID)
	if e != nil {
		return pod.ShopifyPreparedOwn{}, collection.ErrUnknown
	}
	if receipt.OperationID != op || item.Source.Kind != "own" || item.Source.ProductKey != key || item.Source.PublicationID != op || item.Source.Version != 1 {
		return pod.ShopifyPreparedOwn{}, collection.ErrConflict
	}
	publication, e := p.Publications.Read(ctx, scope.OrganizationID, op)
	if e != nil {
		return pod.ShopifyPreparedOwn{}, collection.ErrUnknown
	}
	media, _, approval, e := p.Receiver.readRender(ctx, scope, q)
	if e != nil {
		return pod.ShopifyPreparedOwn{}, e
	}
	f := q.Reference()
	pr, er := publication.Receipt, publication.Envelope.RawReference
	m := er.Metadata
	if pr.OrganizationID != scope.OrganizationID || pr.ActorID != scope.ActorID || pr.ProductKey != key || pr.PublicationID != op || pr.CatalogVersion != 1 ||
		er.ReferenceType != "pod-shopify-draft-v1" || m["member_id"] != scope.MemberID || m["pod_operation_id"] != id || m["merchant_id"] != f.MerchantID ||
		m["finished_id"] != f.ID || m["finished_digest"] != f.EvidenceDigest || m["plan_digest"] != collection.Digest(o.Plan) ||
		len(m["confirmation_hash"]) != 64 || (confirmationHash != "" && m["confirmation_hash"] != confirmationHash) || m["artwork_hash"] != o.Plan.Artwork.Hash || m["render_slot"] != "0" || m["render_hash"] != media.Hash {
		return pod.ShopifyPreparedOwn{}, collection.ErrConflict
	}
	if approval != nil {
		if m["render_custody"] != "approved_private_v1" || m["render_artifact_id"] != approval.ArtifactID || m["render_approval_id"] != approval.ApprovalID || m["render_mime"] != approval.MIME || m["render_bytes"] != strconv.FormatInt(approval.Bytes, 10) {
			return pod.ShopifyPreparedOwn{}, collection.ErrConflict
		}
	} else if m["render_custody"] != "" {
		return pod.ShopifyPreparedOwn{}, collection.ErrConflict
	}
	return pod.ShopifyPreparedOwn{ID: id, Status: "PRODUCT_PREPARED_NOT_LISTED", Receipt: receipt}, nil
}
