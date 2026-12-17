package pod

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

type supplierFixture func(context.Context, SupplierConnection, string) (SupplierOffer, error)

func (f supplierFixture) ReadOffer(c context.Context, v SupplierConnection, s string) (SupplierOffer, error) {
	return f(c, v, s)
}

func TestPODSupplierSwitchUsesSamePortWithoutDroppingSizesOrEditingDrafts(t *testing.T) {
	ctx := context.Background()
	o := testPlan()
	sds := SupplierConnection{OrganizationID: o.Scope.OrganizationID, Provider: "sds", AccountID: o.Binding.MerchantID, Revision: o.Binding.Revision}
	pf := SupplierConnection{OrganizationID: o.Scope.OrganizationID, Provider: "printful-fixture", AccountID: "partner-test", Revision: "fixture-v1"}
	m, l := RetailOption{Color: "Black", Size: "M"}, RetailOption{Color: "Black", Size: "L"}
	version := "fixture-v1"
	// Only the read-side field structure is derived from the official mockup
	// generator example, never the live API or its credentials.
	// https://developers.printful.com/docs/#section/Mockup-Generator/Usage-example
	const printfiles = `{"product_id":71,"printfiles":[{"printfile_id":1,"width":1800,"height":2400}],"variant_printfiles":[{"variant_id":4017,"placements":{"front":1}}]}`
	calls := 0
	secondManifest := o.Template
	secondManifest.VariantID = "95148"
	layer := o.Template.Layers[0]
	sdsOffer := SDSPinnedTemplate{Connection: sds, Style: "t-shirt", Template: Template{ID: o.Template.ParentID, Name: "T-shirt", Images: []string{"https://cdn.sdspod.com/template.png"}, Variants: []TemplateVariant{
		{ID: o.Template.VariantID, Color: m.Color, Size: m.Size}, {ID: secondManifest.VariantID, Color: l.Color, Size: l.Size},
	}}, Manifests: map[string]TemplateManifest{o.Template.VariantID: o.Template, secondManifest.VariantID: secondManifest},
		FrontLayers: map[string]string{o.Template.VariantID: layer.ID, secondManifest.VariantID: layer.ID}}
	pfOffer := supplierFixture(func(_ context.Context, c SupplierConnection, style string) (SupplierOffer, error) {
		if c != pf || style != "t-shirt" {
			return SupplierOffer{}, ErrConflict
		}
		var doc struct {
			Product    int `json:"product_id"`
			PrintFiles []struct {
				ID            int `json:"printfile_id"`
				Width, Height int
			} `json:"printfiles"`
			Variants []struct {
				ID         int `json:"variant_id"`
				Placements map[string]int
			} `json:"variant_printfiles"`
		}
		if err := json.Unmarshal([]byte(printfiles), &doc); err != nil {
			return SupplierOffer{}, err
		}
		require.Equal(t, doc.Variants[0].Placements["front"], doc.PrintFiles[0].ID)
		return SupplierOffer{Connection: c, ProductID: strconv.Itoa(doc.Product), Version: version, Variants: []SupplierVariant{
			{Option: m, ID: strconv.Itoa(doc.Variants[0].ID), Area: SupplierPrintArea{Slot: "front", ProviderID: strconv.Itoa(doc.PrintFiles[0].ID), Width: doc.PrintFiles[0].Width, Height: doc.PrintFiles[0].Height}},
		}}, nil
	})
	adapters := map[string]SupplierPreviewReader{"sds": sdsOffer, "printful-fixture": pfOffer}
	both := supplierFixture(func(ctx context.Context, c SupplierConnection, style string) (SupplierOffer, error) {
		calls++
		adapter := adapters[c.Provider]
		if adapter == nil {
			return SupplierOffer{}, ErrUnavailable
		}
		return adapter.ReadOffer(ctx, c, style)
	})

	plan := SupplierPreviewPlan{Owner: o.Scope, Previous: sds, Proposed: pf, Style: "t-shirt", ArtworkHash: o.Artwork.Hash, Requested: []RetailOption{m, l}}
	old := plan
	old.Previous, old.Proposed = pf, sds
	oldState, e := PrepareSupplierChange(ctx, both, old)
	require.NoError(t, e)
	require.Equal(t, "reconfirm", oldState.State)
	require.Len(t, oldState.Mapped, 2)
	noDrop, e := PrepareSupplierChange(ctx, both, plan)
	require.NoError(t, e)
	require.Equal(t, "missing_variants", noDrop.State)
	require.Equal(t, []RetailOption{l}, noDrop.Missing)
	require.Equal(t, []RetailOption{m, l}, noDrop.Requested)
	require.Empty(t, noDrop.Mapped)
	_, e = ReconfirmSupplierChange(ctx, both, plan, noDrop.Hash)
	require.ErrorIs(t, e, ErrConflict)

	// The operator chooses to start a separate single-variant proposal rather
	// than silently dropping L from the original proposal.
	single := plan
	single.Requested = []RetailOption{m}
	fresh, e := PrepareSupplierChange(ctx, both, single)
	require.NoError(t, e)
	require.Equal(t, "reconfirm", fresh.State)
	require.Equal(t, "4017", fresh.Mapped[0].ID)
	require.Equal(t, 1800, fresh.Mapped[0].Area.Width)
	require.NotEqual(t, oldState.Mapped[0].Area.Width, fresh.Mapped[0].Area.Width)
	decided, e := ReconfirmSupplierChange(ctx, both, single, fresh.Hash)
	require.NoError(t, e)
	require.Equal(t, "confirmed", decided.State)
	version = "fixture-v2"
	_, e = ReconfirmSupplierChange(ctx, both, single, fresh.Hash)
	require.ErrorIs(t, e, ErrConflict)
	before := calls
	single.DraftLocked = true
	_, e = PrepareSupplierChange(ctx, both, single)
	require.ErrorIs(t, e, ErrConflict)
	require.Equal(t, before, calls)
}

type artifactFixture func(context.Context, RetainedMockupRef) ([]byte, error)

func (f artifactFixture) ReadAuthorizedBytes(c context.Context, r RetainedMockupRef) ([]byte, error) {
	return f(c, r)
}

func TestPODRetainedMockupSurvivesExpiredProviderURLOnlyWhenExactBytesWereSaved(t *testing.T) {
	o := testPlan()
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 3, 4))))
	sum := sha256.Sum256(b.Bytes())
	ref := RetainedMockupRef{Owner: o.Scope, Connection: SupplierConnection{OrganizationID: o.Scope.OrganizationID, Provider: "sds", AccountID: o.Binding.MerchantID, Revision: o.Binding.Revision}, PlanDigest: o.Artwork.Hash, FinishedDigest: o.Artwork.Hash, Slot: "front", ArtifactID: o.OperationID, SHA256: hex.EncodeToString(sum[:]), MediaType: "image/png", Size: int64(b.Len())}
	ctx := context.Background()
	// The capture URL is intentionally unusable. The recovery interface does
	// not take a URL, so it cannot attempt to refresh or replace that image.
	expiredDownload := errors.New("provider screenshot URL expired")
	retained := artifactFixture(func(_ context.Context, got RetainedMockupRef) ([]byte, error) {
		require.Equal(t, ref, got)
		return b.Bytes(), nil
	})
	got, e := ReadRetainedMockup(ctx, retained, o.Scope, ref)
	require.NoError(t, e)
	require.Equal(t, b.Bytes(), got)
	got[0] = 0
	require.NotEqual(t, b.Bytes()[0], got[0])
	missing := artifactFixture(func(_ context.Context, got RetainedMockupRef) ([]byte, error) { return nil, expiredDownload })
	_, e = ReadRetainedMockup(ctx, missing, o.Scope, ref)
	require.ErrorIs(t, e, expiredDownload)
	other := o.Scope
	other.MemberID = "different-member"
	_, e = ReadRetainedMockup(ctx, retained, other, ref)
	require.ErrorIs(t, e, ErrInvalid)
	corrupt := artifactFixture(func(_ context.Context, got RetainedMockupRef) ([]byte, error) {
		v := bytes.Clone(b.Bytes())
		v[0] = 0
		return v, nil
	})
	_, e = ReadRetainedMockup(ctx, corrupt, o.Scope, ref)
	require.ErrorIs(t, e, ErrConflict)
}
