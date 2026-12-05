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
		if *expectedDB == "" || *expectedAddress == "" || *expectedPort < 1 {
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
	if *expectedDB != "" || *expectedAddress != "" || *expectedPort != 0 {
		fmt.Fprintln(os.Stderr, "target flags require --execution-only")
		os.Exit(2)
	}
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := store.InstallSchema(tx); err != nil {
			return err
		}
		return store.GrantRuntime(tx)
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "Project Center schema initialization failed")
		os.Exit(1)
	}
	fmt.Println("Project Center schema ready; no business data created")
}
