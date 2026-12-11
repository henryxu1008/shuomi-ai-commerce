package draft

import (
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/offlinepackage"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/offlinepackage/previewdata"
)

func TestToResolvedAttributesDeduplicatesWithoutGuessingCompositionPercentage(t *testing.T) {
	t.Parallel()

	valueID := 526
	materialID := 160
	pkg := &offlinepackage.Package{
		ResolvedAttributes: []offlinepackage.ResolvedAttribute{
			{
				Name:             "Composition",
				Value:            "Polyester",
				AttributeID:      62,
				AttributeValueID: &valueID,
				AttributeType:    3,
			},
			{
				Name:             "Material",
				Value:            "Polyester",
				AttributeID:      materialID,
				AttributeValueID: &valueID,
				AttributeType:    4,
			},
			{
				Name:             "Material",
				Value:            "Polyester from description",
				AttributeID:      materialID,
				AttributeValueID: &valueID,
				AttributeType:    4,
			},
		},
		DraftPayload: &offlinepackage.RequestDraft{},
	}

	got := toResolvedAttributes(pkg)
	if len(got) != 2 {
		t.Fatalf("product attributes = %#v, want 2 unique attributes", got)
	}
	if got[0].AttributeExtraValue != "" {
		t.Fatalf("composition attribute_extra_value = %q, want empty", got[0].AttributeExtraValue)
	}
}

func TestToResolvedAttributesSkipsNumericDisplayAttributes(t *testing.T) {
	t.Parallel()

	widthID := 118
	materialID := 160
	valueID := 526
	pkg := &offlinepackage.Package{
		ResolvedAttributes: []offlinepackage.ResolvedAttribute{
			{
				Name:                "Width (cm)",
				Value:               "25",
				AttributeID:         widthID,
				AttributeExtraValue: "25",
				AttributeType:       2,
			},
			{
				Name:             "Material",
				Value:            "Polyester",
				AttributeID:      materialID,
				AttributeValueID: &valueID,
				AttributeType:    4,
			},
		},
		DraftPayload: &offlinepackage.RequestDraft{},
	}

	got := toResolvedAttributes(pkg)
	if len(got) != 1 {
		t.Fatalf("product attributes = %#v, want only non-numeric attributes", got)
	}
	if got[0].AttributeID != materialID {
		t.Fatalf("attribute id = %d, want %d", got[0].AttributeID, materialID)
	}
}

func TestToResolvedAttributesKeepsMultipleValuesForSameAttribute(t *testing.T) {
	t.Parallel()

	firstValueID := 2001
	secondValueID := 2002
	pkg := &offlinepackage.Package{
		ResolvedAttributes: []offlinepackage.ResolvedAttribute{
			{
				Name:             "Applicable Space",
				Value:            "Living Room",
				AttributeID:      2000,
				AttributeValueID: &firstValueID,
				AttributeType:    4,
			},
			{
				Name:             "Applicable Space",
				Value:            "Bedroom",
				AttributeID:      2000,
				AttributeValueID: &secondValueID,
				AttributeType:    4,
			},
		},
		DraftPayload: &offlinepackage.RequestDraft{},
	}

	got := toResolvedAttributes(pkg)
	if len(got) != 2 {
		t.Fatalf("product attributes = %#v, want 2 values for the same attribute", got)
	}
	if got[0].AttributeValueID == nil || *got[0].AttributeValueID != firstValueID {
		t.Fatalf("first attribute value id = %#v, want %d", got[0].AttributeValueID, firstValueID)
	}
	if got[1].AttributeValueID == nil || *got[1].AttributeValueID != secondValueID {
		t.Fatalf("second attribute value id = %#v, want %d", got[1].AttributeValueID, secondValueID)
	}
}

func TestBuildPreviewProductIncludesSizeAttributeList(t *testing.T) {
	t.Parallel()

	valueID := 417
	pkg := &offlinepackage.Package{
		DraftPayload: &offlinepackage.RequestDraft{
			SpuName:      "Oversized Tee",
			SupplierCode: "SKU",
			SizeAttributeList: []previewdata.SizeAttribute{{
				AttributeID:                10,
				AttributeExtraValue:        "55",
				RelateSaleAttributeID:      87,
				RelateSaleAttributeValueID: valueID,
			}},
		},
	}

	got := buildLocalPreview(pkg)

	if got == nil {
		t.Fatal("BuildPreviewProduct() = nil")
	}
	if len(got.SizeAttributeList) != 1 {
		t.Fatalf("size_attribute_list = %#v, want 1 item", got.SizeAttributeList)
	}
	if got.SizeAttributeList[0].AttributeID != 10 || got.SizeAttributeList[0].RelateSaleAttributeValueID != valueID {
		t.Fatalf("size_attribute_list[0] = %#v", got.SizeAttributeList[0])
	}
}

func TestBuildPreviewProductUsesAuthorizedBrandCode(t *testing.T) {
	t.Parallel()

	pkg := &offlinepackage.Package{
		Metadata: map[string]string{
			"authorized_brand_code": "2fd1n",
		},
		DraftPayload: &offlinepackage.RequestDraft{
			SpuName:      "Authorized Brand Product",
			SupplierCode: "SUP-1",
		},
	}

	got := buildLocalPreview(pkg)
	if got == nil {
		t.Fatal("BuildPreviewProduct() = nil, want product")
	}
	if got.BrandCode == nil || *got.BrandCode != "2fd1n" {
		t.Fatalf("BrandCode = %#v, want 2fd1n", got.BrandCode)
	}
}

func TestToResolvedAttributesUsesOnlyTheExplicitExtraValue(t *testing.T) {
	valueID := 1
	pkg := &offlinepackage.Package{
		ProductNameEn: "Pack of 5",
		Description:   "3-piece gift box",
		ResolvedAttributes: []offlinepackage.ResolvedAttribute{
			{Name: "Quantity", AttributeID: 1000411, AttributeValueID: &valueID, AttributeType: 4, Value: "piece(s)"},
			{Name: "Capacity", AttributeID: 2, AttributeValueID: &valueID, AttributeType: 4, Value: "500ml", AttributeExtraValue: "600"},
			{Name: "Composition", AttributeID: 3, AttributeValueID: &valueID, AttributeType: 3, Value: "Polyester"},
		},
	}

	got := toResolvedAttributes(pkg)
	if len(got) != 3 || got[0].AttributeExtraValue != "" || got[1].AttributeExtraValue != "600" || got[2].AttributeExtraValue != "" {
		t.Fatalf("expected only the explicit extra value: %#v", got)
	}
}
