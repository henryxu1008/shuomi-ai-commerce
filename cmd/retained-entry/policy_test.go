package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPolicyRejectsUnknownFieldsAndEmptyProfiles(t *testing.T) {
	for _, data := range []string{
		"{\"profiles\":{\"backend\":{\"checks\":[]}}}",
		"{\"profiles\":{\"backend\":{\"checks\":[{\"kind\":\"http\",\"url\":\"http://127.0.0.1/ready\",\"status\":200,\"sql\":\"SELECT 1\"}]}}}",
		"{\"profiles\":{\"backend\":{\"checks\":[{\"kind\":\"idle\"}]}}}",
		"{\"profiles\":{\"backend\":{\"checks\":[{\"kind\":\"http\",\"url\":\"http://127.0.0.1/ready\",\"status\":200}],\"command\":\"ignored\"}}}",
	} {
		if _, err := decodePolicy(strings.NewReader(data)); err == nil {
			t.Fatal("invalid policy accepted")
		}
	}
}

func TestPolicyKeepsIdleCheckLastAndRequiresBackendConfig(t *testing.T) {
	data := `{"profiles":{"backend":{"checks":[{"kind":"http","url":"http://127.0.0.1/ready","status":200},{"kind":"oidc"},{"kind":"idle"}]}},"application":{"configFile":"CONFIG_PATH","databases":{"acquisition":"capture","productAgent":"products","imageAgent":"media","commercial":"billing"},"databasePort":5433,"identityIssuer":"https://id.test","temporalAddress":"127.0.0.1:7233","temporalNamespace":"default","fxNamespace":"local-fx"}}`
	f := filepath.Join(t.TempDir(), "runtime.json")
	if err := os.WriteFile(f, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	candidate := strings.ReplaceAll(data, "CONFIG_PATH", strings.ReplaceAll(f, "\\", "\\\\"))
	if _, err := decodePolicy(strings.NewReader(candidate)); err != nil {
		t.Fatal(err)
	}
}

func TestWaitDelaysExecutionAndHonorsTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	visits := 0
	if err := wait(ctx, time.Millisecond, func(context.Context) error {
		visits++
		if visits < 3 {
			return errors.New("fixture not ready")
		}
		return nil
	}); err != nil || visits != 3 {
		t.Fatalf("visits=%d err=%v", visits, err)
	}
	deadline, done := context.WithTimeout(ctx, 12*time.Millisecond)
	defer done()
	if err := wait(deadline, time.Millisecond, func(context.Context) error { return errors.New("fixture stalled") }); err == nil {
		t.Fatal("gave permission to execute while dependency was unready")
	}
}

func TestHealthDoesNotFollowRedirectsOrDialPublicAddresses(t *testing.T) {
	hits := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		http.Redirect(w, r, "/secret", 302)
	}))
	defer s.Close()
	if err := checkHTTP(context.Background(), s.URL, 200); err == nil || hits != 1 {
		t.Fatal("redirect was followed or admitted")
	}
	if _, err := dialPrivate(context.Background(), "tcp", "203.0.113.5:80"); err == nil {
		t.Fatal("public address was dialed")
	}
}

func TestBackendCommandRequiresGuardedProfileAndCheckedConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.json")
	p := policy{
		Profiles: map[string]profile{
			"backend":  {Checks: []check{{Kind: "oidc"}, {Kind: "idle"}}},
			"frontend": {Checks: []check{{Kind: "http"}}},
		},
		Application: &appPolicy{ConfigFile: path},
	}
	good := []string{backendExecutable, "-config", path}
	if err := p.validateCommand("backend", backendExecutable, good); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		profile, executable string
		args                []string
	}{
		{"frontend", backendExecutable, good},
		{"backend", backendExecutable, []string{backendExecutable, "-config", path + ".other"}},
		{"backend", backendExecutable, append(append([]string{}, good...), "-config", path+".other")},
		{"frontend", backendExecutable, []string{"/path/to/alias", "-config", path}},
		{"backend", "/bin/sh", []string{"/bin/sh"}},
	} {
		if err := p.validateCommand(tc.profile, tc.executable, tc.args); err == nil {
			t.Fatal("admitted command that would bypass the checked application config or profile")
		}
	}
}

func TestWaitRejectsCheckThatCompletesAfterDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	err := wait(ctx, time.Millisecond, func(ctx context.Context) error {
		<-ctx.Done()
		return nil
	})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("late health incorrectly admitted: %v", err)
	}
}
