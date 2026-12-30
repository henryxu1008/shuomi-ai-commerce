package tests

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// maintainedOperationalCommands is shared by classification, documentation and owner guards.
func maintainedOperationalCommands() map[string]struct{} {
	return map[string]struct{}{
		"retained-model-guard":                {},
		"retained-entry":                      {},
		"listingkit-setup":                    {},
		"supply-asset-init":                   {},
		"account-acceptance-fixture":          {},
		"account-audit-ledger-schema-init":    {},
		"agent-configuration-schema-init":     {},
		"agent-customization-schema-init":     {},
		"ai-workbench-schema-init":            {},
		"ai-workbench-retained-prepare":       {},
		"market-research-schema-init":         {},
		"project-center-schema-init":          {},
		"report-center-schema-init":           {},
		"1688-batch-import":                   {},
		"commercial-owner-schema-migrate":     {},
		"ecoservices-schema-init":             {},
		"knowledge-schema-init":               {},
		"notification-center-schema-init":     {},
		"browser-kernel-schema-init":          {},
		"issue36-local-trial-init":            {},
		"image-agent-schema-init":             {},
		"product-agent-credential-provision":  {},
		"product-agent-runtime-prepare":       {},
		"local-ai-trial-grant":                {},
		"model-invocation-recovery":           {},
		"product-acquisition-init":            {},
		"store-center-schema-init":            {},
		"source-account-registry-schema-init": {},
		"organization-membership-schema-init": {},
		"referral-schema-init":                {},
	}
}

func TestCmdContainsOnlyOfficialEntrypoints(t *testing.T) {
	productRuntimeCommands := map[string]struct{}{
		"1688-public-browser-collector": {},
		"current-application":           {},
		"image-agent-temporal-worker":   {},
	}
	operationalCommands := maintainedOperationalCommands()
	trackedCommands := map[string]struct{}{}
	for _, line := range trackedFiles(t, "cmd") {
		parts := strings.Split(filepath.ToSlash(line), "/")
		if len(parts) < 2 || parts[0] != "cmd" {
			continue
		}
		name := parts[1]
		trackedCommands[name] = struct{}{}
		_, productRuntime := productRuntimeCommands[name]
		_, operational := operationalCommands[name]
		if productRuntime == operational {
			t.Errorf("cmd/%s must belong to exactly one maintained command category; put one-off debug programs under hack/debug or long-lived developer tools under tools", name)
		}
	}
	for command := range productRuntimeCommands {
		if _, tracked := trackedCommands[command]; !tracked {
			t.Errorf("maintained command %s has no tracked cmd directory", command)
		}
	}
	for command := range operationalCommands {
		if _, tracked := trackedCommands[command]; !tracked {
			t.Errorf("maintained command %s has no tracked cmd directory", command)
		}
	}
}

func TestOperationalCommandsHaveDeploymentBuildOrScriptOwner(t *testing.T) {
	operationalCommands := maintainedOperationalCommands()
	ownerRoots := []string{".github", "deployments", "scripts"}
	repoRootBytes, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Fatal(err)
	}
	repoRoot := strings.TrimSpace(string(repoRootBytes))

	for command := range operationalCommands {
		owned := false
		for _, ownerRoot := range ownerRoots {
			for _, file := range trackedFiles(t, ownerRoot) {
				// A Pester assertion about a script is not that command's operational owner.
				if strings.HasSuffix(strings.ToLower(file), ".tests.ps1") {
					continue
				}
				contents, err := os.ReadFile(filepath.Join(repoRoot, filepath.FromSlash(file)))
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(contents), command) {
					owned = true
					break
				}
			}
			if owned {
				break
			}
		}
		if !owned {
			t.Errorf("cmd/%s is an operational command without a tracked .github, deployments, or scripts owner reference", command)
		}
	}
}

func TestTrackedLocalArtifactsStayOutOfProductionEntrypoints(t *testing.T) {
	assertNoTrackedLocalArtifacts(t, "cmd")
}

func TestTrackedFilesResolvesFromPackageDirectory(t *testing.T) {
	t.Parallel()

	files := trackedFiles(t, "cmd")
	if len(files) == 0 {
		t.Fatal("expected tracked cmd files when the test process runs from the tests package directory")
	}
	if !slices.Contains(files, "cmd/current-application/main.go") {
		t.Fatalf("tracked cmd files do not contain current-application: %v", files)
	}
}

func TestProductionEntrypointsContainNoLocalArtifacts(t *testing.T) {
	assertNoLocalArtifactPaths(t, filepath.Join("..", "cmd"))
}

func TestHackContainsOnlyManagedSupportAreas(t *testing.T) {
	allowed := map[string]struct{}{
		"debug": {},
		"k8s":   {},
	}

	for _, line := range trackedFiles(t, "hack") {
		parts := strings.Split(filepath.ToSlash(line), "/")
		if len(parts) < 2 || parts[0] != "hack" {
			continue
		}
		name := parts[1]
		if _, ok := allowed[name]; !ok {
			t.Errorf("hack/%s is not a managed support area; put debug experiments under hack/debug or promote long-lived tools to tools", name)
		}
	}
}

func TestHackSupportAreasContainNoLocalArtifacts(t *testing.T) {
	assertNoLocalArtifactPaths(t, filepath.Join("..", "hack"))
}

func TestTrackedLocalArtifactsStayOutOfTools(t *testing.T) {
	assertNoTrackedLocalArtifacts(t, "tools")
}

func TestToolsContainNoLocalArtifacts(t *testing.T) {
	assertNoLocalArtifactPaths(t, filepath.Join("..", "tools"))
}

func TestInternalPackagesContainNoLocalArtifacts(t *testing.T) {
	assertNoLocalArtifactPaths(t, filepath.Join("..", "internal"))
}

func TestSDSLoginRuntimeStateStaysOutOfInternalPackages(t *testing.T) {
	path := filepath.Join("..", "internal", "sdslogin", "data")
	if _, err := os.Stat(path); err == nil {
		t.Fatalf("%s is SDS login runtime state; keep browser/auth state under .local or another ignored runtime directory outside internal packages", path)
	} else if !os.IsNotExist(err) {
		t.Fatalf("stat %s: %v", path, err)
	}
}

func TestHistoricalTemuFormattingFacadeStaysRetired(t *testing.T) {
	if files := trackedFiles(t, "internal/temu/format"); len(files) > 0 {
		t.Fatalf("internal/temu/format is a retired compatibility facade; use the current explicit-value TEMU goods/rules owners: %v", files)
	}
}

// Keep the renamed runtime infrastructure distinct from marketplace and business
// permissions. Do not reintroduce the former root or ownerless placeholders.
func TestRuntimeInfrastructureRetiredPathsStayRetired(t *testing.T) {
	for _, retired := range []string{
		"internal/platform",
		"internal/runtimeinfra/authz",
		"internal/runtimeinfra/metrics",
		"internal/runtimeinfra/objectstore",
	} {
		if files := trackedFiles(t, retired); len(files) > 0 {
			t.Errorf("%s is a retired or ownerless path; use the actual runtime, authorization or integration owner: %v", retired, files)
		}
	}
}

func TestImageContractAndOwnerlessAdapterPathsStayRetired(t *testing.T) {
	for _, retired := range []string{
		"internal/ai",
		"internal/marketplace/shein/api",
		"internal/marketplace/temu/api",
		"internal/marketplace/temu/workspace",
		"internal/marketplace/walmart/api",
		"internal/marketplace/walmart/model",
		"internal/marketplace/walmart/publishing",
		"internal/marketplace/walmart/workspace",
		"internal/integration/playwright",
	} {
		if files := trackedFiles(t, retired); len(files) > 0 {
			t.Errorf("%s is a retired ambiguous or ownerless path; use the existing image contract, marketplace or integration owner: %v", retired, files)
		}
	}
}

func TestStoreCenterRaceEntrypointsStayOwnerScoped(t *testing.T) {
	if files := trackedFiles(t, "internal/listingadmin"); len(files) > 0 {
		t.Errorf("retired listingadmin root returned: %v", files)
	}
	const testPath = "internal/storecenter/racetest/current_store_concurrency_test.go"
	if _, err := os.Stat(filepath.Join("..", filepath.FromSlash(testPath))); err != nil {
		t.Errorf("retained StoreCenter receipt concurrency test is missing: %s: %v", testPath, err)
	}
	for _, relative := range []string{"Makefile", "scripts/test-fast.ps1"} {
		content, err := os.ReadFile(filepath.Join("..", filepath.FromSlash(relative)))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(content), "./internal/storecenter/racetest") || strings.Contains(string(content), "./internal/listingadmin") {
			t.Errorf("%s must use the dedicated StoreCenter race test package, not the retired numeric owner", relative)
		}
	}
}

func TestLocalArtifactPathDetectionCoversLocalRuntimeDirectories(t *testing.T) {
	if !containsLocalArtifactPathPart(filepath.Join("internal", "sdslogin", ".local", "auth_state.json")) {
		t.Fatal("expected .local runtime directory to be detected as a local artifact path")
	}
}

func TestLocalArtifactPathsInspectIgnoredFilesystemEntries(t *testing.T) {
	repoRoot := t.TempDir()
	artifactDir := filepath.Join(repoRoot, "internal", "example", "tmp", "logs")
	if err := os.MkdirAll(artifactDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(artifactDir, "app.log"), []byte("test"), 0o644); err != nil {
		t.Fatal(err)
	}

	paths, err := localArtifactPaths(repoRoot, "internal")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"internal/example/tmp"}
	if !slices.Equal(paths, want) {
		t.Fatalf("localArtifactPaths() = %v, want %v", paths, want)
	}
}

func trackedFiles(t *testing.T, pathspec string) []string {
	t.Helper()

	repoRootBytes, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Fatal(err)
	}
	repoRoot := strings.TrimSpace(string(repoRootBytes))
	cmd := exec.Command("git", "-C", repoRoot, "ls-files", "--", filepath.ToSlash(pathspec))
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	trimmed := strings.TrimSpace(string(out))
	if trimmed == "" {
		return nil
	}
	return strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n")
}

func assertNoTrackedLocalArtifacts(t *testing.T, pathspec string) {
	t.Helper()

	for _, line := range trackedFiles(t, pathspec) {
		if containsLocalArtifactPathPart(line) {
			t.Errorf("%s is a tracked local artifact path under %s; keep runtime files under .local instead", line, pathspec)
		}
	}
}

func assertNoLocalArtifactPaths(t *testing.T, pathspec string) {
	t.Helper()

	repoRootBytes, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Fatal(err)
	}
	repoRoot := strings.TrimSpace(string(repoRootBytes))
	paths, err := localArtifactPaths(repoRoot, pathspec)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		t.Errorf("%s is a local artifact path under %s; keep runtime files under .local instead", path, pathspec)
	}
}

func localArtifactPaths(repoRoot, pathspec string) ([]string, error) {
	root := filepath.Join(repoRoot, filepath.FromSlash(normalizeRepoRelativePath(pathspec)))
	if _, err := os.Stat(root); os.IsNotExist(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}

	var paths []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == root {
			return nil
		}
		relative, err := filepath.Rel(repoRoot, path)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		if !containsLocalArtifactPathPart(relative) {
			return nil
		}
		paths = append(paths, relative)
		if entry.IsDir() {
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	return paths, nil
}

func normalizeRepoRelativePath(path string) string {
	normalized := filepath.ToSlash(filepath.Clean(path))
	for strings.HasPrefix(normalized, "../") {
		normalized = strings.TrimPrefix(normalized, "../")
	}
	if normalized == "." {
		return ""
	}
	return normalized
}

func containsLocalArtifactPathPart(path string) bool {
	parts := strings.Split(filepath.ToSlash(path), "/")
	for _, part := range parts {
		if strings.HasPrefix(part, "__debug_bin") {
			return true
		}
		if strings.HasSuffix(strings.ToLower(part), ".exe") {
			return true
		}
		switch part {
		case ".local", "logs", "tmp", "bin", "dev-logs", "playwright-cli", "node_modules", "result":
			return true
		}
	}
	return false
}
