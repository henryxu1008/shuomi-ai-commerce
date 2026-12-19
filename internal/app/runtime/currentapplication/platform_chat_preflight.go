package currentapplication

import (
	"context"
	"database/sql"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type PlatformChatPreflightTarget struct {
	Connection string `json:"connection,omitempty"`
	Model      string `json:"model,omitempty"`
}

func ParsePlatformChatPreflightTarget(value string) (PlatformChatPreflightTarget, bool) {
	account, model, ok := strings.Cut(value, "/")
	v := PlatformChatPreflightTarget{Connection: account, Model: model}
	return v, ok && v.valid()
}

func (t PlatformChatPreflightTarget) valid() bool {
	return credential.IsRegisteredConnection(t.Connection) && aicapability.ValidRegisteredPlainChatModel(t.Model)
}

type PlatformChatPreflightCheck struct {
	Provider string `json:"provider"`
	PlatformChatPreflightTarget
	qualified.PlatformChatTargetInspection
	LocalQueue string `json:"localQueue"`
}

type PlatformChatPreflight struct {
	Status          string                               `json:"status"`
	DispatchEnabled bool                                 `json:"dispatchEnabled"`
	Missing         []string                             `json:"missing,omitempty"`
	Ledger          aistore.PlatformChatLedgerInspection `json:"ledger"`
	Targets         []PlatformChatPreflightCheck         `json:"targets,omitempty"`
}

// InspectPlatformChatVerification never assembles sender, budget grant, key
// resolver or a worker. Missing facts cannot enable the feature. The operator
// chooses exact existing targets; the command does not enumerate accounts.
func InspectPlatformChatVerification(ctx context.Context, cfg *Config, openai, bailian PlatformChatPreflightTarget, open ReadOnlyModuleOpener) PlatformChatPreflight {
	out := PlatformChatPreflight{Status: "blocked", Missing: []string{"isolated_send_composition", "provider_payer_mapping", "explicit_single_test_spend_approval"}}
	add := func(missing string) { out.Missing = append(out.Missing, missing) }
	if !openai.valid() || !bailian.valid() || openai.Connection == bailian.Connection {
		add("one_different_registered_connection_per_provider")
		return out
	}
	out.Targets = []PlatformChatPreflightCheck{
		{Provider: "openai", LocalQueue: "unchecked", PlatformChatTargetInspection: qualified.PlatformChatTargetInspection{Registration: "unchecked", ReferencePrice: "unchecked", Currency: "USD"}},
		{Provider: "bailian", LocalQueue: "unchecked", PlatformChatTargetInspection: qualified.PlatformChatTargetInspection{Registration: "unchecked", ReferencePrice: "unchecked", Currency: "CNY"}},
	}
	if cfg == nil || cfg.ProductAgent == nil || cfg.ModelRoutePricing == nil || cfg.ModelRoutePricing.Writer == nil {
		add("original_run_and_price_owners")
		return out
	}
	dbConfig := cfg.ProductAgent.Database
	owner := cfg.ModelRoutePricing
	if !sameDatabaseTarget(dbConfig, *owner.Writer) || dbConfig.User != "product_agent_runtime" || owner.Writer.User != "model_route_config_writer" {
		add("shared_primary_with_separate_route_writer")
		return out
	}
	if !credential.ValidID(owner.PlatformMaintainerOrganization) || owner.PlatformMaintainerOrganization == credential.PlatformOwner ||
		!credential.ValidID(cfg.Identity.ProjectID) || !cfg.channelManagementEnabled() {
		add("existing_platform_maintainer_configuration")
	}
	if open == nil {
		open = openReadOnlyInspectionPool
	}
	db, closeDB, err := open(ctx, dbConfig)
	if closeDB != nil {
		defer closeDB()
	}
	if err != nil || db == nil {
		add("run_read_only_connection")
		return out
	}
	db = db.Session(&gorm.Session{Logger: logger.Discard})
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		out.Ledger = aistore.InspectPlatformChatLedger(ctx, tx)
		if !out.Ledger.PrimaryVisible {
			add("authoritative_readable_primary")
			return nil
		}
		if !out.Ledger.SharedSchema {
			add("prepared_shared_invocation_schema")
		}
		if !out.Ledger.VerificationBillingMode {
			add("prepared_verification_billing_constraint")
		}
		if !out.Ledger.RuntimeLedgerPrivileges {
			add("bounded_run_ledger_privileges")
		}
		if !out.Ledger.PriceHeadFencePrepared {
			add("prepared_price_head_fence")
		}
		if routestore.VerifyReader(ctx, tx, false) != nil || !routestore.VerifyManagedChannelAccess(ctx, tx, false) ||
			channelstore.VerifyMetadataProjection(ctx, tx) != nil {
			add("readable_managed_registrations_and_prices")
			return nil
		}
		channels, e := channelstore.New(tx, nil)
		if e != nil {
			return e
		}
		routes, e := routestore.New(tx)
		if e != nil {
			return e
		}
		s := &qualified.PlatformChannels{Reader: routes, BailianResponsesRegistration: channelstore.BailianResponsesRegistrationEnabled(ctx, tx),
			Catalog: &qualified.SharedCatalog{Managed: &qualified.ManagedDefinitions{Metadata: channels, Registrations: channels},
				Prices: &d.PlatformPricesService{Repository: routes}}}
		for i, selection := range []PlatformChatPreflightTarget{openai, bailian} {
			t := &out.Targets[i]
			t.PlatformChatTargetInspection = s.InspectPlatformChatTarget(ctx, t.Provider, selection.Connection, selection.Model)
			if t.ModelVersion != "" {
				t.PlatformChatPreflightTarget = selection
			}
			if t.Provider == "bailian" {
				t.LocalQueue = "payer_mapping_required"
			} else if out.Ledger.SharedSchema {
				t.LocalQueue = aistore.InspectRecordedPlatformChatQueue(ctx, tx, aicapability.OpenAITextProbeAccount)
			}
		}
		return nil
	}, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		add("read_only_run_inspection_unavailable")
	}
	if c := cfg.ChannelCredentials; c != nil && c.Reader.User == "ai_channel_secret_reader" &&
		sameDatabaseTarget(c.Reader, dbConfig) && c.Reader.MaxConnections > 0 && c.Reader.MaxConnections <= 2 {
		secretRole, closeSecretRole, e := open(ctx, c.Reader)
		if closeSecretRole != nil {
			defer closeSecretRole()
		}
		if e != nil || secretRole == nil || channelstore.VerifySecretReader(ctx, secretRole.Session(&gorm.Session{Logger: logger.Discard})) != nil {
			add("existing_bounded_secret_role_privileges")
		}
	} else {
		add("existing_bounded_secret_role_configuration")
	}
	return out
}
