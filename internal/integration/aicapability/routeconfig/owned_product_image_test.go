package routeconfiguration

import (
	"context"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
)

type ownedImageCatalogFixture struct {
	credential.RegistrationReader
	row  credential.Registration
	meta credential.Metadata
}

func (f *ownedImageCatalogFixture) Registrations(_ context.Context, org string) ([]credential.Registration, error) {
	if f.row.OrganizationID != org {
		return nil, nil
	}
	return []credential.Registration{f.row}, nil
}

func (f *ownedImageCatalogFixture) Metadata(_ context.Context, org, connection string) (credential.Metadata, error) {
	if f.meta.OrganizationID != org || f.meta.ConnectionID != connection {
		return credential.Metadata{}, credential.ErrNotFound
	}
	return f.meta, nil
}

func TestOwnedProductImageOptionsPreserveGRSaiRouteAndBindFlareSeparately(t *testing.T) {
	const org = "test-org"
	id := aicapability.ScopedCommandID("uc-", "create-channel-v1", org, "editor", "key")
	f := &ownedImageCatalogFixture{
		row: credential.Registration{OrganizationID: org, ConnectionID: id, Template: credential.GRSaiImageTemplate, Name: "GRSai"},
		meta: (credential.Metadata{OrganizationID: org, ConnectionID: id, Provider: "grsai", Channel: credential.GRSaiImageChannel,
			BaseURL: aicapability.GRSaiProductImageChinaBaseURL, Region: "cn", Account: "fixture", Enabled: true, KeyPresent: true, Revision: 1}).WithIdentity(),
	}
	catalog := &SharedCatalog{Managed: &ManagedDefinitions{Registrations: f, Metadata: f}}
	options, err := catalog.ReadOwnedProductImages(t.Context(), org)
	require.NoError(t, err)
	require.Len(t, options, 2)
	old, flare := options[0], options[1]
	require.Equal(t, aicapability.GRSaiProductImageModel, old.Model)
	require.Equal(t, ownedProductImageDigest(aicapability.GRSaiProductImageProtocol, org, id), old.BindingID)
	require.Equal(t, ownedProductImageDigest(old.BindingID, f.meta.Reference, f.meta.EndpointDigest), old.RevisionID)
	require.Equal(t, aicapability.GRSaiFlareProductImageModel, flare.Model)
	require.NotEqual(t, old.BindingID, flare.BindingID)
	require.NotEqual(t, old.RevisionID, flare.RevisionID)
	require.Equal(t, old.ConnectionID, flare.ConnectionID)
	require.Equal(t, old.CredentialVersion, flare.CredentialVersion)

	other, err := catalog.ReadOwnedProductImages(t.Context(), "other-org")
	require.NoError(t, err)
	require.Empty(t, other)
	f.meta.Enabled = false
	revoked, err := catalog.ReadOwnedProductImages(t.Context(), org)
	require.NoError(t, err)
	require.Empty(t, revoked)
}
