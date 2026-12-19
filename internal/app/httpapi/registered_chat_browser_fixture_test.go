//go:build integration

package httpapi

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Browser mode reuses the same Gin routes, PostgreSQL, original auth and real
// guarded TLS transport as the Go test. No browser intercepts model settings or
// Chat writes. Only the synthetic client's workbench profile display is mocked.
func runRegisteredChatBrowserFixture(t *testing.T, backend string) {
	t.Helper()
	runModelSettingsBrowserFixture(t, backend, "registered-chat.fixture.config.ts", "REGISTERED_CHAT")
}

// Only a fixture-specific prefix plus the supplied synthetic values reach the client.
func runModelSettingsBrowserFixture(t *testing.T, backend, config, prefix string, vars ...string) {
	t.Helper()
	web, err := filepath.Abs("../../../web/listingkit-ui")
	require.NoError(t, err)
	local, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	port := local.Addr().(*net.TCPAddr).Port
	require.NoError(t, local.Close())
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	node, err := exec.LookPath("node")
	require.NoError(t, err)
	cmd := exec.CommandContext(ctx, node, filepath.Join("node_modules", "@playwright", "test", "cli.js"),
		"test", "--config", "e2e/"+config)
	cmd.Dir = web
	// Never pass unrelated model credentials from a developer's environment to
	// a frontend fixture process. These are only OS and browser-launch settings.
	for _, k := range []string{"PATH", "SystemRoot", "WINDIR", "ComSpec", "PATHEXT", "TEMP", "TMP", "USERPROFILE", "HOMEDRIVE", "HOMEPATH", "APPDATA", "LOCALAPPDATA", "PLAYWRIGHT_BROWSERS_PATH", "NUMBER_OF_PROCESSORS"} {
		if v := os.Getenv(k); v != "" {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	cmd.Env = append(cmd.Env, prefix+"_BROWSER_FIXTURE=1", prefix+"_FIXTURE_BACKEND="+backend,
		prefix+"_FIXTURE_WEB_PORT="+strconv.Itoa(port))
	cmd.Env = append(cmd.Env, vars...)
	out, e := cmd.CombinedOutput()
	t.Logf("%s", out)
	require.NoError(t, e, fmt.Sprintf("isolated synthetic Playwright on loopback port %d", port))
}
