package httpapi

import (
	"context"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func runResearchListingBrowser(t *testing.T, backend, chat, user, assistant, item, batch, shop string, receiptProduct ...string) {
	t.Helper()
	require.LessOrEqual(t, len(receiptProduct), 1)
	root, err := filepath.Abs("../../../web/listingkit-ui")
	require.NoError(t, err)
	local, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	port := strconv.Itoa(local.Addr().(*net.TCPAddr).Port)
	require.NoError(t, local.Close())
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	node, err := exec.LookPath("node")
	require.NoError(t, err)
	cmd := exec.CommandContext(ctx, node, filepath.Join("node_modules", "@playwright", "test", "cli.js"), "test", "--config", "e2e/research-listing-isolated.config.ts")
	cmd.Dir = root
	// Do not inherit provider/API credentials from a developer's computer.
	for _, k := range []string{"PATH", "SystemRoot", "WINDIR", "ComSpec", "PATHEXT", "TEMP", "TMP", "USERPROFILE", "HOMEDRIVE", "HOMEPATH", "APPDATA", "LOCALAPPDATA", "PLAYWRIGHT_BROWSERS_PATH", "NUMBER_OF_PROCESSORS"} {
		if v := os.Getenv(k); v != "" {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
	}
	cmd.Env = append(cmd.Env, "RESEARCH_LISTING_EDGE=1", "RESEARCH_LISTING_WEB_PORT="+port, "RESEARCH_LISTING_BACKEND="+backend, "RESEARCH_LISTING_CHAT="+chat, "RESEARCH_LISTING_USER="+user, "RESEARCH_LISTING_ASSISTANT="+assistant, "RESEARCH_LISTING_ITEM="+item, "RESEARCH_LISTING_BATCH="+batch, "RESEARCH_LISTING_SHOP="+shop)
	if len(receiptProduct) == 1 {
		require.NotEmpty(t, receiptProduct[0])
		cmd.Env = append(cmd.Env, "RESEARCH_LISTING_RECEIPT_PRODUCT="+receiptProduct[0])
	}
	out, err := cmd.CombinedOutput()
	t.Logf("%s", out)
	require.NoError(t, err)
}
