package channelcredentialstore

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"

	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestProviderPresetUpgradeAndRegistrationTransaction(t *testing.T) {
	ctx := context.Background()
	db, store := channelFixture(t)
	require.NoError(t, InstallRegistrations(ctx, db))
	_, err := EnableBailianResponsesRegistration(ctx, db)
	require.NoError(t, err)
	base, err := cred.NewManagement(store, store, nil)
	require.NoError(t, err)
	base = base.WithRegistrations(store, store)
	legacy, err := base.CreateRegistration(ctx, "enterprise-a", "operator", "legacy", cred.RegistrationInput{Template: cred.OfficialMiniTemplate, Name: "旧渠道", APIKey: "synthetic-legacy-key"})
	require.NoError(t, err)
	const first = "deepseek-official-chat-v1"
	input := cred.RegistrationInput{Template: first, Name: "新渠道", APIKey: "synthetic-preset-key"}
	require.False(t, ProviderPresetRegistrationEnabled(ctx, db))
	// A prepared manager must derive readiness from the store. Even if that
	// caller incorrectly supplies true, the old CHECK rolls back all writes.
	fixtureScope := []cred.PresetRegistrationScope{{OrganizationID: "enterprise-a", Template: first}}
	experiment, err := base.WithPresetRegistrationScopes(true, fixtureScope)
	require.NoError(t, err)
	_, err = experiment.CreateRegistration(ctx, "enterprise-a", "operator", "rejected-key", input)
	require.Error(t, err)
	_, err = base.RegistrationReceipt(ctx, "enterprise-a", "operator", "rejected-key")
	require.ErrorIs(t, err, cred.ErrNotFound)
	var count int64
	require.NoError(t, db.Model(&ConnectionRow{}).Count(&count).Error)
	require.EqualValues(t, 1, count)
	require.True(t, BailianResponsesRegistrationEnabled(ctx, db))

	// Only the existing schema owner may widen its own registration constraint.
	u, err := url.Parse(db.Dialector.(*postgres.Dialector).Config.DSN)
	require.NoError(t, err)
	u.User = url.UserPassword("fixture1089", "synthetic1089")
	admin, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	connection, err := admin.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, connection.Close()) })
	_, err = EnableProviderPresetRegistration(ctx, admin)
	require.ErrorIs(t, err, cred.ErrUnavailable)

	changed, err := EnableProviderPresetRegistration(ctx, db)
	require.NoError(t, err)
	require.True(t, changed)
	require.True(t, ProviderPresetRegistrationEnabled(ctx, db))
	changed, err = EnableProviderPresetRegistration(ctx, db)
	require.NoError(t, err)
	require.False(t, changed)
	require.True(t, BailianResponsesRegistrationEnabled(ctx, db))

	// A partial/edited CHECK may never be auto-repaired or called installed.
	// This edit is inside a savepoint fixture transaction, not an installer.
	require.ErrorIs(t, db.Transaction(func(tx *gorm.DB) error {
		q := strings.Replace(registrationTemplateList(templateGRSaiImage|templateBailianResponses|templateProviderPresets), "'ark-beijing-chat-v1'", "'ark-beijing- chat-v1'", 1)
		require.NoError(t, tx.Exec("ALTER TABLE public.ai_channel_registrations DROP CONSTRAINT ai_channel_registrations_template_check, ADD CONSTRAINT ai_channel_registrations_template_check CHECK (template IN ("+q+"))").Error)
		require.False(t, ProviderPresetRegistrationEnabled(ctx, tx))
		old, err := registrationTemplateConstraint(ctx, tx)
		require.Error(t, err)
		require.Empty(t, old)
		_, err = EnableProviderPresetRegistration(ctx, tx)
		require.ErrorIs(t, err, cred.ErrUnavailable)
		return cred.ErrConflict
	}), cred.ErrConflict)
	require.True(t, ProviderPresetRegistrationEnabled(ctx, db))

	scopes := append(fixtureScope, cred.PresetRegistrationScope{OrganizationID: cred.PlatformOwner, Template: first})
	for _, template := range providerpreset.Templates() {
		if template != first {
			scopes = append(scopes, cred.PresetRegistrationScope{OrganizationID: "enterprise-a", Template: template})
		}
	}
	active, err := base.WithPresetRegistrationScopes(ProviderPresetRegistrationEnabled(ctx, db), scopes)
	require.NoError(t, err)
	_, err = base.CreateRegistration(ctx, "enterprise-a", "operator", "still-closed", input)
	require.Error(t, err)

	// Direct store access cannot launder a legacy command into a preset.
	forged, err := cred.NewRegistrationCommand("enterprise-a", "operator", "forged", cred.RegistrationInput{Template: cred.OfficialMiniTemplate, Name: "fake", APIKey: "synthetic"})
	require.NoError(t, err)
	forged.Registration.Template = first
	forged.Command.Channel = first
	forged.Command.Provider = "deepseek"
	forged.Command.Region = "official"
	forged.Command.BaseURL = "https://api.deepseek.com"
	_, err = store.CreateRegistration(ctx, forged)
	require.ErrorIs(t, err, cred.ErrInvalid)

	commit := store.commitTransaction
	store.commitTransaction = func(tx *gorm.DB) error {
		require.NoError(t, tx.Commit().Error)
		return errors.New("synthetic commit acknowledgment lost")
	}
	_, err = active.CreateRegistration(ctx, "enterprise-a", "operator", "preset-original", input)
	require.ErrorIs(t, err, cred.ErrOutcomeUnknown)
	store.commitTransaction = commit
	original, err := base.RegistrationReceipt(ctx, "enterprise-a", "operator", "preset-original")
	require.NoError(t, err)
	require.True(t, original.PresetIdentityValid())
	replay, err := active.CreateRegistration(ctx, "enterprise-a", "operator", "preset-original", input)
	require.NoError(t, err)
	require.Equal(t, original, replay)
	modified := input
	modified.Name = "changed"
	_, err = active.CreateRegistration(ctx, "enterprise-a", "operator", "preset-original", modified)
	require.ErrorIs(t, err, cred.ErrConflict)
	_, err = base.RegistrationReceipt(ctx, "enterprise-b", "operator", "preset-original")
	require.ErrorIs(t, err, cred.ErrNotFound)
	_, err = base.RegistrationReceipt(ctx, "enterprise-a", "another-operator", "preset-original")
	require.ErrorIs(t, err, cred.ErrNotFound)

	id := original.Connection.ConnectionID
	var row ConnectionRow
	require.NoError(t, db.Where("organization_id=? AND connection_id=?", "enterprise-a", id).Take(&row).Error)
	require.NotEmpty(t, row.SecretCiphertext)
	require.NotContains(t, string(row.SecretCiphertext), input.APIKey)
	reply, err := json.Marshal(original)
	require.NoError(t, err)
	require.NotContains(t, string(reply), input.APIKey)
	require.Empty(t, original.Connection.Models)
	rows, err := base.RegisteredConnections(ctx, "enterprise-a")
	require.NoError(t, err)
	require.ElementsMatch(t, []cred.ManagedConnection{legacy.Connection, original.Connection}, rows)

	// Same request joins only its own provider account. New platform save is
	// separate (reserved owner), older versions/credentials are untouched.
	platform, err := active.CreateRegistration(ctx, cred.PlatformOwner, "operator", "preset-original", input)
	require.NoError(t, err)
	require.NotEqual(t, id, platform.Connection.ConnectionID)
	require.Equal(t, cred.PlatformOwner, platform.Connection.OrganizationID)
	for _, template := range providerpreset.Templates() {
		if template == first {
			continue
		}
		p, ok := providerpreset.Lookup(template)
		require.True(t, ok)
		stored, err := active.CreateRegistration(ctx, "enterprise-a", "operator", "case-"+template, cred.RegistrationInput{Template: template, Name: "fixture", APIKey: "synthetic"})
		require.NoError(t, err)
		require.Equal(t, p.BaseURL(), stored.Connection.BaseURL)
		require.Empty(t, stored.Connection.Models)
	}
	rotation := cred.ManagementInput{Action: "set-key", ExpectedRevision: 1, APIKey: "synthetic-rotate"}
	_, err = base.Publish(ctx, "enterprise-a", "operator", id, "blocked-rotate", rotation)
	require.ErrorIs(t, err, cred.ErrUnavailable)
	updated, err := active.Publish(ctx, "enterprise-a", "operator", id, "rotate", rotation)
	require.NoError(t, err)
	require.EqualValues(t, 2, updated.Connection.Revision)
	replayedUpdate, err := active.Publish(ctx, "enterprise-a", "operator", id, "rotate", rotation)
	require.NoError(t, err)
	require.Equal(t, updated, replayedUpdate)
	rotateReceipt, err := base.Receipt(ctx, "enterprise-a", "operator", id, "rotate")
	require.NoError(t, err)
	require.Equal(t, updated, rotateReceipt)
	disabled, err := base.Publish(ctx, "enterprise-a", "operator", id, "stop", cred.ManagementInput{Action: "disable", ExpectedRevision: 2})
	require.NoError(t, err)
	require.False(t, disabled.Connection.Enabled)
	rotation.ExpectedRevision = 3
	_, err = base.Publish(ctx, "enterprise-a", "operator", id, "try-reenable", rotation)
	require.ErrorIs(t, err, cred.ErrUnavailable)

	require.NoError(t, db.Exec("UPDATE public.ai_channel_connections SET base_url=? WHERE organization_id=? AND connection_id=?", "https://noncanonical.example/v1", "enterprise-a", id).Error)
	_, err = base.RegisteredConnections(ctx, "enterprise-a")
	require.ErrorIs(t, err, cred.ErrUnavailable)
	_, err = base.Publish(ctx, "enterprise-a", "operator", id, "tampered", cred.ManagementInput{Action: "disable", ExpectedRevision: 3})
	require.ErrorIs(t, err, cred.ErrUnavailable)
	checked, err := base.Receipt(ctx, "enterprise-a", "operator", id, "rotate")
	require.NoError(t, err, "frozen historical receipt does not hydrate from current data")
	require.Equal(t, updated, checked)
}
