package httpapi

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

// A successful Vitest process can still contain skip/todo. Check every result,
// including clients launched from Go outside the main frontend job.
func runBFFContract(t *testing.T, ctx context.Context, config string, env ...string) {
	t.Helper()
	web, err := filepath.Abs(filepath.Join("..", "..", "..", "web", "listingkit-ui"))
	require.NoError(t, err)
	report := filepath.Join(t.TempDir(), "vitest.json")
	args := []string{"exec", "vitest", "run", "--config", config, "--allowOnly=false", "--reporter=json", "--outputFile", report}
	command := exec.CommandContext(ctx, "pnpm", args...)
	if runtime.GOOS == "windows" {
		command = exec.CommandContext(ctx, "cmd", "/c", "pnpm.cmd")
		command.Args = append(command.Args, args...)
	}
	command.Dir = web
	command.Env = append(os.Environ(), env...)
	output, err := command.CombinedOutput()
	require.NoError(t, err, string(output))
	check := filepath.Join(web, "..", "..", ".github", "scripts", "check-vitest.cjs")
	output, err = exec.CommandContext(ctx, "node", check, report).CombinedOutput()
	require.NoError(t, err, string(output))
	t.Log(string(output))
}
