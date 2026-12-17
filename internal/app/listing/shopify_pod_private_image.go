package listingapp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"time"

	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

// podPrivateImageFacts is a local read-only boundary. When eventually wired, it
// must acquire the current target/source/approval and verified installation.
// PartnerDevelopment is proved by the Store owner, never a UI/store label.
type podPrivateImageFacts struct {
	NoPriorEffectVerified                 bool
	Owner                                 collection.Scope
	RecordHash, ApprovalHash, BindingHash string
	PartnerDevelopment                    bool
}
type podPrivateImageTrialDeps struct {
	facts          func(context.Context) (podPrivateImageFacts, error)
	read           func(context.Context, collection.Scope, record.PODPrivateMainImage) ([]byte, error)
	verifiedStager func(context.Context, collection.Scope, storecenter.ProductMerchantBinding) (podPrivateStagingLease, error)
}
type podPrivateStagingLease struct {
	Owner              collection.Scope
	Binding            storecenter.ProductMerchantBinding
	PartnerDevelopment bool
	Writer             podPrivateImageStager
}
type podPrivateImageStager interface {
	StageImages(context.Context, [][]byte) ([]string, error)
	StartDeadline() time.Time
}

// stagePODPrivateMainImage is an isolated preflight candidate, not an upload
// use case. It cannot acquire a kernel permit, create a draft, or activate it.
// No serving code constructs its dependencies while the canonical POD write
// gate is closed. The caller must first prove no original/unknown effect.
func stagePODPrivateMainImage(ctx context.Context, owner collection.Scope, saved record.TargetRecord, d podPrivateImageTrialDeps) (shopify.Draft, error) {
	fail := shopify.Draft{}
	if ctx == nil || ctx.Err() != nil || saved.PODPrivateMainImage == nil || d.facts == nil || d.read == nil || d.verifiedStager == nil ||
		saved.PODPrivateMainImage.Owner != owner || !saved.PODPrivateMainImage.ValidFor(saved) {
		return fail, record.ErrNotReady
	}
	img := *saved.PODPrivateMainImage
	expected := podPrivateImageFacts{Owner: owner, RecordHash: collection.Digest(saved), ApprovalHash: collection.Digest(img), BindingHash: collection.Digest(saved.Merchant), PartnerDevelopment: true, NoPriorEffectVerified: true}
	revalidate := func() bool {
		current, err := d.facts(ctx)
		return err == nil && ctx.Err() == nil && current == expected
	}
	if !revalidate() {
		return fail, record.ErrNotReady
	}
	raw, err := d.read(ctx, owner, img)
	if err != nil || !validPODTransferBytes(img, raw) || !revalidate() {
		return fail, record.ErrNotReady
	}
	lease, err := d.verifiedStager(ctx, owner, saved.Merchant)
	if err != nil || lease.Owner != owner || lease.Binding != saved.Merchant || !lease.PartnerDevelopment || lease.Writer == nil || !time.Now().Before(lease.Writer.StartDeadline()) || !revalidate() {
		return fail, record.ErrNotReady
	}
	resources, err := lease.Writer.StageImages(ctx, [][]byte{bytes.Clone(raw)})
	if err != nil || len(resources) != 1 || !wire.ValidStagedDraftImageResource(resources[0]) || !revalidate() {
		return fail, record.ErrNotReady
	}
	// The caller receives only a send candidate. Before BeginShopifySend it
	// still must revalidate the actual same installation with a new writer.
	draft := *saved.Shopify
	draft.Images = []shopify.DraftImage{{URL: resources[0]}}
	draft.Variants = append([]shopify.DraftVariant(nil), draft.Variants...)
	draft.Variants[0].ImageIndex = 1
	return draft, nil
}
func validPODTransferBytes(img record.PODPrivateMainImage, raw []byte) bool {
	if len(raw) < 1 || len(raw) > record.PODPrivateMainImageMaxBytes || int64(len(raw)) != img.Size {
		return false
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != img.SHA256 {
		return false
	}
	c, f, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || "image/"+f != img.MIME || (f != "png" && f != "jpeg") ||
		c.Width < 1 || c.Height < 1 || c.Width > 10000 || c.Height > 10000 || int64(c.Width)*int64(c.Height) > 40_000_000 {
		return false
	}
	decoded, _, err := image.Decode(bytes.NewReader(raw))
	return err == nil && decoded.Bounds().Dx() == c.Width && decoded.Bounds().Dy() == c.Height
}
