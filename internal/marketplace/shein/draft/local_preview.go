package draft

import (
	"strconv"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/offlinepackage"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/offlinepackage/previewdata"
)

func buildLocalPreview(pkg *offlinepackage.Package) *previewdata.Product {
	if pkg == nil || pkg.DraftPayload == nil {
		return nil
	}
	productTypeID := pkg.ProductTypeID
	var brandCode *string
	if value := strings.TrimSpace(pkg.Metadata["authorized_brand_code"]); value != "" {
		brandCode = &value
	}
	return &previewdata.Product{
		BrandCode:               brandCode,
		SPUName:                 pkg.DraftPayload.SpuName,
		SupplierCode:            pkg.DraftPayload.SupplierCode,
		CategoryID:              pkg.CategoryID,
		CategoryIDList:          append([]int(nil), pkg.CategoryIDList...),
		ProductTypeID:           productTypeID,
		TopCategoryID:           pkg.TopCategoryID,
		SourceSystem:            "listingkit",
		MultiLanguageNameList:   toLanguageContents(pkg.DraftPayload.MultiLanguageNameList),
		MultiLanguageDescList:   toLanguageContents(pkg.DraftPayload.MultiLanguageDescList),
		ProductAttributeList:    buildProductAttributes(pkg),
		SizeAttributeList:       append([]previewdata.SizeAttribute(nil), pkg.DraftPayload.SizeAttributeList...),
		ImageInfo:               toImageInfo(pkg.DraftPayload.ImageInfo),
		SiteList:                toSiteInfo(pkg.DraftPayload.SiteList),
		SKCList:                 toSKCs(pkg.DraftPayload.SKCList),
		CustomAttributeRelation: append([]previewdata.CustomAttributeRelation(nil), pkg.CustomAttributeRelation...),
		Extra:                   previewdata.Extra{SwitchToSPUPic: true, UseCVTransformImage: true},
		ProductCertificateList:  []int{},
		CertificateList:         []int{},
	}
}

func buildProductAttributes(pkg *offlinepackage.Package) []previewdata.ProductAttribute {
	return toResolvedAttributes(pkg)
}

func toLanguageContents(items []offlinepackage.LocalizedText) []previewdata.LanguageContent {
	if len(items) == 0 {
		return nil
	}
	result := make([]previewdata.LanguageContent, 0, len(items))
	for _, item := range items {
		if strings.TrimSpace(item.Name) == "" {
			continue
		}
		lang := strings.TrimSpace(item.Language)
		if lang == "" {
			lang = "en"
		}
		result = append(result, previewdata.LanguageContent{Language: lang, Name: item.Name})
	}
	return result
}

func toResolvedAttributes(pkg *offlinepackage.Package) []previewdata.ProductAttribute {
	if pkg != nil && len(pkg.ResolvedAttributes) > 0 {
		result := make([]previewdata.ProductAttribute, 0, len(pkg.ResolvedAttributes))
		seenAttributeKeys := make(map[string]struct{}, len(pkg.ResolvedAttributes))
		for _, item := range pkg.ResolvedAttributes {
			if item.AttributeID <= 0 {
				continue
			}
			if item.AttributeType == 2 {
				// Numeric display attributes such as length/width/height are
				// submitted through SKU dimension fields. Sending them again as
				// generic product attributes causes SHEIN pre-validation type
				// mismatches for attribute_type=2 templates.
				continue
			}
			extraValue := strings.TrimSpace(item.AttributeExtraValue)
			dedupKey := resolvedAttributeDedupKey(item, extraValue)
			if _, exists := seenAttributeKeys[dedupKey]; exists {
				continue
			}
			seenAttributeKeys[dedupKey] = struct{}{}
			result = append(result, previewdata.ProductAttribute{
				AttributeID:         item.AttributeID,
				AttributeValueID:    item.AttributeValueID,
				AttributeExtraValue: extraValue,
			})
		}
		if len(result) > 0 {
			return result
		}
	}
	if pkg == nil || pkg.DraftPayload == nil {
		return nil
	}
	return toProductAttributes(pkg.DraftPayload.ProductAttributeList)
}

func resolvedAttributeDedupKey(item offlinepackage.ResolvedAttribute, extraValue string) string {
	valueID := 0
	if item.AttributeValueID != nil {
		valueID = *item.AttributeValueID
	}
	return strconv.Itoa(item.AttributeID) + ":" + strconv.Itoa(valueID) + ":" + extraValue
}
