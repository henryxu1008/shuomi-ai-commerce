// project-center-schema-init installs the fresh-install Workbench schema in the
// Project Center database, then grants the pre-created bounded serving role.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"regexp"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	store "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench/projectcenter"
)

func main() {
	role := flag.String("runtime-role", "", "existing restricted PostgreSQL runtime role")
	executionOnly := flag.Bool("execution-only", false, "prepare only project rounds and independent copies")
	expectedDB := flag.String("expected-database", "", "explicit approved database name")
	expectedAddress := flag.String("expected-server-address", "", "explicit approved PostgreSQL server IP")
	expectedPort := flag.Int("expected-server-port", 0, "explicit approved PostgreSQL server port")
	expectedOwner := flag.String("expected-owner", "", "approved database owner for full installation")
	flag.Parse()
	if flag.NArg() != 0 || *role != store.RuntimeRole || !regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`).MatchString(*role) {
		fmt.Fprintln(os.Stderr, "requires --runtime-role with an existing role")
		os.Exit(2)
	}
	dsn := os.Getenv("PROJECT_CENTER_SCHEMA_DSN")
	if dsn == "" {
		fmt.Fprintln(os.Stderr, "PROJECT_CENTER_SCHEMA_DSN required")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		fmt.Fprintln(os.Stderr, "schema database unavailable")
		os.Exit(1)
	}
	raw, err := db.DB()
	if err != nil {
		os.Exit(1)
	}
	defer raw.Close()
	if *executionOnly {
		if *expectedOwner != "" || *expectedDB == "" || *expectedAddress == "" || *expectedPort < 1 {
			fmt.Fprintln(os.Stderr, "project execution requires the exact database target")
			os.Exit(2)
		}
		var matches bool
		if db.WithContext(ctx).Raw("SELECT current_database()=? AND host(inet_server_addr())=? AND inet_server_port()=?", *expectedDB, *expectedAddress, *expectedPort).Scan(&matches).Error != nil || !matches ||
			store.InstallExecutionSchema(ctx, db) != nil {
			fmt.Fprintln(os.Stderr, "project execution schema preparation failed")
			os.Exit(1)
		}
		fmt.Println("Project execution schema ready")
		return
	}
	err = installFull(ctx, db, fullInstallTarget{*expectedDB, *expectedAddress, *expectedOwner, *expectedPort})
	if err != nil {
		fmt.Fprintln(os.Stderr, "Project Center schema initialization failed")
		os.Exit(1)
	}
	fmt.Println("Project Center schema ready; no business data created")
}

type fullInstallTarget struct {
	database, address, owner string
	port                     int
}

func installFull(ctx context.Context, db *gorm.DB, target fullInstallTarget) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var ready bool
		if err := tx.Raw(`SELECT current_database()=? AND current_database() NOT IN ('postgres','template0','template1')
 AND host(inet_server_addr())=? AND inet_server_port()=? AND current_user=?
 AND current_user=session_user AND current_user=pg_get_userbyid(d.datdba)
 AND current_schema()='public' AND NOT d.datistemplate AND pg_my_temp_schema()=0
 AND EXISTS (SELECT FROM pg_roles r WHERE r.oid=d.datdba AND r.rolcanlogin AND NOT (r.rolsuper OR r.rolcreatedb OR r.rolcreaterole OR r.rolreplication OR r.rolbypassrls)
 AND NOT EXISTS(SELECT FROM pg_auth_members WHERE member=r.oid OR roleid=r.oid))
 AND NOT EXISTS (SELECT FROM pg_event_trigger WHERE evtenabled<>'D')
 AND NOT EXISTS (SELECT FROM aclexplode(coalesce(d.datacl,acldefault('d',d.datdba))) a WHERE a.grantee NOT IN (d.datdba,'ai_projects_runtime'::regrole))
 AND NOT EXISTS (SELECT FROM pg_namespace WHERE nspname NOT IN ('information_schema','public') AND nspname !~ '^pg_')
 AND NOT EXISTS (SELECT FROM pg_depend WHERE refclassid='pg_namespace'::regclass AND refobjid='public'::regnamespace)
 AND NOT EXISTS (SELECT FROM pg_default_acl)
 AND EXISTS (SELECT FROM pg_roles r WHERE r.rolname=? AND r.rolcanlogin AND r.rolconnlimit<>0 AND (rolvaliduntil IS NULL OR rolvaliduntil>now()) AND r.oid<>d.datdba
 AND NOT EXISTS(SELECT FROM pg_database o WHERE o.datdba=r.oid OR (o.datname<>current_database() AND EXISTS(SELECT FROM aclexplode(o.datacl) a WHERE a.grantee=r.oid)))
 AND NOT (r.rolsuper OR r.rolcreatedb OR r.rolcreaterole OR r.rolreplication OR r.rolbypassrls)
 AND NOT EXISTS (SELECT FROM pg_auth_members WHERE member=r.oid OR roleid=r.oid)
 AND has_database_privilege(r.oid,d.oid,'CONNECT')
 AND NOT has_database_privilege(r.oid,d.oid,'CREATE,TEMPORARY,CONNECT WITH GRANT OPTION')
 AND NOT has_schema_privilege(r.oid,'public','CREATE,USAGE WITH GRANT OPTION'))
 FROM pg_database d WHERE datname=current_database()`, target.database, target.address, target.port, target.owner, store.RuntimeRole).Scan(&ready).Error; err != nil || !ready {
			return fmt.Errorf("expected empty Project Center database, owner and restricted runtime role")
		}
		if err := store.InstallSchema(tx); err != nil {
			return err
		}
		return store.GrantRuntime(tx)
	})
}
