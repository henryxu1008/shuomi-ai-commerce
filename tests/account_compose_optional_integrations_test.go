package tests

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Only compose config runs: no provider, Docker Engine or real private file is accessed.
func TestFullComposeOptionalIntegrations(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("POSIX shell required for the deployment entrypoint")
	}
	if err := exec.Command("docker", "compose", "version").Run(); err != nil {
		t.Skip("Docker Compose required for offline rendering")
	}
	dir := filepath.Join(t.TempDir(), "account-compose")
	copyFullComposeTestFiles(t, dir)
	const envFile = "COMPOSE_PROJECT_NAME=account-optional-fixture\nACCOUNT_IDENTITY_PORT=48443\nACCOUNT_APPLICATION_PORT=48444\nACCOUNT_MAIL_PORT=48425\nACCOUNT_TOOL_RELEASE_DIRECTORY=./synthetic-release\n" +
		"CHAT_ALLOWED_ORGANIZATION_IDS='[\"org-fixture\"]'\nACCOUNT_PUBLIC_APPLICATION_ORIGIN=https://site.example.test\nACCOUNT_PUBLIC_APPLICATION_HOST=site.example.test\nACCOUNT_PUBLIC_IDENTITY_ORIGIN=https://id.example.test\nACCOUNT_PUBLIC_IDENTITY_HOST=id.example.test\n" +
		"ACCOUNT_SMS_VOLUME_SUFFIX=secrets\nZITADEL_SMS_CONFIG_HOST_FILE=/synthetic/sms.json\nALIYUN_PERSONAL_VERIFICATION_CONFIG_HOST_FILE=/synthetic/personal.json\nTENCENT_ESIGN_VERIFICATION_CONFIG_HOST_FILE=/synthetic/enterprise.json\n" +
		"CHATWOOT_ACCOUNT_ID=777\nCHATWOOT_INBOX_ID=888\nCHATWOOT_API_TOKEN_HOST_FILE=/synthetic/chatwoot-token\nCHATWOOT_NETWORK_NAME=fixture-support-api\nLOCAL_TLS_PUBLIC_DIR=/synthetic/public-crl\n"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(envFile), 0600); err != nil {
		t.Fatal(err)
	}
	env := []string{"DOCKER_HOST=tcp://127.0.0.1:1"}
	for _, v := range os.Environ() {
		key, _, _ := strings.Cut(strings.ToUpper(v), "=")
		strip := false
		for _, prefix := range []string{"DOCKER_", "COMPOSE_", "ACCOUNT_", "CHAT_", "CHATWOOT_", "ZITADEL_", "ALIYUN_", "TENCENT_", "LOCAL_TLS_"} {
			if strings.HasPrefix(key, prefix) {
				strip = true
				break
			}
		}
		if !strip || key == "DOCKER_CONFIG" {
			env = append(env, v)
		}
	}
	run := func(flags, extra []string) ([]byte, error) {
		args := append([]string{"./compose-modules.sh"}, flags...)
		args = append(args, "--", "config", "--format", "json")
		cmd := exec.Command("sh", args...)
		cmd.Dir = dir
		cmd.Env = append(append([]string{}, env...), extra...)
		return cmd.Output()
	}
	for _, flags := range []string{"", "--sms-file", "--sms-volume", "--personal-verification", "--enterprise-verification", "--chatwoot", "--local-tls-crl",
		"--sms-file --personal-verification --enterprise-verification --chatwoot --local-tls-crl",
		"--public --store-observations --sms-volume --personal-verification --enterprise-verification --chatwoot --local-tls-crl"} {
		t.Run(strings.TrimSpace("selection "+flags), func(t *testing.T) {
			options := strings.Fields(flags)
			has := func(opt string) bool { return slices.Contains(options, opt) }
			out, err := run(options, nil)
			if err != nil {
				t.Fatal(err)
			}
			type mount struct {
				Type, Source, Target string
				ReadOnly             bool `json:"read_only"`
			}
			type service struct {
				Environment map[string]string
				Volumes     []mount
				Networks    map[string]any
			}
			var doc struct {
				Services          map[string]service
				Volumes, Networks map[string]struct {
					Name     string
					External bool
				}
			}
			if err := json.Unmarshal(out, &doc); err != nil {
				t.Fatal(err)
			}
			app, ui := doc.Services["current-application"], doc.Services["listingkit-ui"]
			checkMount := func(s service, target, typ, source string, selected bool) {
				t.Helper()
				count := 0
				for _, m := range s.Volumes {
					if m.Target == target {
						count++
						if !selected || !m.ReadOnly || m.Type != typ || m.Source != source {
							t.Fatalf("unexpected mount for %s: %+v", target, m)
						}
					}
				}
				if selected != (count == 1) {
					t.Fatalf("wrong number of mounts for %s: %d", target, count)
				}
			}
			const sms = "/private/notifications"
			file, volume := has("--sms-file"), has("--sms-volume")
			checkMount(app, sms+"/zitadel-sms.json", "bind", "/synthetic/sms.json", file)
			checkMount(app, sms, "volume", "sms-secrets", volume)
			ext, exists := doc.Volumes["sms-secrets"]
			if exists != volume || (exists && (!ext.External || ext.Name != "account-optional-fixture-sms-secrets")) {
				t.Fatal("wrong external SMS volume")
			}
			if (app.Environment["ZITADEL_SMS_CONFIG_FILE"] == sms+"/zitadel-sms.json") != (file || volume) {
				t.Fatal("wrong SMS adapter opt-in")
			}
			for _, v := range []struct{ flag, source, target, key string }{
				{"--personal-verification", "/synthetic/personal.json", "/private/verification/aliyun-personal.json", "ALIYUN_PERSONAL_VERIFICATION_CONFIG_FILE"},
				{"--enterprise-verification", "/synthetic/enterprise.json", "/private/verification/tencent-esign.json", "TENCENT_ESIGN_VERIFICATION_CONFIG_FILE"},
			} {
				checkMount(app, v.target, "bind", v.source, has(v.flag))
				if (app.Environment[v.key] == v.target) != has(v.flag) {
					t.Fatalf("wrong %s opt-in", v.flag)
				}
			}
			checkMount(ui, "/private/chatwoot/api-token", "bind", "/synthetic/chatwoot-token", has("--chatwoot"))
			checkMount(ui, "/app/public/.well-known/local-tls", "bind", "/synthetic/public-crl", has("--local-tls-crl"))
			net, exists := doc.Networks["support-api"]
			_, joined := doc.Services["runtime-network"].Networks["support-api"]
			if exists != has("--chatwoot") || joined != exists || (exists && (!net.External || net.Name != "fixture-support-api")) || (ui.Environment["CHATWOOT_ACCOUNT_ID"] == "777") != exists {
				t.Fatal("wrong Chatwoot network/consumer")
			}
			if (doc.Services["bootstrap"].Environment["ACCOUNT_PUBLIC_TRIAL"] == "1") != has("--public") {
				t.Fatal("unexpected public origin selection")
			}
			if has("--public") {
				// Compose resolves the override's binds from the first (account)
				// Compose file, not from the relocated override directory.
				want := filepath.Clean(filepath.Join(dir, "..", "ingress", "traefik-public-trial.yml"))
				found := false
				for _, m := range doc.Services["traefik"].Volumes {
					if m.Target == "/etc/traefik/dynamic.yml" {
						if m.Type != "bind" || !m.ReadOnly || filepath.Clean(m.Source) != want {
							t.Fatalf("public routing source did not follow grouped layout: %+v", m)
						}
						if _, err := os.Stat(want); err != nil {
							t.Fatalf("grouped public routing source missing: %v", err)
						}
						found = true
					}
				}
				if !found {
					t.Fatal("public routing bind missing")
				}
			}
		})
	}
	for _, tc := range []struct{ flag, unset string }{
		{"--sms-file", "ZITADEL_SMS_CONFIG_HOST_FILE"}, {"--personal-verification", "ALIYUN_PERSONAL_VERIFICATION_CONFIG_HOST_FILE"},
		{"--enterprise-verification", "TENCENT_ESIGN_VERIFICATION_CONFIG_HOST_FILE"}, {"--chatwoot", "CHATWOOT_API_TOKEN_HOST_FILE"},
		{"--chatwoot", "CHATWOOT_NETWORK_NAME"}, {"--local-tls-crl", "LOCAL_TLS_PUBLIC_DIR"}, {"--public", "ACCOUNT_PUBLIC_APPLICATION_HOST"},
	} {
		t.Run("missing "+tc.unset, func(t *testing.T) {
			if _, err := run([]string{tc.flag}, []string{tc.unset + "="}); err == nil {
				t.Fatal("accepted incomplete optional configuration")
			}
		})
	}
	// Native callers using the base-only expert path cannot accidentally combine
	// a host file with a private volume; neither input is also invalid.
	for _, overrides := range [][]string{nil, {"ZITADEL_SMS_CONFIG_HOST_FILE=", "ACCOUNT_SMS_VOLUME_SUFFIX="}, {"ZITADEL_SMS_CONFIG_HOST_FILE=", "ACCOUNT_SMS_VOLUME_SUFFIX=0"}, {"ZITADEL_SMS_CONFIG_HOST_FILE=", "ACCOUNT_SMS_VOLUME_SUFFIX=business-db"}} {
		cmd := exec.Command("docker", "compose", "--env-file", ".env", "-f", "docker-compose.yml", "-f", "../integrations/docker-compose.sms.yml", "config", "--quiet")
		cmd.Dir = dir
		cmd.Env = append(append([]string{}, env...), overrides...)
		if err := cmd.Run(); err == nil {
			t.Fatal("native SMS template accepted mixed, missing or unknown sources")
		}
	}
}
