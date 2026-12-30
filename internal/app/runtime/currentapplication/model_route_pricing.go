package currentapplication

import (
	"context"
	"errors"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	store "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"net"
	"slices"
	"strconv"

	"gorm.io/gorm"
)

// Opt-in per database. Bindings are private, deployment-admitted descriptors;
// they do not select a current route. No credentials or published rates live here.
type ModelRoutePricingConfig struct {
	CommerceDecisionEvidence              []qualified.CommerceDecisionEvidence `json:"commerceDecisionEvidence,omitempty"`
	OwnedCommerceActionTests              bool                                 `json:"ownedCommerceActionTests,omitempty"`
	TextTests                             *qualified.TextTestConfig            `json:"textTests,omitempty"`
	FixedMiniPurposes                     *qualified.FixedMiniPurposes         `json:"fixedMiniPurposes,omitempty"`
	fixedMini                             *qualified.FixedMiniActivation
	OfficialOpenAIModelDraftConnection    string                                           `json:"officialOpenAIModelDraftConnection,omitempty"`
	PlatformTextSetupTemplates            []string                                         `json:"platformTextSetupTemplates,omitempty"`
	PresetRegistrationScopes              []providerPresetRegistrationScope                `json:"presetRegistrationScopes,omitempty"`
	EnterpriseBailianCatalogOrganization  string                                           `json:"enterpriseBailianCatalogOrganization,omitempty"`
	StoreRouteChoiceApprovalTarget        *d.BailianStoreRouteChoiceApproval               `json:"storeRouteChoiceApprovalTarget,omitempty"`
	PlatformMaintainerOrganization        string                                           `json:"platformMaintainerOrganization,omitempty"`
	Writer                                *DatabaseConfig                                  `json:"writer,omitempty"`
	Bindings                              []qualified.Definition                           `json:"bindings,omitempty"`
	OpenAITextEvidence                    []qualified.OpenAITextEvidence                   `json:"openAITextEvidence,omitempty"`
	OpenAIPlatformTextProbe               *qualified.PlatformOpenAITextProbeGrant          `json:"openAIPlatformTextProbe,omitempty"`
	BailianTextEvidence                   []qualified.BailianTextEvidence                  `json:"bailianTextEvidence,omitempty"`
	ConfirmedChatVerification             *qualified.BailianConfirmedChatVerification      `json:"bailianConfirmedChatVerification,omitempty"`
	BailianDescriptionPilot               *qualified.BailianDescriptionPilot               `json:"bailianDescriptionPilot,omitempty"`
	BailianContentVerification            *qualified.BailianContentVerification            `json:"bailianContentVerification,omitempty"`
	BailianIndependentContentConfirmation *qualified.BailianIndependentContentConfirmation `json:"bailianIndependentContentConfirmation,omitempty"`
	BailianIndependentContentQuote        *qualified.BailianIndependentContentQuote        `json:"bailianIndependentContentQuote,omitempty"`
	BailianProjectPlanPilot               *qualified.BailianProjectPlanPilot               `json:"bailianProjectPlanPilot,omitempty"`
	PlatformTextEvidence                  []qualified.PlatformTextEvidence                 `json:"platformTextEvidence,omitempty"`
	OwnedImageEvidence                    []qualified.OwnedImageEvidence                   `json:"ownedImageEvidence,omitempty"`
	AutomaticFX                           *AutomaticFXConfig                               `json:"automaticFX,omitempty"`
}

func (c *Config) hasOwnedCommerceActionTests() bool {
	return c != nil && c.ModelRoutePricing != nil && c.ModelRoutePricing.OwnedCommerceActionTests
}

// These opt-ins are deployment configuration only, not a credential catalog
// and not model qualification. The platform sentinel retains its existing
// maintainer organization/project permission checks in the application.
type providerPresetRegistrationScope struct {
	OrganizationID string `json:"organizationId"`
	Template       string `json:"template"`
}

func (c *Config) providerPresetScopes() ([]credential.PresetRegistrationScope, error) {
	if c.ModelRoutePricing == nil || len(c.ModelRoutePricing.PresetRegistrationScopes) == 0 {
		return nil, nil
	}
	configured := c.ModelRoutePricing.PresetRegistrationScopes
	if !c.channelManagementEnabled() || len(configured) > 128 {
		return nil, errors.New("provider preset registration requires bounded scopes and the existing credential writer")
	}
	result := make([]credential.PresetRegistrationScope, 0, len(configured))
	seen := make(map[credential.PresetRegistrationScope]struct{}, len(configured))
	for _, entry := range configured {
		scope := credential.PresetRegistrationScope{OrganizationID: entry.OrganizationID, Template: entry.Template}
		if _, ok := providerpreset.Lookup(scope.Template); !ok || !credential.ValidID(scope.OrganizationID) ||
			scope.OrganizationID == credential.PlatformOwner && c.ModelRoutePricing.PlatformMaintainerOrganization == "" {
			return nil, errors.New("invalid provider preset registration scope")
		}
		if _, duplicate := seen[scope]; duplicate {
			return nil, errors.New("duplicate provider preset registration scope")
		}
		seen[scope] = struct{}{}
		result = append(result, scope)
	}
	return result, nil
}

func (c *Config) platformTextSetupScopes() ([]string, error) {
	if c == nil || c.ModelRoutePricing == nil || len(c.ModelRoutePricing.PlatformTextSetupTemplates) == 0 {
		return nil, nil
	}
	flags := c.ModelRoutePricing.PlatformTextSetupTemplates
	if !c.channelManagementEnabled() || !credential.ValidID(c.ModelRoutePricing.PlatformMaintainerOrganization) ||
		c.ModelRoutePricing.PlatformMaintainerOrganization == credential.PlatformOwner || !credential.ValidID(c.Identity.ProjectID) || len(flags) > 2 {
		return nil, errors.New("platform text setup requires the existing platform maintainer and credential writer")
	}
	seen := map[string]bool{}
	for _, template := range flags {
		if !providerpreset.IsPlatformTextSetup(template) || seen[template] {
			return nil, errors.New("invalid or duplicate platform text setup template")
		}
		seen[template] = true
	}
	return slices.Clone(flags), nil
}

// Omission leaves all automatic execution disabled.
type AutomaticFXConfig struct {
	TemporalAddress   string `json:"temporalAddress"`
	TemporalNamespace string `json:"temporalNamespace"`
}

func (c *AutomaticFXConfig) validate() error {
	if c == nil {
		return nil
	}
	host, port, err := net.SplitHostPort(c.TemporalAddress)
	p, perr := strconv.Atoi(port)
	ip := net.ParseIP(host)
	if err != nil || perr != nil || ip == nil || !ip.IsLoopback() || p < 1 || p > 65535 || !boundedValue(c.TemporalNamespace, 128) {
		return errors.New("automatic FX requires bounded loopback Temporal")
	}
	return nil
}

func (m *ModelRoutePricingConfig) writerConnections(target DatabaseConfig) int {
	required := 0
	for _, writer := range []*DatabaseConfig{m.Writer} {
		if writer != nil && writer.Host == target.Host && writer.Port == target.Port && writer.User == target.User {
			required += writer.MaxConnections
		}
	}
	return required
}

func (c *Config) enterpriseBailianCatalogOwner() string {
	if c == nil || c.ModelRoutePricing == nil {
		return ""
	}
	return c.ModelRoutePricing.EnterpriseBailianCatalogOrganization
}

func (c *Config) modelRouteDefinitions() ([]qualified.Definition, error) {
	m := c.ModelRoutePricing
	if m == nil {
		return nil, nil
	}
	if tests := m.TextTests; tests != nil && (!tests.Valid() || !c.channelManagementEnabled() || tests.Operator.Organization != m.PlatformMaintainerOrganization || c.ProductAgent == nil || c.validateChannelSecretReader() != nil) {
		return nil, errors.New("platform text tests require a valid rate card, account approval and managed credentials")
	}
	if c.hasOwnedCommerceActionTests() && (!c.channelManagementEnabled() || !credential.ValidID(m.PlatformMaintainerOrganization) || m.PlatformMaintainerOrganization == credential.PlatformOwner || !credential.ValidID(c.Identity.ProjectID) || c.ProductAgent == nil || c.validateChannelSecretReader() != nil) {
		return nil, errors.New("enterprise commerce action tests require the existing model owner and bounded credential reader")
	}
	if tests := m.TextTests; tests != nil && tests.OwnedText {
		if m.FixedMiniPurposes == nil || !m.FixedMiniPurposes.Valid() || m.EnterpriseBailianCatalogOrganization != "" && m.EnterpriseBailianCatalogOrganization != m.FixedMiniPurposes.OrganizationID {
			return nil, errors.New("owned text requires one explicitly admitted enterprise")
		}
	}
	if target := m.FixedMiniPurposes; target != nil && (!target.Valid() || !c.channelManagementEnabled() || m.PlatformMaintainerOrganization == "" || c.ProductAgent == nil || !c.ProductAgent.Enabled || !c.ProductAgent.OwnedResearchSelection || c.ProductAgent.Currency != "USD" || !slices.Contains(c.ProductAgent.AllowedOrganizationIDs, target.OrganizationID)) {
		return nil, errors.New("fixed Mini purposes require an admitted enterprise, USD budget and managed channel")
	}
	if id := m.OfficialOpenAIModelDraftConnection; id != "" &&
		(!credential.IsRegisteredConnection(id) || !c.channelManagementEnabled() ||
			!credential.ValidID(m.PlatformMaintainerOrganization) || m.PlatformMaintainerOrganization == credential.PlatformOwner ||
			!credential.ValidID(c.Identity.ProjectID)) {
		return nil, errors.New("platform model draft requires one official connection and an admitted platform maintainer")
	}
	if _, err := c.platformTextSetupScopes(); err != nil {
		return nil, err
	}
	if _, err := c.providerPresetScopes(); err != nil {
		return nil, err
	}
	if org := c.enterpriseBailianCatalogOwner(); org != "" && (!credential.ValidID(org) || org == credential.PlatformOwner || !c.channelManagementEnabled() || c.ProductAgent == nil || c.validateChannelSecretReader() != nil) {
		return nil, errors.New("enterprise Bailian catalog requires one dedicated enterprise and existing bounded credential roles")
	}
	if target := m.StoreRouteChoiceApprovalTarget; target != nil {
		w := c.AIWorkbench
		if !target.Enabled || !target.Valid() || m.PlatformMaintainerOrganization == "" || !c.channelManagementEnabled() ||
			w == nil || !w.Enabled || !slices.Contains(w.AllowedOrganizationIDs, target.OrganizationID) {
			return nil, errors.New("StoreRoute purpose publication requires a managed platform and an admitted Workbench organization")
		}
	}
	if c.hasFixedMini() && (c.ProductAgent == nil || !c.channelManagementEnabled() || c.validateChannelSecretReader() != nil) {
		return nil, errors.New("fixed Mini requires platform credential management and the restricted reader")
	}
	if g := m.OpenAIPlatformTextProbe; g != nil && (!g.ValidForReceiptRead() || c.ProductAgent == nil ||
		!c.channelManagementEnabled() || !credential.ValidID(m.PlatformMaintainerOrganization) ||
		m.PlatformMaintainerOrganization == credential.PlatformOwner || !credential.ValidID(c.Identity.ProjectID)) {
		return nil, errors.New("platform OpenAI text probe requires its exact, bounded and separate deployment approval")
	}
	if err := qualified.ValidateOpenAITextEvidence(m.OpenAITextEvidence); err != nil {
		return nil, err
	}
	if err := m.ConfirmedChatVerification.Validate(); err != nil {
		return nil, err
	}
	if err := qualified.ValidateBailianTextEvidence(m.BailianTextEvidence); err != nil {
		return nil, err
	}
	if err := m.BailianDescriptionPilot.Validate(); err != nil {
		return nil, err
	}
	if m.BailianDescriptionPilot != nil && (m.PlatformMaintainerOrganization == "" || c.AIWorkbench == nil || !c.AIWorkbench.ContentTasks) {
		return nil, errors.New("Bailian description pilot requires platform channels and Workbench content tasks")
	}
	if preview := m.BailianContentVerification; preview != nil {
		w, agent := c.AIWorkbench, c.ProductAgent
		if err := preview.Validate(); err != nil {
			return nil, err
		}
		if m.PlatformMaintainerOrganization == "" || c.ProjectCenter == nil || w == nil || !w.Enabled || w.ConversationOnly ||
			!w.ContentTasks || agent == nil || !agent.Enabled || agent.Currency != "CNY" ||
			!slices.Contains(w.AllowedOrganizationIDs, preview.Source.OrganizationID) ||
			!slices.Contains(agent.AllowedOrganizationIDs, preview.Source.OrganizationID) {
			return nil, errors.New("Bailian content verification requires an allowed enterprise and the priced workbench and project center")
		}
	}
	if err := m.BailianIndependentContentConfirmation.Validate(m.BailianIndependentContentQuote); err != nil {
		return nil, err
	}
	if quote := m.BailianIndependentContentQuote; quote != nil {
		w, agent := c.AIWorkbench, c.ProductAgent
		if err := quote.Validate(); err != nil {
			return nil, err
		}
		if m.PlatformMaintainerOrganization == "" || w == nil || !w.Enabled || w.ConversationOnly || !w.ContentTasks ||
			agent == nil || !agent.Enabled || agent.Currency != "CNY" ||
			!slices.Contains(w.AllowedOrganizationIDs, quote.OrganizationID) || !slices.Contains(agent.AllowedOrganizationIDs, quote.OrganizationID) {
			return nil, errors.New("independent content quote requires the allowed enterprise and priced Workbench")
		}
	}
	if pilot := m.BailianProjectPlanPilot; pilot != nil {
		w, agent := c.AIWorkbench, c.ProductAgent
		if err := pilot.Validate(); err != nil {
			return nil, err
		}
		if m.PlatformMaintainerOrganization == "" || c.ProjectCenter == nil || w == nil || !w.Enabled || w.ConversationOnly || !w.ContentTasks ||
			agent == nil || !agent.Enabled || agent.Currency != "CNY" || agent.Tokens < qualified.ProjectPlanPilotMaximumTokens ||
			agent.CostMicros <= 0 || !slices.Contains(w.AllowedOrganizationIDs, pilot.Scope.OrganizationID) ||
			!slices.Contains(agent.AllowedOrganizationIDs, pilot.Scope.OrganizationID) {
			return nil, errors.New("Bailian project plan pilot requires an allowed enterprise and the priced workbench and project center")
		}
	}
	if err := qualified.ValidateCommerceDecisionEvidence(m.CommerceDecisionEvidence); err != nil {
		return nil, err
	}
	if err := qualified.ValidatePlatformTextEvidence(m.PlatformTextEvidence); err != nil {
		return nil, err
	}
	if err := qualified.ValidateOwnedImageEvidence(m.OwnedImageEvidence); err != nil {
		return nil, err
	}
	if err := m.AutomaticFX.validate(); err != nil {
		return nil, err
	}
	invalid := errors.New("model route pricing requires original consumer metadata, same database and bounded dedicated writer")
	if m.Writer == nil {
		return nil, invalid
	}
	check := func(writer, original *DatabaseConfig) bool {
		return writer != nil && original != nil && writer.validate("modelRoutePricing.writer") == nil && sameDatabaseTarget(*writer, *original) && writer.User == "model_route_config_writer" && writer.User != original.User && writer.MaxConnections <= 2
	}
	defs := []qualified.Definition{}
	anchors := map[d.Scope]governed.RoutePolicy{}
	if m.Writer != nil {
		if c.ProductAgent == nil || !check(m.Writer, &c.ProductAgent.Database) {
			return nil, invalid
		}
		p := c.ProductAgent
		if !p.Enabled && p.hasPolicies() {
			if err := p.validatePolicyMetadata(); err != nil {
				return nil, err
			}
		}
		add := func(op aicapability.Operation, policies map[string]governed.RoutePolicy) {
			for org, policy := range policies {
				copy := policy
				sc := d.Scope{OrganizationID: org, Capability: string(op)}
				anchors[sc] = policy
				defs = append(defs, qualified.Definition{Scope: sc, Text: &copy, MaximumCostMicros: c.modelRouteCostCeiling(string(op))})
			}
		}
		add(aicapability.OperationProductAgentDecision, p.TextPolicies)
		add(aicapability.OperationProductContentDecision, p.ContentTextPolicies)
		add(aicapability.OperationProductImageAnalysis, p.ImageAnalysisPolicies)
		if c.ImageAgent != nil && c.AIWorkbench != nil && c.AIWorkbench.Enabled && !c.AIWorkbench.ConversationOnly {
			add(aicapability.OperationProductImagePlanning, p.ImagePlanningPolicies)
		}
		if c.SupplyChain != nil {
			add(aicapability.OperationListingMaterialsDecision, p.MaterialsTextPolicies)
		}
		if c.ProductCollections {
			add(aicapability.OperationProductSelectionDecision, p.SelectionTextPolicies)
			add(aicapability.OperationOwnProductIntake, p.OwnIntakePolicies)
			if c.MarketResearch != nil {
				add(aicapability.OperationProductResearchDecision, p.ResearchTextPolicies)
			}
		}
		if c.StoreCenter != nil && c.StoreCenter.Enabled && c.StoreCenter.OperationsCockpit {
			add(aicapability.OperationShopDiagnosisDecision, p.DiagnosisTextPolicies)
		}
		if c.AIWorkbench != nil && c.AIWorkbench.Enabled && !c.AIWorkbench.ConversationOnly {
			add(aicapability.OperationAIWorkbenchChatPlan, c.AIWorkbench.PlanningTextPolicies)
			add(aicapability.OperationAIWorkbenchStoreRoute, c.AIWorkbench.StoreRouteTextPolicies)
			add(aicapability.OperationAIWorkbenchChatIntent, c.AIWorkbench.ChatIntentTextPolicies)
			if c.AIWorkbench.ContentTasks && c.AIWorkbench.ChatImageStorage != nil && c.StorageCapacity {
				add(aicapability.OperationAIWorkbenchChatImages, c.AIWorkbench.ChatImageTextPolicies)
			}
			add(aicapability.OperationAIWorkbenchSkillAuthoring, c.AIWorkbench.SkillAuthoringTextPolicies)
			add(aicapability.OperationAIWorkbenchProjectPlan, c.AIWorkbench.ProjectPlanTextPolicies)
		}
		if len(anchors) == 0 && p.Enabled {
			return nil, invalid
		}
	}

	type bindingKey struct {
		scope d.Scope
		id    string
	}
	explicit := map[bindingKey]bool{}
	var privatePriceScope d.Scope
	for _, def := range m.Bindings {
		id := ""
		if def.Text != nil {
			id = def.Text.Profile.ClientName
		}
		if def.Image != nil {
			id = def.Image.ClientName
		}
		key := bindingKey{def.Scope, id}
		if explicit[key] {
			return nil, invalid
		}
		explicit[key] = true
		if def.PrivateTrialPrice != nil {
			if privatePriceScope != (d.Scope{}) || c.ProductAgent == nil || c.ProductAgent.ScriptSandbox == nil ||
				c.ProductAgent.ScriptTrialIdentity == nil || !c.ProductAgent.ScriptTrialIdentity.Valid() ||
				def.Scope.OrganizationID != c.ProductAgent.ScriptTrialIdentity.OrganizationID {
				return nil, invalid
			}
			privatePriceScope = def.Scope
		}
		if def.Image != nil {
			if c.ImageAgent == nil || !slices.Contains(c.ImageAgent.AllowedOrganizationIDs, def.Scope.OrganizationID) || def.Scope.Capability != d.ImageCapability || def.Image.UnitVersion != aicapability.AIPointMicrounitV1 {
				return nil, invalid
			}
			generation := c.ImageAgent.Generation
			if !generation.Enabled || generation.UnitVersion != def.Image.UnitVersion || generation.MaximumMicropoints <= 0 ||
				def.Image.MaximumMicropoints < 0 || def.Image.MaximumMicropoints > generation.MaximumMicropoints {
				return nil, invalid
			}
			if def.Image.MaximumMicropoints == 0 {
				// A per-binding restriction is optional. Only this deployment's
				// active generation allowance can authorize a priced image.
				image := *def.Image
				image.MaximumMicropoints = generation.MaximumMicropoints
				def.Image = &image
			}
		} else {
			anchor, ok := anchors[def.Scope]
			if !ok || def.Text == nil {
				return nil, invalid
			}
			a, p := anchor.ShapeProfile(), def.Text.ShapeProfile()
			if p.PromptVersion != a.PromptVersion || p.OutputSchemaVersion != a.OutputSchemaVersion || p.Currency != a.Currency || p.MaximumInputBytes > a.MaximumInputBytes || p.MaximumOutputBytes > a.MaximumOutputBytes || p.MaximumPromptTokens > a.MaximumPromptTokens || p.MaximumCompletionTokens > a.MaximumCompletionTokens || p.DeadlineBound > a.DeadlineBound {
				return nil, invalid
			}
			ceiling := c.modelRouteCostCeiling(def.Scope.Capability)
			if def.MaximumCostMicros < 0 {
				return nil, invalid
			}
			if def.MaximumCostMicros > 0 {
				ceiling = min(ceiling, def.MaximumCostMicros)
			}
			def.MaximumCostMicros = ceiling
		}
		enriched := false
		if def.Text != nil {
			for i, anchor := range defs {
				if anchor.Scope == def.Scope && anchor.Text != nil && anchor.Text.Profile.ClientName == id {
					defs[i], enriched = def, true
					break
				}
			}
		}
		if !enriched {
			defs = append(defs, def)
		}
	}
	if privatePriceScope != (d.Scope{}) {
		count := 0
		for _, def := range defs {
			if def.Scope.OrganizationID == privatePriceScope.OrganizationID {
				count++
			}
		}
		if count != 1 {
			return nil, invalid
		}
	}
	if c.AIWorkbench != nil {
		for i := range defs {
			scope := defs[i].Scope
			defs[i].OptionalTitle = c.ProductAgent != nil && c.ProductAgent.OwnedTitleOptimization && scope.Capability == string(aicapability.OperationProductAgentDecision)
			defs[i].OptionalProjectPlan = scope.Capability == string(aicapability.OperationAIWorkbenchProjectPlan) &&
				slices.Contains(c.AIWorkbench.OptionalProjectPlanOrganizations, scope.OrganizationID)
			defs[i].RequireProjectPlanEstimate = defs[i].OptionalProjectPlan &&
				slices.Contains(c.AIWorkbench.EstimatedProjectPlanOrganizations, scope.OrganizationID)
		}
	}
	if _, e := qualified.NewCatalog(defs); e != nil {
		return nil, e
	}
	return defs, nil
}

func prepareSharedModelServices(ctx context.Context, reader, writer *gorm.DB, catalog *qualified.Catalog) (*d.SharedModelService, *d.SharedModelService, *d.PlatformPricesService, error) {
	if reader == nil || writer == nil || reader == writer {
		return nil, nil, nil, d.ErrUnavailable
	}
	if e := store.VerifyReader(ctx, reader, false); e != nil {
		return nil, nil, nil, e
	}
	if e := store.VerifyWriter(ctx, writer, false); e != nil {
		return nil, nil, nil, e
	}
	read, e := store.New(reader)
	if e != nil {
		return nil, nil, nil, e
	}
	write, e := store.New(writer)
	if e != nil {
		return nil, nil, nil, e
	}
	prices := &d.PlatformPricesService{Repository: write}
	trusted := &qualified.SharedCatalog{Catalog: catalog, Credentials: read, Prices: &d.PlatformPricesService{Repository: read}}
	if store.VerifyManagedChannelAccess(ctx, reader, false) && store.VerifyManagedChannelAccess(ctx, writer, true) {
		channels, err := channelstore.New(reader, nil)
		if err != nil {
			return nil, nil, nil, err
		}
		trusted.Managed = &qualified.ManagedDefinitions{Catalog: catalog, Bindings: read, Registrations: channels, Metadata: channels}
	}

	return &d.SharedModelService{Repository: read, Catalog: trusted}, &d.SharedModelService{Repository: write, Catalog: trusted}, prices, nil
}

func (c *Config) modelRouteCostCeiling(capability string) int64 {
	if capability == string(aicapability.OperationProductResearchDecision) || capability == string(aicapability.OperationProductSelectionDecision) || capability == string(aicapability.OperationShopDiagnosisDecision) {
		return c.ProductAgent.CostMicros / 2
	}
	return c.ProductAgent.CostMicros
}
