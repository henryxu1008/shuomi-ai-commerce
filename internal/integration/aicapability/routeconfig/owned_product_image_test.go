package routeconfiguration

import (
	"context"
	"strconv"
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

	catalog.Managed.OwnedImageEvidence = []OwnedImageEvidence{{
		OrganizationID: org, ConnectionID: id, CredentialReference: f.meta.Reference, EndpointDigest: f.meta.EndpointDigest,
		Model: "synthetic-image-v3", Version: "fixture-v1", MaximumReferences: 2,
	}}
	require.NoError(t, ValidateOwnedImageEvidence(catalog.Managed.OwnedImageEvidence))
	configured, err := catalog.ReadOwnedProductImages(t.Context(), org)
	require.NoError(t, err)
	require.Len(t, configured, 3)
	require.Equal(t, options, configured[:2])
	require.Equal(t, "synthetic-image-v3", configured[2].Model)
	require.Equal(t, 2, configured[2].ConfiguredMaximumReferences)
	require.NotEqual(t, flare.RevisionID, configured[2].RevisionID)

	f.meta.Revision++
	f.meta = f.meta.WithIdentity()
	rotated, err := catalog.ReadOwnedProductImages(t.Context(), org)
	require.NoError(t, err)
	require.Len(t, rotated, 2)

	other, err := catalog.ReadOwnedProductImages(t.Context(), "other-org")
	require.NoError(t, err)
	require.Empty(t, other)
	f.meta.Enabled = false
	revoked, err := catalog.ReadOwnedProductImages(t.Context(), org)
	require.NoError(t, err)
	require.Empty(t, revoked)
}

func TestOwnedImageEvidenceRejectsDuplicateModelsAndExcessOptions(t *testing.T) {
	const org = "test-org"
	id := aicapability.ScopedCommandID("uc-", "create-channel-v1", org, "editor", "key")
	meta := (credential.Metadata{OrganizationID: org, ConnectionID: id, Provider: "grsai", Channel: credential.GRSaiImageChannel,
		BaseURL: aicapability.GRSaiProductImageChinaBaseURL, Region: "cn", Account: "fixture", Revision: 1}).WithIdentity()
	first := OwnedImageEvidence{OrganizationID: org, ConnectionID: id, CredentialReference: meta.Reference, EndpointDigest: meta.EndpointDigest,
		Model: "fixture-0", Version: "fixture-v1", MaximumReferences: 3}
	require.Error(t, ValidateOwnedImageEvidence([]OwnedImageEvidence{first, first}))
	tooManyReferences := first
	tooManyReferences.MaximumReferences++
	require.Error(t, ValidateOwnedImageEvidence([]OwnedImageEvidence{tooManyReferences}))
	rows := make([]OwnedImageEvidence, MaximumExtraOwnedImageModelsPerOrganization+1)
	for i := range rows {
		rows[i] = first
		rows[i].Model = "fixture-" + strconv.Itoa(i)
	}
	require.NoError(t, ValidateOwnedImageEvidence(rows[:MaximumExtraOwnedImageModelsPerOrganization]))
	require.Error(t, ValidateOwnedImageEvidence(rows))
}

func TestOwnedOpenAIRequiresFreshOfficialProductImageApproval(t *testing.T) {
	const org = "test-org"
	id := aicapability.ScopedCommandID("uc-", "create-channel-v1", org, "editor", "key")
	f := &ownedImageCatalogFixture{row: credential.Registration{OrganizationID: org, ConnectionID: id, Template: credential.OfficialMiniTemplate, Name: "Text"},
		meta: (credential.Metadata{OrganizationID: org, ConnectionID: id, Provider: "openai", Channel: credential.OfficialOpenAIChannel, BaseURL: credential.OfficialOpenAIBaseURL, Region: "global", Account: "fixture", Enabled: true, KeyPresent: true, Revision: 1}).WithIdentity()}
	catalog := &SharedCatalog{Managed: &ManagedDefinitions{Registrations: f, Metadata: f}}
	read := func() []string {
		opts, err := catalog.ReadOwnedProductImages(t.Context(), org)
		require.NoError(t, err)
		var ids []string
		for _, o := range opts {
			require.Equal(t, id, o.ConnectionID)
			require.Equal(t, f.meta.Reference, o.CredentialVersion)
			require.Equal(t, aicapability.FlareImageProtocol, o.Protocol)
			ids = append(ids, o.RevisionID)
		}
		return ids
	}
	require.Empty(t, read())
	e := OwnedImageEvidence{Purpose: aicapability.OwnedFlarePurpose, OrganizationID: org, ConnectionID: id, CredentialReference: f.meta.Reference, EndpointDigest: f.meta.EndpointDigest, Model: aicapability.FlareImageModel, Version: "approval-1", MaximumReferences: 3}
	catalog.Managed.OwnedImageEvidence = []OwnedImageEvidence{e}
	require.NoError(t, ValidateOwnedImageEvidence(catalog.Managed.OwnedImageEvidence))
	initial := read()
	require.Len(t, initial, 1)
	for _, change := range []func(*OwnedImageEvidence){
		func(e *OwnedImageEvidence) { e.Purpose = "" }, func(e *OwnedImageEvidence) { e.Model = "other" }, func(e *OwnedImageEvidence) { e.OrganizationID = "other" },
		func(e *OwnedImageEvidence) { e.MaximumReferences = 9 }, func(e *OwnedImageEvidence) { e.EndpointDigest = ownedProductImageDigest("other") },
		func(e *OwnedImageEvidence) { e.CredentialReference = "old" },
	} {
		bad := e
		change(&bad)
		catalog.Managed.OwnedImageEvidence[0] = bad
		require.Empty(t, read())
	}
	catalog.Managed.OwnedImageEvidence[0] = e
	catalog.Managed.OwnedImageEvidence[0].MaximumReferences = 2
	require.NotEqual(t, initial, read())
	catalog.Managed.OwnedImageEvidence[0] = e
	catalog.Managed.OwnedImageEvidence[0].Version = "approval-2"
	require.NotEqual(t, initial, read())
	f.row.Template = "compatible"
	require.Empty(t, read())
	f.row.Template = credential.OfficialMiniTemplate
	f.meta.Revision++
	f.meta = f.meta.WithIdentity()
	require.Empty(t, read())
}
