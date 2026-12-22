package tests

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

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
