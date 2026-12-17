package productsourcing

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
)

type SavedPODDraftSource interface {
	ReadShopifyDraftFinished(context.Context, collection.Scope, string) (pod.Operation, pod.QualifiedFinished, error)
}

type PODFinishedRenderReader interface {
	// ReadVerifiedRender accepts the sealed finished proof, not a browser URL.
	// It must read an approved immutable object bound to this proof and slot.
	ReadVerifiedRender(context.Context, collection.Scope, pod.QualifiedFinished, int) (VerifiedPODRender, error)
}

// VerifiedPODRender must come from an immutable approved artifact bound to
// this exact finished proof and slot, not a live supplier URL or browser input.
type VerifiedPODRender struct {
	// PublicProductMediaApproved is distinct from permission to read a private approved picture.
	// Default false: the existing Own product media path requires a public URL.
	PublicProductMediaApproved bool
	PrivateApproval            *PODApprovedRenderReceipt
	Bytes                      []byte
	SHA256                     string
}
type PODShopifyDraftReceiver struct {
	Authorization      collection.Authorizer
	Finished           SavedPODDraftSource
	Render             PODFinishedRenderReader
	Media              SourceMedia
	AllowPrivateRender bool
	Collections        interface {
		Execute(context.Context, collection.Command) (collection.Receipt, error)
	}
}

// Adopt stages a canonical owned product only. It never creates a listing,
// sets inventory, changes an SDS operation, or uses a provider order API.
func (r PODShopifyDraftReceiver) adopt(ctx context.Context, scope collection.Scope, id string, review pod.ShopifyDraftReview, approvedHash string, expectedApproval *PODApprovedRenderReceipt, confirmationHash string) (collection.Receipt, error) {
	empty := collection.Receipt{}
	if ctx == nil || scope.Validate() != nil || !collection.ValidID(id) {
		return empty, collection.ErrInvalid
	}
	if r.Authorization == nil || r.Finished == nil || r.Render == nil || r.Collections == nil {
		return empty, collection.ErrUnavailable
	}
	fresh, err := r.Authorization.Authorize(ctx, collection.PermissionManage)
	if err != nil || fresh != scope {
		return empty, collection.ErrForbidden
	}
	o, qualified, err := r.Finished.ReadShopifyDraftFinished(ctx, scope, id)
	if err != nil {
		return empty, err
	}
	f := qualified.Reference()
	identity, raw, approval, err := r.readRender(ctx, scope, qualified)
	if err != nil {
		return empty, err
	}
	if len(f.RenderURLs) == 0 || identity.Hash != approvedHash || (expectedApproval == nil) != (approval == nil) || (approval != nil && *approval != *expectedApproval) {
		return empty, collection.ErrConflict
	}

	var facts pod.ShopifyDraftSource
	if approval != nil {
		facts, err = pod.PreparePrivateShopifyDraftSource(scope, o, qualified, review, raw, identity.Hash)
		if err != nil {
			return empty, err
		}
	} else {
		if r.Media.Storage == nil {
			return empty, collection.ErrUnavailable
		}
		controlledURL, err := r.Media.objectURL(scope, identity)
		if err != nil {
			return empty, err
		}
		pinned := pod.PinnedRender{OriginalURL: f.RenderURLs[0], MediaURL: controlledURL, SHA256: identity.Hash, Bytes: raw}
		facts, err = pod.PrepareShopifyDraftSource(scope, o, qualified, review, pinned, "USD")
		if err != nil {
			return empty, err
		}
		fresh, err = r.Authorization.Authorize(ctx, collection.PermissionManage)
		if err != nil || fresh != scope {
			return empty, collection.ErrForbidden
		}
		stage, err := r.Media.Upload(ctx, identity, raw)
		if err != nil {
			return empty, err
		}
		if stage.URL != controlledURL {
			return empty, collection.ErrConflict
		}
		retained, err := r.Media.ReadOwnedTaskMedia(ctx, scope, identity)
		if err != nil || !bytes.Equal(retained, raw) {
			return empty, collection.ErrUnknown
		}
	}
	key := collection.StableID("pod-shopify-adopt-v1", facts.SourceID)
	op := collection.StableID(scope.OrganizationID, scope.ActorID, key)
	payload, err := collection.OwnEnvelope(facts.SourceID, facts.Product)
	if err != nil {
		return empty, err
	}
	payload.Identity.SourcePlatform = collection.PODShopifyDraftSourcePlatform
	payload.RawReference.ReferenceType = "pod-shopify-draft-v1"
	payload.RawReference.Metadata = map[string]string{"pod_operation_id": o.Plan.OperationID, "finished_id": f.ID, "finished_digest": facts.FinishedDigest, "merchant_id": f.MerchantID, "template_variant_id": o.Plan.Template.VariantID, "artwork_hash": o.Plan.Artwork.Hash, "render_hash": facts.MediaHash, "member_id": scope.MemberID, "plan_digest": collection.Digest(o.Plan), "render_slot": "0", "confirmation_hash": confirmationHash}
	if approval != nil {
		payload.RawReference.Metadata["render_custody"] = "approved_private_v1"
		payload.RawReference.Metadata["render_artifact_id"] = approval.ArtifactID
		payload.RawReference.Metadata["render_approval_id"] = approval.ApprovalID
		payload.RawReference.Metadata["render_mime"] = approval.MIME
		payload.RawReference.Metadata["render_bytes"] = strconv.FormatInt(approval.Bytes, 10)
		payload.RawReference.Metadata["retail_price"] = review.Price
		payload.RawReference.Metadata["retail_currency"] = review.Currency
	}
	guard := func(ctx context.Context) error {
		fresh, err := r.Authorization.Authorize(ctx, collection.PermissionManage)
		if err != nil || fresh != scope {
			return collection.ErrForbidden
		}
		next, nq, err := r.Finished.ReadShopifyDraftFinished(ctx, scope, id)
		if err != nil || next.Plan.OperationID != o.Plan.OperationID || collection.Digest(nq.Reference()) != collection.Digest(f) || collection.Digest(next.Plan) != collection.Digest(o.Plan) {
			return collection.ErrConflict
		}
		if approval != nil {
			nextMedia, _, current, e := r.readRender(ctx, scope, nq)
			if e != nil || current == nil || *current != *approval || nextMedia != identity {
				return collection.ErrConflict
			}
		}
		return nil
	}
	if err = guard(ctx); err != nil {
		return empty, err
	}
	return r.Collections.Execute(ctx, collection.Command{Scope: scope, Key: key, OperationID: op,
		InputHash: collection.Digest(payload), Mutation: collection.Mutation{Action: "adopt_pod_shopify_draft"}, Envelope: &payload, PODShopifyDraftWriteGuard: guard})
}

func (r PODShopifyDraftReceiver) render(ctx context.Context, scope collection.Scope, q pod.QualifiedFinished) (collection.MediaIdentity, []byte, error) {
	identity, raw, _, err := r.readRender(ctx, scope, q)
	return identity, raw, err
}
func (r PODShopifyDraftReceiver) readRender(ctx context.Context, scope collection.Scope, q pod.QualifiedFinished) (collection.MediaIdentity, []byte, *PODApprovedRenderReceipt, error) {
	if r.Render == nil {
		return collection.MediaIdentity{}, nil, nil, collection.ErrUnavailable
	}
	approved, err := r.Render.ReadVerifiedRender(ctx, scope, q, 0)
	if err != nil {
		return collection.MediaIdentity{}, nil, nil, err
	}
	private := approved.PrivateApproval
	if private != nil {
		if !r.AllowPrivateRender || approved.PublicProductMediaApproved || !private.matches(scope, q.Reference(), 0) || private.SHA256 != approved.SHA256 || private.Bytes != int64(len(approved.Bytes)) {
			return collection.MediaIdentity{}, nil, nil, collection.ErrForbidden
		}
	} else if !approved.PublicProductMediaApproved {
		return collection.MediaIdentity{}, nil, nil, collection.ErrForbidden
	}
	raw := bytes.Clone(approved.Bytes)
	sum := sha256.Sum256(raw)
	id := collection.MediaIdentity{Hash: hex.EncodeToString(sum[:]), Bytes: int64(len(raw))}
	if id.Hash != approved.SHA256 {
		return collection.MediaIdentity{}, nil, nil, collection.ErrConflict
	}
	inspection, err := inspectSourceMedia(id, raw)
	if err != nil {
		return collection.MediaIdentity{}, nil, nil, err
	}
	if private != nil && inspection.MediaType != private.MIME {
		return collection.MediaIdentity{}, nil, nil, collection.ErrConflict
	}
	return id, raw, private, nil
}
