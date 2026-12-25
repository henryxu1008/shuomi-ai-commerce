package pod

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
)

func TestSupplierCatalogIdentityVersionAndMissingFacts(t *testing.T) {
	scope := collection.Scope{OrganizationID: "org", ActorID: "actor", MemberID: "member"}
	conn := SupplierConnection{OrganizationID: "org", Provider: "printkk", AccountID: "acct", Revision: "r1"}
	a := CatalogAccess{Scope: scope, Connection: conn, Recheck: func(context.Context) error { return nil }}
	e := CatalogEvidence{Protocol: "catalog-v1", SpecificationSHA256: strings.Repeat("a", 64), Endpoint: "/api/v1/product/P-A", SHA256: strings.Repeat("b", 64), ObservedAt: time.Now()}
	s := CatalogSelection{ProductID: "P-A"}
	d := CatalogDetail{Connection: conn, Selection: s, Product: CatalogSummary{ID: "P-A", Name: "Tee"}, Evidence: []CatalogEvidence{e}, Variants: []CatalogVariant{{ID: "1", Name: "Red M", OriginalPrice: &CatalogAmount{Amount: "1.10"}}}, ProductPrintGroups: []CatalogPrintGroup{{Whole: false, Areas: []CatalogPlacement{{Code: "7", Name: "Front"}}}}, Missing: []string{"price_currency", "geometry"}}
	require.NoError(t, d.Validate(a, s))
	require.Empty(t, d.Variants[0].Options)
	require.Empty(t, d.Variants[0].OriginalPrice.Currency)
	require.Empty(t, d.Variants[0].Placements)
	require.Nil(t, d.ProductPrintGroups[0].Areas[0].Geometry)
	v := d.StableVersion()
	d.Evidence[0].ObservedAt = d.Evidence[0].ObservedAt.Add(time.Hour)
	d.Evidence[0].SHA256 = strings.Repeat("c", 64)
	require.Equal(t, v, d.StableVersion(), "observation date/raw document bytes do not alter the stable normalized binding")
	d.Connection.Revision = "r2"
	require.NotEqual(t, v, d.StableVersion())
	require.Error(t, d.Validate(a, s))
	d.Connection = conn
	d.Variants[0].OriginalPrice = &CatalogAmount{Amount: "\"1.10\""}
	require.Error(t, d.Validate(a, s), "not a numeric literal")
	d.Variants[0].OriginalPrice = nil
	d.Variants = append(d.Variants, d.Variants[0])
	require.Error(t, d.Validate(a, s), "duplicate native specification")
}
