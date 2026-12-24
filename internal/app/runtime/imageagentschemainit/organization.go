package imageagentschemainit

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/gorm"

	aicapabilitystore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/configadapter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/currentapplication"
	nativeschema "github.com/henryxu1008/shuomi-ai-commerce/internal/app/schema/productagentruntime"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/core/config"
	imagestore "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/store"
	assetpersistence "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/asset"
	platformdatabase "github.com/henryxu1008/shuomi-ai-commerce/internal/runtimeinfra/database"
)

// InitializeOrganizationImageAgent is explicit one-shot maintenance for a new,
// empty ImageAgent owner database. It does not run the broad product-listing
// migrator, create roles, or execute during ordinary API/worker startup.
func InitializeOrganizationImageAgent(ctx context.Context, ownerConfigPath, currentManifestPath string) error {
	return initializeOrganizationImageAgent(ctx, ownerConfigPath, currentManifestPath, false, migrateEmptyOrganizationImageAgent)
}

// PrepareLedgerOnlyOrganizationImageAgent preserves an already-current ledger
// while installing only the missing Image/Asset owner tables.
func PrepareLedgerOnlyOrganizationImageAgent(ctx context.Context, ownerConfigPath, currentManifestPath string) error {
	return initializeOrganizationImageAgent(ctx, ownerConfigPath, currentManifestPath, false, prepareLedgerOnlyOrganizationImageAgent)
}

// PrepareAssetOnlyOrganizationImageAgent reuses an existing Asset owner
// database by adding the current ImageAgent owner schema and its existing
// narrow runtime grant. The exact database name must be confirmed explicitly.
func PrepareAssetOnlyOrganizationImageAgent(ctx context.Context, ownerConfigPath, confirmedDatabase string) error {
	if ctx == nil || !filepath.IsAbs(ownerConfigPath) || strings.TrimSpace(confirmedDatabase) == "" {
		return errors.New("explicit owner config and exact database confirmation are required")
	}
	owner, err := config.LoadConfigFromFileWithoutValidation(ownerConfigPath)
	if err != nil {
		return fmt.Errorf("load explicit image agent owner config: %w", err)
	}
	if owner == nil || owner.Database == nil || owner.Database.Database != confirmedDatabase || owner.Database.Database == "postgres" || owner.Database.Database == "template0" || owner.Database.Database == "template1" || owner.Database.User == "" || owner.Database.User == imagestore.OrganizationRuntimeRole || owner.Database.User == imagestore.OrganizationWorkerRuntimeRole || owner.Database.User == assetpersistence.SourceRuntimeRole {
		return errors.New("explicit owner config must match the confirmed non-system Asset database and use its owner credential")
	}
	bounded, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	db, err := platformdatabase.OpenExistingWritableContext(bounded, configadapter.Database(owner.Database))
	if err != nil {
		return fmt.Errorf("connect explicit Asset owner database: %w", err)
	}
	defer func() { _ = closeDB(db) }()
	return prepareAssetOnlyOrganizationImageAgent(bounded, db)
}

func initializeOrganizationImageAgent(ctx context.Context, ownerConfigPath, currentManifestPath string, auditOnly bool, install func(context.Context, *gorm.DB) error) error {
	if ctx == nil || !filepath.IsAbs(ownerConfigPath) || !filepath.IsAbs(currentManifestPath) || ownerConfigPath == currentManifestPath {
		return errors.New("explicit image agent owner config and current application manifest are required")
	}
	owner, err := config.LoadConfigFromFileWithoutValidation(ownerConfigPath)
	if err != nil {
		return fmt.Errorf("load explicit image agent owner config: %w", err)
	}
	current, err := currentapplication.LoadConfig(currentManifestPath)
	if err != nil {
		return fmt.Errorf("load current application manifest: %w", err)
	}
	if auditOnly && (current.ProductAgent == nil || !current.ProductAgent.ContentImageConfigurationOnly || current.AccountAuditUsage == nil || current.AccountAuditUsage.Image.User != "account_audit_image_reader" || current.ImageAgent == nil || current.ImageAgent.Generation.Enabled) {
		return errors.New("audit grant requires the shared content and image profile with generation disabled")
	}
	if err := validateImageAgentGrantTarget(owner, current); err != nil {
		return err
	}
	bounded, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	db, err := platformdatabase.OpenExistingWritableContext(bounded, configadapter.Database(owner.Database))
	if err != nil {
		return fmt.Errorf("connect explicit image agent owner database: %w", err)
	}
	defer func() { _ = closeDB(db) }()
	return install(bounded, db)
}

func prepareLedgerOnlyOrganizationImageAgent(ctx context.Context, db *gorm.DB) error {
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" {
		return errors.New("image agent preparation requires PostgreSQL")
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_database()||':organization-image-agent-init',0))").Error; err != nil {
			return err
		}
		var ledgerOnly bool
		if err := tx.Raw(`SELECT current_schema()='public' AND to_regclass('public.ai_invocations') IS NOT NULL AND NOT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname NOT LIKE 'pg_%' AND n.nspname<>'information_schema' AND c.relkind IN ('r','p','v','m','f','S') AND NOT(n.nspname='public' AND c.relname='ai_invocations' AND c.relkind='r'))`).Scan(&ledgerOnly).Error; err != nil || !ledgerOnly {
			return errors.New("explicit image preparation requires only the current invocation ledger; verify installed schemas separately")
		}
		if err := tx.Exec("LOCK TABLE public.ai_invocations IN ACCESS EXCLUSIVE MODE").Error; err != nil {
			return err
		}
		var owner string
		if err := tx.Raw("SELECT current_user").Scan(&owner).Error; err != nil {
			return err
		}
		if err := nativeschema.VerifyImageInvocationRelation(ctx, tx, owner); err != nil {
			return err
		}
		if err := imagestore.AutoMigrateOrganizationScope(tx); err != nil {
			return err
		}
		return assetpersistence.AutoMigrate(tx)
	})
}

func prepareAssetOnlyOrganizationImageAgent(ctx context.Context, db *gorm.DB) error {
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" {
		return errors.New("Asset-only Image Agent preparation requires PostgreSQL")
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockImageOwner(tx); err != nil {
			return err
		}
		var assetOnly bool
		if err := tx.Raw(`SELECT current_schema()='public'
		 AND (SELECT count(*)=4 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relkind='r' AND c.relname IN ('product_approval_receipts','product_approved_assets','product_approved_inventory_heads','product_approved_inventory_version_heads'))
		 AND NOT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname NOT LIKE 'pg_%' AND n.nspname<>'information_schema' AND c.relkind IN ('r','p','v','m','f','S') AND NOT(n.nspname='public' AND c.relkind='r' AND c.relname IN ('product_approval_receipts','product_approved_assets','product_approved_inventory_heads','product_approved_inventory_version_heads')))`).Scan(&assetOnly).Error; err != nil || !assetOnly {
			return errors.New("explicit preparation requires exactly the four current Asset owner tables and no other application relations")
		}
		if err := assetpersistence.VerifySourceApprovalSchema(ctx, tx); err != nil {
			return errors.New("existing Asset owner schema is not current; verify it without automatic repair")
		}
		var imageRoleOID int64
		var imageRoleSafe bool
		if err := tx.Raw(`SELECT oid,rolcanlogin AND NOT rolsuper AND NOT rolcreatedb AND NOT rolcreaterole AND NOT rolreplication AND NOT rolbypassrls AND NOT EXISTS(SELECT 1 FROM pg_auth_members WHERE member=pg_roles.oid) FROM pg_roles WHERE rolname=?`, imagestore.OrganizationRuntimeRole).Row().Scan(&imageRoleOID, &imageRoleSafe); err != nil || !imageRoleSafe {
			return errors.New("pre-provisioned Image Agent runtime role is unavailable or unsafe")
		}
		var roleHasNoDirectGrants bool
		if err := tx.Raw(`SELECT NOT EXISTS (
		 SELECT 1 FROM pg_database d CROSS JOIN LATERAL aclexplode(d.datacl) a WHERE d.datname=current_database() AND a.grantee=?
		 UNION ALL SELECT 1 FROM pg_namespace n CROSS JOIN LATERAL aclexplode(n.nspacl) a WHERE n.nspname NOT LIKE 'pg_%' AND n.nspname<>'information_schema' AND a.grantee=?
		 UNION ALL SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace CROSS JOIN LATERAL aclexplode(c.relacl) a WHERE n.nspname NOT LIKE 'pg_%' AND n.nspname<>'information_schema' AND a.grantee=?
		 UNION ALL SELECT 1 FROM pg_attribute att JOIN pg_class c ON c.oid=att.attrelid JOIN pg_namespace n ON n.oid=c.relnamespace CROSS JOIN LATERAL aclexplode(att.attacl) a WHERE n.nspname NOT LIKE 'pg_%' AND n.nspname<>'information_schema' AND att.attnum>0 AND NOT att.attisdropped AND a.grantee=?
		UNION ALL SELECT 1 FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a WHERE a.grantee=?
		)`, imageRoleOID, imageRoleOID, imageRoleOID, imageRoleOID, imageRoleOID).Scan(&roleHasNoDirectGrants).Error; err != nil || !roleHasNoDirectGrants {
			return errors.New("Image Agent runtime role already has explicit grants in the target database; refusing to change existing permissions")
		}
		if err := aicapabilitystore.AutoMigrateInvocationLedger(tx); err != nil {
			return fmt.Errorf("migrate Image Agent invocation owner: %w", err)
		}
		if err := imagestore.AutoMigrateOrganizationScope(tx); err != nil {
			return fmt.Errorf("migrate Image Agent owner schema: %w", err)
		}
		if err := imagestore.GrantOrganizationRuntimePermissions(ctx, tx); err != nil {
			return fmt.Errorf("grant Image Agent runtime permissions: %w", err)
		}
		return nil
	})
}

func migrateEmptyOrganizationImageAgent(ctx context.Context, db *gorm.DB) error {
	if ctx == nil || db == nil || db.Dialector.Name() != "postgres" {
		return errors.New("organization image agent init requires PostgreSQL")
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_database()||':organization-image-agent-init',0))").Error; err != nil {
			return err
		}
		var empty bool
		if err := tx.Raw(`SELECT current_schema()='public' AND NOT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname NOT LIKE 'pg_%' AND n.nspname<>'information_schema' AND c.relkind IN ('r','p','v','m','f','S'))`).Scan(&empty).Error; err != nil || !empty {
			return errors.New("organization image agent init requires an empty dedicated database")
		}
		if err := aicapabilitystore.AutoMigrateInvocationLedger(tx); err != nil {
			return fmt.Errorf("migrate image agent invocation owner: %w", err)
		}
		if err := imagestore.AutoMigrateOrganizationScope(tx); err != nil {
			return fmt.Errorf("migrate organization image agent owner: %w", err)
		}
		if err := assetpersistence.AutoMigrate(tx); err != nil {
			return fmt.Errorf("migrate approved product asset owner: %w", err)
		}
		return nil
	})
}

func lockImageOwner(tx *gorm.DB) error {
	if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(current_database()||':organization-image-agent-init',0))").Error; err != nil {
		return err
	}
	var ownerConnection bool
	if err := tx.Raw(`SELECT r.rolcanlogin AND NOT r.rolsuper AND NOT r.rolcreatedb AND NOT r.rolcreaterole AND NOT r.rolreplication AND NOT r.rolbypassrls AND d.datdba=r.oid
		 FROM pg_roles r JOIN pg_database d ON d.datname=current_database() WHERE r.rolname=current_user`).Scan(&ownerConnection).Error; err != nil || !ownerConnection {
		return errors.New("Image Agent preparation must connect as the non-privileged owner of the confirmed database")
	}

	return nil
}

// GrantImageAuditReader only admits the existing reader on the current shared owner.
func GrantImageAuditReader(ctx context.Context, ownerConfigPath, currentManifestPath string) error {
	return initializeOrganizationImageAgent(ctx, ownerConfigPath, currentManifestPath, true, grantImageAuditReader)
}

func grantImageAuditReader(ctx context.Context, db *gorm.DB) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := lockImageOwner(tx); err != nil {
			return err
		}
		var database, owner string
		if err := tx.Raw("SELECT current_database(), current_user WHERE current_user=session_user AND current_schema()='public'").Row().Scan(&database, &owner); err != nil {
			return err
		}
		if err := nativeschema.VerifyImageInvocationRelation(ctx, tx, owner); err != nil {
			return err
		}
		var safe bool
		if err := tx.Raw(`SELECT rolcanlogin AND NOT (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls)
 AND NOT EXISTS (SELECT FROM pg_auth_members WHERE member=r.oid OR roleid=r.oid)
 AND NOT has_database_privilege(r.oid,current_database(),'CREATE,TEMPORARY,CONNECT WITH GRANT OPTION')
 AND NOT EXISTS (SELECT FROM pg_default_acl d CROSS JOIN LATERAL aclexplode(d.defaclacl) a WHERE a.grantee=r.oid)
 FROM pg_roles r WHERE rolname='account_audit_image_reader'`).Row().Scan(&safe); err != nil || !safe {
			return errors.New("pre-provisioned image audit reader is missing or unsafe")
		}
		if err := nativeschema.VerifyImageAuditReaderBounds(tx); err != nil {
			return err
		}
		for _, statement := range []string{
			"GRANT CONNECT ON DATABASE \"" + strings.ReplaceAll(database, "\"", "\"\"") + "\" TO account_audit_image_reader",
			"GRANT USAGE ON SCHEMA public TO account_audit_image_reader",
			"GRANT SELECT ON TABLE public.ai_invocations TO account_audit_image_reader",
		} {
			if err := tx.Exec(statement).Error; err != nil {
				return err
			}
		}
		var ready bool
		if err := tx.Raw(`SELECT has_database_privilege('account_audit_image_reader',current_database(),'CONNECT')
 AND has_schema_privilege('account_audit_image_reader','public','USAGE')
 AND has_table_privilege('account_audit_image_reader','public.ai_invocations','SELECT')`).Row().Scan(&ready); err != nil || !ready {
			return errors.New("image audit reader grant incomplete")
		}
		return nativeschema.VerifyImageAuditReaderBounds(tx)
	})
}
