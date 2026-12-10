package productagentruntime

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	agentstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agent"
	configstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agentconfig"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	RetainedContentWorkbench = "retained-content-workbench"
	RetainedContentReview    = "retained-content-review"
)

// RetainedContentAnchor is the private maintenance approval for a single
// already identified database. It contains no credentials.
type RetainedContentAnchor struct {
	SystemIdentifier string    `json:"systemIdentifier"`
	DatabaseOID      uint32    `json:"databaseOid"`
	SocketDirectory  string    `json:"socketDirectory"`
	Port             uint16    `json:"port"`
	ReviewSource     string    `json:"reviewSource,omitempty"`
	HBALoadedAt      time.Time `json:"hbaLoadedAt,omitempty"`
}

var retainedRunRoles = []string{"product_agent_runtime", "title_credential_writer", "ai_channel_secret_reader", "model_route_config_writer"}
var retainedRouteRelations = []string{"ai_route_config_current", "ai_route_config_revisions", "ai_route_config_options", "ai_channel_registrations", "ai_enterprise_model_bindings", "ai_enterprise_model_binding_receipts"}

// PrepareRetainedContent acts only on the fixed 36520 owner layout. For Review,
// the caller attests the active HBA from the approved source and proves
// the socket and loopback rejects on the same server.
func PrepareRetainedContent(ctx context.Context, db *gorm.DB, target string, anchor RetainedContentAnchor, verifyReviewNetwork func(context.Context) error) (Result, error) {
	if ctx == nil || db == nil || db.Statement == nil || db.Dialector == nil || db.Dialector.Name() != "postgres" {
		return Result{}, errors.New("retained preparation requires PostgreSQL and a context")
	}
	system, err := strconv.ParseUint(anchor.SystemIdentifier, 10, 64)
	if err != nil || system == 0 || strconv.FormatUint(system, 10) != anchor.SystemIdentifier || anchor.DatabaseOID == 0 || anchor.Port == 0 || !strings.HasPrefix(anchor.SocketDirectory, "/") {
		return Result{}, errors.New("retained preparation requires a valid maintenance anchor")
	}
	var database, owner string
	var lock int
	var reviewAddr netip.Addr
	switch target {
	case RetainedContentWorkbench:
		database, owner, lock = "shopify1842_workbench", "shopify1842_workbench_owner", 1842003
		if anchor.ReviewSource != "" || !anchor.HBALoadedAt.IsZero() || verifyReviewNetwork != nil {
			return Result{}, errors.New("Workbench target cannot use Review admission")
		}
	case RetainedContentReview:
		database, owner, lock = "shopify1842_product", "source_acquisition_owner", 1842004
		reviewAddr, err = netip.ParseAddr(anchor.ReviewSource)
		if err != nil || !reviewAddr.Is4() || !reviewAddr.IsPrivate() || anchor.HBALoadedAt.IsZero() || verifyReviewNetwork == nil {
			return Result{}, errors.New("Review requires the approved IPv4 source and active HBA verification")
		}
	default:
		return Result{}, errors.New("unsupported retained content target")
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	result := Result{Target: target, Database: database}
	err = db.Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}).WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := execRetained(tx, "SET LOCAL search_path=public,pg_catalog", "SET LOCAL lock_timeout='5s'", "SET LOCAL statement_timeout='40s'"); err != nil {
			return err
		}
		var approved bool
		binding := tx.Raw(`SELECT current_database() = ? AND oid = ? AND pg_catalog.pg_get_userbyid(datdba) = ?
 AND current_user = 'postgres' AND session_user = 'postgres'
 AND pg_catalog.inet_server_addr() IS NULL AND pg_catalog.inet_client_addr() IS NULL
 AND current_setting('port')::integer = ?
 AND ? = ANY(regexp_split_to_array(current_setting('unix_socket_directories'), '\s*,\s*'))
 AND (SELECT system_identifier::text FROM pg_catalog.pg_control_system()) = ?
 AND EXISTS (SELECT 1 FROM pg_catalog.pg_roles WHERE rolname = ?
 AND NOT (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls))
 FROM pg_catalog.pg_database WHERE datname = current_database()`, database, anchor.DatabaseOID, owner, anchor.Port, anchor.SocketDirectory, anchor.SystemIdentifier, owner).Scan(&approved)
		if binding.Error != nil || !approved {
			return errors.New("database connection does not match the retained maintenance anchor")
		}
		if err := tx.Exec("SELECT pg_catalog.pg_advisory_xact_lock(?)", lock).Error; err != nil {
			return err
		}
		if target == RetainedContentWorkbench {
			return prepareRetainedWorkbench(ctx, tx, &result, owner)
		}
		if err := verifyRetainedReviewHBA(tx, reviewAddr, anchor.HBALoadedAt); err != nil {
			return err
		}
		if err := verifyReviewNetwork(ctx); err != nil {
			return err
		}
		return prepareRetainedReview(tx, &result, owner)
	})
	if err != nil {
		return Result{}, err
	}
	return result, nil
}

func execRetained(tx *gorm.DB, statements ...string) error {
	for _, statement := range statements {
		if err := tx.Exec(statement).Error; err != nil {
			return err
		}
	}
	return nil
}

func retainedAs(tx *gorm.DB, role string, run func() error) error {
	if err := tx.Exec("SET LOCAL ROLE " + quote(role)).Error; err != nil {
		return err
	}
	if err := run(); err != nil {
		return err
	}
	return tx.Exec("RESET ROLE").Error
}

func prepareRetainedWorkbench(ctx context.Context, tx *gorm.DB, result *Result, owner string) error {
	if err := retainedAs(tx, "ai_workbench_runtime", func() error {
		if err := workstore.VerifySchema(ctx, tx); err != nil {
			return err
		}
		if err := workstore.VerifyListingReference(ctx, tx); err != nil {
			return err
		}
		if err := workstore.VerifyMessageListings(ctx, tx); err != nil {
			return err
		}
		store, err := workstore.New(tx)
		if err != nil || !store.CanPrepareDirectContent(ctx) {
			return errors.New("retain the approved current Workbench command shape before preparing content")
		}
		return nil
	}); err != nil {
		return err
	}
	ledger, err := invocationContract(tx)
	if err != nil {
		return err
	}
	runtimeTables, err := runContracts(tx)
	if err != nil {
		return err
	}
	relations := append([]relationContract{ledger, projectStopContract()}, runtimeTables...)
	grants := append(runGrants(ledger), projectStopGrants()...)
	result.Roles = slices.Clone(retainedRunRoles)
	result.Tables = slices.Clone(retainedRouteRelations)
	for _, spec := range relations {
		result.Tables = append(result.Tables, spec.Name)
	}
	result.Tables = append(result.Tables, "ai_channel_credential_bindings", "agent_configuration.*")
	var publicNames []string
	for _, name := range result.Tables[:len(result.Tables)-1] {
		publicNames = append(publicNames, "public."+name)
	}
	var present int64
	if err := tx.Raw(`SELECT count(*) FROM pg_catalog.unnest(?::text[]) AS n(name)
 WHERE pg_catalog.to_regclass(n.name) IS NOT NULL`, "{"+strings.Join(publicNames, ",")+"}").Scan(&present).Error; err != nil {
		return err
	}
	var configuration, temporaryAuthority bool
	if err := tx.Raw(`SELECT to_regnamespace('agent_configuration') IS NOT NULL,
 has_schema_privilege('product_agent_owner','public','CREATE')`).Row().Scan(&configuration, &temporaryAuthority); err != nil {
		return err
	}
	if temporaryAuthority {
		return errors.New("retained Workbench has unexpected runtime schema authority or layout")
	}
	switch {
	case present == int64(len(publicNames)) && configuration:
		result.Outcome = "ALREADY_READY"
	case present == 0 && !configuration:
		var roles, connections int64
		if err := tx.Raw(`SELECT count(*),count(*) FILTER (WHERE has_database_privilege(oid,current_database(),'CONNECT'))
 FROM pg_roles WHERE rolname IN ? AND rolcanlogin`, retainedRunRoles).Row().Scan(&roles, &connections); err != nil {
			return err
		}
		var configurationOwner bool
		if err := tx.Raw(`SELECT EXISTS(SELECT 1 FROM pg_roles WHERE rolname='agent_configuration_owner'
 AND NOT (rolcanlogin OR rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls))`).Scan(&configurationOwner).Error; err != nil {
			return err
		}
		if roles != int64(len(retainedRunRoles)) || connections != 0 || !configurationOwner {
			return errors.New("retained Workbench role group is absent or has existing runtime grants")
		}
		if err := installRetainedWorkbench(ctx, tx, result.Database, owner, grants); err != nil {
			return err
		}
		result.Outcome = "CREATED"
	default:
		return errors.New("retained Workbench has a partial content runtime group")
	}
	for _, spec := range relations {
		if err := verifyRelation(tx, spec); err != nil {
			return err
		}
		if spec.Name != ledger.Name {
			if err := verifyPrivateACL(tx, spec.Name); err != nil {
				return err
			}
		}
	}
	var scoped bool
	if err := tx.Raw(`SELECT
 NOT has_schema_privilege('product_agent_owner','public','CREATE')
 AND EXISTS (SELECT 1 FROM pg_namespace n JOIN pg_roles r ON r.oid=n.nspowner
      WHERE n.nspname='agent_configuration' AND r.rolname='agent_configuration_owner'
      AND NOT (r.rolcanlogin OR r.rolsuper OR r.rolcreatedb OR r.rolcreaterole OR r.rolreplication OR r.rolbypassrls))
 AND (SELECT count(*)=8 AND bool_and(pg_get_userbyid(c.relowner)='agent_configuration_owner')
      FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
      WHERE n.nspname='agent_configuration' AND c.relkind='r')
 AND (SELECT count(*)=7 AND bool_and(pg_get_userbyid(c.relowner)='product_agent_owner')
      FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relname IN ?)
 AND EXISTS (SELECT 1 FROM pg_roles WHERE rolname='model_route_config_writer' AND rolcanlogin AND rolconnlimit BETWEEN 1 AND 2
 AND NOT (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls)
 AND NOT EXISTS(SELECT 1 FROM pg_auth_members WHERE member=pg_roles.oid OR roleid=pg_roles.oid)
 AND has_database_privilege(oid,current_database(),'CONNECT')
 AND NOT has_database_privilege(oid,current_database(),'CREATE,TEMP,CONNECT WITH GRANT OPTION')
 AND NOT has_schema_privilege(oid,'public','CREATE,USAGE WITH GRANT OPTION')
 AND NOT has_schema_privilege(oid,'agent_configuration','USAGE')
 AND NOT has_schema_privilege(oid,'ai_workbench','USAGE'))`, append(slices.Clone(retainedRouteRelations), "ai_channel_credential_bindings")).Scan(&scoped).Error; err != nil {
		return err
	}
	if !scoped {
		return errors.New("retained Workbench has unexpected schema ownership or writer authority")
	}
	for _, role := range retainedRunRoles {
		if err := verifyRole(tx, role); err != nil {
			return err
		}
	}
	ready, err := verifyGrants(tx, grants)
	if err != nil {
		return err
	}
	if !ready {
		return errors.New("retained Workbench runtime grants differ")
	}
	if err := retainedAs(tx, "product_agent_runtime", func() error {
		if err := configstore.VerifySchema(ctx, tx); err != nil {
			return err
		}
		if err := configstore.VerifyContentConfigurationSchema(ctx, tx); err != nil {
			return err
		}
		if err := routestore.VerifyReader(ctx, tx, true); err != nil {
			return err
		}
		if !routestore.VerifyManagedChannelAccess(ctx, tx, false) || !channelstore.BailianResponsesRegistrationEnabled(ctx, tx) {
			return errors.New("retained Workbench managed channel read or registration contract differs")
		}
		return nil
	}); err != nil {
		return err
	}
	return retainedAs(tx, "model_route_config_writer", func() error {
		if err := routestore.VerifyWriter(ctx, tx, true); err != nil {
			return err
		}
		if !routestore.VerifyManagedChannelAccess(ctx, tx, true) {
			return errors.New("retained Workbench managed channel writer grants differ")
		}
		return nil
	})
}

func installRetainedWorkbench(ctx context.Context, tx *gorm.DB, database, owner string, grants []tableGrant) error {
	roles := strings.Join(retainedRunRoles, ",")
	var qualifiedOwner bool
	if err := tx.Raw(`SELECT EXISTS(SELECT 1 FROM pg_roles WHERE rolname='product_agent_owner'
 AND NOT (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls))`).Scan(&qualifiedOwner).Error; err != nil {
		return err
	}
	if !qualifiedOwner {
		return errors.New("retained Run object owner is not bounded")
	}
	if err := retainedAs(tx, owner, func() error {
		return execRetained(tx, "GRANT CONNECT ON DATABASE "+quote(database)+" TO "+roles,
			"GRANT USAGE ON SCHEMA public TO "+roles, "GRANT CREATE ON SCHEMA public TO product_agent_owner")
	}); err != nil {
		return err
	}
	if err := retainedAs(tx, "product_agent_owner", func() error {
		if err := aistore.AutoMigrateInvocationLedger(tx); err != nil {
			return err
		}
		if err := agentstore.EnsureRuntimeSchema(ctx, tx); err != nil {
			return err
		}
		if err := channelstore.EnsureSchema(ctx, tx); err != nil {
			return err
		}
		if err := applyObjectGrants(tx, grants); err != nil {
			return err
		}
		if err := routestore.InstallSchema(ctx, tx); err != nil {
			return err
		}
		if err := execRetained(tx, routestore.GrantSQL("product_agent_runtime", false), routestore.GrantSQL("model_route_config_writer", true)); err != nil {
			return err
		}
		if err := routestore.VerifyManagedChannelPrerequisites(ctx, tx); err != nil {
			return err
		}
		if err := routestore.InstallManagedChannels(ctx, tx); err != nil {
			return err
		}
		_, err := channelstore.EnableBailianResponsesRegistration(ctx, tx)
		return err
	}); err != nil {
		return err
	}
	if err := configstore.InstallSchema(tx); err != nil {
		return err
	}
	if err := configstore.GrantRuntime(tx, "product_agent_runtime"); err != nil {
		return err
	}
	return retainedAs(tx, owner, func() error {
		return tx.Exec("REVOKE CREATE ON SCHEMA public FROM product_agent_owner").Error
	})
}

func verifyRetainedReviewHBA(tx *gorm.DB, source netip.Addr, loadedAt time.Time) error {
	var approved bool
	if err := tx.Raw(`WITH rules AS (
 SELECT *, row_number() OVER (ORDER BY rule_number) AS position
 FROM pg_catalog.pg_hba_file_rules WHERE rule_number IS NOT NULL
)
SELECT (SELECT count(*)=0 FROM pg_catalog.pg_hba_file_rules WHERE error IS NOT NULL)
 AND (SELECT count(*)=3 FROM rules WHERE position<=3 AND
 file_name=current_setting('hba_file') AND user_name=ARRAY['product_review_runtime']
 AND coalesce(cardinality(options),0)=0 AND (
	(position=1 AND type='host' AND database=ARRAY['shopify1842_product'] AND address=? AND netmask='255.255.255.255' AND auth_method='scram-sha-256')
	OR (position=2 AND type='host' AND database=ARRAY['all'] AND address='all' AND auth_method='reject')
	OR (position=3 AND type='local' AND database=ARRAY['all'] AND auth_method='reject')))
 AND pg_catalog.pg_conf_load_time() = ?
 AND pg_catalog.pg_conf_load_time() >= (pg_catalog.pg_stat_file(current_setting('hba_file'))).modification`, source.String(), loadedAt).Scan(&approved).Error; err != nil {
		return err
	}
	if !approved {
		return errors.New("Review requires the approved leading, reloaded HBA rules")
	}
	return nil
}

func prepareRetainedReview(tx *gorm.DB, result *Result, owner string) error {
	const role = "product_review_runtime"
	specs, err := reviewContracts(tx)
	if err != nil {
		return err
	}
	result.Roles = []string{role}
	for _, spec := range specs {
		spec.Owner = owner
		if err := verifyRelation(tx, spec); err != nil {
			return err
		}
		result.Tables = append(result.Tables, spec.Name)
	}
	var login, credential bool
	if err := tx.Raw(`SELECT rolcanlogin, rolconnlimit BETWEEN 1 AND 8 AND rolpassword LIKE 'SCRAM-SHA-256$%'
 FROM pg_catalog.pg_authid WHERE rolname=?`, role).Row().Scan(&login, &credential); err != nil || !credential {
		return errors.New("Review requires the existing bounded role and privately provisioned SCRAM credential")
	}
	var sessions int
	if err := tx.Raw("SELECT count(*) FROM pg_stat_activity WHERE usename=?", role).Scan(&sessions).Error; err != nil {
		return err
	}
	if sessions != 0 {
		return errors.New("Review preparation requires no active Review connections")
	}
	grants := reviewGrants()
	ready, err := verifyGrants(tx, grants)
	if err != nil {
		return err
	}
	switch {
	case login && ready:
		result.Outcome = "ALREADY_READY"
	case !login && ready:
		if err := tx.Exec("ALTER ROLE product_review_runtime LOGIN").Error; err != nil {
			return err
		}
		result.Outcome = "RESUMED"
	case !login && !ready:
		var existing bool
		if err := tx.Raw(`SELECT has_database_privilege(?,current_database(),'CONNECT')
 OR EXISTS(SELECT 1 FROM pg_class c CROSS JOIN LATERAL aclexplode(c.relacl) a WHERE a.grantee=(SELECT oid FROM pg_roles WHERE rolname=?))
 OR EXISTS(SELECT 1 FROM pg_attribute c CROSS JOIN LATERAL aclexplode(c.attacl) a WHERE a.grantee=(SELECT oid FROM pg_roles WHERE rolname=?))`, role, role, role).Scan(&existing).Error; err != nil {
			return err
		}
		if existing {
			return errors.New("Review target has partial or unproven grants")
		}
		if err := retainedAs(tx, owner, func() error { return applyGrants(tx, grants) }); err != nil {
			return err
		}
		if err := tx.Exec("ALTER ROLE product_review_runtime LOGIN").Error; err != nil {
			return err
		}
		result.Outcome = "GRANTED"
	default:
		return errors.New("Review role and grants do not match an approved preparation state")
	}
	if err := verifyRole(tx, role); err != nil {
		return err
	}
	ready, err = verifyGrants(tx, grants)
	if err != nil {
		return err
	}
	if !ready {
		return errors.New("Review bounded grants differ")
	}
	var unproven bool
	if err := tx.Raw(`SELECT EXISTS(
 SELECT 1 FROM pg_class c CROSS JOIN LATERAL aclexplode(c.relacl) a
 WHERE a.grantee=(SELECT oid FROM pg_roles WHERE rolname=?) AND pg_get_userbyid(a.grantor)<>?
 UNION ALL
 SELECT 1 FROM pg_attribute c CROSS JOIN LATERAL aclexplode(c.attacl) a
 WHERE a.grantee=(SELECT oid FROM pg_roles WHERE rolname=?) AND pg_get_userbyid(a.grantor)<>?
 )`, role, owner, role, owner).Scan(&unproven).Error; err != nil {
		return err
	}
	if unproven {
		return errors.New("Review grants do not come from the original Product owner")
	}
	return nil
}
