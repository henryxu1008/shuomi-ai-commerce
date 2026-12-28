package currentapplication

import (
	"context"
	"encoding/json"
	"strings"
	"sync"

	workbenchstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	projectstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench/projectcenter"
	kernelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/browserkernel"
	ecostore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/ecoservices"
	knowledgestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/knowledge"
	notificationstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/notificationcenter"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	researchstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/research"
	reportstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/reportcenter"
	toolstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/toolmarket"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/runtimeinfra/database"
	"gorm.io/gorm"
)

// InstallModule is deployment metadata, never an authorization or installed fact.
type InstallModule struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	UIFlag string `json:"uiFlag,omitempty"`
	Toggle string `json:"toggle"`
}

func InstallationModules() []InstallModule {
	return []InstallModule{
		{"aiWorkbench", "AI工作台", "", "enabled"}, {"projectCenter", "项目中心", "", "presence"},
		{"marketResearch", "市场调研与智能选品", "", "presence"}, {"productCollections", "自有商品与商品资料", "LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED", "boolean"},
		{"dataServices", "数据服务", "LISTINGKIT_DATA_SERVICES_ENABLED", "presence"}, {"acquisitionPlans", "采集计划", "LISTINGKIT_ACQUISITION_PLANS_ENABLED", "boolean"},
		{"supplyCompletionDrafts", "待补全资料", "LISTINGKIT_SUPPLY_COMPLETION_DRAFTS_ENABLED", "boolean"}, {"sourceMaterials", "原素材与图库", "LISTINGKIT_SOURCE_MATERIALS_ENABLED", "presence"},
		{"supplyChain", "正式商品刊登", "LISTINGKIT_SUPPLY_CHAIN_ENABLED", "presence"}, {"controlledLocalDraft", "本地测试草稿", "LISTINGKIT_CONTROLLED_LOCAL_DRAFT_ENABLED", "enabled"},
		{"knowledge", "知识库", "LISTINGKIT_KNOWLEDGE_ENABLED", "enabled"}, {"notificationCenterDatabase", "通知", "LISTINGKIT_NOTIFICATION_CENTER_ENABLED", "presence"},
		{"reportCenter", "报告", "LISTINGKIT_REPORT_CENTER_ENABLED", "presence"}, {"toolMarket", "工具市场", "LISTINGKIT_TOOL_MARKET_ENABLED", "presence"},
		{"ecoservices", "生态服务", "LISTINGKIT_ECOSERVICES_ENABLED", "enabled"}, {"productAgent", "商品智能体", "LISTINGKIT_PRODUCT_AGENT_ENABLED", "enabled"},
		{"browserKernel", "浏览器内核", "", "presence"}, {"fulfillment", "订单履约", "", "presence"}, {"pod", "POD设计", "LISTINGKIT_SDS_POD_ENABLED", "presence"},
	}
}

type ModuleInspection struct {
	InstallModule
	Configured  bool   `json:"configured"`
	Enabled     bool   `json:"enabled"`
	Installed   string `json:"installed"`
	Ready       bool   `json:"ready"`
	Note        string `json:"note"`
	CheckStatus string `json:"checkStatus"`
}
type ReadOnlyModuleOpener func(context.Context, DatabaseConfig) (*gorm.DB, func(), error)

func openReadOnlyInspectionPool(ctx context.Context, c DatabaseConfig) (*gorm.DB, func(), error) {
	db, err := database.OpenExistingReadOnlyContext(ctx, &database.Config{Host: c.Host, Port: c.Port, User: c.User, Password: c.Password, Database: c.Database, MaxConnections: 1, MaxIdleConnections: 1})
	if err != nil {
		return nil, func() {}, err
	}
	s, err := db.DB()
	if err != nil {
		return nil, func() {}, err
	}
	return db, func() { _ = s.Close() }, nil
}

// InspectModules only opens read-only runtime pools and calls existing verifiers.
// It deliberately never constructs Run, workers, providers or an installer.
func InspectModules(ctx context.Context, cfg *Config, open ReadOnlyModuleOpener) []ModuleInspection {
	if open == nil {
		open = openReadOnlyInspectionPool
	}
	raw, _ := json.Marshal(cfg)
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(raw, &fields)
	// Only these Product rows use the same connection identity, capability
	// union and verifier. A new inspection must observe grants afresh.
	product := sync.OnceValue(func() error {
		return inspectDatabase(ctx, *cfg.ProductAcquisitionDatabase, open, cfg.verifyProductInspection)
	})
	definitions := InstallationModules()
	result := make([]ModuleInspection, len(definitions))
	var research *ModuleInspection
	for i, definition := range definitions {
		v := fields[definition.ID]
		m := &result[i]
		*m = ModuleInspection{InstallModule: definition, Configured: len(v) > 0 && string(v) != "null", Installed: "unverified", CheckStatus: "unavailable", Note: "安装状态尚未核实；启用后仍需账户权限和外部服务配置"}
		if definition.Toggle == "boolean" {
			m.Configured = cfg.ProductAcquisitionDatabase != nil
			_ = json.Unmarshal(v, &m.Enabled)
		} else if m.Configured {
			m.Enabled = true
			if definition.Toggle == "enabled" {
				var flags struct {
					Enabled bool `json:"enabled"`
				}
				_ = json.Unmarshal(v, &flags)
				m.Enabled = flags.Enabled
			}
		}
		if !m.Configured {
			m.Installed = "missing_configuration"
			m.Note = "缺少必要配置；请联系维护人员提供本系统的配置文件"
			continue
		}
		if ctx.Err() != nil {
			continue
		}
		switch m.ID {
		case "marketResearch":
			// Its dependencies appear on both sides of this row in the manifest.
			research = m
		case "productCollections", "acquisitionPlans", "supplyCompletionDrafts", "supplyChain", "controlledLocalDraft":
			if cfg.ProductAcquisitionDatabase != nil {
				m.recordInspection(product())
			}
		default:
			if db, verify := inspectionOwner(cfg, m.ID); db != nil && verify != nil {
				m.recordInspection(inspectDatabase(ctx, *db, open, verify))
			}
		}
	}
	if research != nil && ctx.Err() == nil {
		research.inspectResearch(ctx, cfg, open, result)
	}
	return result
}

func inspectDatabase(ctx context.Context, db DatabaseConfig, open ReadOnlyModuleOpener, verify func(context.Context, *gorm.DB) error) error {
	pool, closePool, err := open(ctx, db)
	if closePool != nil {
		defer closePool()
	}
	if err != nil {
		return err
	}
	if pool == nil {
		return gorm.ErrInvalidDB
	}
	return verify(ctx, pool)
}

func (m *ModuleInspection) recordInspection(err error) {
	if err != nil {
		m.CheckStatus = "rejected"
		m.Note = "安装检查未通过；缺少必要数据或访问权限，请联系维护人员处理"
		return
	}
	m.CheckStatus = "passed"
	if m.Toggle == "boolean" && !m.Enabled {
		m.Note = "当前访问权限检查通过；此功能未启用，所需数据是否齐全仍待核实"
		return
	}
	m.Installed = "verified"
	m.Ready = m.Enabled
	m.Note = "必需的数据和访问权限已核实；还需在业务系统中配置外部服务、AI使用额度及账户权限"
}

func (c *Config) verifyProductInspection(ctx context.Context, db *gorm.DB) error {
	return acquisitionstore.VerifyRuntimePermissions(ctx, db, acquisitionstore.RuntimeCapabilities{
		Collections:         c.ProductCollections,
		AdoptedSheinDrafts:  c.AdoptedSheinDrafts,
		WalmartReuseDrafts:  c.WalmartReuseDrafts,
		AcquisitionPlans:    c.AcquisitionPlans,
		CompletionDrafts:    c.SupplyCompletionDrafts,
		SupplyChain:         c.SupplyChain != nil || c.PrivateDraftTrial != nil || c.ControlledLocalDraft != nil,
		SupplyMarket:        c.SupplyMarket != nil,
		POD:                 c.POD != nil,
		PODCatalog:          c.SupplyMarket != nil && c.SupplyMarket.CatalogCredentials != nil,
		ImageSets:           c.ImageAgent != nil && c.ImageAgent.WorkerConfigFile != "",
		OfflineRecords:      c.SheinOfflineRecords != nil,
		ShopifyChannelTrial: c.SupplyChain != nil && c.SupplyChain.ShopifyChannelWindowFile != "",
	})
}

func (m *ModuleInspection) inspectResearch(ctx context.Context, c *Config, open ReadOnlyModuleOpener, modules []ModuleInspection) {
	var missing []string
	for _, dependency := range modules {
		switch dependency.ID {
		case "projectCenter", "productCollections", "dataServices":
			if !dependency.Ready {
				missing = append(missing, dependency.Label)
			}
		}
	}
	if len(missing) > 0 {
		m.Note = "请先启用并核实" + strings.Join(missing, "、") + "，再检查市场调研"
		return
	}
	if c.validateResearch() != nil {
		m.CheckStatus = "rejected"
		m.Note = "请核实市场调研的数据库配置和专用访问身份"
		return
	}
	err := inspectDatabase(ctx, c.MarketResearch.Database, open, func(ctx context.Context, db *gorm.DB) error {
		if err := researchstore.VerifyRuntimePermissions(ctx, db); err != nil {
			return err
		}
		if err := researchstore.VerifySchema(ctx, db); err != nil {
			return err
		}
		if c.MarketResearch.SupplierReview {
			return researchstore.VerifySupplierReviewSchema(ctx, db)
		}
		return nil
	})
	m.recordInspection(err)
	if err != nil && c.MarketResearch.SupplierReview {
		m.Note = "请核实市场调研和货源核对所需的数据及访问权限"
	}
}

func inspectionOwner(c *Config, id string) (*DatabaseConfig, func(context.Context, *gorm.DB) error) {
	switch id {
	case "aiWorkbench":
		if c.AIWorkbench != nil {
			return &c.AIWorkbench.Database, func(ctx context.Context, db *gorm.DB) error {
				if err := workbenchstore.VerifySchema(ctx, db); err != nil {
					return err
				}
				if c.SupplyChain != nil && c.SupplyChain.ShopifyChannelWindowFile != "" {
					return workbenchstore.VerifyListingReference(ctx, db)
				}
				return nil
			}
		}
	case "projectCenter":
		if c.ProjectCenter != nil {
			return &c.ProjectCenter.Database, projectstore.VerifySchema
		}
	case "notificationCenterDatabase":
		return c.NotificationCenterDatabase, notificationstore.VerifySchema
	case "knowledge":
		if c.Knowledge != nil {
			return &c.Knowledge.Database, knowledgestore.VerifyRuntime
		}
	case "reportCenter":
		if c.ReportCenter != nil {
			return &c.ReportCenter.Database, reportstore.VerifySchema
		}
	case "toolMarket":
		if c.ToolMarket != nil {
			return &c.ToolMarket.Database, toolstore.VerifySchema
		}
	case "dataServices":
		if c.DataServices != nil {
			return &c.DataServices.Database, acquisitionstore.VerifyDataServicesRuntimePermissions
		}
	case "ecoservices":
		if eco := c.Ecoservices; eco != nil {
			if eco.Enabled && eco.NonPaymentOnly {
				return &eco.Database, func(ctx context.Context, db *gorm.DB) error {
					repo, err := ecostore.NewRepository(ctx, db)
					if err != nil {
						return err
					}
					return repo.VerifyQualificationRuntime(ctx)
				}
			}
			return &eco.Database, ecostore.VerifyRuntime
		}
	case "browserKernel":
		if c.BrowserKernel != nil {
			if c.BrowserKernel.InventoryOnly() {
				return &c.BrowserKernel.Database, kernelstore.VerifyInventory
			}
			return &c.BrowserKernel.Database, kernelstore.VerifySchema
		}
	}
	return nil, nil
}
