package tests

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestFreshNativeBusinessManifestPreparesOwnersWithoutModelAdmission(t *testing.T) {
	jq, err := exec.LookPath("jq")
	if err != nil {
		t.Skip("jq is required for the actual native manifest filter")
	}
	raw, err := os.ReadFile("../deployments/docker/modules/native-modules-init.sh")
	if err != nil {
		t.Fatal(err)
	}
	_, filter, ok := strings.Cut(string(raw), " def db(")
	filter, _, ended := strings.Cut(filter, "\n ' /base/current-application.json")
	if !ok || !ended {
		t.Fatal("native manifest owner filter missing")
	}
	args := []string{"--arg", "appURL", "https://localhost:39862/capture/1688"}
	for _, name := range []string{"nc", "ac", "pc", "rc", "tc", "pr", "token", "ak", "sk", "research", "review"} {
		args = append(args, "--arg", name, "synthetic-"+name)
	}
	args = append(args, " def db("+filter)
	c := exec.Command(jq, args...)
	c.Stdin = strings.NewReader(`{"referrals":{"instanceID":"local-account-center-compose","signupOrganizationID":"actual-bootstrap-org"},"identity":{"projectID":"actual-project"},"productCollections":true,"dataServices":{},"storeCenter":{"enabled":true}}`)
	out, err := c.Output()
	if err != nil {
		t.Fatal(err)
	}
	var prepared struct {
		NativeModelOwnerCredentials bool `json:"nativeModelOwnerCredentials"`
		ProductAgent                struct {
			Enabled                  bool `json:"enabled"`
			Database, ReviewDatabase struct{ User, Database, Password string }
		} `json:"productAgent"`
		MarketResearch struct {
			Database struct{ User, Database string }
		} `json:"marketResearch"`
		ModelRoutePricing struct {
			Writer struct {
				User, Database, Password string
				MaxConnections           int
			}
			PlatformMaintainerOrganization     string
			OwnedCommerceActionTests           bool
			Bindings, CommerceDecisionEvidence []json.RawMessage
		} `json:"modelRoutePricing"`
		ChannelCredentials struct {
			Reader, ManagementWriter struct {
				User, Database, Password string
				MaxConnections           int
			}
			ProtectionKey string
		} `json:"channelCredentials"`
		AIWorkbench, SupplyChain json.RawMessage
	}
	if err := json.Unmarshal(out, &prepared); err != nil {
		t.Fatal(err)
	}
	if prepared.ProductAgent.Enabled || prepared.ProductAgent.Database.User != "product_agent_runtime" || prepared.ProductAgent.ReviewDatabase.User != "product_review_runtime" ||
		prepared.MarketResearch.Database.User != "product_research_runtime" || prepared.MarketResearch.Database.Database != "product_acquisition" ||
		!prepared.NativeModelOwnerCredentials || prepared.ModelRoutePricing.Writer.User != "model_route_config_writer" || prepared.ModelRoutePricing.Writer.MaxConnections != 2 || prepared.ModelRoutePricing.PlatformMaintainerOrganization != "actual-bootstrap-org" || prepared.ModelRoutePricing.Writer.Password != "" ||
		!prepared.ModelRoutePricing.OwnedCommerceActionTests || prepared.ChannelCredentials.Reader.User != "ai_channel_secret_reader" || prepared.ChannelCredentials.Reader.Database != "product_agent" || prepared.ChannelCredentials.Reader.MaxConnections != 2 || prepared.ChannelCredentials.Reader.Password != "" || prepared.ChannelCredentials.ManagementWriter.User != "title_credential_writer" || prepared.ChannelCredentials.ManagementWriter.Password != "" ||
		prepared.ChannelCredentials.ManagementWriter.MaxConnections != 2 || prepared.ChannelCredentials.ProtectionKey != "" ||
		len(prepared.ModelRoutePricing.Bindings) != 0 || len(prepared.ModelRoutePricing.CommerceDecisionEvidence) != 0 || len(prepared.AIWorkbench) != 0 || len(prepared.SupplyChain) != 0 {
		t.Fatal("fresh manifest must prepare only the existing owners and no model, store or task admission")
	}
	// The actual shipped V3 secret-bundle filter contains only the four
	// current model-owner values. It is separate from the
	// shared manifest (which still carries its own qualification storage keys).
	_, bundle, ok := strings.Cut(string(raw), " '{routeWriterPassword:")
	bundle, _, ended = strings.Cut(bundle, "' > /model-private/credentials.json.tmp")
	if !ok || !ended {
		t.Fatal("native model credential bundle filter missing")
	}
	privateArgs := []string{"-n", "--arg", "routes", "synthetic-route-secret", "--arg", "credentials", "synthetic-credential-secret", "--arg", "reader", "synthetic-reader-secret", "--arg", "protection", "synthetic-protection-secret", "{routeWriterPassword:" + bundle}
	secret, err := exec.Command(jq, privateArgs...).Output()
	if err != nil {
		t.Fatal(err)
	}
	var values map[string]string
	if json.Unmarshal(secret, &values) != nil || len(values) != 4 || values["secretReaderPassword"] != "synthetic-reader-secret" || values["routeWriterPassword"] != "synthetic-route-secret" || values["credentialWriterPassword"] != "synthetic-credential-secret" || values["protectionKey"] != "synthetic-protection-secret" {
		t.Fatal("native model credentials must contain only the four model owner facts")
	}
	for _, value := range values {
		if strings.Contains(string(out), value) {
			t.Fatal("model secret leaked into shared manifest")
		}
	}
	if !strings.Contains(string(out), "synthetic-ak") || !strings.Contains(string(out), "synthetic-sk") {
		t.Fatal("qualification storage lost its original access keys")
	}
	// These are the original explicit owner preparation targets, in order,
	// before the marker or manifest can advertise a test owner.
	previous := -1
	for _, target := range []string{"run", "invocation-billing-mode", "invocation-direct-settlement", "invocation-shared-dispatch", "invocation-platform-verification", "managed-model-channels"} {
		index := strings.Index(string(raw), "product-agent-runtime-prepare --target "+target+"\n")
		if index <= previous {
			t.Fatalf("fresh native ledger preparation missing or out of order: %s", target)
		}
		previous = index
	}
	if strings.Contains(string(raw), "platform-verification-price-fence") || !strings.Contains(string(raw), "native-modules-v3 > /state/.complete") {
		t.Fatal("only enterprise test owner belongs in fresh V3 preparation")
	}
}

func TestNativeV1RetainedDoesNotReenterFreshBusinessInstallation(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh is required for the shipped installer")
	}
	raw, err := os.ReadFile("../deployments/docker/modules/native-modules-init.sh")
	if err != nil {
		t.Fatal(err)
	}
	script := strings.NewReplacer("/usr/local/lib/account-compose/deployment-origins.sh", "./origins.sh", "/state/", "./state/", "/runtime/", "./runtime/", "/qualification-storage-secret/", "./qualification/", "/model-private/", "./model-private/", "\r\n", "\n").Replace(string(raw))
	root := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	const manifest = `{"productAgent":{"enabled":false},"original":"retained-v1"}`
	write("installer", script)
	write("origins.sh", "account_resolve_origins() { :; }\n")
	write("state/.complete", "native-modules-v1\n")
	write("runtime/current-application.json", manifest)
	write("qualification/root-password", "synthetic-retained-secret")
	// No base, DB credentials or owner secret files are provided. A fresh
	// install (or any attempt to run its database steps) must fail in this fixture.
	c := exec.Command(sh, "installer")
	c.Dir = root
	c.Env = append(os.Environ(), "ACCOUNT_NATIVE_MODULES_ENABLED=1", "ACCOUNT_APPLICATION_PORT=39862")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("retained native startup must remain read-only: %v %s", err, out)
	}
	after, err := os.ReadFile(filepath.Join(root, "runtime/current-application.json"))
	if err != nil || string(after) != manifest {
		t.Fatal("retained v1 manifest changed")
	}
	if _, err := os.Stat(filepath.Join(root, "state/.started")); !os.IsNotExist(err) {
		t.Fatal("retained startup reentered initialization")
	}
	if _, err := exec.LookPath("jq"); err != nil {
		t.Log("v2/v3 retained cases require jq")
		return
	}
	v2 := `{"productAgent":{"enabled":false},"marketResearch":{"database":{"user":"product_research_runtime"}},"modelRoutePricing":{"writer":{"user":"model_route_config_writer"}},"channelCredentials":{"managementWriter":{"user":"title_credential_writer"}},"nativeModelOwnerCredentials":true}`
	v3 := strings.Replace(strings.Replace(v2, `"writer":`, `"ownedCommerceActionTests":true,"writer":`, 1), `"managementWriter":`, `"reader":{"host":"127.0.0.1","port":5433,"user":"ai_channel_secret_reader","database":"product_agent","maxConnections":2},"managementWriter":`, 1)
	for _, tc := range []struct {
		marker, manifest string
		success          bool
	}{
		{"native-modules-v2", v2, true},
		{"native-modules-v3", v3, true},
		{"native-modules-v2", v3, false},
		{"native-modules-v3", v2, false},
		{"native-modules-v3", strings.Replace(v3, "ai_channel_secret_reader", "product_agent_runtime", 1), false},
		{"native-modules-v3", strings.Replace(v3, `"maxConnections":2`, `"maxConnections":2,"password":"synthetic"`, 1), false},
	} {
		t.Run(tc.marker+"/"+fmt.Sprint(tc.success), func(t *testing.T) {
			write("state/.complete", tc.marker+"\n")
			write("runtime/current-application.json", tc.manifest)
			write("model-private/credentials.json", "synthetic-retained-private")
			c := exec.Command(sh, "installer")
			c.Dir = root
			c.Env = append(os.Environ(), "ACCOUNT_NATIVE_MODULES_ENABLED=1", "ACCOUNT_APPLICATION_PORT=39862")
			if out, err := c.CombinedOutput(); (err == nil) != tc.success {
				t.Fatalf("retained marker/manifest mismatch: %v %s", err, out)
			}
			for name, value := range map[string]string{"runtime/current-application.json": tc.manifest, "state/.complete": tc.marker + "\n", "model-private/credentials.json": "synthetic-retained-private"} {
				data, err := os.ReadFile(filepath.Join(root, name))
				if err != nil || string(data) != value {
					t.Fatal("retained private facts or marker changed")
				}
			}
			if _, err := os.Stat(filepath.Join(root, "state/.started")); !os.IsNotExist(err) {
				t.Fatal("retained startup reentered initialization")
			}
		})
	}
}

func TestSetupConsumedInstallersDoNotPassPasswordsInArguments(t *testing.T) {
	for _, name := range []string{"database/business-db-init.sh", "modules/native-modules-init.sh", "modules/retained-module-init.sh", "modules/product-module-init.sh", "modules/private-storage-init.sh"} {
		raw, err := os.ReadFile(filepath.Join("..", "deployments", "docker", name))
		if err != nil {
			t.Fatal(err)
		}
		logical := strings.ReplaceAll(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\\\n", "")
		for _, line := range strings.Split(logical, "\n") {
			if strings.Contains(line, "psql ") && regexp.MustCompile(`-v\s+"?(?:ownerpassword|runtimepassword|password)=`).MatchString(line) {
				t.Errorf("%s exposes generated password in psql argv", name)
			}
			commandParts := strings.Split(line, "|")
			command := commandParts[len(commandParts)-1]
			if (strings.Contains(command, "mc alias set ") || strings.Contains(command, "mc admin user add ")) && strings.Contains(command, "$(cat") {
				t.Errorf("%s exposes generated storage credential in mc argv", name)
			}
		}
	}
}

// Run the shipped installer with only the selected role's synthetic mounts.
// The mc stub checks the credentials on stdin; it never contacts MinIO.
func TestPrivateStorageProfiles(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh is required for the storage installer")
	}
	src, err := os.ReadFile("../deployments/docker/modules/private-storage-init.sh")
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, dir := range []string{"/private", "/object-runtime", "/ecoservices-private", "/qualification-private", "/runtime", "/init", "/capacity-identity"} {
		paths = append(paths, dir+"/", "."+dir+"/", dir+"\n", "."+dir+"\n")
	}
	script := strings.NewReplacer(paths...).Replace(string(src))
	for _, p := range []struct{ module, endpoint, bucket, rootDir, keyPrefix, policy string }{
		{"knowledge", "http://knowledge-objects:9000", "knowledge", "private/", "private/", "policy.json"},
		{"ecoservices", "http://127.0.0.1:9101", "ecoservices", "ecoservices-private/", "object-runtime/", "ecoservices-storage-policy.json"},
		{"qualification", "http://127.0.0.1:9000", "qualifications", "qualification-private/", "runtime/qualification-", "qualification-storage-policy.json"},
	} {
		t.Run(p.module, func(t *testing.T) {
			root := t.TempDir()
			write := func(name, value string) {
				t.Helper()
				path := filepath.Join(root, name)
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(value), 0700); err != nil {
					t.Fatal(err)
				}
			}
			write("installer", script)
			write(p.rootDir+"root-password", "fixture-root-secret")
			write(p.keyPrefix+"access-key", "fixture-user")
			write(p.keyPrefix+"secret-key", "fixture-user-secret")
			write("init/"+p.policy, "{}")
			if p.module != "qualification" {
				write("capacity-identity/.fixture", "")
				write("init/capacity-policy.json", "{}")
			}
			// Shape only: the Linux pin test below uses the real jq filters.
			write("bin/jq", "#!/bin/sh\nprintf '%s\\n' fixture-pin\n")
			write("bin/mc", `#!/bin/sh
set -eu
test "$MC_CONFIG_DIR" = "/tmp/$PROFILE-mc"
printf '%s\n' "$*" >>calls
case "$1 $2" in
 'alias set') read -r user; read -r pw
  case "$3" in local) test "$user:$pw" = "${PROFILE}_local_root:fixture-root-secret" ;; capacity-runtime) test "$user:$pw" = "fixture-user:fixture-user-secret" ;; *) exit 97 ;; esac ;;
 'admin user') read -r user; read -r pw; test "$user:$pw" = "fixture-user:fixture-user-secret" ;;
esac
test "$1 $2" != "$FAIL_ON"
`)
			run := func(ok bool, capacity, fail string, args ...string) string {
				t.Helper()
				write("calls", "")
				cmd := exec.Command(sh, append([]string{"-c", `PATH="./bin:$PATH"; export PATH; exec sh installer "$@"`, "profile-test"}, args...)...)
				cmd.Dir = root
				cmd.Env = append(os.Environ(), "PROFILE="+p.module, "FAIL_ON="+fail, "ACCOUNT_STORAGE_CAPACITY_ENABLED="+capacity)
				out, err := cmd.CombinedOutput()
				if ok != (err == nil) || strings.Contains(string(out), "fixture-root-secret") || strings.Contains(string(out), "fixture-user-secret") {
					t.Fatalf("unexpected installer result (want success %t): %v, %s", ok, err, out)
				}
				calls, err := os.ReadFile(filepath.Join(root, "calls"))
				if err != nil {
					t.Fatal(err)
				}
				return string(calls)
			}
			calls := []string{
				"alias set local " + p.endpoint,
				"mb --ignore-existing local/" + p.bucket,
				"anonymous set none local/" + p.bucket,
				"admin policy create local " + p.module + "-runtime ./init/" + p.policy,
				"admin user add local",
				"admin policy attach local " + p.module + "-runtime --user fixture-user",
			}
			expected := strings.Join(calls, "\n") + "\n"
			if got := run(true, "", "", p.module); got != expected {
				t.Fatalf("wrong private bucket setup:\n%s", got)
			}
			if p.module != "qualification" {
				prefix := "knowledge/"
				if p.module == "ecoservices" {
					prefix = "ecoservices/files/"
				}
				expected += strings.Join([]string{
					"admin info --json local",
					"admin policy create local " + p.bucket + "-capacity-read ./init/capacity-policy.json",
					"admin policy attach local " + p.bucket + "-capacity-read --user fixture-user",
					"alias set capacity-runtime " + p.endpoint,
					"admin info --json capacity-runtime",
					"ls --json --recursive --versions capacity-runtime/" + p.bucket + "/" + prefix,
				}, "\n") + "\n"
			}
			for i := 0; i < 2; i++ {
				if got := run(true, "1", "", p.module); got != expected {
					t.Fatalf("wrong capacity setup on run %d:\n%s", i+1, got)
				}
			}
			if got := run(false, "1", "anonymous set", p.module); got != strings.Join(calls[:3], "\n")+"\n" {
				t.Fatal("installer continued after privacy setup failed")
			}
			for _, args := range [][]string{nil, {"source-media"}, {p.module, "extra"}} {
				if run(false, "1", "", args...) != "" {
					t.Fatal("accepted an unrecognised storage profile")
				}
			}
			write(p.keyPrefix+"secret-key", "")
			if run(false, "1", "", p.module) != "" {
				t.Fatal("storage was touched with an incomplete credential set")
			}
		})
	}
}
