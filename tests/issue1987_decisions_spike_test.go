// Non-formal #1987 spike: temporary test entry on a never-merge branch.
// The normal architecture-test job executes the independent SDK module.
// This file is not a proposed production test or a new CI policy.
package tests

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestIssue1987OfflineDecisionsSDKSpike(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "test", "-mod=mod", "-count=1", "-v", "./...")
	cmd.Dir = filepath.Join("..", "poc", "issue1987-decisions-sdk")
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOTOOLCHAIN=local")
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("isolated SDK spike: %v\n%s", err, output)
	}
	t.Logf("isolated SDK spike:\n%s", output)
}
