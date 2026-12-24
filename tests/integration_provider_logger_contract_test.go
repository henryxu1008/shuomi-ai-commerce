package tests

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// walkInventoryRoot retains the original inventory traversal. In a clean
// checkout the root tmp scratch directory is optional; only a missing root
// itself is tolerated. Existing scratch files and errors below the root are
// handled by the original scanner just as before.
func walkInventoryRoot(root string, allowMissingRoot bool, visit fs.WalkDirFunc) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if allowMissingRoot && path == root && entry == nil && errors.Is(walkErr, fs.ErrNotExist) {
			return nil
		}
		return visit(path, entry, walkErr)
	})
}

func TestScratchInventoryRootOnlySkipsAbsentRoot(t *testing.T) {
	scratch := filepath.Join(t.TempDir(), "tmp")
	var files []string
	visit := func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			files = append(files, path)
		}
		return nil
	}
	if err := walkInventoryRoot(scratch, true, visit); err != nil || len(files) != 0 {
		t.Fatalf("absent scratch root: files=%v err=%v", files, err)
	}
	if err := walkInventoryRoot(scratch, false, visit); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a missing required root must still fail: %v", err)
	}
	nested := filepath.Join(scratch, "nested")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	fixture := filepath.Join(nested, "fixture.go")
	if err := os.WriteFile(fixture, []byte("package fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := walkInventoryRoot(scratch, true, visit); err != nil || !reflect.DeepEqual(files, []string{fixture}) {
		t.Fatalf("present scratch root must still visit nested files: files=%v err=%v", files, err)
	}
	err := walkInventoryRoot(scratch, true, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == fixture {
			return fs.ErrNotExist
		}
		return nil
	})
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing file/error below present scratch root must not be suppressed: %v", err)
	}
}

type providerConstructorCounts struct {
	openAI int
	grsai  int
	gemini int
}

func scanProviderConstructors(t *testing.T, roots ...string) map[string]providerConstructorCounts {
	t.Helper()
	result := make(map[string]providerConstructorCounts)
	for _, root := range roots {
		scanRoot := root
		if filepath.Clean(root) == filepath.Join("..", "hack") {
			scanRoot = filepath.Dir(root)
		}
		err := walkInventoryRoot(scanRoot, filepath.Clean(root) == filepath.Join("..", "tmp"), func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if scanRoot != root && path != scanRoot && !pathIsWithin(path, root) {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || pathIsWithin(path, filepath.Join("..", "internal", "integration")) {
				return nil
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			providers := make(map[string]string)
			for _, spec := range file.Imports {
				importPath, err := decodeGoImportPath(spec.Path.Value)
				if err != nil {
					return err
				}
				provider := ""
				switch importPath {
				case "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/openai":
					provider = "openai"
				case "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/grsai":
					provider = "grsai"
				case "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/geminiimage":
					provider = "gemini"
				}
				if provider == "" {
					continue
				}
				alias := filepath.Base(importPath)
				if spec.Name != nil {
					alias = spec.Name.Name
				}
				providers[alias] = provider
			}
			counts := providerConstructorCounts{}
			ast.Inspect(file, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				selector, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				qualifier, ok := selector.X.(*ast.Ident)
				if !ok {
					return true
				}
				provider := providers[qualifier.Name]
				switch selector.Sel.Name {
				case "NewClient", "NewManager", "NewRequestPool", "NewCachedClient", "NewResilientClient":
					switch provider {
					case "openai":
						counts.openAI++
					case "grsai":
						counts.grsai++
					case "gemini":
						counts.gemini++
					}
				}
				return true
			})
			if counts.openAI+counts.grsai+counts.gemini > 0 {
				rel, err := filepath.Rel("..", path)
				if err != nil {
					return err
				}
				result[filepath.ToSlash(rel)] = counts
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return result
}

func TestProductionProviderConstructorInventoryIsComplete(t *testing.T) {
	want := map[string]providerConstructorCounts{
		"internal/app/worker/imageagent/generation_provider.go": {grsai: 1},
	}
	got := scanProviderConstructors(t,
		filepath.Join("..", "internal"),
		filepath.Join("..", "cmd"),
		filepath.Join("..", "hack"),
		filepath.Join("..", "tools"),
		filepath.Join("..", "tmp"),
	)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("production provider constructor inventory = %#v, want %#v", got, want)
	}
}

func TestProductionLLMManagerAdapterCallersPassLogger(t *testing.T) {
	callers := make(map[string]int)
	for _, root := range []string{
		filepath.Join("..", "internal"),
		filepath.Join("..", "cmd"),
		filepath.Join("..", "hack"),
		filepath.Join("..", "tools"),
		filepath.Join("..", "tmp"),
	} {
		scanRoot := root
		if filepath.Clean(root) == filepath.Join("..", "hack") {
			scanRoot = filepath.Dir(root)
		}
		err := walkInventoryRoot(scanRoot, filepath.Clean(root) == filepath.Join("..", "tmp"), func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if scanRoot != root && path != scanRoot && !pathIsWithin(path, root) {
				if entry.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			aliases := make(map[string]struct{})
			for _, spec := range file.Imports {
				importPath, err := decodeGoImportPath(spec.Path.Value)
				if err != nil {
					return err
				}
				if importPath != "github.com/henryxu1008/shuomi-ai-commerce/internal/productenrich" {
					continue
				}
				alias := "productenrich"
				if spec.Name != nil {
					alias = spec.Name.Name
				}
				aliases[alias] = struct{}{}
			}
			ast.Inspect(file, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				selector, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || selector.Sel.Name != "NewLLMManagerAdapter" {
					return true
				}
				qualifier, ok := selector.X.(*ast.Ident)
				if !ok {
					return true
				}
				if _, ok := aliases[qualifier.Name]; !ok {
					return true
				}
				rel, err := filepath.Rel("..", path)
				if err != nil {
					t.Error(err)
					return true
				}
				rel = filepath.ToSlash(rel)
				callers[rel]++
				if len(call.Args) != 2 {
					t.Errorf("%s: NewLLMManagerAdapter arguments = %d, want config and component logger", fset.Position(call.Pos()), len(call.Args))
					return true
				}
				if logger, ok := call.Args[1].(*ast.Ident); ok && logger.Name == "nil" {
					t.Errorf("%s: NewLLMManagerAdapter uses nil production logger", fset.Position(call.Pos()))
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]int{}
	if !reflect.DeepEqual(callers, want) {
		t.Fatalf("NewLLMManagerAdapter production callers = %v, want %v", callers, want)
	}
}

func TestIntegrationProviderLoggingUsesOnlyLocalExplicitPorts(t *testing.T) {
	providerRoot := filepath.Join("..", "internal", "integration")
	for _, name := range []string{"openai", "grsai"} {
		root := filepath.Join(providerRoot, name)
		err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			logrusAliases := make(map[string]struct{})
			for _, spec := range file.Imports {
				importPath, err := decodeGoImportPath(spec.Path.Value)
				if err != nil {
					return err
				}
				if importMatchesPrefix(importPath, "github.com/henryxu1008/shuomi-ai-commerce/internal/core/logger") ||
					importMatchesPrefix(importPath, "github.com/henryxu1008/shuomi-ai-commerce/internal/runtimeinfra") ||
					importMatchesPrefix(importPath, "github.com/henryxu1008/shuomi-ai-commerce/internal/infra") {
					t.Errorf("%s imports forbidden logging/runtime package %s", filepath.ToSlash(path), importPath)
				}
				if importPath == "github.com/sirupsen/logrus" {
					alias := "logrus"
					if spec.Name != nil {
						alias = spec.Name.Name
					}
					logrusAliases[alias] = struct{}{}
				}
			}
			ast.Inspect(file, func(node ast.Node) bool {
				call, ok := node.(*ast.CallExpr)
				if !ok {
					return true
				}
				selector, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				qualifier, ok := selector.X.(*ast.Ident)
				if !ok {
					return true
				}
				if _, ok := logrusAliases[qualifier.Name]; !ok {
					return true
				}
				switch selector.Sel.Name {
				case "StandardLogger", "WithField", "WithFields", "WithError", "Debug", "Debugf", "Info", "Infof", "Warn", "Warnf", "Error", "Errorf":
					t.Errorf("%s calls forbidden package-global logrus.%s", filepath.ToSlash(path), selector.Sel.Name)
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestHTTPImageResolverIsImmutableFunction(t *testing.T) {
	path := filepath.Join("..", "internal", "integration", "httpimage", "client.go")
	file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	functions := 0
	ast.Inspect(file, func(node ast.Node) bool {
		switch declaration := node.(type) {
		case *ast.FuncDecl:
			if declaration.Name.Name == "resolvePublicImageHostIPs" {
				functions++
			}
		case *ast.ValueSpec:
			for _, name := range declaration.Names {
				if name.Name == "resolvePublicImageHostIPs" {
					t.Error("resolvePublicImageHostIPs must not be a mutable package variable")
				}
			}
		}
		return true
	})
	if functions != 1 {
		t.Fatalf("resolvePublicImageHostIPs function declarations = %d, want 1", functions)
	}
}
