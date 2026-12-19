package routeconfig

import (
	"context"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
	"testing"
)

type chatDirectoryRepo struct {
	Repository
	credential.RegistrationReader
	credential.MetadataReader
	reg     credential.Registration
	meta    credential.Metadata
	current Revision
	locked  bool
}

func (r *chatDirectoryRepo) LockRegisteredChatCredential(context.Context, string, string) (credential.Registration, credential.Metadata, error) {
	r.locked = true
	return r.reg, r.meta, nil
}

func (r *chatDirectoryRepo) Current(context.Context, Scope) (Revision, error) {
	if r.current.ID == "" {
		return Revision{}, ErrNotFound
	}
	return r.current, nil
}

func (r *chatDirectoryRepo) Publish(ctx context.Context, cmd Command, build func(CredentialReader, string) (Payload, error)) (Revision, error) {
	r.locked = false
	payload, err := build(r, "rev")
	if err != nil {
		return Revision{}, err
	}
	if err = cmd.AuthorizeWrite(ctx); err != nil {
		return Revision{}, err
	}
	r.current = Revision{ID: "rev", Scope: cmd.Scope, SchemaVersion: 1, Payload: payload}
	return r.current, nil
}

func TestRegisteredChatDirectoryNewSelectionOnly(t *testing.T) {
	for _, compatible := range []bool{false, true} {
		target := credential.RegistrationInput{Template: credential.OfficialMiniTemplate, Name: "fixture", APIKey: "fixture-only"}
		if compatible {
			target.Template = credential.CompatibleMiniTemplate
			target.BaseURL = "https://compat.test/v1"
		}
		cmd, err := credential.NewRegistrationCommand("org", "actor", "fixture", target)
		require.NoError(t, err)
		r := &chatDirectoryRepo{reg: cmd.Registration, meta: (credential.Metadata{OrganizationID: "org", ConnectionID: cmd.ConnectionID, Provider: cmd.Provider, Channel: cmd.Channel, Account: cmd.Account, Region: cmd.Region, BaseURL: cmd.BaseURL, Revision: 1, Enabled: true, KeyPresent: true}).WithIdentity()}
		s := RegisteredChatSettings{OrganizationID: "org", Configurable: true, AllowManualChatCompletions: true, Reader: r, Writer: r, Registrations: r, Metadata: r, Management: &credential.Management{}}
		p := RegisteredChatProfile{ConnectionID: cmd.ConnectionID, Model: "org/alpha", Protocol: PlainChatCompletions}
		in := RegisteredChatInput{RegisteredChatSelection: RegisteredChatSelection{RegisteredChatProfile: &p}, ExpectedRevision: NoRevision, ExpectedCredentialRevision: 1}
		save := func(check func(context.Context, string) bool) error {
			_, err := s.Save(context.Background(), "org", "actor", "request", in, func(context.Context) error { return nil }, check)
			return err
		}
		require.ErrorIs(t, save(nil), ErrConflict)
		require.ErrorIs(t, save(func(context.Context, string) bool { return false }), ErrConflict)
		provider := "openai-compatible"
		check := func(_ context.Context, actual string) bool {
			require.True(t, r.locked)
			require.Equal(t, provider, actual)
			return true
		}
		if !compatible {
			provider = "openai"
			s.AllowManualChatCompletions = false
			require.ErrorIs(t, save(check), ErrConflict)
			s.AllowManualChatCompletions = true
			s.OfficialResponsesModels = []RegisteredOfficialResponsesModel{{Model: "invalid"}}
			require.ErrorIs(t, save(check), ErrConflict)
			s.OfficialResponsesModels = nil
		}
		require.NoError(t, save(check))
		in.ExpectedRevision = r.current.ID
		require.NoError(t, save(nil))
		p.Model = "org/beta"
		require.ErrorIs(t, save(nil), ErrConflict)
		if !compatible {
			continue
		}
		p.Model = "org/alpha"
		r.meta.Revision++
		r.meta = r.meta.WithIdentity()
		in.ExpectedCredentialRevision++
		require.ErrorIs(t, save(nil), ErrConflict)
	}
}
