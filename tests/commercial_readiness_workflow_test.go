package tests

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommercialReadinessWorkflowCollectsPinnedReleaseEvidence(t *testing.T) {
	path := filepath.Join("..", ".github", "workflows", "commercial-readiness.yml")
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read commercial-readiness workflow: %v", err)
	}

	workflow := string(content)
	packageContent, err := os.ReadFile(filepath.Join("..", "web", "listingkit-ui", "package.json"))
	if err != nil {
		t.Fatalf("read frontend package manifest: %v", err)
	}
	var packageManifest struct {
		PackageManager string `json:"packageManager"`
	}
	if err := json.Unmarshal(packageContent, &packageManifest); err != nil {
		t.Fatalf("parse frontend package manifest: %v", err)
	}
	packageManager, _, found := strings.Cut(packageManifest.PackageManager, "@")
	if !found || packageManager == "" {
		t.Fatalf("frontend packageManager must pin a package manager and version, got %q", packageManifest.PackageManager)
	}

	var installCommand, lockfile string
	scriptCommand := func(script string) string { return packageManager + " " + script }
	switch packageManager {
	case "pnpm":
		installCommand = "pnpm install --frozen-lockfile"
		lockfile = "pnpm-lock.yaml"
	case "npm":
		installCommand = "npm ci"
		lockfile = "package-lock.json"
		scriptCommand = func(script string) string {
			if script == "test" {
				return "npm test"
			}
			return "npm run " + script
		}
	default:
		t.Fatalf("commercial-readiness workflow policy does not support package manager %q", packageManager)
	}

	for _, required := range []string{
		"workflow_dispatch:",
		"commit_sha:",
		"^[0-9a-fA-F]{40}$",
		"ref: ${{ inputs.commit_sha }}",
		"go test ./... -count=1",
		"id: race_tests",
		"set -o pipefail",
		"tee evidence/listingadmin-race.log",
		"go test -race ./internal/listingadmin -count=1",
		"make build-all",
		"cache: " + packageManager,
		"cache-dependency-path: web/listingkit-ui/" + lockfile,
		installCommand,
		scriptCommand("lint"),
		scriptCommand("typecheck"),
		scriptCommand("test"),
		scriptCommand("build"),
		"deployments/docker/Dockerfile.product-listing-api",
		"deployments/docker/Dockerfile.listingkit-ui",
		"docker compose --env-file deployments/docker/account-compose/.env.example -f deployments/docker/account-compose/docker-compose.yml config --quiet",
		"actions/upload-artifact@v4",
		"if: ${{ always() }}",
	} {
		if !strings.Contains(workflow, required) {
			t.Errorf("commercial-readiness workflow must contain %q", required)
		}
	}

	if strings.Contains(workflow, "continue-on-error: true") {
		t.Fatal("commercial-readiness workflow must not hide failed validation steps")
	}
	for _, retired := range []string{
		"needs.manifests", "setup-kustomize", "K8S_OVERLAY_PATH",
		"./internal/app/runtime/listingcontrol", "evidence/listingcontrol-race.log",
		"TestConcurrentClaimForDispatchOnlyOneWorkerWins",
		"TestConcurrentRollbackDispatchOnlyOriginalQueuedClaimIsRestoredOnce",
		"TestConcurrentRecoveryOnlyUpdatesStillEligibleRowsOnce",
	} {
		if strings.Contains(workflow, retired) {
			t.Errorf("commercial-readiness workflow must not reference retired runtime evidence %q", retired)
		}
	}
}

func TestListingKitReleaseImageRetainsNormalSchemaCLI(t *testing.T) {
	dockerfilePath := filepath.Join("..", "deployments", "docker", "Dockerfile.product-listing-api")
	dockerfile, err := os.ReadFile(dockerfilePath)
	if err != nil {
		t.Fatalf("read product-listing API Dockerfile: %v", err)
	}
	for _, required := range []string{
		"cmd/image-agent-schema-init/",
		"/out/image-agent-schema-init",
		"/app/image-agent-schema-init",
	} {
		if !strings.Contains(string(dockerfile), required) {
			t.Errorf("product-listing API image must contain %q", required)
		}
	}

}

func TestListingKitProductListingAPIImageCarriesV3NewStartsContract(t *testing.T) {
	t.Parallel()

	content, err := os.ReadFile(filepath.Join("..", "deployments", "docker", "Dockerfile.product-listing-api"))
	if err != nil {
		t.Fatal(err)
	}
	const label = `org.opencontainers.image.listingkit.image-agent-routing="image-agent-v3-new-starts-v1"`
	if !strings.Contains(string(content), label) {
		t.Fatalf("product-listing API image must carry immutable v3 new-start routing label %q", label)
	}
}

func TestSheinWorkerUsesOnlyFreshPrivateFileInputs(t *testing.T) {
	for _, relative := range []string{
		"deployments/kubernetes/listingkit-workbench/base/shein-login-worker-deployment.yaml",
		"deployments/docker/Dockerfile.shein-login-worker", ".github/workflows/shein-login-worker-deploy.yml",
	} {
		if _, err := os.Stat(filepath.Join("..", filepath.FromSlash(relative))); !os.IsNotExist(err) {
			t.Fatalf("retired standalone worker deployment remains: %s: %v", relative, err)
		}
	}
}
