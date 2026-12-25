package httpapi

import (
	"context"
	"errors"
	k "github.com/henryxu1008/shuomi-ai-commerce/internal/browserkernel"
	kh "github.com/henryxu1008/shuomi-ai-commerce/internal/browserkernel/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	kp "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/browserkernel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/modulecontract"
	"gorm.io/gorm"
)

// WithBrowserKernelCatalog opts in to a pre-installed, independently owned
// metadata pool. Neither this constructor nor startup publishes any releases.
func WithBrowserKernelCatalog(db *gorm.DB, origins []string) CurrentApplicationOption {
	return func(o *currentApplicationOptions) {
		o.browserKernels++
		o.browserKernelDB = db
		o.browserKernelOrigins = append([]string(nil), origins...)
	}
}

// WithBrowserKernelInventory mounts only the platform administrator projection.
func WithBrowserKernelInventory(db *gorm.DB) CurrentApplicationOption {
	return func(o *currentApplicationOptions) {
		o.browserKernels++
		o.browserKernelDB = db
		o.browserKernelInventory = true
	}
}

type browserKernelModule struct{ routes []httproute.Descriptor }

func (browserKernelModule) Name() string                { return kh.Module }
func (browserKernelModule) Enabled(*config.Config) bool { return true }
func (m browserKernelModule) Register(reg *modulecontract.Registry) error {
	reg.AddRoutes(m.routes...)
	return nil
}
func buildBrowserKernelModule(ctx context.Context, source *gorm.DB, o currentApplicationOptions) (modulecontract.Module, error) {
	db := o.browserKernelDB
	if db == nil || o.browserKernels != 1 || o.browserKernelInventory && len(o.browserKernelOrigins) != 0 {
		return nil, errors.New("browser kernel requires one owner pool")
	}
	others := []*gorm.DB{source, o.commercialOwnerDB, o.moneyOwnerDB, o.referralDB, o.productAcquisitionDB, o.imageAgentDB, o.storeCenterDB, o.localTrialDB, o.agentConfigurationDB, o.accountAuditImageDB, o.accountAuditProductDB, o.notificationDB, o.agentCustomizationDB, o.reportCenterDB, o.projectCenterDB, o.sourceMaterialDB}
	if o.ecoservices != nil {
		others = append(others, o.ecoservices.DB)
	}
	if o.listing != nil {
		others = append(others, o.listing.AssetDB)
	}
	if o.toolMarket != nil {
		others = append(others, o.toolMarket.DB)
	}
	if o.pod != nil {
		others = append(others, o.pod.AssetDB)
	}
	if o.membership != nil {
		others = append(others, o.membership.ReceiptDB)
	}
	if o.productAgent != nil {
		others = append(others, o.productAgent.RunDB, o.productAgent.ReviewDB, o.productAgent.AssetDB)
	}
	if o.fullImages != nil {
		others = append(others, o.fullImages.AssetDB, o.fullImages.WorkerDB)
	}
	if o.aiWorkbench != nil {
		others = append(others, o.aiWorkbench.DB)
	}
	if o.dataServices != nil {
		others = append(others, o.dataServices.ProductDB)
	}
	for _, other := range others {
		if db == other {
			return nil, errors.New("browser kernel cannot share an owner pool")
		}
	}
	verify := kp.VerifySchema
	if o.browserKernelInventory {
		verify = kp.VerifyInventory
	}
	if e := verify(ctx, db); e != nil {
		return nil, e
	}
	repo, e := kp.New(db)
	if e != nil {
		return nil, e
	}
	if o.browserKernelInventory {
		return browserKernelModule{[]httproute.Descriptor{kh.InventoryRoute(&k.Inventory{Reader: repo})}}, nil
	}
	service, e := k.New(repo, o.browserKernelOrigins)
	if e != nil {
		return nil, e
	}
	return browserKernelModule{kh.Routes(&kh.Handler{Service: service})}, nil
}
