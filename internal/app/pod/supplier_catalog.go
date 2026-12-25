package podapp

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/supplymarket"
)

// CatalogAccountResolver is the metadata owner; it must resolve current
// account membership/revision, not credential material. Production account
// registration, storage and HTTP/UI wiring are deliberately not installed.
type CatalogAccountResolver interface {
	ResolveCatalogConnection(context.Context, collection.Scope, string, string) (pod.SupplierConnection, error)
}
type CatalogAccountSelection struct{ Provider, AccountID, Revision string }

type SupplierCatalog struct {
	service   *Service
	accounts  CatalogAccountResolver
	providers map[string]pod.SupplierCatalogReader
}

func NewSupplierCatalog(service *Service, accounts CatalogAccountResolver, providers map[string]pod.SupplierCatalogReader) (*SupplierCatalog, error) {
	if service == nil || service.Authorization == nil || accounts == nil || len(providers) == 0 {
		return nil, pod.ErrUnavailable
	}
	current := make(map[string]pod.SupplierCatalogReader, len(providers))
	for name, reader := range providers {
		if !pod.ValidCatalogID(name) || reader == nil {
			return nil, pod.ErrInvalid
		}
		current[name] = reader
	}
	return &SupplierCatalog{service, accounts, current}, nil
}

func (c *SupplierCatalog) access(ctx context.Context, selected CatalogAccountSelection) (pod.CatalogAccess, pod.SupplierCatalogReader, error) {
	none := pod.CatalogAccess{}
	if c == nil || !pod.ValidCatalogID(selected.Provider) || !pod.ValidCatalogID(selected.AccountID) || !pod.ValidCatalogID(selected.Revision) {
		return none, nil, pod.ErrInvalid
	}
	reader := c.providers[selected.Provider]
	if reader == nil {
		return none, nil, pod.ErrUnavailable
	}
	owner, err := c.service.scope(ctx, supplymarket.PermissionRead)
	if err != nil {
		return none, nil, err
	}
	expected := pod.SupplierConnection{OrganizationID: owner.OrganizationID, Provider: selected.Provider, AccountID: selected.AccountID, Revision: selected.Revision}
	check := func(ctx context.Context) error {
		if err := c.service.guard(ctx, owner, supplymarket.PermissionRead); err != nil {
			return err
		}
		current, err := c.accounts.ResolveCatalogConnection(ctx, owner, selected.Provider, selected.AccountID)
		if err != nil || current != expected {
			return pod.ErrForbidden
		}
		if err := c.service.guard(ctx, owner, supplymarket.PermissionRead); err != nil {
			return err
		}
		return nil
	}
	a := pod.CatalogAccess{Scope: owner, Connection: expected, Recheck: check}
	if err := a.Authorize(ctx, selected.Provider); err != nil {
		return none, nil, err
	}
	return a, reader, nil
}

func (c *SupplierCatalog) List(ctx context.Context, account CatalogAccountSelection, q pod.CatalogQuery) (pod.CatalogPage, error) {
	if q.Validate() != nil {
		return pod.CatalogPage{}, pod.ErrInvalid
	}
	a, r, err := c.access(ctx, account)
	if err != nil {
		return pod.CatalogPage{}, err
	}
	out, err := r.ListCatalog(ctx, a, q)
	if err != nil {
		return pod.CatalogPage{}, err
	}
	if err = out.Validate(a, q); err != nil {
		return pod.CatalogPage{}, err
	}
	if err = a.Authorize(ctx, account.Provider); err != nil {
		return pod.CatalogPage{}, err
	}
	return out, nil
}
func (c *SupplierCatalog) Detail(ctx context.Context, account CatalogAccountSelection, s pod.CatalogSelection) (pod.CatalogDetail, error) {
	if s.Validate() != nil {
		return pod.CatalogDetail{}, pod.ErrInvalid
	}
	a, r, err := c.access(ctx, account)
	if err != nil {
		return pod.CatalogDetail{}, err
	}
	out, err := r.ReadCatalog(ctx, a, s)
	if err != nil {
		return pod.CatalogDetail{}, err
	}
	if err = out.Validate(a, s); err != nil {
		return pod.CatalogDetail{}, err
	}
	if err = a.Authorize(ctx, account.Provider); err != nil {
		return pod.CatalogDetail{}, err
	}
	return out, nil
}
func (c *SupplierCatalog) Categories(ctx context.Context, account CatalogAccountSelection, productType string) (pod.CatalogCategoryList, error) {
	if !pod.ValidCatalogID(productType) {
		return pod.CatalogCategoryList{}, pod.ErrInvalid
	}
	a, r, err := c.access(ctx, account)
	if err != nil {
		return pod.CatalogCategoryList{}, err
	}
	categories, ok := r.(pod.SupplierCatalogCategoryReader)
	if !ok {
		return pod.CatalogCategoryList{}, pod.ErrUnavailable
	}
	out, err := categories.ListCatalogCategories(ctx, a, productType)
	if err != nil {
		return pod.CatalogCategoryList{}, err
	}
	if err = out.Validate(a, productType); err != nil {
		return pod.CatalogCategoryList{}, err
	}
	if err = a.Authorize(ctx, account.Provider); err != nil {
		return pod.CatalogCategoryList{}, err
	}
	return out, nil
}
