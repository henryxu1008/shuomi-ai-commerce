package httpapi

import (
	"encoding/json"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/stretchr/testify/require"
	"net/http"
	"testing"
)

func TestCockpitAvailabilityRequiresMountedModuleAndSelectedOrganization(t *testing.T) {
	h := NewHandlerWithWorkbenchAuthorizer(authz.DefaultListingKitAuthorizer())
	id := authidentity.AuthenticatedIdentity{UserID: "actor", HomeOrganizationID: "org-a", EffectiveOrganizationID: "org-a", OrganizationGrants: []authidentity.OrganizationGrant{{OrganizationID: "org-a", OrganizationName: "A", Roles: []string{"listingkit_admin"}}}}
	read := func() map[string]any {
		w := serveHandler(t, http.MethodGet, "/api/v1/workbench/context", "", id, h.GetContext)
		require.Equal(t, 200, w.Code)
		var body map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		return body
	}
	require.NotContains(t, read(), "operationsCockpitAvailable")
	h.SetOperationsCockpitAvailable(true)
	require.Equal(t, true, read()["operationsCockpitAvailable"])
	id.EffectiveOrganizationID = ""
	id.OrganizationGrants = nil
	require.NotContains(t, read(), "operationsCockpitAvailable")
}

func TestStorageAvailabilityRequiresAdmittedModuleAndSelectedOrganization(t *testing.T) {
	h := NewHandlerWithWorkbenchAuthorizer(authz.DefaultListingKitAuthorizer())
	id := authidentity.AuthenticatedIdentity{UserID: "actor", HomeOrganizationID: "org-a", EffectiveOrganizationID: "org-a", OrganizationGrants: []authidentity.OrganizationGrant{{OrganizationID: "org-a", OrganizationName: "A", Roles: []string{"listingkit_admin"}}}}
	read := func() map[string]any {
		w := serveHandler(t, http.MethodGet, "/api/v1/workbench/context", "", id, h.GetContext)
		require.Equal(t, 200, w.Code)
		var body map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		return body
	}
	require.NotContains(t, read(), "storageCapacityAvailable")
	h.SetStorageCapacityAvailable(true)
	require.Equal(t, true, read()["storageCapacityAvailable"])
	h.SetStorageCapacityAvailable(false)
	require.NotContains(t, read(), "storageCapacityAvailable")
	h.SetStorageCapacityAvailable(true)
	id.EffectiveOrganizationID = ""
	id.OrganizationGrants = nil
	require.NotContains(t, read(), "storageCapacityAvailable")
}

func TestImageAnalysisAvailabilityRequiresMountedRoutesAndEffectivePermission(t *testing.T) {
	h := NewHandlerWithWorkbenchAuthorizer(authz.DefaultListingKitAuthorizer())
	id := authidentity.AuthenticatedIdentity{UserID: "actor", HomeOrganizationID: "org-a", EffectiveOrganizationID: "org-a",
		OrganizationGrants: []authidentity.OrganizationGrant{
			{OrganizationID: "org-a", OrganizationName: "A", Roles: []string{"listingkit_admin"}},
			{OrganizationID: "org-b", OrganizationName: "B", Roles: []string{"listingkit_viewer"}},
		},
	}
	read := func() map[string]any {
		w := serveHandler(t, http.MethodGet, "/api/v1/workbench/context", "", id, h.GetContext)
		require.Equal(t, http.StatusOK, w.Code)
		var body map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
		return body
	}

	h.SetImageDeliveryTasksAvailable(true)
	body := read()
	require.Equal(t, true, body["imageDeliveryTasksAvailable"])
	require.NotContains(t, body, "imageAnalysisAvailable")

	h.SetImageDeliveryTasksAvailable(false)
	h.SetImageAnalysisAvailable(true)
	body = read()
	require.Equal(t, true, body["imageAnalysisAvailable"])
	require.NotContains(t, body, "imageDeliveryTasksAvailable")

	id.EffectiveOrganizationID = "org-b"
	require.NotContains(t, read(), "imageAnalysisAvailable")
	id.EffectiveOrganizationID = ""
	require.NotContains(t, read(), "imageAnalysisAvailable")
	id.EffectiveOrganizationID = "org-a"
	id.OrganizationGrants[0].Roles = []string{"listingkit_viewer"}
	require.NotContains(t, read(), "imageAnalysisAvailable")
}
