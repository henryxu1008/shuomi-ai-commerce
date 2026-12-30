//go:build integration

// Package rolefixture supplies enterprise role policies for integration tests.
package rolefixture

import (
	"context"
	"slices"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
)

// Module grants a single module to the organization's first role only.
// A different organization's key and an unassigned slot grant nothing.
type Module string

func (m Module) RoleModules(_ context.Context, org string, keys []string) (map[string][]string, error) {
	key := authz.EnterpriseRoleKey(org, 1)
	if !slices.Contains(keys, key) {
		return nil, nil
	}
	return map[string][]string{key: {string(m)}}, nil
}
