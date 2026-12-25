//go:build shuomi_isolated_fx

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"
)

// This tagged binary can only observe the exact original policy. Never exec
// the application, poll Temporal, adjust policy, or assert that it is idle.
func init() { isolatedColdPrerequisites = isolatedFXPrerequisites }
func isolatedFXPrerequisites(args []string) error {
	if len(args) != 3 || args[0] != "isolated-fx-prerequisites" || !filepath.IsAbs(args[1]) {
		return errors.New("original app prerequisites required")
	}
	p, e := readPolicy(args[1])
	if e != nil {
		return e
	}
	checks := p.Profiles[args[2]].Checks
	if p.Application == nil || len(checks) == 0 || checks[len(checks)-1].Kind != "idle" {
		return errors.New("original app profile required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// The sentinel can only be reached after the original OIDC/PG/default
	// Temporal checks, with the matching non-imminent FX schedule. Its exact
	// remaining work is checked independently by the owner immediately before
	// starting its one allowed worker. A nil result is NOT this recovery case.
	if !errors.Is(checkProfile(ctx, p, args[2]), errOriginalFXPending) {
		return errors.New("not exclusively the original pending FX admission point")
	}
	_, e = os.Stdout.WriteString("original-non-fx-prerequisites-passed\n")
	return e
}
