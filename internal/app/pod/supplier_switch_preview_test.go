package podapp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/sds"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/stretchr/testify/require"
)

type switchAuthority struct{ scope collection.Scope }

func (a switchAuthority) Authorize(context.Context, string) (collection.Scope, error) {
	return a.scope, nil
}

type switchRepo struct {
	collection.Repository
	item  collection.Item
	owner collection.Scope
}

func (r switchRepo) ReadItem(_ context.Context, owner collection.Scope, id string) (collection.Item, error) {
	if r.owner != owner || r.item.ID != id {
		return collection.Item{}, collection.ErrForbidden
	}
	return r.item, nil
}

type switchAcquisitions struct {
	sourcing.PublishedAcquisitionReader
}
type switchCredential struct{ sds.Credentials }

func (c switchCredential) Current(context.Context) (sds.Credentials, error) {
	return c.Credentials, nil
}

type switchTemplates struct {
	Templates
	detail   pod.Template
	manifest pod.TemplateManifest
	reads    int
}

func (s *switchTemplates) Detail(_ context.Context, id string) (pod.Template, error) {
	if id != s.detail.ID {
		return pod.Template{}, pod.ErrConflict
	}
	s.reads++
	return s.detail, nil
}
func (s *switchTemplates) Manifest(_ context.Context, b pod.AccountBinding, id, v string) (pod.TemplateManifest, error) {
	if b.MerchantID != "222" || id != s.manifest.ParentID || v != s.manifest.VariantID {
		return pod.TemplateManifest{}, pod.ErrConflict
	}
	s.reads++
	return s.manifest, nil
}

type switchEvidence struct{ ev SupplierPreviewEvidence }

func (s *switchEvidence) ReadSupplierPreviewEvidence(_ context.Context, c collection.Scope, _ string) (SupplierPreviewEvidence, error) {
	if c != s.ev.Plan.Owner {
		return SupplierPreviewEvidence{}, pod.ErrForbidden
	}
	return s.ev, nil
}

type switchMockup []byte

func (m switchMockup) ReadAuthorizedBytes(context.Context, pod.RetainedMockupRef) ([]byte, error) {
	return bytes.Clone(m), nil
}

type switchPins struct{ pin ApprovedSDSLayerPins }

func (s switchPins) ReadApprovedSDSLayerPins(_ context.Context, _ collection.Scope, _ pod.SupplierConnection, _ string) (ApprovedSDSLayerPins, error) {
	return s.pin, nil
}

type switchOffer pod.SupplierOffer

func (s switchOffer) ReadOffer(context.Context, pod.SupplierConnection, string) (pod.SupplierOffer, error) {
	return pod.SupplierOffer(s), nil
}

func TestSupplierSwitchCompositionUsesExistingSDSReadsAndAlternateAdapter(t *testing.T) {
	owner := collection.Scope{OrganizationID: "tenant-a", ActorID: "operator-a", MemberID: "member-a"}
	auth := switchAuthority{owner}
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), authidentity.AuthenticatedIdentity{UserID: owner.ActorID, TenantID: owner.OrganizationID, EffectiveOrganizationID: owner.OrganizationID, EffectiveMemberID: owner.MemberID, TokenExpiresAt: time.Now().Add(time.Minute)})
	const parent, variant, front = "95146", "95147", "730897620537384960"
	m, l := pod.RetailOption{Color: "Black", Size: "M"}, pod.RetailOption{Color: "Black", Size: "L"}
	templates := &switchTemplates{detail: pod.Template{ID: parent, Name: "T-shirt", Images: []string{"https://cdn.sdspod.com/template.png"}, Variants: []pod.TemplateVariant{{ID: variant, Color: m.Color, Size: m.Size}}},
		manifest: pod.TemplateManifest{ParentID: parent, VariantID: variant, PrototypeID: "730897612975054849", GroupID: "15261", Type: "FREE", Layers: []pod.EditableLayer{{ID: front, Width: 567, Height: 850, PrintWidth: 1334, PrintHeight: 2000}}, RenderFiles: []pod.RenderFile{{ID: "753068348962332672", Thumbnail: "http://e.sdspod.com/builds?content=test"}}}}
	item := collection.Item{ID: uuid.NewString(), Revision: 1, Source: collection.Source{Kind: "sds_template", PublicationID: uuid.NewString(), ProductKey: "template-a", Version: 1}}
	product := catalog.ProductSnapshot{Attributes: []catalog.Attribute{{Name: "sds_parent_id", Value: parent}}, Variants: []catalog.Variant{{SourceID: variant, Attributes: []catalog.Attribute{{Name: "sds_variant_id", Value: variant}}}}}
	ownerCollection, err := collection.NewService(switchRepo{item: item, owner: owner}, auth, switchAcquisitions{})
	require.NoError(t, err)
	ownerCollection.WithSnapshots(snapshotReader{catalog.PublishedSnapshot{PublicationID: item.Source.PublicationID, Version: 1, Identity: catalog.SnapshotIdentity{TenantID: owner.OrganizationID, ProductKey: item.Source.ProductKey}, Snapshot: product}})
	svc := &Service{Authorization: auth, Templates: templates, Credentials: switchCredential{sds.Credentials{BindingID: "binding-a", Revision: "revision-a", MerchantID: "222"}}, Inputs: OriginalInputs{Collections: ownerCollection}}
	sdsC := pod.SupplierConnection{OrganizationID: owner.OrganizationID, Provider: "sds", AccountID: "222", Revision: "revision-a"}
	secondary := pod.SupplierConnection{OrganizationID: owner.OrganizationID, Provider: "printful-fixture", AccountID: "test-account", Revision: "fixture-a"}
	var im bytes.Buffer
	require.NoError(t, png.Encode(&im, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	evidence := &switchEvidence{SupplierPreviewEvidence{SDSProductID: parent, Plan: pod.SupplierPreviewPlan{Owner: owner, Previous: secondary, Proposed: sdsC, Style: "t-shirt", ArtworkHash: collection.Digest("approved print"), Requested: []pod.RetailOption{m}}, Mockup: pod.RetainedMockupRef{Owner: owner, Connection: secondary, Slot: "front", ArtifactID: uuid.NewString(), PlanDigest: collection.Digest("old plan"), FinishedDigest: collection.Digest("old finish"), MediaType: "image/png", Size: int64(im.Len()), SHA256: fmt.Sprintf("%x", sha256.Sum256(im.Bytes()))}}}
	d := SupplierPreviewDependencies{Evidence: evidence, Mockups: switchMockup(im.Bytes()), SDSPins: switchPins{ApprovedSDSLayerPins{Connection: sdsC, Style: "t-shirt", ProductID: parent, TemplateItemID: item.ID, FrontLayers: map[string]string{variant: front}}}, Other: map[string]pod.SupplierPreviewReader{"printful-fixture": switchOffer{Connection: secondary, ProductID: "71", Version: "fixture-v1", Variants: []pod.SupplierVariant{{ID: "4017", Option: m, Area: pod.SupplierPrintArea{Slot: "front", ProviderID: "1", Width: 1800, Height: 2400}}}}}}
	comp, err := NewSupplierSwitchPreview(svc, d)
	require.NoError(t, err)
	id := uuid.NewString()
	p, err := comp.Preview(ctx, id)
	require.NoError(t, err)
	require.Equal(t, "reconfirm", p.State)
	require.Equal(t, front, p.Mapped[0].Area.ProviderID)
	require.Equal(t, 2, templates.reads, "uses the existing authorized Template and Manifest methods")
	_, err = comp.Confirm(ctx, id, p.Hash)
	require.NoError(t, err)
	evidence.ev.Plan.Previous, evidence.ev.Plan.Proposed = sdsC, secondary
	evidence.ev.Mockup.Connection = sdsC
	evidence.ev.Plan.Requested = []pod.RetailOption{m, l}
	p, err = comp.Preview(ctx, id)
	require.NoError(t, err)
	require.Equal(t, "missing_variants", p.State)
	require.Equal(t, []pod.RetailOption{l}, p.Missing)
	_, err = comp.Confirm(ctx, id, p.Hash)
	require.ErrorIs(t, err, pod.ErrConflict)
	evidence.ev.Plan.Requested = []pod.RetailOption{m}
	p, err = comp.Preview(ctx, id)
	require.NoError(t, err)
	require.Equal(t, "4017", p.Mapped[0].ID)
	evidence.ev.Plan.DraftLocked = true
	_, err = comp.Confirm(ctx, id, p.Hash)
	require.ErrorIs(t, err, pod.ErrConflict)
}
