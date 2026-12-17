package productsourcing

import (
	"context"
	"strconv"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	target "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

// ReadPODPrivateListingImage projects only the same Own publication's private
// approval. It cannot return a URL or grant a Shopify write.
func (p *PODShopifyPreparation) ReadPODPrivateListingImage(ctx context.Context, owner collection.Scope, s preparation.SourceItem, product catalog.PublishedSnapshot) (target.PODPrivateMainImage, error) {
	empty := target.PODPrivateMainImage{}
	current, e := p.scope(ctx)
	if e != nil || current != owner || !p.Receiver.AllowPrivateRender {
		return empty, collection.ErrForbidden
	}
	source := s.Source
	if source.Kind != "own" || !collection.IsPODShopifyDraftProductKey(source.ProductKey) || !collection.ValidID(source.PublicationID) ||
		source.Version != 1 || product.Version != 1 || product.Identity.TenantID != owner.OrganizationID || product.Identity.ProductKey != source.ProductKey ||
		product.PublicationID != source.PublicationID || len(product.Snapshot.Images) != 0 {
		return empty, collection.ErrConflict
	}
	publication, e := p.Publications.Read(ctx, owner.OrganizationID, source.PublicationID)
	if e != nil {
		return empty, e
	}
	r, ref := publication.Receipt, publication.Envelope.RawReference
	m := ref.Metadata
	if r.OrganizationID != owner.OrganizationID || r.ActorID != owner.ActorID || r.PublicationID != source.PublicationID ||
		r.ProductKey != source.ProductKey || r.CatalogVersion != product.Version || collection.Digest(publication.Snapshot) != collection.Digest(product.Snapshot) ||
		ref.ReferenceType != "pod-shopify-draft-v1" || m["member_id"] != owner.MemberID || m["render_custody"] != "approved_private_v1" {
		return empty, collection.ErrConflict
	}
	id := m["pod_operation_id"]
	saved, e := p.Read(ctx, id)
	if e != nil || saved.Receipt.OperationID != source.PublicationID || saved.Receipt.ItemID != s.CollectionItemID {
		return empty, collection.ErrConflict
	}
	n, e := strconv.ParseInt(m["render_bytes"], 10, 64)
	if e != nil || n < 1 || n > target.PODPrivateMainImageMaxBytes || m["retail_currency"] != "USD" {
		return empty, collection.ErrConflict
	}
	return target.PODPrivateMainImage{ApprovedPrice: m["retail_price"], ApprovedCurrency: m["retail_currency"], Owner: owner, OperationID: id, FinishedDigest: m["finished_digest"], PublicationID: r.PublicationID, Version: r.CatalogVersion, ProductKey: r.ProductKey, ApprovalID: m["render_approval_id"], ArtifactID: m["render_artifact_id"], Slot: "main", SHA256: m["render_hash"], MIME: m["render_mime"], Size: n}, nil
}

// ReadPODPrivateListingBytes is for the scoped Listing owner after store
// preflight. It does not rely on the caller's in-memory receipt or fetch URLs.
func (p *PODShopifyPreparation) ReadPODPrivateListingBytes(ctx context.Context, owner collection.Scope, s preparation.SourceItem, product catalog.PublishedSnapshot, expected target.PODPrivateMainImage) ([]byte, error) {
	current, e := p.ReadPODPrivateListingImage(ctx, owner, s, product)
	if e != nil || current != expected {
		return nil, collection.ErrConflict
	}
	_, proof, e := p.Receiver.Finished.ReadShopifyDraftFinished(ctx, owner, current.OperationID)
	if e != nil {
		return nil, e
	}
	media, raw, approval, e := p.Receiver.readRender(ctx, owner, proof)
	if e != nil || approval == nil || approval.ArtifactID != expected.ArtifactID || approval.ApprovalID != expected.ApprovalID ||
		media.Hash != expected.SHA256 || media.Bytes != expected.Size || approval.MIME != expected.MIME || approval.FinishedDigest != expected.FinishedDigest {
		return nil, collection.ErrConflict
	}
	return raw, nil
}
