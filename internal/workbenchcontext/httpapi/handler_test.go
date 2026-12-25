package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/modulecontract"
)

func TestSourceAccountCapabilityUsesConfiguredAuthorityForEachVerifiedGrant(t *testing.T) {
	configured, err := authz.NewListingKitAuthorizer([]string{"support-user"}, []string{"support-role"})
	require.NoError(t, err)
	for _, tc := range []struct {
		name, user, role string
		authorizer       *authz.ListingKitAuthorizer
		want, chatUse    bool
	}{
		{"viewer", "viewer", "listingkit_viewer", configured, false, false},
		{"retired operator", "operator", "listingkit_operator", configured, false, false},
		{"admin", "admin", "listingkit_admin", configured, true, true},
		{"configured role", "support", "support-role", configured, true, true},
		{"configured user", "support-user", "custom-viewer", configured, true, true},
		{"nil authorizer", "admin", "listingkit_admin", nil, false, false},
		{"zero authorizer", "admin", "listingkit_admin", &authz.ListingKitAuthorizer{}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := serveHandler(t, http.MethodGet, "/api/v1/workbench/context", "", authidentity.AuthenticatedIdentity{
				UserID: tc.user, HomeOrganizationID: "home", EffectiveOrganizationID: "org-b",
				OrganizationGrants: []authidentity.OrganizationGrant{{OrganizationID: "org-b", OrganizationName: "B", Roles: []string{tc.role}}},
			}, NewHandlerWithWorkbenchAuthorizer(tc.authorizer).GetContext)
			if tc.authorizer == nil {
				require.Equal(t, http.StatusServiceUnavailable, response.Code)
				return
			}
			require.Equal(t, http.StatusOK, response.Code)
			var result struct {
				Organizations []struct {
					ID           string
					Capabilities map[string]bool
				}
			}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
			require.Len(t, result.Organizations, 1)
			require.Equal(t, "org-b", result.Organizations[0].ID)
			require.Equal(t, map[string]bool{authz.PermissionWorkbenchSourceAccountManage: tc.want, authz.PermissionWorkbenchChatUse: tc.chatUse, "storeServiceEnterpriseFunding": tc.authorizer.IsTenantAdmin(tc.user, []string{tc.role})}, result.Organizations[0].Capabilities)
		})
	}
}

func TestStoreServiceFundingProjectionUsesTheCommandAuthorizerForEachGrant(t *testing.T) {
	authorizer, err := authz.NewListingKitAuthorizer([]string{"configured-user"}, []string{"configured-role"})
	require.NoError(t, err)
	for _, tc := range []struct{ user, role string }{
		{"member", "listingkit_operator"}, {"admin", "listingkit_admin"},
		{"configured-user", "custom-viewer"}, {"member", "configured-role"},
	} {
		t.Run(tc.user+"/"+tc.role, func(t *testing.T) {
			identity := authidentity.AuthenticatedIdentity{UserID: tc.user, HomeOrganizationID: "org-a", EffectiveOrganizationID: "org-b",
				OrganizationGrants: []authidentity.OrganizationGrant{{OrganizationID: "org-a", OrganizationName: "A", Roles: []string{"listingkit_admin"}}, {OrganizationID: "org-b", OrganizationName: "B", Roles: []string{tc.role}}},
			}
			response := serveHandler(t, http.MethodGet, "/api/v1/workbench/context", "", identity, NewHandlerWithWorkbenchAuthorizer(authorizer).GetContext)
			require.Equal(t, http.StatusOK, response.Code)
			var result struct {
				Organizations []struct {
					ID           string
					Capabilities map[string]bool
				}
			}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
			require.Len(t, result.Organizations, 2)
			require.Contains(t, result.Organizations[1].Capabilities, "storeServiceEnterpriseFunding")
			require.Equal(t, authorizer.IsTenantAdmin(tc.user, []string{tc.role}), result.Organizations[1].Capabilities["storeServiceEnterpriseFunding"])
			require.True(t, result.Organizations[0].Capabilities["storeServiceEnterpriseFunding"])
		})
	}
}

func TestAIWorkbenchAvailabilityReflectsMountedCurrentApplicationModule(t *testing.T) {
	handler := NewHandlerWithWorkbenchAuthorizer(authz.DefaultListingKitAuthorizer())
	identity := authidentity.AuthenticatedIdentity{UserID: "actor", HomeOrganizationID: "org-a", EffectiveOrganizationID: "org-a",
		OrganizationGrants: []authidentity.OrganizationGrant{{OrganizationID: "org-a", OrganizationName: "A", Roles: []string{"listingkit_operator"}}},
	}
	read := func() map[string]any {
		t.Helper()
		response := serveHandler(t, http.MethodGet, "/api/v1/workbench/context", "", identity, handler.GetContext)
		require.Equal(t, http.StatusOK, response.Code)
		var body map[string]any
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
		return body
	}
	require.NotContains(t, read(), "aiWorkbenchAvailable", "an optional module is absent by default")
	handler.SetAIWorkbenchAvailable(true)
	handler.SetAIWorkbenchAdmission(func(string) bool { return true })
	require.Equal(t, true, read()["aiWorkbenchAvailable"])
}

func TestAIWorkbenchPlanningReadinessFollowsSelectedOrganization(t *testing.T) {
	handler := NewHandlerWithWorkbenchAuthorizer(authz.DefaultListingKitAuthorizer())
	handler.SetAIWorkbenchAvailable(true)
	handler.SetAIWorkbenchAdmission(func(string) bool { return true })
	readOrganizations := []string{}
	handler.SetAIWorkbenchPlanningReadiness(func(_ context.Context, organizationID string) string {
		readOrganizations = append(readOrganizations, organizationID)
		if organizationID == "org-b" {
			return "NEEDS_CONFIGURATION"
		}
		return "AVAILABLE"
	})
	titleReadOrganizations := []string{}
	handler.SetAIWorkbenchTitleReadiness(func(_ context.Context, organizationID string) string {
		titleReadOrganizations = append(titleReadOrganizations, organizationID)
		if organizationID == "org-b" {
			return "NEEDS_CONFIGURATION"
		}
		return "AVAILABLE"
	})
	identity := authidentity.AuthenticatedIdentity{UserID: "actor", HomeOrganizationID: "org-a", EffectiveOrganizationID: "org-b",
		OrganizationGrants: []authidentity.OrganizationGrant{
			{OrganizationID: "org-a", OrganizationName: "A", Roles: []string{"listingkit_operator"}},
			{OrganizationID: "org-b", OrganizationName: "B", Roles: []string{"listingkit_operator"}},
		},
	}
	response := serveHandler(t, http.MethodGet, "/api/v1/workbench/context", "", identity, handler.GetContext)
	require.Equal(t, http.StatusOK, response.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Equal(t, "NEEDS_CONFIGURATION", body["aiWorkbenchPlanningReadiness"])
	require.Equal(t, "NEEDS_CONFIGURATION", body["aiWorkbenchTitleReadiness"])
	require.Equal(t, []string{"org-b"}, readOrganizations, "do not read another organization's credential for the current page")
	require.Equal(t, []string{"org-b"}, titleReadOrganizations)
	identity.EffectiveOrganizationID = "org-a"
	response = serveHandler(t, http.MethodGet, "/api/v1/workbench/context", "", identity, handler.GetContext)
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Equal(t, "AVAILABLE", body["aiWorkbenchPlanningReadiness"])
	require.Equal(t, "AVAILABLE", body["aiWorkbenchTitleReadiness"])
	require.Equal(t, []string{"org-b", "org-a"}, readOrganizations)
	require.Equal(t, []string{"org-b", "org-a"}, titleReadOrganizations)
}

func TestStoreObservationAvailabilityRequiresReadyAndSelectedPermission(t *testing.T) {
	handler := NewHandlerWithWorkbenchAuthorizer(authz.DefaultListingKitAuthorizer())
	ready := false
	handler.SetStoreObservationsReadiness(func() bool { return ready })
	identity := authidentity.AuthenticatedIdentity{UserID: "actor", HomeOrganizationID: "org-a", EffectiveOrganizationID: "org-a", OrganizationGrants: []authidentity.OrganizationGrant{{OrganizationID: "org-a", OrganizationName: "A", Roles: []string{"listingkit_admin"}}, {OrganizationID: "org-b", OrganizationName: "B", Roles: []string{}}}}
	read := func() map[string]any {
		response := serveHandler(t, http.MethodGet, "/api/v1/workbench/context", "", identity, handler.GetContext)
		require.Equal(t, http.StatusOK, response.Code)
		var result map[string]any
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
		return result
	}
	require.NotContains(t, read(), "storeObservationsAvailable")
	ready = true
	require.Equal(t, true, read()["storeObservationsAvailable"])
	require.NotContains(t, read(), "storeObservationsHistoryReadOnly")
	handler.SetStoreObservationsHistoryReadOnly(true)
	require.Equal(t, true, read()["storeObservationsHistoryReadOnly"])
	identity.EffectiveOrganizationID = "org-b"
	require.NotContains(t, read(), "storeObservationsAvailable", "another enterprise's permission must not advertise the current module")
	require.NotContains(t, read(), "storeObservationsHistoryReadOnly")
	identity.EffectiveOrganizationID = "org-a"
	ready = false
	require.NotContains(t, read(), "storeObservationsAvailable")
}

func TestAIWorkbenchAvailabilityRequiresSelectedOrganizationAdmission(t *testing.T) {
	handler := NewHandlerWithWorkbenchAuthorizer(authz.DefaultListingKitAuthorizer())
	handler.SetAIWorkbenchAvailable(true)
	handler.SetAIWorkbenchAdmission(func(organizationID string) bool { return organizationID == "org-a" })
	composeOrganizations := []string{}
	handler.SetAIWorkbenchGeneralComposeAvailable(func(org string) bool {
		composeOrganizations = append(composeOrganizations, org)
		return true
	})
	routeOrganizations := []string{}
	handler.SetAIWorkbenchCommerceRouteState(func(_ context.Context, org string) string {
		routeOrganizations = append(routeOrganizations, org)
		return "UNAVAILABLE"
	})
	readOrganizations := []string{}
	handler.SetAIWorkbenchPlanningReadiness(func(_ context.Context, organizationID string) string {
		readOrganizations = append(readOrganizations, organizationID)
		return "NEEDS_CONFIGURATION"
	})
	identity := authidentity.AuthenticatedIdentity{UserID: "actor", HomeOrganizationID: "org-a", EffectiveOrganizationID: "org-a",
		OrganizationGrants: []authidentity.OrganizationGrant{
			{OrganizationID: "org-a", OrganizationName: "A", Roles: []string{"listingkit_operator"}},
			{OrganizationID: "org-b", OrganizationName: "B", Roles: []string{"listingkit_operator"}},
		},
	}
	read := func() map[string]any {
		response := serveHandler(t, http.MethodGet, "/api/v1/workbench/context", "", identity, handler.GetContext)
		require.Equal(t, http.StatusOK, response.Code)
		var body map[string]any
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
		return body
	}
	require.Equal(t, true, read()["aiWorkbenchAvailable"], "an admitted organization keeps Chat history access when its route needs configuration")
	require.Equal(t, "NEEDS_CONFIGURATION", read()["aiWorkbenchPlanningReadiness"])
	require.NotContains(t, read(), "aiWorkbenchGeneralComposeAvailable", "read-only or retired role must not advertise sending")
	identity.OrganizationGrants[0].Roles = []string{"listingkit_admin"}
	body := read()
	require.Equal(t, true, body["aiWorkbenchGeneralComposeAvailable"])
	require.Equal(t, "UNAVAILABLE", body["aiWorkbenchCommerceRouteState"])
	require.NotContains(t, body, "aiWorkbenchExecutionKind")
	identity.EffectiveOrganizationID = "org-b"
	require.NotContains(t, read(), "aiWorkbenchAvailable", "a valid but non-admitted organization must not advertise Chat or Task Center")
	require.NotContains(t, read(), "aiWorkbenchPlanningReadiness")
	absent := read()
	require.NotContains(t, absent, "aiWorkbenchGeneralComposeAvailable")
	require.NotContains(t, absent, "aiWorkbenchCommerceRouteState")
	require.Equal(t, []string{"org-a"}, routeOrganizations)
	require.Equal(t, []string{"org-a", "org-a", "org-a", "org-a"}, readOrganizations, "do not resolve a non-admitted organization's model route")
	require.Equal(t, []string{"org-a"}, composeOrganizations)
}

func TestSourceAccountCapabilityDoesNotUseHomeOrAnotherOrganizationRole(t *testing.T) {
	response := serveHandler(t, http.MethodGet, "/api/v1/workbench/context", "", authidentity.AuthenticatedIdentity{
		UserID: "actor", HomeOrganizationID: "org-a", EffectiveOrganizationID: "org-b",
		OrganizationGrants: []authidentity.OrganizationGrant{
			{OrganizationID: "org-a", OrganizationName: "A", Roles: []string{"listingkit_admin"}},
			{OrganizationID: "org-b", OrganizationName: "B", Roles: []string{"listingkit_viewer"}},
		},
	}, NewHandlerWithWorkbenchAuthorizer(authz.DefaultListingKitAuthorizer()).GetContext)
	var result struct {
		Organizations []struct{ Capabilities map[string]bool }
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	require.Equal(t, map[string]bool{authz.PermissionWorkbenchSourceAccountManage: true, authz.PermissionWorkbenchChatUse: true, "storeServiceEnterpriseFunding": true}, result.Organizations[0].Capabilities)
	require.Equal(t, map[string]bool{authz.PermissionWorkbenchSourceAccountManage: false, authz.PermissionWorkbenchChatUse: false, "storeServiceEnterpriseFunding": false}, result.Organizations[1].Capabilities)
}

type workbenchBodyBoundaryReader struct {
	payload          []byte
	offset           int
	readsPastPayload int
}

func TestWorkbenchContextExposesConfiguredPlatformAdminToBrowserRoleChecks(t *testing.T) {
	authorizer, err := authz.NewListingKitAuthorizer([]string{"configured-user"}, []string{"configured-role"})
	require.NoError(t, err)
	response := serveHandler(t, http.MethodGet, "/api/v1/workbench/context", "", authidentity.AuthenticatedIdentity{
		UserID:                  "configured-user",
		HomeOrganizationID:      "org-a",
		EffectiveOrganizationID: "org-a",
		OrganizationGrants:      []authidentity.OrganizationGrant{{OrganizationID: "org-a", OrganizationName: "Organization A", Roles: []string{"custom-role"}}},
	}, NewHandlerWithWorkbenchAuthorizer(authorizer).GetContext)

	require.Equal(t, http.StatusOK, response.Code)
	var result contextResponse
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	require.Equal(t, []string{"custom-role"}, result.Organizations[0].Roles)
	require.Contains(t, result.Organizations[0].Permissions, authz.PermissionWorkbenchStoreDelete)
	require.Contains(t, result.Organizations[0].Permissions, authz.PermissionWorkbenchKnowledgeManage)
	require.Contains(t, result.Organizations[0].Permissions, authz.PermissionListingKitPlatformAdm)

}

func TestPlatformMaintenancePermissionProjectionUsesInjectedAuthorityPerOrganization(t *testing.T) {
	authorizer, err := authz.NewListingKitAuthorizer([]string{"configured-user"}, []string{"configured-role"})
	require.NoError(t, err)
	for _, tc := range []struct {
		name, user, homeRole, selectedRole string
		wantHome, wantSelected             bool
	}{
		{"platform role in home only", "member", "platform_admin", "listingkit_admin", true, false},
		{"configured role in selected only", "member", "listingkit_admin", "configured-role", false, true},
		{"configured user", "configured-user", "listingkit_admin", "listingkit_admin", true, true},
		{"ordinary enterprise admin", "member", "listingkit_admin", "listingkit_admin", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			identity := authidentity.AuthenticatedIdentity{
				UserID: tc.user, HomeOrganizationID: "org-a", EffectiveOrganizationID: "org-b",
				Roles: []string{"platform_admin"}, // Global claims must not replace each verified enterprise grant.
				OrganizationGrants: []authidentity.OrganizationGrant{
					{OrganizationID: "org-a", Roles: []string{tc.homeRole}},
					{OrganizationID: "org-b", Roles: []string{tc.selectedRole}},
				},
			}
			response := serveHandler(t, http.MethodGet, "/api/v1/workbench/context", "", identity, NewHandlerWithWorkbenchAuthorizer(authorizer).GetContext)
			require.Equal(t, http.StatusOK, response.Code)
			var result contextResponse
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
			require.Len(t, result.Organizations, 2)
			for i, want := range []bool{tc.wantHome, tc.wantSelected} {
				require.Equal(t, identity.OrganizationGrants[i].OrganizationID, result.Organizations[i].ID)
				require.Equal(t, want, slices.Contains(result.Organizations[i].Permissions, authz.PermissionListingKitPlatformAdm))
				require.Equal(t, identity.OrganizationGrants[i].Roles, result.Organizations[i].Roles, "permission projection must not rewrite roles")
			}
		})
	}
}

func TestKnowledgeManagementRoleProjectionMatchesAuthorityPerOrganization(t *testing.T) {
	authorizer, err := authz.NewListingKitAuthorizer([]string{"configured-user"}, []string{"configured-role"})
	require.NoError(t, err)
	for _, tc := range []struct{ user, role string }{
		{"reader", "listingkit_viewer"}, {"reader", "listingkit_operator"},
		{"reader", "listingkit_admin"}, {"reader", "platform_admin"},
		{"reader", "admin"}, {"reader", ""},
		{"configured-user", "listingkit_operator"}, {"reader", "configured-role"},
	} {
		t.Run(tc.user+"/"+tc.role, func(t *testing.T) {
			grants := []authidentity.OrganizationGrant{
				{OrganizationID: "org-a", Roles: []string{"listingkit_admin"}},
				{OrganizationID: "org-b", Roles: []string{tc.role}},
			}
			response := serveHandler(t, http.MethodGet, "/api/v1/workbench/context", "", authidentity.AuthenticatedIdentity{
				UserID: tc.user, HomeOrganizationID: "org-a", EffectiveOrganizationID: "org-b", OrganizationGrants: grants,
			}, NewHandlerWithWorkbenchAuthorizer(authorizer).GetContext)
			require.Equal(t, http.StatusOK, response.Code)
			var result contextResponse
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
			require.Len(t, result.Organizations, len(grants))
			for i, organization := range result.Organizations {
				visible := slices.Contains(organization.Permissions, authz.PermissionWorkbenchKnowledgeManage)
				require.Equal(t, authz.AllowedOrganization(context.Background(), authorizer, tc.user, organization.ID, grants[i].Roles, authz.PermissionWorkbenchKnowledgeManage), visible, organization.ID)
			}
		})
	}
}

func (reader *workbenchBodyBoundaryReader) Read(buffer []byte) (int, error) {
	if reader.offset >= len(reader.payload) {
		reader.readsPastPayload++
		return 0, io.EOF
	}
	read := copy(buffer, reader.payload[reader.offset:])
	reader.offset += read
	return read, nil
}

func TestWorkbenchContextModuleRegistersBothPoliciesExactlyOnce(t *testing.T) {
	module := NewModule(NewHandler())
	require.False(t, module.Enabled(&config.Config{}))
	require.True(t, module.Enabled(&config.Config{Workbench: config.WorkbenchConfig{Enabled: true}}))
	registry := modulecontract.NewRegistry()
	require.NoError(t, module.Register(registry))

	routes := registry.Routes()
	require.Len(t, routes, 4)
	require.Equal(t, http.MethodGet, routes[0].Method)
	require.Equal(t, "/api/v1/workbench/context", routes[0].Path)
	require.Equal(t, httproute.AuthPolicyVerifiedIdentity, routes[0].AuthPolicy)
	require.Equal(t, httproute.OrganizationAccessPolicyContextRead, routes[0].OrganizationAccessPolicy)
	require.Nil(t, routes[0].OrganizationTargetResolver)
	require.Equal(t, http.MethodPut, routes[1].Method)
	require.Equal(t, "/api/v1/workbench/context/effective-organization", routes[1].Path)
	require.Equal(t, httproute.AuthPolicyVerifiedIdentity, routes[1].AuthPolicy)
	require.Equal(t, httproute.OrganizationAccessPolicyLiveSwitch, routes[1].OrganizationAccessPolicy)
	require.NotNil(t, routes[1].OrganizationTargetResolver)
}

func TestWorkbenchContextSwitchTargetStrictlyRejectsUntrustedCandidatesAndRestoresBody(t *testing.T) {
	testCases := []struct {
		name   string
		body   string
		header string
	}{
		{name: "unknown field", body: `{"organizationId":"org-a","extra":true}`},
		{name: "duplicate field", body: `{"organizationId":"org-a","organizationId":"org-b"}`},
		{name: "wrong field casing", body: `{"OrganizationId":"org-a"}`},
		{name: "blank id", body: `{"organizationId":"   "}`},
		{name: "trailing JSON", body: `{"organizationId":"org-a"}{"organizationId":"org-b"}`},
		{name: "missing body", body: ``},
		{name: "header mismatch", body: `{"organizationId":"org-a"}`, header: "org-b"},
	}
	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodPut, "/api/v1/workbench/context/effective-organization", strings.NewReader(tt.body))
			request.Header.Set("X-Requested-Organization-ID", tt.header)

			_, err := ResolveSwitchOrganizationTarget(request)

			require.Error(t, err)
			restored, readErr := io.ReadAll(request.Body)
			require.NoError(t, readErr)
			require.Equal(t, tt.body, string(restored))
		})
	}
}

func TestWorkbenchContextSwitchTargetAcceptsExactBodyAndMatchingHeader(t *testing.T) {
	const body = `{"organizationId":"org-a"}`
	request := httptest.NewRequest(http.MethodPut, "/api/v1/workbench/context/effective-organization", strings.NewReader(body))
	request.Header.Set("X-Requested-Organization-ID", "org-a")

	target, err := ResolveSwitchOrganizationTarget(request)

	require.NoError(t, err)
	require.Equal(t, "org-a", target)
	restored, readErr := io.ReadAll(request.Body)
	require.NoError(t, readErr)
	require.Equal(t, body, string(restored))
}

func TestWorkbenchContextSwitchTargetRejects4097ByteBodyWithoutReadingPastLimit(t *testing.T) {
	reader := &workbenchBodyBoundaryReader{payload: []byte(strings.Repeat("x", 4097))}
	request := httptest.NewRequest(http.MethodPut, "/api/v1/workbench/context/effective-organization", reader)

	_, err := ResolveSwitchOrganizationTarget(request)

	require.Error(t, err)
	require.Zero(t, reader.readsPastPayload)
}

func TestWorkbenchContextSwitchTargetAccepts4096ByteBodyAndRestoresIt(t *testing.T) {
	body := `{"organizationId":"` + strings.Repeat("a", 4075) + `"}`
	require.Len(t, body, 4096)
	request := httptest.NewRequest(http.MethodPut, "/api/v1/workbench/context/effective-organization", strings.NewReader(body))

	target, err := ResolveSwitchOrganizationTarget(request)

	require.NoError(t, err)
	require.Equal(t, strings.Repeat("a", 4075), target)
	restored, readErr := io.ReadAll(request.Body)
	require.NoError(t, readErr)
	require.Equal(t, body, string(restored))
}

func TestWorkbenchContextSwitchTargetDeadlineClosesSlowBody(t *testing.T) {
	body := &workbenchBlockingBody{closed: make(chan struct{})}
	request := httptest.NewRequest(http.MethodPut, "/api/v1/workbench/context/effective-organization", body)
	done := make(chan error, 1)
	go func() {
		_, err := httproute.WithRequestBodyReadTimeoutResolver(5*time.Millisecond, ResolveSwitchOrganizationTarget)(request)
		done <- err
	}()

	select {
	case err := <-done:
		require.Error(t, err)
	case <-time.After(250 * time.Millisecond):
		_ = body.Close()
		t.Fatal("slow request body was not interrupted")
	}
}

type workbenchBlockingBody struct{ closed chan struct{} }

func (body *workbenchBlockingBody) Read([]byte) (int, error) {
	<-body.closed
	return 0, io.ErrClosedPipe
}

func (body *workbenchBlockingBody) Close() error {
	select {
	case <-body.closed:
	default:
		close(body.closed)
	}
	return nil
}

func TestWorkbenchContextGetProjectsOnlyPublicIdentityContract(t *testing.T) {
	response := serveHandler(t, http.MethodGet, "/api/v1/workbench/context", "", authidentity.AuthenticatedIdentity{
		UserID:                  "user-1",
		HomeOrganizationID:      "org-a",
		EffectiveOrganizationID: "org-b",
		TenantID:                "org-b",
		Roles:                   []string{"listingkit_editor"},
		TokenExpiresAt:          time.Unix(2_000_000_000, 0),
		OrganizationGrants: []authidentity.OrganizationGrant{
			{OrganizationID: "org-a", OrganizationName: "Organization A", ProjectID: "project-secret", Roles: []string{"listingkit_admin"}},
		},
	}, NewHandlerWithWorkbenchAuthorizer(&authz.ListingKitAuthorizer{}).GetContext)

	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `{
		"user":{"id":"user-1"},
		"homeOrganizationId":"org-a",
		"effectiveOrganizationId":"org-b",
		"selectionRequired":false,
		"organizations":[{"id":"org-a","name":"Organization A","roles":["listingkit_admin"],"permissions":[],"capabilities":{"workbench.source_account.manage":false,"workbench.chat.use":false,"storeServiceEnterpriseFunding":true}}]
	}`, response.Body.String())
	for _, forbidden := range []string{"project-secret", "tokenExpiresAt", "authorizationId", `"source":`, "bearer"} {
		require.NotContains(t, response.Body.String(), forbidden)
	}
}

func TestWorkbenchContextGetReturnsSelectionRequiredWithNullEffectiveOrganization(t *testing.T) {
	response := serveHandler(t, http.MethodGet, "/api/v1/workbench/context", "", authidentity.AuthenticatedIdentity{
		UserID:             "user-1",
		HomeOrganizationID: "org-home-without-grant",
		OrganizationGrants: []authidentity.OrganizationGrant{
			{OrganizationID: "org-a", OrganizationName: "Organization A", Roles: []string{"role-a"}},
			{OrganizationID: "org-b", OrganizationName: "Organization B", Roles: []string{"role-b"}},
		},
	}, NewHandlerWithWorkbenchAuthorizer(&authz.ListingKitAuthorizer{}).GetContext)

	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `{
		"user":{"id":"user-1"},
		"homeOrganizationId":"org-home-without-grant",
		"effectiveOrganizationId":null,
		"selectionRequired":true,
		"organizations":[
			{"id":"org-a","name":"Organization A","roles":["role-a"],"permissions":[],"capabilities":{"workbench.source_account.manage":false,"workbench.chat.use":false,"storeServiceEnterpriseFunding":false}},
			{"id":"org-b","name":"Organization B","roles":["role-b"],"permissions":[],"capabilities":{"workbench.source_account.manage":false,"workbench.chat.use":false,"storeServiceEnterpriseFunding":false}}
		]
	}`, response.Body.String())
}

func TestWorkbenchContextGetReturnsExplicitNoAccessWithOrganizationsArray(t *testing.T) {
	response := serveHandler(t, http.MethodGet, "/api/v1/workbench/context", "", authidentity.AuthenticatedIdentity{
		UserID:             "user-1",
		HomeOrganizationID: "org-a",
	}, NewHandlerWithWorkbenchAuthorizer(&authz.ListingKitAuthorizer{}).GetContext)

	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `{
		"user":{"id":"user-1"},
		"homeOrganizationId":"org-a",
		"effectiveOrganizationId":null,
		"selectionRequired":false,
		"organizations":[]
	}`, response.Body.String())
}

func TestWorkbenchContextPutReturnsSamePublicContractAfterLiveSwitch(t *testing.T) {
	response := serveHandler(t, http.MethodPut, "/api/v1/workbench/context/effective-organization", `{"organizationId":"org-b"}`, authidentity.AuthenticatedIdentity{
		UserID:                  "user-1",
		HomeOrganizationID:      "org-a",
		EffectiveOrganizationID: "org-b",
		OrganizationGrants: []authidentity.OrganizationGrant{
			{OrganizationID: "org-b", OrganizationName: "Organization B", Roles: []string{"listingkit_admin"}},
		},
	}, NewHandlerWithWorkbenchAuthorizer(&authz.ListingKitAuthorizer{}).SwitchEffectiveOrganization)

	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `{
		"user":{"id":"user-1"},
		"homeOrganizationId":"org-a",
		"effectiveOrganizationId":"org-b",
		"selectionRequired":false,
		"organizations":[{"id":"org-b","name":"Organization B","roles":["listingkit_admin"],"permissions":[],"capabilities":{"workbench.source_account.manage":false,"workbench.chat.use":false,"storeServiceEnterpriseFunding":true}}]
	}`, response.Body.String())
}

func serveHandler(t *testing.T, method string, path string, body string, identity authidentity.AuthenticatedIdentity, handler gin.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Handle(method, path, func(c *gin.Context) {
		c.Request = c.Request.WithContext(authidentity.WithAuthenticatedIdentity(c.Request.Context(), identity))
		c.Next()
	}, handler)
	response := httptest.NewRecorder()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	router.ServeHTTP(response, request)
	return response
}

func TestBrowserInventoryContextOnlyExposesCurrentAdminCapability(t *testing.T) {
	a, err := authz.NewListingKitAuthorizer([]string{"configured-user"}, []string{})
	require.NoError(t, err)
	h := NewHandlerWithWorkbenchAuthorizer(a)
	h.SetBrowserKernelCatalogOnly(true)
	identity := authidentity.AuthenticatedIdentity{UserID: "configured-user", HomeOrganizationID: "org-a", EffectiveOrganizationID: "org-a", OrganizationGrants: []authidentity.OrganizationGrant{{OrganizationID: "org-a", OrganizationName: "A", Roles: []string{"member"}}}}
	read := func() map[string]any {
		response := serveHandler(t, http.MethodGet, "/api/v1/workbench/context", "", identity, h.GetContext)
		require.Equal(t, 200, response.Code)
		var body map[string]any
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
		return body
	}
	require.Equal(t, true, read()["browserKernelCatalogOnly"])
	identity.UserID = "ordinary-user"
	require.NotContains(t, read(), "browserKernelCatalogOnly")
}
