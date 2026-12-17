package routeconfiguration

import (
	"context"
	"strings"
	"testing"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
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
