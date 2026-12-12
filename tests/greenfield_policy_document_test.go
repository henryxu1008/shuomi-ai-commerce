package tests

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"
)

func TestHistoricalIdentityPreparationToolsStayRetired(t *testing.T) {
	for _, relative := range []string{
		"cmd/source-account-ownership-preflight",
		"internal/integration/persistence/sourceaccount/ownershipmigration",
		"internal/tenantbridge/bootstrap",
	} {
		t.Run(relative, func(t *testing.T) {
			err := filepath.WalkDir(filepath.Join("..", filepath.FromSlash(relative)), func(path string, entry os.DirEntry, err error) error {
				if os.IsNotExist(err) {
					return nil
				}
				if err != nil {
					return err
				}
				if !entry.IsDir() {
					t.Errorf("retired identity preparation artifact remains: %s", path)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
	for _, name := range []string{"source-account-ownership-preflight.ps1", "yudao-zitadel-migration-dry-run.ps1"} {
		if _, err := os.Stat(filepath.Join("..", "scripts", name)); !os.IsNotExist(err) {
			t.Errorf("retired identity preparation script must be absent: %s", name)
		}
	}
}

func TestHistoricalOwnerScopeToolsStayRetired(t *testing.T) {
	for _, relative := range []string{
		"cmd/listingkit-owner-scope-dry-run",
		"cmd/listingkit-owner-scope-exceptions",
		"internal/app/runtime/listingkitownerreconcile",
		"internal/app/runtime/listingkitownerexceptions",
	} {
		files := trackedFiles(t, relative)
		if len(files) != 0 {
			t.Errorf("retired owner-scope tool has tracked artifacts: %v", files)
		}
	}
	for _, name := range []string{"listingkit-owner-scope-dry-run.ps1", "listingkit-owner-scope-dry-run.Tests.ps1", "listingkit-owner-scope-exceptions.ps1"} {
		if _, err := os.Stat(filepath.Join("..", "scripts", name)); !os.IsNotExist(err) {
			t.Errorf("retired owner-scope wrapper remains: %s", name)
		}
	}
	files, err := filepath.Glob(filepath.Join("..", "internal", "listingkit", "ownerreconcile", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range files {
		source, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, declaration := range source.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok {
				continue
			}
			switch function.Name.Name {
			case "ApplyUnique", "ValidateApprovedExceptionReport", "InsertSystemOwnedExceptions":
				t.Errorf("%s exposes retired historical owner mutation %s", path, function.Name.Name)
			}
		}
	}
}
