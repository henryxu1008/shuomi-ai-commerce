package tests

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConcreteImportsStayWithinCurrentOwnerAllowlist(t *testing.T) {
	targets := []string{
		"github.com/henryxu1008/shuomi-ai-commerce/internal/core/logger",
		"github.com/henryxu1008/shuomi-ai-commerce/internal/runtimeinfra/logging",
		"github.com/henryxu1008/shuomi-ai-commerce/internal/runtimeinfra/database",
		"github.com/henryxu1008/shuomi-ai-commerce/internal/runtimeinfra/redis",
		"github.com/henryxu1008/shuomi-ai-commerce/internal/runtimeinfra/queue/rabbitmq",
		"github.com/henryxu1008/shuomi-ai-commerce/internal/runtimeinfra/workerpool",
		"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/openai",
		"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/geminiimage",
		"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/grsai",
		"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/s3",
		"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/httpimage",
	}
	importersByTarget := directInternalImporterMap(t, targets)
	// These are the same current owner exceptions previously recorded in the
	// runtime consumer document. New dependencies still require explicit review.
	allowed := map[string]map[string]bool{
		"github.com/henryxu1008/shuomi-ai-commerce/internal/runtimeinfra/logging":      {"github.com/henryxu1008/shuomi-ai-commerce/internal/core/config": true, "github.com/henryxu1008/shuomi-ai-commerce/internal/pkg/appenv": true},
		"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/httpimage": {"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent": true},
	}
	for _, target := range targets {
		expected := map[string]bool{}
		for _, importer := range importersByTarget[target] {
			if !isPhase2IntentionalConcreteWiring(importer) {
				expected[importer] = true
			}
		}
		for importer := range expected {
			if !allowed[target][importer] {
				t.Errorf("unapproved concrete import %s -> %s", importer, target)
			}
		}
		for importer := range allowed[target] {
			if !expected[importer] {
				t.Errorf("stale concrete import allowance %s -> %s", importer, target)
			}
		}
	}
}

func normalizedArchitectureDocReferences(t *testing.T, content string) []string {
	t.Helper()

	referencePattern := regexp.MustCompile("`([^`]+\\.md)`")
	matches := referencePattern.FindAllStringSubmatch(content, -1)
	if len(matches) == 0 {
		t.Fatalf("markdown content must include at least one doc reference")
	}

	references := make([]string, 0, len(matches))
	for _, match := range matches {
		reference := match[1]
		if !strings.HasPrefix(reference, "docs/") {
			reference = "docs/architecture/" + reference
		}
		references = append(references, reference)
	}
	return references
}

func TestArchitectureReviewChecklistReferencesExistingDocuments(t *testing.T) {
	checklistPath := filepath.Join("..", "docs", "architecture", "architecture-review-checklist.md")
	checklistContent, err := os.ReadFile(checklistPath)
	require.NoError(t, err)
	assertMarkdownReferencesExistingDocuments(t, checklistPath, string(checklistContent))
}

func TestArchitectureReadmeReferencesExistingDocuments(t *testing.T) {
	readmePath := filepath.Join("..", "docs", "architecture", "README.md")
	readmeContent, err := os.ReadFile(readmePath)
	if err != nil {
		t.Fatalf("read %s: %v", readmePath, err)
	}

	assertMarkdownReferencesExistingDocuments(t, readmePath, string(readmeContent))
}

func assertMarkdownReferencesExistingDocuments(t *testing.T, sourcePath string, markdownContent string) {
	t.Helper()

	for _, reference := range normalizedArchitectureDocReferences(t, markdownContent) {
		name := filepath.Base(reference)
		if strings.Contains(name, "*") {
			continue
		}

		targetPath := filepath.Join("..", filepath.FromSlash(reference))
		if _, err := os.Stat(targetPath); err != nil {
			t.Errorf("%s references %s, but it must resolve to an existing repository document: %v", sourcePath, reference, err)
		}
	}
}

func isPhase2IntentionalConcreteWiring(importer string) bool {
	for _, prefix := range []string{
		"github.com/henryxu1008/shuomi-ai-commerce/internal/app",
		"github.com/henryxu1008/shuomi-ai-commerce/internal/runtimeinfra",
		"github.com/henryxu1008/shuomi-ai-commerce/internal/integration",
	} {
		if importMatchesPrefix(importer, prefix) {
			return true
		}
	}
	return false
}

type directInternalImports struct {
	importer string
	imports  []string
}

func listDirectInternalImports(t *testing.T) []directInternalImports {
	t.Helper()
	cmd := exec.Command("go", "list", "-f", `{{.ImportPath}}|{{join .Imports ","}}`, "./internal/...")
	cmd.Dir = ".."
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list internal importers: %v\n%s", err, stderr.String())
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	result := make([]directInternalImports, 0, len(lines))
	for _, line := range lines {
		importer, imports, ok := strings.Cut(strings.TrimSpace(line), "|")
		if ok {
			result = append(result, directInternalImports{importer: importer, imports: strings.Split(imports, ",")})
		}
	}
	return result
}

func directInternalImporterMap(t *testing.T, targets []string) map[string][]string {
	t.Helper()
	result := make(map[string][]string, len(targets))
	for _, pkg := range listDirectInternalImports(t) {
		for _, target := range targets {
			for _, imported := range pkg.imports {
				if imported == target || strings.HasPrefix(imported, target+"/") {
					result[target] = append(result[target], pkg.importer)
					break
				}
			}
		}
	}
	return result
}
