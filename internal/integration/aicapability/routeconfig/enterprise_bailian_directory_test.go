package routeconfiguration

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

type bailianDirectorySecretTrap struct{ t *testing.T }

func (s bailianDirectorySecretTrap) ResolveEnterpriseBailianDirectory(context.Context, credential.Metadata) (credential.Secret, error) {
	s.t.Fatal("invalid workspace reached secret resolution")
	return credential.Secret{}, credential.ErrChanged
}

func TestEnterpriseBailianRequiresDedicatedWorkspaceBeforeSecret(t *testing.T) {
	const org, id = "org-a", "uc-aaaaaaaa-aaaa-8aaa-aaaa-aaaaaaaaaaaa"
	reg := credential.Registration{OrganizationID: org, ConnectionID: id, Name: "Synthetic", Revision: 1, Template: credential.EnterpriseBailianCatalog}
	meta := &queryCredentials{}
	q := &ModelQuery{managed: &ManagedDefinitions{Registrations: platformImageRegistrations{registration: reg}}, metadata: meta}
	require.NoError(t, q.SetEnterpriseBailianDirectory(org, bailianDirectorySecretTrap{t}, nil))
	for _, workspace := range []string{"trial", "public", "dashscope", "unverified", "llm-", "LLM-test", "llm-demo.test", "llm-test/", "llm-ab#", "llm-abc\n", "llm-" + strings.Repeat("x", 60)} {
		base := "https://" + workspace + ".cn-beijing.maas.aliyuncs.com/api/v1"
		meta.row = (credential.Metadata{OrganizationID: org, ConnectionID: id, Account: "default", Provider: credential.BailianResponsesProvider, Region: credential.BailianResponsesRegion, Channel: credential.EnterpriseBailianCatalog, BaseURL: base, Enabled: true, KeyPresent: true, Revision: 1}).WithIdentity()
		require.Empty(t, credential.EnterpriseBailianCatalogBase(workspace), workspace)
		require.Empty(t, enterpriseBailianDirectoryURL(base, 1), workspace)
		require.False(t, reg.Matches(meta.row), workspace)
		require.False(t, q.EnterpriseBailianDirectoryTarget(org, credential.NewRegistrationResult(reg, meta.row).Connection), workspace)
		_, err := q.ListEnterpriseBailianDirectory(t.Context(), org, id, 1, 1, func(context.Context) bool { return true })
		require.ErrorIs(t, err, credential.ErrConflict, workspace)
	}
}

func TestEnterpriseBailianDoesNotEnableOpenAIQuery(t *testing.T) {
	var calls atomic.Int64
	openAI, secrets, reference := queryFixture(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"object":"model","id":"gpt-5.4-mini-2026-03-17","owned_by":"vendor"}`))
	}))
	definitions := &ManagedDefinitions{Catalog: openAI.catalog, Registrations: platformImageRegistrations{}, Metadata: secrets}
	pilot := definitions.LocalProviderCheck()
	openAI.WithManagedDefinitions(definitions)
	for _, q := range []*ModelQuery{pilot, openAI} {
		require.NoError(t, q.SetEnterpriseBailianDirectory("org-a", bailianDirectorySecretTrap{t}, nil))
	}
	model := credential.ManagedModel{ID: reference.ID, Version: reference.Version, Category: string(d.ModelCategoryText), Model: OpenAIQueryModel}
	single := credential.ManagedConnection{OrganizationID: "org-a", ConnectionID: secrets.row.ConnectionID, Channel: secrets.row.Channel, Provider: "openai", Models: []credential.ManagedModel{model}}
	model.ID = "um-aaaaaaaa-aaaa-8aaa-aaaa-aaaaaaaaaaaa"
	model.Version = d.ManagedTextBindingVersion
	managed := credential.ManagedConnection{OrganizationID: "org-a", ConnectionID: "uc-aaaaaaaa-aaaa-8aaa-aaaa-aaaaaaaaaaaa", Channel: secrets.row.Channel, Provider: "openai", BaseURL: secrets.row.BaseURL, Models: []credential.ManagedModel{model}, Registration: &credential.Registration{Template: credential.OfficialMiniTemplate}}
	allowed := func(context.Context) bool { return true }
	require.Nil(t, pilot.Target(managed))
	require.Nil(t, pilot.Target(single))
	_, err := pilot.Check(t.Context(), "org-a", single.ConnectionID, 2, reference, allowed)
	require.ErrorIs(t, err, credential.ErrUnavailable)
	managedRef := d.ModelBindingReference{ID: model.ID, Version: model.Version}
	_, err = pilot.Check(t.Context(), "org-a", managed.ConnectionID, 2, managedRef, allowed)
	require.ErrorIs(t, err, credential.ErrUnavailable)
	require.Zero(t, calls.Load())
	require.Equal(t, &managedRef, openAI.Target(managed))
	require.Equal(t, &reference, openAI.Target(single))
	result, err := openAI.Check(t.Context(), "org-a", single.ConnectionID, 2, reference, allowed)
	require.NoError(t, err)
	require.Equal(t, "found", result.Status)
	require.EqualValues(t, 1, calls.Load())
}
