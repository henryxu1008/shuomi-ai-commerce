package channelcredentialstore

import (
	"testing"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/stretchr/testify/require"
)

func TestPresetImageCredentialIsolation(t *testing.T) {
	ctx := t.Context()
	db, store := channelFixture(t)
	require.NoError(t, InstallRegistrations(ctx, db))
	require.True(t, GRSaiImageRegistrationEnabled(ctx, db))
	_, err := EnableProviderPresetRegistration(ctx, db)
	require.NoError(t, err)
	_, err = EnablePlatformTextSetupRegistration(ctx, db)
	require.NoError(t, err)
	manager, err := cred.NewManagement(store, store, nil)
	require.NoError(t, err)
	var scopes []cred.PresetRegistrationScope
	for _, org := range []string{"org", cred.PlatformOwner} {
		for _, template := range providerpreset.Templates() {
			scopes = append(scopes, cred.PresetRegistrationScope{OrganizationID: org, Template: template})
		}
	}
	manager, err = manager.WithRegistrations(store, store).WithPresetRegistrationScopes(true, scopes)
	require.NoError(t, err)
	manager, err = manager.WithPlatformTextSetupScopes(true, []string{providerpreset.PlatformGRSaiTextSetup})
	require.NoError(t, err)
	for _, org := range []string{"org", cred.PlatformOwner} {
		template := cred.GRSaiImageTemplate
		if org == cred.PlatformOwner {
			template = providerpreset.PlatformGRSaiTextSetup
		}
		for _, id := range append(providerpreset.Templates(), template) {
			secret := "synthetic-" + org + "-" + id
			out, err := manager.CreateRegistration(ctx, org, "actor", "register-"+id, cred.RegistrationInput{Template: id, Name: "test", APIKey: secret})
			require.NoError(t, err)
			m, err := store.Metadata(ctx, org, out.Connection.ConnectionID)
			require.NoError(t, err)
			got, err := store.ResolveAbilityImage(ctx, m)
			if !ai.PresetImageProvider(m.Provider) {
				require.ErrorIs(t, err, cred.ErrChanged)
				require.Empty(t, got)
				continue
			}
			require.NoError(t, err, id)
			require.Equal(t, secret, got.APIKey)
			require.Equal(t, m, got.Metadata)
			if m.OwnedGRSaiImageAccount() {
				_, err = store.ResolveOwnedText(ctx, m)
				require.ErrorIs(t, err, cred.ErrChanged)
			}
			m.Revision++
			_, err = store.ResolveAbilityImage(ctx, m.WithIdentity())
			require.ErrorIs(t, err, cred.ErrChanged)
		}
	}
	other, err := manager.CreateRegistration(ctx, "org", "actor", "domestic", cred.RegistrationInput{Template: cred.GRSaiImageTemplate, Name: "cn", BaseURL: ai.GRSaiProductImageChinaBaseURL, APIKey: "synthetic-cn"})
	require.NoError(t, err)
	m, err := store.Metadata(ctx, "org", other.Connection.ConnectionID)
	require.NoError(t, err)
	_, err = store.ResolveAbilityImage(ctx, m)
	require.ErrorIs(t, err, cred.ErrChanged)
}
