package tests

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestEcoservicesRetainedInstallerRequiresOriginalManifestsAndPrivateKeys(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX installer execution")
	}
	for _, variant := range []string{"retained", "changed source", "changed runtime", "missing root", "missing access key", "missing runtime key"} {
		t.Run(variant, func(t *testing.T) {
			root := t.TempDir()
			for _, dir := range []string{"base", "state", "runtime", "object-root", "object-runtime", "bin"} {
				if err := os.Mkdir(filepath.Join(root, dir), 0700); err != nil {
					t.Fatal(err)
				}
			}
			base := []byte(`{"productCollections":true,"dataServices":{}}`)
			manifest := []byte(`{"ecoservices":{"enabled":true,"nonPaymentOnly":true}}`)
			files := map[string][]byte{
				"base/current-application.json": base, "runtime/current-application.json": manifest,
				"state/.complete":               []byte("ecoservices-qualification-v1"),
				"state/source-manifest.sha256":  []byte(fmt.Sprintf("%x", sha256.Sum256(base))),
				"state/runtime-manifest.sha256": []byte(fmt.Sprintf("%x", sha256.Sum256(manifest))),
				"object-root/root-password":     []byte("fixture"), "object-runtime/access-key": []byte("fixture"), "object-runtime/secret-key": []byte("fixture"),
			}
			switch variant {
			case "changed source":
				files["base/current-application.json"] = []byte(`{"changed":true}`)
			case "changed runtime":
				files["runtime/current-application.json"] = []byte(`{"changed":true}`)
			case "missing root":
				delete(files, "object-root/root-password")
			case "missing access key":
				delete(files, "object-runtime/access-key")
			case "missing runtime key":
				delete(files, "object-runtime/secret-key")
			}
			for name, data := range files {
				if err := os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			mutation := filepath.Join(root, "unexpected-provision")
			for _, name := range []string{"psql", "openssl", "ecoservices-schema-init"} {
				writeAccountComposeExecutable(t, filepath.Join(root, "bin", name), "#!/bin/sh\nprintf called > "+shellQuote(mutation)+"\nexit 97\n")
			}
			input, err := os.ReadFile(filepath.Join("..", "deployments", "docker", "modules", "retained-module-init.sh"))
			if err != nil {
				t.Fatal(err)
			}
			var pairs []string
			for _, dir := range []string{"object-runtime", "object-root", "base", "state", "runtime"} {
				pairs = append(pairs, "/"+dir+"/", filepath.Join(root, dir)+"/")
			}
			script := filepath.Join(root, "ecoservices-init")
			if err := os.WriteFile(script, []byte(strings.NewReplacer(pairs...).Replace(string(input))), 0700); err != nil {
				t.Fatal(err)
			}
			command := exec.Command("sh", script)
			command.Env = append(os.Environ(), "PATH="+filepath.Join(root, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
			out, err := command.CombinedOutput()
			if (err == nil) != (variant == "retained") {
				t.Fatalf("retained guard failed: %v %s", err, out)
			}
			if _, err := os.Stat(mutation); err == nil {
				t.Fatal("retained branch attempted provisioning")
			}
		})
	}
}

// Only the selected synthetic role's mounts exist. jq, permissions, state and
// renames are real; database/owner clients are local recorders, never services.
type moduleFixture struct {
	t           *testing.T
	root, entry string
}

func newModuleFixture(t *testing.T, source, entry string) moduleFixture {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell and filesystem permissions")
	}
	if _, err := exec.LookPath("jq"); err != nil {
		t.Fatal("jq required for module acceptance")
	}
	f := moduleFixture{t: t, root: t.TempDir(), entry: entry}
	raw, err := os.ReadFile(filepath.Join("..", "deployments/docker/modules", source))
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, dir := range []string{"secrets", "base", "state", "runtime", "schema-state", "collector-private", "object-root", "object-runtime"} {
		paths = append(paths, "/"+dir+"/", filepath.Join(f.root, dir)+"/")
	}
	target := entry
	if entry == "chat-init" {
		target = "ecoservices-init"
	}
	f.write("bin/"+target, strings.NewReplacer(paths...).Replace(string(raw)), 0700)
	if entry != target {
		if err := os.Symlink(target, filepath.Join(f.root, "bin", entry)); err != nil {
			t.Fatal(err)
		}
	}
	// Every external installer/client is intercepted, including the other module's.
	for _, app := range []string{"psql", "ai-workbench-schema-init", "ecoservices-schema-init", "product-acquisition-init", "chgrp"} {
		f.write("bin/"+app, mockModuleOwner, 0700)
	}
	return f
}

const mockModuleOwner = `#!/bin/sh
set -eu
name=${0##*/}
printf '%s\n' "$name" >> "$ROOT/calls"
case "$name" in
 psql)
  test "$PGHOST:$PGPORT:$PGUSER:$PGPASSWORD" = "127.0.0.1:5433:business_cluster_admin:synthetic-admin"
  case " $* " in
   *" -At "*) case "${PREFLIGHT_MODE:-}" in
    preflight-exit) printf '0\n'; exit 19 ;;
    preflight-mixed) printf '1\n0\n' ;;
    preflight-nonempty) printf '1\n' ;;
    *) printf '0\n' ;;
   esac ;;
   *" -c "*) : ;;
   *) cat > "$ROOT/role.sql" ;;
  esac ;;
 ai-workbench-schema-init)
  test -z "${PGPASSWORD:-}"
  case "$AI_WORKBENCH_SCHEMA_DSN" in *'user=product_agent_owner password=synthetic-product-owner dbname=product_agent'*) : ;; *) exit 3 ;; esac
  test "$*" = '--runtime-role ai_workbench_runtime' ;;
 ecoservices-schema-init)
  case "$ECOSERVICES_SCHEMA_DSN" in *'user=ecoservices_owner password='*' dbname=ecoservices'*) : ;; *) exit 4 ;; esac
  test "$#" = 0 ;;
 product-acquisition-init)
  test "$1" = -config; cp "$2" "$ROOT/owner.json"; shift 2; printf '%s\n' "$*" > "$ROOT/product-flags" ;;
 chgrp)
  test "$1" = 65534; test -s "$2" ;;
esac
test "$name" != "${FAIL_OWNER:-}"
`

func (f moduleFixture) write(name, data string, mode os.FileMode) {
	f.t.Helper()
	p := filepath.Join(f.root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(data), mode); err != nil {
		f.t.Fatal(err)
	}
}
func (f moduleFixture) read(name string) string {
	f.t.Helper()
	b, err := os.ReadFile(filepath.Join(f.root, name))
	if err != nil {
		f.t.Fatal(err)
	}
	return string(b)
}
func (f moduleFixture) run(ok bool, env ...string) {
	f.t.Helper()
	entry := filepath.Join(f.root, "bin", f.entry)
	cmd := exec.Command(entry)
	if f.entry == "acquisition-plans-init.sh" {
		cmd = exec.Command("sh", entry)
	}
	cmd.Env = append([]string{"ROOT=" + f.root, "HOME=" + f.root, "LANG=C", "PATH=" + filepath.Join(f.root, "bin") + ":" + os.Getenv("PATH"), "LD_LIBRARY_PATH=" + os.Getenv("LD_LIBRARY_PATH"), "CHAT_ALLOWED_ORGANIZATION_IDS=[\"demo\"]"}, env...)
	out, err := cmd.CombinedOutput()
	if ok != (err == nil) || strings.Contains(string(out), "synthetic-admin") || strings.Contains(string(out), "synthetic-product-owner") {
		f.t.Fatalf("unexpected %s success (want %t): %v %s", f.entry, ok, err, out)
	}
	for _, glob := range []string{"runtime/.manifest.*", "collector-private/.credential.*"} {
		if tmp, _ := filepath.Glob(filepath.Join(f.root, glob)); len(tmp) != 0 {
			f.t.Fatal("unpublished temporary file retained")
		}
	}
}
func (f moduleFixture) privateManifest() map[string]any {
	f.t.Helper()
	p := "runtime/current-application.json"
	var m map[string]any
	if err := json.Unmarshal([]byte(f.read(p)), &m); err != nil {
		f.t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(f.root, p)); err != nil || info.Mode().Perm() != 0600 {
		f.t.Fatal("serving manifest not private")
	}
	if m["prior"] != "retain" {
		f.t.Fatal("prior fields lost")
	}
	return m
}

func TestRetainedModuleOwnerLifecycle(t *testing.T) {
	for _, role := range []string{"chat", "ecoservices"} {
		for _, mode := range []string{"ready", "schema-failure", "preflight-exit", "preflight-mixed", "preflight-nonempty"} {
			t.Run(role+"/"+mode, func(t *testing.T) {
				f := newModuleFixture(t, "retained-module-init.sh", role+"-init")
				f.write("secrets/admin/admin-password", "synthetic-admin", 0600)
				f.write("runtime/current-application.json", "original", 0600)
				f.write("state/fixture", "", 0600)
				schema, marker := "ecoservices-schema-init", "ecoservices-qualification-v1"
				base := `{"prior":"retain","productCollections":true,"dataServices":{}}`
				wantCalls := "psql\npsql\npsql\necoservices-schema-init\n"
				if role == "chat" {
					schema, marker = "ai-workbench-schema-init", "chat-conversations-v1"
					base = `{"prior":"retain","ecoservices":{"enabled":true},"productAgent":{"enabled":false,"database":{"database":"product_agent"}}}`
					wantCalls = "psql\npsql\nai-workbench-schema-init\n"
					f.write("secrets/product-agent-owner/product-agent-db-password", "synthetic-product-owner", 0600)
				} else {
					f.write("object-root/.scope", "", 0600)
					f.write("object-runtime/.scope", "", 0600)
				}
				f.write("base/current-application.json", base, 0600)
				if strings.HasPrefix(mode, "preflight-") {
					f.run(false, "PREFLIGHT_MODE="+mode)
					if f.read("calls") != "psql\n" || f.read("runtime/current-application.json") != "original" {
						t.Fatal("unverified preflight continued to provisioning or published a manifest")
					}
					for _, dir := range []string{"state", "object-root", "object-runtime"} {
						if role == "chat" && dir != "state" {
							continue
						}
						entries, err := os.ReadDir(filepath.Join(f.root, dir))
						if err != nil || len(entries) != 1 || (entries[0].Name() != "fixture" && entries[0].Name() != ".scope") {
							t.Fatalf("preflight wrote markers or credentials in %s: %v (%v)", dir, entries, err)
						}
					}
					if _, err := os.Stat(filepath.Join(f.root, "role.sql")); !os.IsNotExist(err) {
						t.Fatal("preflight executed role SQL")
					}
					return
				}
				if mode == "schema-failure" {
					f.run(false, "FAIL_OWNER="+schema)
					if f.read("runtime/current-application.json") != "original" {
						t.Fatal("owner failure published metadata")
					}
					if _, err := os.Stat(filepath.Join(f.root, "state/.complete")); !os.IsNotExist(err) {
						t.Fatal("incomplete owner was marked ready")
					}
					f.run(false)
					if f.read("calls") != wantCalls {
						t.Fatal("interrupted state reprovisioned")
					}
					return
				}
				f.run(true)
				if f.read("calls") != wantCalls || strings.TrimSpace(f.read("state/.complete")) != marker {
					t.Fatal("wrong owner, order or completion marker")
				}
				m := f.privateManifest()
				sql := f.read("role.sql")
				if !strings.Contains(sql, "NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS") {
					t.Fatal("owner grants became unrestricted")
				}
				switch role {
				case "chat":
					chat := m["aiWorkbench"].(map[string]any)
					if chat["conversationOnly"] != true || chat["database"].(map[string]any)["user"] != "ai_workbench_runtime" || strings.Contains(sql, "ecoservices") {
						t.Fatal("wrong Chat grants")
					}
				case "ecoservices":
					eco := m["ecoservices"].(map[string]any)
					if eco["nonPaymentOnly"] != true || eco["database"].(map[string]any)["user"] != "ecoservices_runtime" || strings.Contains(sql, "ai_workbench") {
						t.Fatal("wrong Ecoservices grants")
					}
				}
				first := f.read("runtime/current-application.json")
				f.run(true)
				if role == "chat" {
					f.run(false, "CHAT_ALLOWED_ORGANIZATION_IDS=[\"different\"]")
				}
				f.write("base/current-application.json", base+"\n", 0600)
				f.run(false)
				if f.read("calls") != wantCalls || f.read("runtime/current-application.json") != first {
					t.Fatal("retained owner or private config mutated")
				}
			})
		}
	}
}

func TestProductModuleOwnerModes(t *testing.T) {
	for _, mode := range []string{"data-services-init", "acquisition-plans-init.sh"} {
		for _, fail := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/fail=%t", mode, fail), func(t *testing.T) {
				f := newModuleFixture(t, "product-module-init.sh", mode)
				f.write("secrets/acquisition-owner/acquisition-db-password", "synthetic-product-owner\n", 0600)
				base := `{"prior":"retain","productCollections":true,"productAcquisitionDatabase":{"database":"product_acquisition","user":"source_acquisition_runtime"}}`
				output := "runtime/current-application.json"
				original, flags := "original", "-enable-acquisition-plans -confirm-database product_acquisition"
				if mode == "data-services-init" {
					original, flags = base, "-confirm-empty-database product_acquisition"
					f.write("secrets/acquisition-runtime/acquisition-runtime-password", "synthetic-reader\n", 0600)
					f.write("secrets/data-services-runtime/password", "synthetic-data\n", 0600)
				} else {
					f.write("base/current-application.json", base, 0600)
					f.write("collector-private/.scope", "", 0600)
				}
				f.write(output, original, 0600)
				if fail {
					f.run(false, "FAIL_OWNER=product-acquisition-init")
					if f.read(output) != original || f.read("calls") != "product-acquisition-init\n" {
						t.Fatal("failed Product owner published runtime or credentials")
					}
					return
				}
				f.run(true, "ACCOUNT_NATIVE_MODULES_ENABLED=1")
				var owner map[string]any
				if err := json.Unmarshal([]byte(f.read("owner.json")), &owner); err != nil {
					t.Fatal(err)
				}
				db := owner["database"].(map[string]any)
				if db["user"] != "acquisition_owner" || db["database"] != "product_acquisition" || db["password"] != "synthetic-product-owner" || db["host"] != "127.0.0.1" || db["port"] != float64(5433) || f.read("product-flags") != flags+"\n" {
					t.Fatal("wrong Product owner or phase")
				}
				m := f.privateManifest()
				first := f.read(output)
				if mode == "data-services-init" {
					if owner["dataServices"] != true || owner["supplyMarket"] != true || owner["acquisitionPlans"] != nil || m["dataServices"].(map[string]any)["database"].(map[string]any)["user"] != "data_services_runtime" {
						t.Fatal("fresh installer selected another phase")
					}
					f.write("schema-state/.init-complete", "complete", 0600)
					f.run(false)
					if f.read("calls") != "product-acquisition-init\n" {
						t.Fatal("fresh only owner touched retained installation")
					}
				} else {
					if owner["acquisitionPlans"] != true || owner["dataServices"] != nil || owner["supplyMarket"] != nil || m["acquisitionPlans"] != true {
						t.Fatal("incremental installer added other modules")
					}
					cred := f.read("collector-private/credential")
					info, _ := os.Stat(filepath.Join(f.root, "collector-private/credential"))
					if len(cred) != 64 || info.Mode().Perm() != 0440 || m["browserCollector"].(map[string]any)["credential"] != cred {
						t.Fatal("credential handoff failed")
					}
					f.run(true)
					if f.read("collector-private/credential") != cred || f.read("calls") != "product-acquisition-init\nchgrp\nproduct-acquisition-init\n" {
						t.Fatal("retained plans rotated credential or changed owner")
					}
				}
				if f.read(output) != first {
					t.Fatal("retained manifest changed")
				}
			})
		}
	}
}

// Only fresh V3 Chat installations acquire the commerce-only serving marker.
// Original retained manifests never acquire it just by starting a newer image.
func TestFreshNativeV3ChatCommerceMarker(t *testing.T) {
	const v3 = `{"prior":"retain","ecoservices":{"enabled":true},"productAgent":{"enabled":false,"database":{"database":"product_agent","user":"product_agent_runtime"}},"nativeModelOwnerCredentials":true,"modelRoutePricing":{"ownedCommerceActionTests":true},"channelCredentials":{"reader":{"host":"127.0.0.1","port":5433,"user":"ai_channel_secret_reader","database":"product_agent","maxConnections":2}}}`
	for _, variant := range []string{"fresh-v3", "fresh-v2", "retained-v3-prior-chat", "wrong-reader"} {
		t.Run(variant, func(t *testing.T) {
			f := newModuleFixture(t, "retained-module-init.sh", "chat-init")
			// Compose mounts both named volumes before the installer starts.
			// Fresh fixtures must contain the same empty mount directories.
			for _, dir := range []string{"state", "runtime"} {
				if err := os.MkdirAll(filepath.Join(f.root, dir), 0700); err != nil {
					t.Fatal(err)
				}
			}
			f.write("secrets/admin/admin-password", "synthetic-admin", 0600)
			f.write("secrets/product-agent-owner/product-agent-db-password", "synthetic-product-owner", 0600)
			base, marker := v3, "chat-commerce-goal-v2"
			if variant == "fresh-v2" {
				base = strings.Replace(v3, `"ownedCommerceActionTests":true`, `"ownedCommerceActionTests":false`, 1)
				marker = "chat-conversations-v1"
			}
			if variant == "wrong-reader" {
				base = strings.Replace(v3, "ai_channel_secret_reader", "product_agent_runtime", 1)
				marker = "chat-conversations-v1"
			}
			f.write("base/current-application.json", base, 0600)
			if variant == "retained-v3-prior-chat" {
				marker = "chat-conversations-v1"
				f.write("state/runtime-password", "synthetic-existing-runtime", 0600)
				final := `{"prior":"retain","aiWorkbench":{"enabled":true,"conversationOnly":true,"allowedOrganizationIds":["org-a","org-b"],"database":{"password":"synthetic-existing-runtime","user":"ai_workbench_runtime"}}}`
				f.write("runtime/current-application.json", final, 0600)
				f.write("state/.complete", marker, 0600)
				f.write("state/source-manifest.sha256", fmt.Sprintf("%x", sha256.Sum256([]byte(base))), 0600)
				f.write("state/runtime-manifest.sha256", fmt.Sprintf("%x", sha256.Sum256([]byte(final))), 0600)
				f.run(true, `CHAT_ALLOWED_ORGANIZATION_IDS=["org-a","org-b"]`)
				if f.read("runtime/current-application.json") != final || f.read("state/.complete") != marker {
					t.Fatal("retained V3 prior Chat manifest migrated automatically")
				}
				if _, err := os.Stat(filepath.Join(f.root, "calls")); !os.IsNotExist(err) {
					t.Fatal("retained startup attempted provisioning")
				}
				return
			}
			f.run(true)
			if strings.TrimSpace(f.read("state/.complete")) != marker || f.read("calls") != "psql\npsql\nai-workbench-schema-init\n" {
				t.Fatal("wrong installer or marker")
			}
			manifest := f.privateManifest()
			chat := manifest["aiWorkbench"].(map[string]any)
			enabled := chat["dynamicCommerceGoal"] == true
			if enabled != (marker == "chat-commerce-goal-v2") || chat["conversationOnly"] != true || chat["plainReplyOrganizationId"] != nil || chat["contentTasks"] != nil {
				t.Fatal("dynamic consumer differs from the retained storage-only contract")
			}
			first := f.read("runtime/current-application.json")
			f.run(true)
			if f.read("runtime/current-application.json") != first || f.read("calls") != "psql\npsql\nai-workbench-schema-init\n" {
				t.Fatal("retained startup rewrote fresh native Chat")
			}
		})
	}
}
