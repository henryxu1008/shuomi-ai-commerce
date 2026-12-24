package tests

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

const commerceInternal = "github.com/henryxu1008/shuomi-ai-commerce/internal/"

func commerceImportAllowed(pkg, imp string) bool {
	switch {
	case importMatchesPrefix(pkg, "agent") && strings.HasPrefix(imp, commerceInternal):
		target := strings.TrimPrefix(imp, commerceInternal)
		return importMatchesPrefix(target, "agent") || target == "commercetool" ||
			(pkg == "agent" && target == "product/review/proposal") // existing persisted contract
	case importMatchesPrefix(pkg, "app/commercegoal"):
		return !importMatchesPrefix(imp, commerceInternal+"app/httpapi")
	case importMatchesPrefix(pkg, "integration"):
		return !importMatchesPrefix(imp, commerceInternal+"app/commercegoal")
	}
	return true
}

// Remaining legacy HTTP composition is a ceiling, not a requirement to keep
// a runner. Key by package + receiver/function, not filename; moving a source
// file is harmless. Multiple calls from the same function still count.
var allowedEinoCalls = map[string]int{
	"app/commercegoal:Start":                       1, // the one commerce use case (not HTTP)
	"app/httpapi:imageAnalysisApplication.runtime": 1,
	"app/httpapi:buildListingMaterialsApplication": 1,
	"app/httpapi:buildMarketResearchApplication":   1,
	"app/httpapi:newIntakeRuntime":                 1,
	"app/httpapi:buildTitleProductRuntime":         2,
	"app/httpapi:buildContentProductApplication":   5,
	"app/httpapi:buildProductSelectionApplication": 1,
	"app/httpapi:buildShopDiagnosisApplication":    1,
}

type governedSelector struct {
	pkg, name string
}

type assemblyPackage struct {
	name    string
	members string // space-delimited exact selector names, never substrings
}

var assemblyImports = map[string]assemblyPackage{
	commerceInternal + "integration/agent/eino":    {"einoruntime", "New"},
	commerceInternal + "product/research/goalread": {"goalread", "Definitions DiscoverRef SamplesRef InspectRef AssessmentRef"},
	"github.com/cloudwego/eino/adk":                {"adk", "NewRunner"},
	commerceInternal + "app/commercegoal":          {"commercegoal", "Start"},
}

// Inspect package selectors in production, not comments, strings, unrelated
// New functions or methods on a local variable shadowing an import. Disallow
// non-call references to guarded symbols: an alias could be called repeatedly.
func commerceAssemblyUses(pkg, path string, facts goFileFacts, visit func(owner string, symbol governedSelector)) error {
	watched := false
	for literal := range facts.imports {
		p, err := decodeGoImportPath(literal)
		if err != nil {
			return err
		}
		if _, ok := assemblyImports[p]; ok {
			watched = true
			break
		}
	}
	if !watched {
		return nil
	}
	f, err := parser.ParseFile(token.NewFileSet(), path, facts.source, 0)
	if err != nil {
		return err
	}
	names := make(map[string]assemblyPackage)
	for _, im := range f.Imports {
		p, err := decodeGoImportPath(im.Path.Value)
		if err != nil {
			return err
		}
		s, ok := assemblyImports[p]
		if !ok {
			continue
		}
		name := s.name
		if im.Name != nil {
			name = im.Name.Name
		}
		if name == "." {
			return fmt.Errorf("%s: use a named import of %s so assembly ownership is explicit", path, p)
		}
		if name != "_" {
			names[name] = s
		}
	}
	var indirect error
	for _, decl := range f.Decls {
		owner := "<package>"
		if fn, ok := decl.(*ast.FuncDecl); ok {
			owner = fn.Name.Name
			if fn.Recv != nil {
				r := fn.Recv.List[0].Type
				if ptr, ok := r.(*ast.StarExpr); ok {
					r = ptr.X
				}
				receiver, ok := r.(*ast.Ident)
				if ok {
					owner = receiver.Name + "." + owner
				} else {
					owner = "<method>." + owner
				}
			}
		}
		direct := make(map[*ast.SelectorExpr]bool)
		ast.Inspect(decl, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				if callee, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr); ok {
					direct[callee] = true
				}
			}
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok || id.Obj != nil {
				return true
			}
			s, ok := names[id.Name]
			if ok && slices.Contains(strings.Fields(s.members), sel.Sel.Name) {
				s := governedSelector{s.name, sel.Sel.Name}
				if !direct[sel] {
					indirect = fmt.Errorf("%s: indirect reference to %s.%s; keep assembly at the original call site", path, s.pkg, s.name)
				} else {
					visit(pkg+":"+owner, s)
				}
			}
			return true
		})
	}
	return indirect
}

func commerceBoundaries(root string) ([]string, error) {
	idx, err := loadGoFileIndex(root, "")
	if err != nil {
		return nil, err
	}
	type use struct {
		owner  string
		symbol governedSelector
	}
	counts := map[use]int{}
	var issues []string
	for path, facts := range idx.files {
		rel, err := filepath.Rel(root, filepath.Dir(path))
		if err != nil {
			return nil, err
		}
		pkg := filepath.ToSlash(rel)
		for literal := range facts.imports {
			imp, err := decodeGoImportPath(literal)
			if err != nil {
				return nil, err
			}
			if !commerceImportAllowed(pkg, imp) {
				issues = append(issues, fmt.Sprintf("%s imports %s: keep business tools with their domain and HTTP wiring in the composition root", path, imp))
			}
		}
		if strings.HasSuffix(path, "_test.go") || !(importMatchesPrefix(pkg, "app/httpapi") || importMatchesPrefix(pkg, "app/commercegoal")) {
			continue
		}
		if err := commerceAssemblyUses(pkg, path, facts, func(owner string, s governedSelector) { counts[use{owner, s}]++ }); err != nil {
			return nil, err
		}
	}
	for u, count := range counts {
		max := 0
		switch u.symbol {
		case (governedSelector{"einoruntime", "New"}):
			max = allowedEinoCalls[u.owner]
		case (governedSelector{"goalread", "DiscoverRef"}), (governedSelector{"goalread", "SamplesRef"}), (governedSelector{"goalread", "InspectRef"}), (governedSelector{"goalread", "AssessmentRef"}):
			if u.owner == "app/commercegoal:Definition" {
				max = 1
			}
		case (governedSelector{"commercegoal", "Start"}):
			if u.owner == "app/httpapi:aiWorkbenchApplication.replyCommerceGoal" {
				max = 1
			}
		}
		if count > max {
			issues = append(issues, fmt.Sprintf("%s: %d references to %s.%s (allowed %d); use the existing commercegoal use case from the original message entry", u.owner, count, u.symbol.pkg, u.symbol.name, max))
		}
	}
	sort.Strings(issues)
	return issues, nil
}

func TestCommerceGoalDependencyAndExecutionOwners(t *testing.T) {
	issues, err := commerceBoundaries(filepath.Join("..", "internal"))
	if err != nil {
		t.Fatal(err)
	}
	for _, issue := range issues {
		t.Error(issue)
	}
}

// File fixtures exercise direct and nested imports and the actual parser,
// including a moved source file, a shadowed import, aliases and repeated calls.
func TestCommerceGoalBoundaryFixtures(t *testing.T) {
	const module = "github.com/henryxu1008/shuomi-ai-commerce/internal/"
	const ei = module + "integration/agent/eino"
	const cg = module + "app/commercegoal"
	cases := []struct {
		name, pkg, imp, body string
		reject               bool
	}{
		{"inject from transport", "app/httpapi", "c " + strconv.Quote(cg), "type aiWorkbenchApplication struct{}; func (aiWorkbenchApplication) replyCommerceGoal(){ c.Start() }", false},
		{"original receiver", "app/httpapi", "runtime " + strconv.Quote(ei), "type imageAnalysisApplication struct{}; func (*imageAnalysisApplication) runtime(){ runtime.New() }", false},
		{"one added in original function", "app/httpapi", "runner " + strconv.Quote(ei), "type imageAnalysisApplication struct{}; func (*imageAnalysisApplication) runtime(){ runner.New(); runner.New() }", true},
		{"new handler", "app/httpapi", strconv.Quote(ei), "func handler(){ einoruntime.New() }", true},
		{"approved app starter", "app/commercegoal", strconv.Quote(ei), "func Start(){ einoruntime.New() }", false},
		{"no second app runner", "app/commercegoal", strconv.Quote(ei), "func Start(){ einoruntime.New(); einoruntime.New() }", true},
		{"no runner in nested composition", "app/commercegoal/v2", strconv.Quote(ei), "func Start(){ einoruntime.New() }", true},
		{"no HTTP explicit tool menu", "app/httpapi", "r " + strconv.Quote(module+"product/research/goalread"), "func build(){ tools(r.DiscoverRef(),r.InspectRef()) }", true},
		{"constructor alias", "app/httpapi", strconv.Quote(ei), "func buildTitleProductRuntime(){ f:=einoruntime.New; f(); f(); f() }", true},
		{"nested package cannot borrow allowance", "app/httpapi/v2", strconv.Quote(ei), "func buildTitleProductRuntime(){ einoruntime.New() }", true},
		{"raw runner", "app/httpapi/v2", strconv.Quote("github.com/cloudwego/eino/adk"), "func handler(){ adk.NewRunner() }", true},
		{"second dispatch", "app/httpapi/v2", "c " + strconv.Quote(cg), "func handler(){ c.Start() }", true},
		{"no HTTP domain menu", "app/httpapi", "research " + strconv.Quote(module+"product/research/goalread"), "func handler(){ research.Definitions() }", true},
		{"legitimate readback", "app/httpapi", strconv.Quote(module + "product/research/goalread"), "func project(g *goalread.Gateway){ g.AuthorizeReadback() }", false},
		{"not an imported selector", "app/httpapi", strconv.Quote(ei), "var _ = einoruntime.Config{}; func f(einoruntime example){ einoruntime.New() }", false},
		{"no reverse root", "app/commercegoal", strconv.Quote(module + "app/httpapi"), "", true},
		{"no reverse nested", "app/commercegoal/next", strconv.Quote(module + "app/httpapi/next"), "", true},
		{"no adapter to app root", "integration", "c " + strconv.Quote(cg), "func dispatch(){ c.Start() }", true},
		{"no adapter to app child", "integration/newadapter", strconv.Quote(cg + "/next"), "", true},
		{"no child adapter to app root", "integration/newadapter", "c " + strconv.Quote(cg), "func dispatch(){ c.Start() }", true},
		{"adapter may reuse runtime", "integration/newadapter", strconv.Quote(ei), "func bind(){ einoruntime.New() }", false},
		{"old proposal root only", "agent", strconv.Quote(module + "product/review/proposal"), "", false},
		{"no copied exception", "agent/next", strconv.Quote(module + "product/review/proposal"), "", true},
		{"no domain import", "agent", strconv.Quote(module + "product/research"), "", true},
		{"no provider import", "agent/next", strconv.Quote(module + "integration/aicapability/einomodel"), "", true},
		{"tool port", "agent/next", strconv.Quote(module + "commercetool"), "", false},
		{"domain owns a new tool", "product/catalog/tools/newread", strconv.Quote(module + "commercetool"), "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, filepath.FromSlash(tc.pkg))
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "moved.go"), []byte("package fixture\nimport "+tc.imp+"\n"+tc.body), 0644); err != nil {
				t.Fatal(err)
			}
			issues, err := commerceBoundaries(root)
			if (err != nil || len(issues) > 0) != tc.reject {
				t.Fatalf("reject=%v: err=%v issues=%v", tc.reject, err, issues)
			}
		})
	}
}
