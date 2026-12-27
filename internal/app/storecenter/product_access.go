package storecenterapp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	model "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/model"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"sync/atomic"
	"time"
)

var ErrProductAccessChanged = errors.New("official product merchant authorization changed or expired")

type OfficialGoodsProvider interface {
	Application() storecenter.OfficialApplication
	QueryProductSites(context.Context, storecenter.OfficialMerchantCredential) ([]model.MainSite, error)
	QueryProductWarehouses(context.Context, storecenter.OfficialMerchantCredential) ([]model.Warehouse, error)
	QueryProductCategories(context.Context, storecenter.OfficialMerchantCredential) ([]model.Category, error)
	QueryProductFillStandards(context.Context, storecenter.OfficialMerchantCredential, int64) (model.FillStandards, error)
	QueryProductAttributes(context.Context, storecenter.OfficialMerchantCredential, int64) (model.AttributeTemplate, error)
	QueryProductLinkedRules(context.Context, storecenter.OfficialMerchantCredential, model.LinkedRulesRequest) ([]model.LinkedRules, error)
	QueryProductBrands(context.Context, storecenter.OfficialMerchantCredential) ([]model.Brand, error)
	QueryProductPublishPermission(context.Context, storecenter.OfficialMerchantCredential, string) (model.PublishPermission, error)
	PublishProduct(context.Context, storecenter.OfficialMerchantCredential, model.PublishProduct) (model.PublishResult, error)
	TransformProductImage(context.Context, storecenter.OfficialMerchantCredential, model.TransformImage) (model.TransformedImage, error)
}
type MerchantBinding = storecenter.ProductMerchantBinding
type OfficialProductAccess struct {
	reader        storecenter.ProductExecutionReader
	authorization storecenter.ProductExecutionAuthorizer
	applications  *OfficialApplicationRegistry
	now           func() time.Time
}

// MerchantHandle has no serializable execution capability or credential. It is
// minted for one current process, original membership and bounded activity.
type MerchantHandle struct {
	owner                         *OfficialProductAccess
	entry                         officialApplicationEntry
	subject                       storecenter.ProductExecutionSubject
	binding                       MerchantBinding
	connectionRef, credentialHash string
	expiresAt                     time.Time
	mutationSent                  atomic.Bool
}

func NewOfficialProductAccess(reader storecenter.ProductExecutionReader, authorization storecenter.ProductExecutionAuthorizer, applications *OfficialApplicationRegistry) (*OfficialProductAccess, error) {
	if reader == nil || authorization == nil || applications == nil {
		return nil, storecenter.ErrOfficialConnectionUnavailable
	}
	return &OfficialProductAccess{reader, authorization, applications, time.Now}, nil
}

// ReadTargetMerchantBinding selects the native contract using current Store
// material. Provider failures never select another platform or merchant mode.
func (a *OfficialProductAccess) ReadTargetMerchantBinding(ctx context.Context, subject storecenter.ProductExecutionSubject, storeID string) (MerchantBinding, error) {
	if a == nil || ctx == nil || ctx.Err() != nil ||
		(subject.Purpose != storecenter.ProductPurposeRules && subject.Purpose != storecenter.ProductPurposeListingTarget) {
		return MerchantBinding{}, ErrProductAccessChanged
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	material, err := a.reader.ReadProductExecution(ctx, subject, storeID, a.authorization, a.now())
	if err != nil {
		return MerchantBinding{}, ErrProductAccessChanged
	}
	if material.Platform == storecenter.PlatformShopify {
		return a.ShopifyProductBinding(ctx, subject, storeID)
	}
	subject.Purpose = storecenter.ProductPurposeRules
	switch material.Platform {
	case storecenter.PlatformWalmart:
		h, e := a.AuthorizeWalmartRules(ctx, subject, storeID, nil)
		if e != nil {
			return MerchantBinding{}, e
		}
		return h.Binding(), nil
	case storecenter.PlatformTikTokShop:
		h, err := a.AuthorizeTikTokRules(ctx, subject, storeID, nil)
		if err != nil {
			return MerchantBinding{}, err
		}
		return h.Binding(), nil
	case storecenter.PlatformShein:
		h, err := a.Authorize(ctx, subject, storeID, nil)
		if err != nil {
			return MerchantBinding{}, err
		}
		return h.Binding(), nil
	case storecenter.PlatformTemu:
		h, err := a.AuthorizeTemuRules(ctx, subject, storeID, nil)
		if err != nil {
			return MerchantBinding{}, err
		}
		return h.Binding(), nil
	default:
		return MerchantBinding{}, ErrProductAccessChanged
	}
}

// SavedTargetMerchantCurrent is the final check for a stage read. Recheck
// local access and the frozen Store binding, never repeat the provider probe.
func (a *OfficialProductAccess) SavedTargetMerchantCurrent(ctx context.Context, subject storecenter.ProductExecutionSubject, expected MerchantBinding) bool {
	if a == nil || ctx == nil || ctx.Err() != nil || subject.Purpose != storecenter.ProductPurposeListingTarget || subject.OrganizationID != expected.OrganizationID {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	id := expected.StoreID
	if expected.Platform == storecenter.PlatformShopify {
		current, err := a.ShopifyProductBinding(ctx, subject, id)
		return err == nil && current == expected
	}
	m, err := a.reader.ReadProductExecution(ctx, subject, id, a.authorization, a.now())
	if err != nil || m.StoreVersion != expected.StoreVersion || m.Connection.Version != expected.ConnectionRevision {
		return false
	}
	subject.Purpose = storecenter.ProductPurposeRules
	var current MerchantBinding
	// The SHEIN owner identifies its merchant by site and application.
	// Dispatch by the authorized Store material as at initial admission.
	switch m.Platform {
	case storecenter.PlatformTemu:
		current, err = a.ReadSavedTemuCreationBinding(ctx, subject, id)
	case storecenter.PlatformWalmart:
		current, err = a.ReadSavedWalmartFeedBinding(ctx, subject, id)
	case storecenter.PlatformTikTokShop:
		if !expected.ValidTikTokApplication() {
			return false
		}
		_, err = a.savedTikTokShopIdentity(ctx, subject, id, &expected)
		return err == nil
	case storecenter.PlatformShein:
		_, err = a.Authorize(ctx, subject, id, &expected)
		return err == nil
	default:
		return false
	}
	return err == nil && current == expected
}

func (a *OfficialProductAccess) Authorize(ctx context.Context, subject storecenter.ProductExecutionSubject, storeID string, expected *MerchantBinding) (*MerchantHandle, error) {
	if a == nil || ctx == nil || ctx.Err() != nil {
		return nil, ErrProductAccessChanged
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	material, err := a.reader.ReadProductExecution(ctx, subject, storeID, a.authorization, a.now())
	if err != nil {
		return nil, ErrProductAccessChanged
	}
	entry, err := a.applications.resolve(material.Attempt.AppID, material.Attempt.AppVersion, material.Platform, material.Attempt.IdentityPartition)
	if err != nil {
		return nil, ErrProductAccessChanged
	}
	if _, ok := entry.provider.(OfficialGoodsProvider); !ok {
		return nil, ErrProductAccessChanged
	}
	credential, err := entry.protection.Open(material.Attempt, material.Attempt.KeyID, material.Attempt.Ciphertext)
	if err != nil || !a.validMaterial(subject, storeID, material, credential, entry) {
		return nil, ErrProductAccessChanged
	}
	binding := merchantBinding(subject, storeID, material, credential, entry.mode)
	if expected != nil && *expected != binding {
		return nil, ErrProductAccessChanged
	}
	expiresAt := a.now().Add(10 * time.Second)
	if deadline, _ := ctx.Deadline(); deadline.Before(expiresAt) {
		expiresAt = deadline
	}
	if !a.now().Before(expiresAt) {
		return nil, ErrProductAccessChanged
	}
	return &MerchantHandle{owner: a, entry: entry, subject: subject, binding: binding, connectionRef: material.Connection.AttemptID, credentialHash: privateCredentialHash(material), expiresAt: expiresAt}, nil
}
func (h *MerchantHandle) Binding() MerchantBinding {
	if h == nil {
		return MerchantBinding{}
	}
	return h.binding
}
func (h *MerchantHandle) credential(ctx context.Context) (storecenter.OfficialMerchantCredential, error) {
	if h == nil || h.owner == nil || ctx == nil || ctx.Err() != nil || !h.owner.now().Before(h.expiresAt) {
		return storecenter.OfficialMerchantCredential{}, ErrProductAccessChanged
	}
	material, err := h.owner.reader.ReadProductExecution(ctx, h.subject, h.binding.StoreID, h.owner.authorization, h.owner.now())
	if err != nil || material.Connection.AttemptID != h.connectionRef || privateCredentialHash(material) != h.credentialHash {
		return storecenter.OfficialMerchantCredential{}, ErrProductAccessChanged
	}
	entry, err := h.owner.applications.resolve(material.Attempt.AppID, material.Attempt.AppVersion, material.Platform, material.Attempt.IdentityPartition)
	if err != nil || entry.application != h.entry.application || entry.mode != h.entry.mode {
		return storecenter.OfficialMerchantCredential{}, ErrProductAccessChanged
	}
	credential, err := entry.protection.Open(material.Attempt, material.Attempt.KeyID, material.Attempt.Ciphertext)
	if err != nil || !h.owner.validMaterial(h.subject, h.binding.StoreID, material, credential, entry) || merchantBinding(h.subject, h.binding.StoreID, material, credential, entry.mode) != h.binding || !h.owner.now().Before(h.expiresAt) {
		return storecenter.OfficialMerchantCredential{}, ErrProductAccessChanged
	}
	return credential, nil
}
func (a *OfficialProductAccess) validMaterial(subject storecenter.ProductExecutionSubject, storeID string, m storecenter.ProductExecutionMaterial, c storecenter.OfficialMerchantCredential, entry officialApplicationEntry) bool {
	return validOfficialMaterial(subject.OrganizationID, storeID, m, c, entry, a.now())
}
func validOfficialMaterial(org string, storeID string, m storecenter.ProductExecutionMaterial, c storecenter.OfficialMerchantCredential, entry officialApplicationEntry, now time.Time) bool {
	application := entry.application
	return m.Platform == storecenter.PlatformShein && m.StoreVersion > 0 && m.Connection.Version > 0 && m.Connection.Status == storecenter.ConnectionStatusConnected && m.Attempt.State == "verified" && m.Attempt.OrganizationID == org && m.Attempt.StoreID == storeID && m.Attempt.AttemptID == m.Connection.AttemptID && m.Attempt.AppID == application.AppID && m.Attempt.AppVersion == application.Version && c.AppID == application.AppID && c.SupplierID != "" && c.OpenKeyID != "" && c.SecretKey != "" && now.Before(m.ServiceExpiresAt)
}
func merchantBinding(subject storecenter.ProductExecutionSubject, storeID string, m storecenter.ProductExecutionMaterial, c storecenter.OfficialMerchantCredential, mode storecenter.OfficialApplicationType) MerchantBinding {
	return officialMerchantBinding(subject.OrganizationID, storeID, m, c, mode)
}
func officialMerchantBinding(org string, storeID string, m storecenter.ProductExecutionMaterial, c storecenter.OfficialMerchantCredential, mode storecenter.OfficialApplicationType) MerchantBinding {
	hash := sha256.Sum256([]byte(c.AppID + "\x00" + c.SupplierID + "\x00" + c.OpenKeyID))
	return MerchantBinding{OrganizationID: org, StoreID: storeID, Site: "shein-us", StoreVersion: m.StoreVersion, ConnectionRevision: m.Connection.Version, ApplicationRevision: m.Attempt.AppVersion, ApplicationID: m.Attempt.AppID, ApplicationType: mode, SupplierIdentityHash: hex.EncodeToString(hash[:]), ServiceExpiresAt: m.ServiceExpiresAt.UTC()}
}
func (h *MerchantHandle) Publish(ctx context.Context, input model.PublishProduct) (model.PublishResult, error) {
	return callMerchant(ctx, h, storecenter.ProductPurposePublish, func(ctx context.Context, c storecenter.OfficialMerchantCredential) (model.PublishResult, error) {
		return h.entry.provider.(OfficialGoodsProvider).PublishProduct(ctx, c, input)
	})
}
func (h *MerchantHandle) TransformImage(ctx context.Context, input model.TransformImage) (model.TransformedImage, error) {
	return callMerchant(ctx, h, storecenter.ProductPurposeImage, func(ctx context.Context, c storecenter.OfficialMerchantCredential) (model.TransformedImage, error) {
		return h.entry.provider.(OfficialGoodsProvider).TransformProductImage(ctx, c, input)
	})
}
func (h *MerchantHandle) Sites(ctx context.Context) ([]model.MainSite, error) {
	return callMerchant(ctx, h, "", func(ctx context.Context, c storecenter.OfficialMerchantCredential) ([]model.MainSite, error) {
		return h.entry.provider.(OfficialGoodsProvider).QueryProductSites(ctx, c)
	})
}
func (h *MerchantHandle) Categories(ctx context.Context) ([]model.Category, error) {
	return callMerchant(ctx, h, "", func(ctx context.Context, c storecenter.OfficialMerchantCredential) ([]model.Category, error) {
		return h.entry.provider.(OfficialGoodsProvider).QueryProductCategories(ctx, c)
	})
}
func (h *MerchantHandle) Warehouses(ctx context.Context) ([]model.Warehouse, error) {
	return callMerchant(ctx, h, "", func(ctx context.Context, c storecenter.OfficialMerchantCredential) ([]model.Warehouse, error) {
		return h.entry.provider.(OfficialGoodsProvider).QueryProductWarehouses(ctx, c)
	})
}
func (h *MerchantHandle) FillStandards(ctx context.Context, id int64) (model.FillStandards, error) {
	return callMerchant(ctx, h, "", func(ctx context.Context, c storecenter.OfficialMerchantCredential) (model.FillStandards, error) {
		return h.entry.provider.(OfficialGoodsProvider).QueryProductFillStandards(ctx, c, id)
	})
}
func (h *MerchantHandle) Attributes(ctx context.Context, id int64) (model.AttributeTemplate, error) {
	return callMerchant(ctx, h, "", func(ctx context.Context, c storecenter.OfficialMerchantCredential) (model.AttributeTemplate, error) {
		return h.entry.provider.(OfficialGoodsProvider).QueryProductAttributes(ctx, c, id)
	})
}
func (h *MerchantHandle) LinkedRules(ctx context.Context, input model.LinkedRulesRequest) ([]model.LinkedRules, error) {
	return callMerchant(ctx, h, "", func(ctx context.Context, c storecenter.OfficialMerchantCredential) ([]model.LinkedRules, error) {
		return h.entry.provider.(OfficialGoodsProvider).QueryProductLinkedRules(ctx, c, input)
	})
}
func (h *MerchantHandle) Brands(ctx context.Context) ([]model.Brand, error) {
	return callMerchant(ctx, h, "", func(ctx context.Context, c storecenter.OfficialMerchantCredential) ([]model.Brand, error) {
		return h.entry.provider.(OfficialGoodsProvider).QueryProductBrands(ctx, c)
	})
}
func (h *MerchantHandle) PublishPermission(ctx context.Context, brand string) (model.PublishPermission, error) {
	return callMerchant(ctx, h, "", func(ctx context.Context, c storecenter.OfficialMerchantCredential) (model.PublishPermission, error) {
		return h.entry.provider.(OfficialGoodsProvider).QueryProductPublishPermission(ctx, c, brand)
	})
}
func (h *MerchantHandle) QuerySPU(ctx context.Context, spu string) (model.ProductReadback, error) {
	if h == nil || h.subject.Purpose != storecenter.ProductPurposePublish {
		return model.ProductReadback{}, ErrProductAccessChanged
	}
	return callMerchant(ctx, h, "", func(ctx context.Context, c storecenter.OfficialMerchantCredential) (model.ProductReadback, error) {
		provider, ok := h.entry.provider.(interface {
			QueryProductSPU(context.Context, storecenter.OfficialMerchantCredential, string) (model.ProductReadback, error)
		})
		if !ok {
			return model.ProductReadback{}, ErrProductAccessChanged
		}
		return provider.QueryProductSPU(ctx, c, spu)
	})
}
func callMerchant[T any](ctx context.Context, h *MerchantHandle, mutationPurpose string, call func(context.Context, storecenter.OfficialMerchantCredential) (T, error)) (T, error) {
	var zero T
	if h == nil || h.owner == nil || ctx == nil || ctx.Err() != nil {
		return zero, ErrProductAccessChanged
	}
	ctx, cancel := context.WithDeadline(ctx, h.expiresAt)
	defer cancel()
	credential, err := h.credential(ctx)
	if err != nil {
		return zero, err
	}
	if mutationPurpose != "" && (h.subject.Purpose != mutationPurpose || !h.mutationSent.CompareAndSwap(false, true)) {
		return zero, ErrProductAccessChanged
	}
	return call(ctx, credential)
}
func privateCredentialHash(material storecenter.ProductExecutionMaterial) string {
	hash := sha256.Sum256([]byte(material.Attempt.KeyID + "\x00" + material.Attempt.Ciphertext))
	return hex.EncodeToString(hash[:])
}
