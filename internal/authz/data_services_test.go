package authz

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDataServicesNativeModulesPreserveSeparateGrants(t *testing.T) {
	ctx := context.Background()
	key := EnterpriseRoleKey("org-a", 1)
	policy := rolePolicyFixture{"org-a": {key: {"data-market", "data-api"}}}
	a, err := NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	a.SetRolePolicyReader(policy)
	require.True(t, ValidModuleIDs([]string{"data-market", "data-api"}))
	require.ElementsMatch(t, []string{"workbench.data-market.use", "workbench.data-api.manage"}, ModulePermissions([]string{"data-market", "data-api"}))
	for _, p := range []string{"workbench.data-market.use", "workbench.data-api.manage"} {
		require.True(t, AllowedOrganization(ctx, a, "member", "org-a", []string{key}, p))
		require.True(t, AllowedOrganization(ctx, a, "admin", "org-a", []string{"listingkit_admin"}, p))
		require.False(t, AllowedOrganization(ctx, a, "member", "org-b", []string{key}, p))
		require.False(t, AllowedOrganization(ctx, a, "member", "org-a", []string{"listingkit_viewer"}, p))
	}
	for _, p := range []string{PermissionWorkbenchCollectionManage, PermissionWorkbenchCollectionRead, PermissionListingKitPlatformAdm} {
		require.False(t, AllowedOrganization(ctx, a, "member", "org-a", []string{key}, p))
	}
	policy["org-a"][key] = []string{"data-market"}
	require.False(t, AllowedOrganization(ctx, a, "member", "org-a", []string{key}, "workbench.data-api.manage"))
	a.SetRolePolicyReader(failedRolePolicy{})
	require.False(t, AllowedOrganization(ctx, a, "member", "org-a", []string{key}, "workbench.data-market.use"))
}

func TestDataServicesPermissionsInOrganization(t *testing.T) {
	ctx := context.Background()
	marketRole := EnterpriseRoleKey("org-a", 1)
	apiRole := EnterpriseRoleKey("org-a", 2)
	authorizer, err := NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	authorizer.SetRolePolicyReader(rolePolicyFixture{
		"org-a": {marketRole: {"data-market"}, apiRole: {"data-api"}},
	})

	cases := []struct {
		name         string
		organization string
		roles        []string
		wantMarket   bool
		wantAPI      bool
	}{
		{"administrator", "org-a", []string{"listingkit_admin"}, true, true},
		{"both modules", "org-a", []string{marketRole, apiRole}, true, true},
		{"market only", "org-a", []string{marketRole}, true, false},
		{"API only", "org-a", []string{apiRole}, false, true},
		{"viewer", "org-a", []string{"listingkit_viewer"}, false, false},
		{"roles from another organization", "org-b", []string{marketRole, apiRole}, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			permissions, err := PermissionsInOrganization(ctx, authorizer, "member", tc.organization, tc.roles)
			require.NoError(t, err)
			require.Equal(t, tc.wantMarket, slices.Contains(permissions, PermissionWorkbenchDataMarket), "data market visibility")
			require.Equal(t, tc.wantAPI, slices.Contains(permissions, PermissionWorkbenchDataAPI), "API management visibility")
		})
	}
}
