package productsourcing

import (
	"bytes"
	"context"
	"time"

	s3integration "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/s3"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
)

// PODApprovedRenderReceipt is an internal, version-bound approval projection.
// A provider URL, generic uploaded file, or approval of the original print
// artwork cannot be substituted for approval of this exact finished mockup.
type PODApprovedRenderReceipt struct {
	Owner                                               collection.Scope
	OperationID, FinishedID, MerchantID, FinishedDigest string
	Slot                                                int
	ApprovalID, ArtifactID, SHA256, MIME                string
	Bytes                                               int64
}
type PODApprovedRenderReceipts interface {
	ReadApprovedFinishedRender(context.Context, collection.Scope, string, int) (PODApprovedRenderReceipt, error)
}
type PODPrivateRenderObjects interface {
	ReadObject(context.Context, string, int64) ([]byte, s3integration.ObjectInspection, error)
}
type PODPrivateRenderReader struct {
	authorizer collection.Authorizer
	receipts   PODApprovedRenderReceipts
	objects    PODPrivateRenderObjects
}

func NewPODPrivateRenderReader(a collection.Authorizer, p PODApprovedRenderReceipts, o PODPrivateRenderObjects) (*PODPrivateRenderReader, error) {
	if a == nil || p == nil || o == nil {
		return nil, collection.ErrUnavailable
	}
	return &PODPrivateRenderReader{a, p, o}, nil
}
func podPrivateRenderKey(r PODApprovedRenderReceipt) string {
	return "pod/approved-finished-render/" + collection.Digest([]string{r.Owner.OrganizationID, r.Owner.ActorID, r.Owner.MemberID, r.OperationID, r.MerchantID, r.FinishedID, r.FinishedDigest}) + "/" + r.ArtifactID + "/" + r.SHA256
}
func (r PODApprovedRenderReceipt) matches(owner collection.Scope, f pod.FinishedReference, slot int) bool {
	return owner.Validate() == nil && r.Owner == owner && slot == 0 && r.Slot == slot && collection.ValidID(f.OperationID) &&
		r.OperationID == f.OperationID && r.FinishedID == f.ID && r.MerchantID == f.MerchantID && f.ID != "" && f.MerchantID != "" &&
		mediaHash.MatchString(f.EvidenceDigest) && r.FinishedDigest == f.EvidenceDigest &&
		collection.ValidID(r.ApprovalID) && collection.ValidID(r.ArtifactID) && mediaHash.MatchString(r.SHA256) &&
		r.Bytes > 0 && r.Bytes <= collection.MaxMediaBytes && (r.MIME == "image/png" || r.MIME == "image/jpeg")
}

// ReadVerifiedRender is read-only by construction. No URL or generic public
// media interface is accepted at the private object-store boundary.
func (r *PODPrivateRenderReader) ReadVerifiedRender(ctx context.Context, owner collection.Scope, proof pod.QualifiedFinished, slot int) (VerifiedPODRender, error) {
	empty := VerifiedPODRender{}
	if ctx == nil || r == nil || r.authorizer == nil || r.receipts == nil || r.objects == nil {
		return empty, collection.ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	verifyScope := func() error {
		current, e := r.authorizer.Authorize(ctx, collection.PermissionManage)
		if e != nil || current != owner || current.Validate() != nil {
			return collection.ErrForbidden
		}
		return ctx.Err()
	}
	if err := verifyScope(); err != nil {
		return empty, err
	}
	f := proof.Reference()
	if !collection.ValidID(f.OperationID) || f.ID == "" || f.MerchantID == "" || !mediaHash.MatchString(f.EvidenceDigest) || slot != 0 || len(f.RenderURLs) == 0 {
		return empty, collection.ErrConflict
	}
	p, err := r.receipts.ReadApprovedFinishedRender(ctx, owner, f.OperationID, slot)
	if err != nil {
		return empty, err
	}
	if !p.matches(owner, f, slot) {
		return empty, collection.ErrConflict
	}
	raw, object, err := r.objects.ReadObject(ctx, podPrivateRenderKey(p), p.Bytes)
	if err != nil {
		return empty, collection.ErrUnavailable
	}
	if !object.Exists {
		return empty, collection.ErrNotFound
	}
	image, err := inspectSourceMedia(collection.MediaIdentity{Hash: p.SHA256, Bytes: p.Bytes}, raw)
	if err != nil || image.MediaType != p.MIME || object.ContentType != p.MIME || object.ContentLength != p.Bytes {
		return empty, collection.ErrConflict
	}
	fresh, err := r.receipts.ReadApprovedFinishedRender(ctx, owner, f.OperationID, slot)
	if err != nil || fresh != p {
		return empty, collection.ErrConflict
	}
	if err = verifyScope(); err != nil {
		return empty, err
	}
	return VerifiedPODRender{Bytes: bytes.Clone(raw), SHA256: p.SHA256, PrivateApproval: &p}, nil
}
