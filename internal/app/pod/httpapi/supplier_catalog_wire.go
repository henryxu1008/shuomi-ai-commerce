package httpapi

import "github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"

// These closed browser projections leave the original domain digest unchanged.
// Secrets and signed URLs are not represented by any field. Image references
// are intentionally omitted until an approved media delivery owner is wired.
func wireConnection(c pod.SupplierConnection) map[string]any {
	return map[string]any{"provider": c.Provider, "accountId": c.AccountID, "revision": c.Revision, "organizationId": c.OrganizationID}
}
func wireSummary(p pod.CatalogSummary) map[string]any {
	return map[string]any{"id": p.ID, "name": p.Name, "description": p.Description, "brand": p.Brand, "model": p.Model, "categoryName": p.CategoryName}
}
func wireCatalogPage(p pod.CatalogPage) map[string]any {
	items := make([]map[string]any, 0, len(p.Items))
	for _, i := range p.Items {
		items = append(items, wireSummary(i))
	}
	return map[string]any{"connection": wireConnection(p.Connection), "page": p.Page, "size": p.Size, "total": p.Total, "items": items, "keyword": p.Query.Keyword, "categoryId": p.Query.CategoryID, "productType": p.Query.ProductType}
}
func wirePlacement(p pod.CatalogPlacement) map[string]any {
	o := map[string]any{"code": p.Code, "name": p.Name, "position": p.Position, "decorationMethod": p.DecorationMethod}
	if p.Geometry != nil {
		o["geometry"] = map[string]any{"width": p.Geometry.Width, "height": p.Geometry.Height, "unit": p.Geometry.Unit}
	}
	return o
}
func wireCatalogDetail(d pod.CatalogDetail) map[string]any {
	makers := make([]map[string]any, 0, len(d.Manufacturers))
	for _, m := range d.Manufacturers {
		makers = append(makers, map[string]any{"id": m.ID, "name": m.Name, "country": m.Country, "region": m.Region, "city": m.City})
	}
	variants := make([]map[string]any, 0, len(d.Variants))
	for _, v := range d.Variants {
		places := make([]map[string]any, 0, len(v.Placements))
		for _, p := range v.Placements {
			places = append(places, wirePlacement(p))
		}
		options := make([]map[string]any, 0, len(v.Options))
		for _, op := range v.Options {
			options = append(options, map[string]any{"name": op.Name, "value": op.Value})
		}
		x := map[string]any{"id": v.ID, "name": v.Name, "options": options, "placements": places, "decorationMethods": append([]string{}, v.DecorationMethods...)}
		if v.OriginalPrice != nil {
			x["originalPrice"] = map[string]any{"amount": v.OriginalPrice.Amount, "currency": v.OriginalPrice.Currency}
		}
		variants = append(variants, x)
	}
	groups := make([]map[string]any, 0, len(d.ProductPrintGroups))
	for _, g := range d.ProductPrintGroups {
		areas := make([]map[string]any, 0, len(g.Areas))
		for _, a := range g.Areas {
			areas = append(areas, wirePlacement(a))
		}
		groups = append(groups, map[string]any{"whole": g.Whole, "areas": areas})
	}
	return map[string]any{"connection": wireConnection(d.Connection), "product": wireSummary(d.Product), "productId": d.Selection.ProductID, "manufacturerId": d.Selection.ManufacturerID, "manufacturers": makers, "variants": variants, "variantFilter": d.VariantFilter, "printGroups": groups, "missing": append([]string{}, d.Missing...)}
}
func wireCategories(categories []pod.CatalogCategory) []map[string]any {
	result := make([]map[string]any, 0, len(categories))
	for _, c := range categories {
		result = append(result, map[string]any{"id": c.ID, "name": c.Name, "parentId": c.ParentID, "hasChildren": c.HasChildren, "children": wireCategories(c.Children)})
	}
	return result
}
