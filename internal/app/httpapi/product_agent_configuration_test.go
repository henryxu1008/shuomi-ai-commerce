package httpapi

import (
	"context"
	"encoding/json"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/stretchr/testify/require"
	"slices"
	"testing"
)

func TestProductAgentCatalogHasDistinctDefinitionsInCursorOrder(t *testing.T) {
	entries, err := (productAgentCatalog{}).ReadCatalog(context.Background())
	require.NoError(t, err)
	require.Len(t, entries, 9)
	for i := 1; i < len(entries); i++ {
		require.Less(t, entries[i-1].Definition.ID, entries[i].Definition.ID, "market cursors require canonical ID order without duplicate definitions")
	}
	schemas := map[string]string{}
	for _, entry := range entries {
		schemas[entry.Definition.ID] = entry.ParameterSchema
		if entry.Definition.ID == agentconfig.OwnIntakeAgentID {
			require.Equal(t, agentconfig.OwnIntakeDefinition(), entry.Definition)
			require.Empty(t, entry.Definition.AllowedTools)
		}
		if entry.Definition.ID == agentconfig.DiagnosisAgentID {
			require.Equal(t, agentconfig.DiagnosisAgentVersion, entry.Definition.Version)
			require.Equal(t, []commercetool.ToolRef{agentconfig.DiagnosisInspectToolRef()}, entry.Definition.AllowedTools, "diagnosis must not borrow another Agent's tools")
		}
		if entry.Definition.ID == agentconfig.ResearchAgentID {
			require.Equal(t, agentconfig.ResearchAgentVersion, entry.Definition.Version)
			require.Equal(t, []commercetool.ToolRef{agentconfig.ResearchInspectToolRef()}, entry.Definition.AllowedTools, "research must use its own bounded evidence tool")
		}
	}
	require.Equal(t, agentconfig.ArtworkParameterSchema, schemas[agentconfig.ArtworkAgentID])
	require.Equal(t, agentconfig.ImageParameterSchema, schemas[agentconfig.ImageAgentID])
	require.Equal(t, agentconfig.ParameterSchema, schemas["product.title.agent"])
	require.Equal(t, agentconfig.ContentParameterSchema, schemas[agentconfig.ContentAgentID])
	require.Equal(t, agentconfig.MaterialsParameterSchema, schemas[agentconfig.MaterialsAgentID])
	require.Equal(t, agentconfig.SelectionParameterSchema, schemas[agentconfig.SelectionAgentID])
	require.Equal(t, agentconfig.ResearchParameterSchema, schemas[agentconfig.ResearchAgentID])
	require.Equal(t, agentconfig.DiagnosisParameterSchema, schemas[agentconfig.DiagnosisAgentID])
	require.Equal(t, agentconfig.OwnIntakeActionVersion, schemas[agentconfig.OwnIntakeAgentID])
}

func TestProductAgentTemplateSelectionIsExplicitAndStartOnly(t *testing.T) {
	b := productAgentRequestBody{}
	ref, e := b.templateSelection("start")
	require.NoError(t, e)
	require.Nil(t, ref)
	b.TemplateSelection = json.RawMessage(`{"templateId":"8fc227bb-b572-4138-8e2a-5f1a0be98617","revision":"3"}`)
	ref, e = b.templateSelection("start")
	require.NoError(t, e)
	require.Equal(t, &agentconfig.TemplateRef{TemplateID: "8fc227bb-b572-4138-8e2a-5f1a0be98617", Revision: "3"}, ref)
	_, e = b.templateSelection("resume")
	require.Error(t, e)
	for _, raw := range []string{`null`, `{}`, `{"templateId":"8fc227bb-b572-4138-8e2a-5f1a0be98617","revision":3}`, `{"templateId":"8fc227bb-b572-4138-8e2a-5f1a0be98617","revision":"03"}`, `{"templateId":"8fc227bb-b572-4138-8e2a-5f1a0be98617","revision":"1","revision":"2"}`, `{"templateId":"8fc227bb-b572-4138-8e2a-5f1a0be98617","revision":"1","organizationId":"other"}`} {
		b.TemplateSelection = json.RawMessage(raw)
		_, e = b.templateSelection("start")
		require.Error(t, e, raw)
	}
}

func TestRestrictedArtworkRequiresMatchingDeploymentAndPreparedStores(t *testing.T) {
	for _, row := range []struct {
		app      *fullImageApplication
		org      string
		approved bool
	}{
		{nil, "one", false},
		{&fullImageApplication{restrictedOrganization: "one"}, "one", false},
		{&fullImageApplication{restrictedOrganization: "one", artworkOrganization: "one"}, "two", false},
		{&fullImageApplication{restrictedOrganization: "one", artworkOrganization: "two"}, "one", false},
		{&fullImageApplication{restrictedOrganization: "one", artworkOrganization: "one"}, "one", true},
	} {
		require.Equal(t, row.approved, row.app.artworkAllowed(row.org))
		require.False(t, row.app.restrictedArtworkReady([]string{row.org}))
	}
	for _, approved := range []bool{false, true} {
		entries, err := (productAgentCatalog{contentOnly: true, imageOrganization: "org", restrictedArtwork: approved}).ReadCatalog(authidentity.WithAuthenticatedIdentity(t.Context(), authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member"}))
		require.NoError(t, err)
		ids := []string{}
		for _, e := range entries {
			ids = append(ids, e.Definition.ID)
		}
		require.Contains(t, ids, agentconfig.ImageAgentID)
		require.Equal(t, approved, slices.Contains(ids, agentconfig.ArtworkAgentID))
		require.NotContains(t, ids, agentconfig.DiagnosisAgentID)
	}
}
