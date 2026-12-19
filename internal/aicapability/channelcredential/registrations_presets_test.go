package channelcredential

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const arkPreset = "ark-beijing-chat-v1"
const arkPresetBase = "https://ark.cn-beijing.volces.com/api/v3"

type presetRecordingStore struct {
	metadata            Metadata
	registration        Registration
	createCount, writes int
	overrideResult      *RegistrationResult
}

func (s *presetRecordingStore) Metadata(_ context.Context, org, id string) (Metadata, error) {
	if org != s.metadata.OrganizationID || id != s.metadata.ConnectionID {
		return Metadata{}, ErrNotFound
	}
	return s.metadata, nil
}
func (s *presetRecordingStore) Registration(_ context.Context, org, id string) (Registration, error) {
	if org != s.registration.OrganizationID || id != s.registration.ConnectionID {
		return Registration{}, ErrNotFound
	}
	return s.registration, nil
}
func (s *presetRecordingStore) Registrations(_ context.Context, org string) ([]Registration, error) {
	if org != s.registration.OrganizationID {
		return []Registration{}, nil
	}
	return []Registration{s.registration}, nil
}
func (s *presetRecordingStore) CreateRegistration(_ context.Context, cmd RegistrationCommand) (RegistrationResult, error) {
	if err := cmd.Validate(); err != nil {
		return RegistrationResult{}, err
	}
	s.createCount++
	if s.overrideResult != nil {
		return *s.overrideResult, nil
	}
	s.registration = cmd.Registration
	s.metadata = (Metadata{OrganizationID: cmd.OrganizationID, ConnectionID: cmd.ConnectionID, Provider: cmd.Provider, Channel: cmd.Channel, Region: cmd.Region, BaseURL: cmd.BaseURL, Account: cmd.Account, Revision: 1, Enabled: true, KeyPresent: true}).WithIdentity()
	return NewRegistrationResult(s.registration, s.metadata), nil
}
func (s *presetRecordingStore) RegistrationReceipt(_ context.Context, org, actor, key string) (RegistrationResult, error) {
	if org != s.registration.OrganizationID || actor != "operator" || key != "key" {
		return RegistrationResult{}, ErrNotFound
	}
	if s.overrideResult != nil {
		return *s.overrideResult, nil
	}
	return NewRegistrationResult(s.registration, s.metadata), nil
}
func (s *presetRecordingStore) RenameRegistration(context.Context, RenameRegistrationCommand) (Registration, error) {
	return Registration{}, ErrUnavailable
}
func (s *presetRecordingStore) RenameReceipt(context.Context, string, string, string) (Registration, error) {
	return Registration{}, ErrUnavailable
}
func (s *presetRecordingStore) Publish(_ context.Context, c Command) (Metadata, error) {
	s.writes++
	s.metadata.Revision++
	s.metadata.Enabled = c.Enabled
	s.metadata = s.metadata.WithIdentity()
	return s.metadata, nil
}
func (s *presetRecordingStore) Receipt(_ context.Context, org, actor, key string) (Metadata, error) {
	if org != s.metadata.OrganizationID || actor != "operator" || key != "key" {
		return Metadata{}, ErrNotFound
	}
	return s.metadata, nil
}

func TestNewProviderRegistrationDefaultsClosedAndIsScopedExactly(t *testing.T) {
	ctx := context.Background()
	s := &presetRecordingStore{}
	base, err := NewManagement(s, s, nil)
	require.NoError(t, err)
	base = base.WithRegistrations(s, s)
	input := RegistrationInput{Template: arkPreset, Name: "方舟账号", APIKey: "synthetic-key-never-published"}
	require.True(t, base.CanRegister())
	require.False(t, base.CanRegisterPreset("enterprise-a", arkPreset))
	_, err = base.CreateRegistration(ctx, "enterprise-a", "operator", "key", input)
	require.Error(t, err)
	require.Zero(t, s.createCount)

	_, err = base.WithPresetRegistrationScopes(false, []PresetRegistrationScope{{"enterprise-a", arkPreset}})
	require.Error(t, err)
	active, err := base.WithPresetRegistrationScopes(true, []PresetRegistrationScope{{"enterprise-a", arkPreset}})
	require.NoError(t, err)
	require.False(t, base.CanRegisterPreset("enterprise-a", arkPreset), "copy must not change original registrations")
	require.True(t, active.CanRegisterPreset("enterprise-a", arkPreset))
	for _, org := range []string{"enterprise-b", PlatformOwner} {
		_, err = active.CreateRegistration(ctx, org, "operator", "key", input)
		require.Error(t, err)
	}
	unauthorized, err := NewRegistrationCommand("enterprise-a", "operator", "forged", input)
	require.ErrorIs(t, err, ErrInvalid)
	require.ErrorIs(t, unauthorized.Validate(), ErrInvalid)
	require.False(t, active.WithRegistrations(s, s).CanRegisterPreset("enterprise-a", arkPreset), "a changed registration writer cannot inherit schema readiness")
	invalidKey := input
	invalidKey.APIKey = "synthetic\ninvalid"
	_, err = active.CreateRegistration(ctx, "enterprise-a", "operator", "key", invalidKey)
	require.ErrorIs(t, err, ErrInvalid)
	spoofed := input
	spoofed.BaseURL = arkPresetBase
	_, err = active.CreateRegistration(ctx, "enterprise-a", "operator", "key", spoofed)
	require.ErrorIs(t, err, ErrInvalid, "even the right URL is not accepted from a create request")
	require.Zero(t, s.createCount)
	saved, err := active.CreateRegistration(ctx, "enterprise-a", "operator", "key", input)
	require.NoError(t, err)
	require.Equal(t, arkPreset, saved.Registration.Template)
	require.Equal(t, arkPreset, saved.Connection.Channel)
	require.Equal(t, "volcengine", saved.Connection.Provider)
	require.Equal(t, "cn-beijing", saved.Connection.Region)
	require.Equal(t, arkPresetBase, saved.Connection.BaseURL)
	require.Empty(t, saved.Connection.Models, "saving credentials is not qualifying a model")
	raw, err := json.Marshal(saved)
	require.NoError(t, err)
	require.False(t, strings.Contains(string(raw), input.APIKey))

	rows, err := base.RegisteredConnections(ctx, "enterprise-a")
	require.NoError(t, err)
	require.Equal(t, []ManagedConnection{saved.Connection}, rows, "turning off new registration cannot erase old metadata")
	_, err = base.RegistrationReceipt(ctx, "enterprise-a", "operator", "key")
	require.NoError(t, err)
	rows, err = base.RegisteredConnections(ctx, "enterprise-b")
	require.NoError(t, err)
	require.Empty(t, rows)
	_, err = active.Publish(ctx, "enterprise-a", "operator", saved.Connection.ConnectionID, "bad-key",
		ManagementInput{Action: "set-key", ExpectedRevision: 1, APIKey: "malformed\nkey"})
	require.ErrorIs(t, err, ErrInvalid)

	_, err = base.Publish(ctx, "enterprise-a", "operator", saved.Connection.ConnectionID, "stop", ManagementInput{Action: "disable", ExpectedRevision: 1})
	require.NoError(t, err, "turning off creation cannot prevent disabling an existing connection")
	require.Equal(t, 1, s.writes)
}

func TestProposedPresetRejectsDriftInReadAndRotate(t *testing.T) {
	ctx := context.Background()
	s := &presetRecordingStore{}
	base, err := NewManagement(s, s, nil)
	require.NoError(t, err)
	base = base.WithRegistrations(s, s)
	active, err := base.WithPresetRegistrationScopes(true, []PresetRegistrationScope{{PlatformOwner, arkPreset}})
	require.NoError(t, err)
	orig, err := active.CreateRegistration(ctx, PlatformOwner, "operator", "key", RegistrationInput{Template: arkPreset, Name: "fixture", APIKey: "synthetic-key"})
	require.NoError(t, err)
	s.metadata.BaseURL = "https://wrong.example/v1"
	s.metadata = s.metadata.WithIdentity()
	_, err = active.RegisteredConnections(ctx, PlatformOwner)
	require.Error(t, err)
	_, err = active.Publish(ctx, PlatformOwner, "operator", orig.Connection.ConnectionID, "rotate", ManagementInput{Action: "set-key", ExpectedRevision: 1, APIKey: "synthetic-new-key"})
	require.Error(t, err)
	require.Zero(t, s.writes)
	_, err = active.Receipt(ctx, PlatformOwner, "operator", orig.Connection.ConnectionID, "key")
	require.Error(t, err)

	broken := orig
	embedded := broken.Registration
	embedded.Template = OfficialMiniTemplate
	broken.Connection.Registration = &embedded
	s.overrideResult = &broken
	_, err = active.RegistrationReceipt(ctx, PlatformOwner, "operator", "key")
	require.Error(t, err)
	_, err = active.CreateRegistration(ctx, PlatformOwner, "operator", "key", RegistrationInput{Template: arkPreset, Name: "fixture", APIKey: "synthetic-key"})
	require.Error(t, err)
}

func TestEnterpriseCatalogAndPlatformSetupRetainSeparateOwners(t *testing.T) {
	ctx := context.Background()
	s := &presetRecordingStore{}
	base, err := NewManagement(s, s, nil)
	require.NoError(t, err)
	base = base.WithRegistrations(s, s)
	const enterprise = "enterprise-a"
	const platformSetup = "platform-bailian-text-setup-v1"
	active, err := base.WithPlatformTextSetupScopes(true, []string{platformSetup})
	require.NoError(t, err)
	active, err = active.WithEnterpriseBailianCatalogOwner(true, enterprise)
	require.NoError(t, err)
	require.False(t, base.CanRegisterEnterpriseBailian(enterprise))
	require.True(t, active.CanRegisterPreset(PlatformOwner, platformSetup))
	catalog := RegistrationInput{Template: EnterpriseBailianCatalog, Name: "Synthetic Beijing catalog", APIKey: "synthetic-key", Workspace: "llm-fixture"}
	platform := RegistrationInput{Template: platformSetup, Name: "Synthetic Beijing setup", APIKey: "synthetic-key", BaseURL: "https://llm-fixture.cn-beijing.maas.aliyuncs.com/"}
	for _, attempt := range []struct {
		owner string
		input RegistrationInput
	}{
		{PlatformOwner, catalog}, {"enterprise-b", catalog}, {enterprise, platform},
	} {
		_, err = active.CreateRegistration(ctx, attempt.owner, "operator", "key", attempt.input)
		require.Error(t, err)
	}
	require.Zero(t, s.createCount)
	got, err := active.CreateRegistration(ctx, enterprise, "operator", "enterprise-key", catalog)
	require.NoError(t, err)
	require.Equal(t, enterprise, got.Registration.OrganizationID)
	require.Equal(t, "https://llm-fixture.cn-beijing.maas.aliyuncs.com/api/v1", got.Connection.BaseURL)
	got, err = active.CreateRegistration(ctx, PlatformOwner, "operator", "platform-key", platform)
	require.NoError(t, err)
	require.Equal(t, PlatformOwner, got.Registration.OrganizationID)
	require.NotEqual(t, EnterpriseBailianCatalog, got.Registration.Template)
}
