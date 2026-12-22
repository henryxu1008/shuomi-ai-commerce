package tests

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func copyFullComposeTestFiles(t *testing.T, root string) {
	t.Helper()
	// Do not enumerate a real deployment directory: it may have a private image
	// selection, credentials and env files unrelated to this test.
	source := filepath.Join("..", "deployments/docker")
	for _, name := range []string{".env.example", "account/base.yaml", "compose.yaml", "ingress/docker-compose.public-trial.yml", "ingress/traefik-public-trial.yml", "integrations/docker-compose.sms.yml", "integrations/docker-compose.verification.yml", "integrations/docker-compose.personal-verification.yml", "chatwoot/docker-compose.chatwoot.yml", "ingress/docker-compose.local-tls-crl.yml", "account/volumes.yml", "modules/module-wiring.yml", "start.sh", "verify-release-images.cjs"} {
		data, err := os.ReadFile(filepath.Join(source, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

// --env-file selects an isolated project; a colocated private daily .env must
// not even be parsed by nested includes. Only tracked templates are copied.
func TestFullComposeIncludesUseSelectedEnvOnly(t *testing.T) {
	if err := exec.Command("docker", "compose", "version").Run(); err != nil {
		t.Skip("Docker Compose required for offline rendering")
	}
	root, trialDir := filepath.Join(t.TempDir(), "docker"), t.TempDir()
	copyFullComposeTestFiles(t, root)
	for _, path := range []string{".env", "account/.env", "modules/.env"} {
		if err := os.WriteFile(filepath.Join(root, path), []byte("not a legal variable !=poison\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	const project = "account-include-trial-fixture"
	trial := filepath.Join(trialDir, "trial.env")
	if err := os.WriteFile(trial, []byte("COMPOSE_PROJECT_NAME="+project+"\nACCOUNT_IDENTITY_PORT=49443\nACCOUNT_APPLICATION_PORT=49444\nACCOUNT_MAIL_PORT=49425\nACCOUNT_TOOL_RELEASE_DIRECTORY=./fixture-release\n"), 0600); err != nil {
		t.Fatal(err)
	}
	env := []string{"DOCKER_HOST=tcp://127.0.0.1:1"}
	for _, v := range os.Environ() {
		key, _, _ := strings.Cut(strings.ToUpper(v), "=")
		if !strings.HasPrefix(key, "ACCOUNT_") && !strings.HasPrefix(key, "COMPOSE_") && (key == "DOCKER_CONFIG" || !strings.HasPrefix(key, "DOCKER_")) {
			env = append(env, v)
		}
	}
	for _, compose := range []string{"account/base.yaml", "compose.yaml"} {
		for _, disableDefault := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/disable-default-%v", compose, disableDefault), func(t *testing.T) {
				cmd := exec.Command("docker", "compose", "--env-file", trial, "-f", compose, "config", "--format", "json")
				cmd.Dir, cmd.Env = root, append([]string{}, env...)
				if disableDefault {
					cmd.Env = append(cmd.Env, "COMPOSE_DISABLE_ENV_FILE=1")
				}
				out, err := cmd.Output()
				if err != nil {
					t.Fatalf("independent trial env could not render %s: %v", compose, err)
				}
				var doc struct {
					Name     string
					Volumes  map[string]struct{ Name string }
					Services map[string]struct {
						Ports   []struct{ Published string }
						Volumes []struct {
							Type, Source, Target string
							ReadOnly             bool `json:"read_only"`
						}
						Build struct{ Context, Dockerfile string }
					}
				}
				if err := json.Unmarshal(out, &doc); err != nil {
					t.Fatal(err)
				}
				if doc.Name != project {
					t.Fatalf("wrong project: %s", doc.Name)
				}
				for _, vol := range []string{"bootstrap-state", "business-db", "identity-db"} {
					if doc.Volumes[vol].Name != project+"-"+vol {
						t.Fatalf("wrong private volume identity: %s", vol)
					}
				}
				ports := map[string]bool{}
				for _, p := range doc.Services["runtime-network"].Ports {
					ports[p.Published] = true
				}
				if len(ports) != 3 || !ports["49443"] || !ports["49444"] || !ports["49425"] {
					t.Fatalf("template overrode selected ports: %v", ports)
				}
				// Both the daily root and isolated base must resolve these exact
				// tracked host files, while preserving their in-container targets.
				type expectedMount struct{ service, target, relative string }
				mounts := []expectedMount{
					{"business-db", "/docker-entrypoint-initdb.d/10-business-databases.sh", "database/business-db-init.sh"},
					{"business-db", "/usr/local/lib/account-compose/commercial-database-name.sh", "database/commercial-database-name.sh"},
					{"tofu-init", "/terraform-source", "account/terraform"},
					{"tofu-init", "/usr/local/bin/account-tofu-init", "account/tofu-init.sh"},
					{"tofu-init", "/usr/local/lib/account-compose/deployment-origins.sh", "account/deployment-origins.sh"},
					{"schema-init", "/terraform-source", "database/referrals"},
				}
				if compose == "compose.yaml" {
					mounts = append(mounts, expectedMount{"traefik", "/etc/traefik/dynamic.yml", "ingress/traefik-data-services.yml"})
					for _, role := range []string{"knowledge", "qualification", "ecoservices"} {
						mounts = append(mounts, expectedMount{role + "-storage-init", "/init/private-storage-init.sh", "modules/private-storage-init.sh"})
					}
				} else {
					mounts = append(mounts, expectedMount{"traefik", "/etc/traefik/dynamic.yml", "ingress/traefik-account.yml"})
				}
				for _, want := range mounts {
					count := 0
					for _, got := range doc.Services[want.service].Volumes {
						if got.Target == want.target {
							count++
							if got.Type != "bind" || !got.ReadOnly || filepath.Clean(got.Source) != filepath.Join(root, want.relative) {
								t.Fatalf("%s: wrong host path or access for %s: %+v", want.service, want.target, got)
							}
						}
					}
					if count != 1 {
						t.Fatalf("%s: expected one mount for %s, got %d", want.service, want.target, count)
					}
					if _, err := os.Stat(filepath.Join("..", "deployments/docker", want.relative)); err != nil {
						t.Fatalf("%s: shipped source missing: %v", want.service, err)
					}
				}
				if compose == "compose.yaml" {
					for _, role := range []string{"knowledge", "qualification", "ecoservices"} {
						build := doc.Services[role+"-objects"].Build
						if filepath.Clean(build.Context) != filepath.Join(root, "knowledge") || build.Dockerfile != "Dockerfile.knowledge-storage" {
							t.Fatalf("%s: wrong private storage build source: %+v", role, build)
						}
					}
				}
			})
		}
	}
}

func TestFullComposeReleaseImageGate(t *testing.T) {
	for _, tool := range []string{"sh", "node", "docker"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip(tool + " required for offline release checks")
		}
	}
	if err := exec.Command("docker", "compose", "version").Run(); err != nil {
		t.Skip("Docker Compose required for rendering")
	}
	dockerPath, err := exec.LookPath("docker")
	if err != nil {
		t.Fatal(err)
	}
	root, bin := filepath.Join(t.TempDir(), "docker"), t.TempDir()
	copyFullComposeTestFiles(t, root)
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("RELEASE_REGISTRY=registry.example.test:5000\n"), 0600); err != nil {
		t.Fatal(err)
	}
	// Only config is ever sent to Docker. Even the expected lifecycle commands are recorded, never run.
	log := filepath.Join(root, "docker-actions")
	shim := "#!/bin/sh\nfor arg do\n case \"$arg\" in\n config) exec " + shellQuote(filepath.ToSlash(dockerPath)) + " \"$@\" ;;\n up|stop|ps) printf '%s\\n' \"$*\" >>" + shellQuote(filepath.ToSlash(log)) + "; exit 0 ;;\n esac\ndone\nexit 92\n"
	writeAccountComposeExecutable(t, filepath.Join(bin, "docker"), shim)
	env := append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "DOCKER_HOST=tcp://127.0.0.1:1", "COMPOSE_PROJECT_NAME=test-full-private-pins", "ACCOUNT_IDENTITY_PORT=39443", "ACCOUNT_APPLICATION_PORT=39444", "ACCOUNT_MAIL_PORT=39425", "ACCOUNT_TOOL_RELEASE_DIRECTORY="+root, `CHAT_ALLOWED_ORGANIZATION_IDS=["fixture-org"]`)
	run := func(args ...string) (string, error) {
		cmd := exec.Command("sh", append([]string{"./start.sh"}, args...)...)
		cmd.Dir = root
		cmd.Env = env
		b, e := cmd.CombinedOutput()
		return string(b), e
	}
	file := filepath.Join(root, "docker-compose.images.yml")
	write := func(data string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	buildRoles := func(flags ...string) []string {
		t.Helper()
		args := append(append([]string{}, flags...), "--", "config", "--format", "json")
		out, e := run(args...)
		if e != nil {
			t.Fatal(e, out)
		}
		var doc struct {
			Services map[string]struct{ Build json.RawMessage }
		}
		if err := json.Unmarshal([]byte(out), &doc); err != nil {
			t.Fatal(err)
		}
		var roles []string
		for k, svc := range doc.Services {
			if len(svc.Build) > 0 {
				roles = append(roles, k)
			}
		}
		sort.Strings(roles)
		return roles
	}
	base, all := buildRoles(), buildRoles("--store-observations")
	if len(base) < 2 || len(all) <= len(base) {
		t.Fatal("expected distinct selected build graphs")
	}
	pins := func(roles []string) string {
		var s strings.Builder
		s.WriteString("services:\n")
		for i, role := range roles {
			image := "${RELEASE_REGISTRY}/shuomi/" + role + ":release-1"
			if i == 0 {
				image = "fixture.invalid/shuomi/" + role + "@sha256:" + strings.Repeat("a", 64)
			}
			fmt.Fprintf(&s, "  %s: {image: \"%s\", pull_policy: never}\n", role, image)
		}
		return s.String()
	}
	basePins := pins(base)
	invalid := []struct{ name, contents, action string }{
		{"empty", "services: {}\n", "check"},
		{"empty-file", "", "start"},
		{"bad-digest", strings.Replace(basePins, "@sha256:"+strings.Repeat("a", 64), "@sha256:abc123", 1), "start"},
		{"partial", pins(base[:1]), "start"},
		{"partial-stop", pins(base[:1]), "stop"},
		{"partial-status", pins(base[:1]), "status"},
		{"unversioned", strings.Replace(basePins, ":release-1", "", 1), "start"},
		{"inferred-latest", strings.Replace(basePins, ":release-1", ":latest", 1), "start"},
		{"default-local-name", strings.Replace(basePins, "${RELEASE_REGISTRY}/shuomi/"+base[1]+":release-1", "test-full-private-pins-"+base[1], 1), "start"},
		{"invalid-reference", strings.Replace(basePins, "${RELEASE_REGISTRY}/shuomi/"+base[1]+":release-1", "DO NOT PRINT PRIVATE VALUE", 1), "start"},
		{"changed-command", strings.Replace(basePins, "pull_policy: never", "pull_policy: never, command: [unexpected]", 1), "start"},
		{"extra-role", basePins + "  unexpected-service: {image: example.invalid/custom:v1}\n", "start"},
		{"force-build", strings.Replace(basePins, "pull_policy: never", "pull_policy: build", 1), "start"},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			write(tc.contents)
			out, e := run(tc.action)
			if e == nil || !strings.Contains(out, "Release check failed") || strings.Contains(out, "DO NOT PRINT PRIVATE VALUE") {
				t.Fatalf("invalid release accepted or private reference disclosed: %v %s", e, out)
			}
			if _, err := os.Stat(log); !os.IsNotExist(err) {
				t.Fatal("attempted Docker lifecycle operation with an invalid release")
			}
		})
	}
	write(basePins)
	if out, e := run("--sms-volume", "check"); e != nil {
		t.Fatalf("release must be checked against the same SMS-volume graph as startup: %v %s", e, out)
	}
	if out, e := run("--store-observations", "start"); e == nil || !strings.Contains(out, "Missing release image") {
		t.Fatalf("opt-in accepted a core-only release: %v %s", e, out)
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Fatal("attempted opt-in operation without its pins")
	}
	for _, action := range []string{"check", "start", "status", "stop"} {
		if out, e := run(action); e != nil {
			t.Fatalf("complete release %s: %v %s", action, e, out)
		}
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 3 || !strings.HasSuffix(lines[0], " up -d --no-build --wait") || !strings.HasSuffix(lines[1], " ps --all") || !strings.HasSuffix(lines[2], " stop") {
		t.Fatalf("unexpected lifecycle commands: %s", data)
	}
	write(pins(all))
	if out, e := run("--store-observations", "check"); e != nil {
		t.Fatalf("full opt-in valid selection: %v %s", e, out)
	}
}

func TestFullComposePrivateImageSelectionIgnoredExactly(t *testing.T) {
	const dir = "deployments/docker/"
	const name = "docker-compose.images.yml"
	for _, tc := range []struct {
		path    string
		ignored bool
	}{{dir + name, true}, {dir + "account-compose/" + name, true}, {dir + "docker-compose.images.example.yml", false}, {"examples/" + name, false}} {
		e := exec.Command("git", "-C", "..", "check-ignore", "--no-index", "--quiet", "--", tc.path).Run()
		if (e == nil) != tc.ignored {
			t.Fatalf("git ignore %s: %v", tc.path, e)
		}
		if e != nil {
			ee, ok := e.(*exec.ExitError)
			if !ok || ee.ExitCode() != 1 {
				t.Fatalf("unexpected git check-ignore error: %v", e)
			}
		}
	}
	for _, tc := range []struct{ file, rule string }{{".dockerignore", dir + name}, {dir + ".dockerignore", name}} {
		data, e := os.ReadFile(filepath.Join("..", tc.file))
		if e != nil {
			t.Fatal(e)
		}
		count := 0
		for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
			if line == tc.rule {
				count++
			}
			if strings.Contains(line, "docker-compose.images") && strings.ContainsAny(line, "*?[") {
				t.Fatalf("overbroad private-image rule in %s", tc.file)
			}
		}
		if count != 1 {
			t.Fatalf("want one exact image selection exclusion in %s", tc.file)
		}
	}
}
