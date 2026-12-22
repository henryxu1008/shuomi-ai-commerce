package setup

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/setupcontrol"
	"github.com/stretchr/testify/require"
)

// Only Compose config reaches the actual CLI, pointed at an unavailable engine.
type freshComposeFixtureRunner struct {
	t       *testing.T
	args    []string
	renders int
}

func renderFixtureConfig(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Dir = dir
	cmd.Env = append(dockerEnvironment(), "DOCKER_HOST=tcp://127.0.0.1:1")
	return cmd.Output()
}

func (r *freshComposeFixtureRunner) Run(ctx context.Context, dir string, args []string) ([]byte, error) {
	switch args[0] {
	case "ps", "volume", "network":
		return nil, nil // empty synthetic host, no engine access
	case "info":
		return []byte("synthetic-engine"), nil
	case "compose":
		require.Equal(r.t, r.args, args) // only this exact config command may reach the CLI
		r.renders++
		out, err := renderFixtureConfig(ctx, dir, args...)
		if ee, ok := err.(*exec.ExitError); ok {
			r.t.Logf("synthetic Compose stderr: %s", ee.Stderr)
		}
		return out, err
	default:
		r.t.Fatalf("unexpected host operation: %s", args[0])
		return nil, setupcontrol.ErrUnavailable
	}
}

func fixturePorts(t *testing.T) [3]int {
	t.Helper()
	var ports [3]int
	for i := range ports {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		require.NoError(t, err)
		ports[i] = listener.Addr().(*net.TCPAddr).Port
		defer listener.Close()
	}
	return ports
}

func TestPrepareFreshUsesCurrentManifestsWithoutEngineOrDailySettings(t *testing.T) {
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("Docker Compose CLI required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	if _, err := renderFixtureConfig(ctx, t.TempDir(), "compose", "version"); err != nil {
		t.Skip("Docker Compose plugin unavailable")
	}
	// A shell from another installation must not select its project or opt-ins.
	t.Setenv("COMPOSE_PROJECT_NAME", "unrelated-project")
	t.Setenv("COMPOSE_PROFILES", "store-observations")
	t.Setenv("ACCOUNT_CAPACITY_INPUT", "store-observations")
	t.Setenv("ACCOUNT_CHAT_SELECTED", "1")
	t.Setenv("CHAT_ALLOWED_ORGANIZATION_IDS", "unrelated-organization")
	source := t.TempDir()
	release := Release{SourceCommit: strings.Repeat("a", 40), BackendImage: "sha256:" + strings.Repeat("b", 64), UIImage: "sha256:" + strings.Repeat("c", 64)}
	dockerDir := filepath.Join(source, "deployments", "docker")
	// Copy public inputs only; never access an actual private .env.
	for _, file := range []string{".env.example", "compose.yaml", "account/base.yaml", "account/volumes.yml", "modules/module-wiring.yml"} {
		relative := filepath.Join("deployments", "docker", filepath.FromSlash(file))
		raw, err := os.ReadFile(filepath.Join("..", "..", "..", "..", relative))
		require.NoError(t, err)
		target := filepath.Join(source, relative)
		require.NoError(t, os.MkdirAll(filepath.Dir(target), 0700))
		require.NoError(t, os.WriteFile(target, raw, 0600))
	}
	daily := []byte("COMPOSE_PROJECT_NAME=unrelated-daily\nACCOUNT_CHAT_SELECTED=1\nACCOUNT_CAPACITY_INPUT=chat\n")
	for _, file := range []string{".env", "account/.env"} {
		require.NoError(t, os.WriteFile(filepath.Join(dockerDir, file), daily, 0600))
	}
	for _, profile := range []string{"base", "unified"} {
		t.Run(profile, func(t *testing.T) {
			ports := fixturePorts(t)
			dir := t.TempDir()
			r := setupcontrol.Request{Mode: "fresh", Profile: profile, Project: "fresh-fixture-" + profile, ApplicationPort: ports[0], IdentityPort: ports[1], MailPort: ports[2]}
			file := filepath.Join(dockerDir, "account", "base.yaml")
			build := []string{"bootstrap", "schema-init"}
			if profile == "unified" {
				file = filepath.Join(dockerDir, "compose.yaml")
				build = append(build, "knowledge-objects", "knowledge-storage-init", "native-modules-init", "qualification-objects", "qualification-storage-init", "ecoservices-init", "ecoservices-objects", "ecoservices-storage-init", "storage-capacity-init")
				r.ToolReleaseDirectory = t.TempDir()
				plugin := []byte("synthetic plugin content")
				require.NoError(t, os.WriteFile(filepath.Join(r.ToolReleaseDirectory, "shuomi-product-capture.zip"), plugin, 0600))
				require.NoError(t, os.WriteFile(filepath.Join(r.ToolReleaseDirectory, "release.json"), marshal(map[string]any{
					"schemaVersion": 1, "captureAppUrl": "https://localhost:" + strconv.Itoa(r.ApplicationPort) + "/capture/1688",
					"sha256": hash(plugin), "filename": "shuomi-product-capture.zip",
				}), 0600))
			}
			runner := &freshComposeFixtureRunner{t: t, args: []string{"compose", "--env-file", filepath.Join(dir, "install.env"), "-p", r.Project, "-f", file, "config", "--format", "json"}}
			driver := Driver{source: source, release: release, runner: runner}
			prepared, err := driver.prepareFresh(ctx, r, dir)
			require.NoError(t, err)
			require.Equal(t, 1, runner.renders)
			n, err := loadNative(prepared)
			require.NoError(t, err)
			require.Equal(t, filepath.Join(dir, "compose.json"), n.ComposeFile)
			doc, err := readPlanDocument(n)
			require.NoError(t, err)
			require.Equal(t, r.Project, doc["name"])
			services := doc["services"].(map[string]any)
			app := services["current-application"].(map[string]any)
			ui := services["listingkit-ui"].(map[string]any)
			require.Equal(t, release.BackendImage, app["image"])
			require.Equal(t, release.UIImage, ui["image"])
			require.NotContains(t, app, "build")
			require.NotContains(t, ui, "build")
			require.ElementsMatch(t, build, n.BuildServices)
			for _, role := range []string{"chat-init", "acquisition-plans-init", "browser-collector", "store-observations-init", "acceptance-fixture"} {
				require.NotContains(t, n.RequiredServices, role)
			}
			env := ui["environment"].(map[string]any)
			for _, flag := range []string{"LISTINGKIT_ACQUISITION_PLANS_ENABLED", "LISTINGKIT_CHAT_ENABLED", "CHATWOOT_ORIGIN"} {
				require.NotContains(t, env, flag)
			}
			require.NotContains(t, string(marshal(doc)), "unrelated-")
			if profile == "unified" {
				require.Equal(t, "true", env["LISTINGKIT_KNOWLEDGE_ENABLED"])
				require.Equal(t, "true", env["LISTINGKIT_ECOSERVICES_ENABLED"])
			} else {
				require.NotContains(t, env, "LISTINGKIT_KNOWLEDGE_ENABLED")
			}
		})
	}
}
