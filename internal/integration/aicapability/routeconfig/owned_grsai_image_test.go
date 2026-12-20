package routeconfiguration

import (
	"context"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

type ownedGRSaiVersions struct {
	*bailianVerificationFixture
	account *scopedDirectoryAccount
}

func (v *ownedGRSaiVersions) LockRegisteredChatCredential(_ context.Context, org, conn string) (cred.Registration, cred.Metadata, error) {
	if org != v.account.meta.OrganizationID || conn != v.account.meta.ConnectionID {
		return cred.Registration{}, cred.Metadata{}, d.ErrConflict
	}
	return v.account.reg, v.account.meta, nil
}

func (v *ownedGRSaiVersions) Publish(ctx context.Context, c d.Command, build func(d.CredentialReader, string) (d.Payload, error)) (d.Revision, error) {
	payload, err := build(v, "test-version")
	if err != nil {
		return d.Revision{}, err
	}
	r := d.Revision{Scope: c.Scope, Payload: payload, SchemaVersion: 1, ID: "test-version", Key: c.Key, ActorID: c.ActorID}
	v.heads[c.Scope] = r
	return r, nil
}

func TestOwnedGRSaiImageDraft(t *testing.T) {
	ctx := t.Context()
	const org, conn, model = "org", "uc-11111111-1111-8111-8111-111111111111", "gpt-image-2.6"
	m := cred.Metadata{OrganizationID: org, ConnectionID: conn, Provider: "grsai", Channel: cred.GRSaiImageChannel, Account: "default", Region: "global", BaseURL: ai.GRSaiProductImageBaseURL, Revision: 1, Enabled: true, KeyPresent: true}.WithIdentity()
	reg := cred.Registration{OrganizationID: org, ConnectionID: conn, Template: cred.GRSaiImageTemplate, Revision: 1}
	account := &scopedDirectoryAccount{meta: m, reg: reg}
	f := scopedDirectoryStore{org: account}
	reader := &ownedGRSaiVersions{&bailianVerificationFixture{heads: map[d.Scope]d.Revision{}}, account}
	manager, err := cred.NewManagement(f, nil, nil)
	require.NoError(t, err)
	cfg := TextTestConfig{UnifiedText: true, OwnedText: true, From: time.Now().Add(-time.Minute), Until: time.Now().Add(time.Minute), Operator: PlatformOpenAITextProbeOperator{Project: "project"}}
	s := &PlatformChannels{ProjectID: "project", TextTests: &TextTests{cfg: cfg}, FixedMiniPurposes: &FixedMiniPurposes{org, conn, 1, "mini"},
		Management: manager.WithRegistrations(f, struct{ cred.RegistrationWriter }{}), Reader: reader, Writer: reader, Catalog: &SharedCatalog{Managed: &ManagedDefinitions{Metadata: f, Registrations: f}}}
	s.OwnedGRSaiImageRegistration = true
	require.False(t, s.CanRegisterOwnedGRSaiImage(org), "no pin")
	s.TextTests.cfg.ModelPins = map[string]string{"grsaiapi.com": "198.18.0.4"}
	require.True(t, s.CanRegisterOwnedGRSaiImage(org))
	require.False(t, s.CanRegisterOwnedGRSaiImage("elsewhere"))
	require.Equal(t, cred.GRSaiResponsesBaseURL, ownedInferenceBase(m))
	allow := func(context.Context) error { return nil }
	input := &EnterpriseBailianDraftInput{ExpectedRevision: d.NoRevision, ExpectedCredentialRevision: 1, Model: model}
	_, err = s.OwnedTextDraft(ctx, org, "actor", "member", conn, "draft", input, allow, func() bool { return false })
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	v, err := s.OwnedTextDraft(ctx, org, "actor", "member", conn, "draft", input, allow, func() bool { return true })
	require.NoError(t, err)
	require.Equal(t, model, v.Model)
	t1, err := s.ownedTextTarget(ctx, org, conn, model)
	require.NoError(t, err)
	require.Equal(t, m, t1.meta)
	t.Run("read-only inventory only for global registration", func(t *testing.T) {
		defer func() { account.meta = m; s.DirectoryHint = nil }()
		account.meta.Enabled = false
		rows := func() []cred.ManagedConnection {
			return []cred.ManagedConnection{cred.NewRegistrationResult(reg, account.meta).Connection}
		}
		s.DirectoryHint = func(string, int64, string) DirectoryHint {
			return DirectoryHint{Text: true, Vision: true, Generation: true, Editing: true}
		}
		require.Equal(t, []ModelAbilities{{Model: model, Abilities: []string{"generation", "editing"}}}, s.OwnedModelInventory(ctx, org, rows(), nil)[conn])
		s.OwnedGRSaiImageRegistration = false
		require.Empty(t, s.OwnedModelInventory(ctx, org, rows(), nil))
		s.OwnedGRSaiImageRegistration = true
		account.meta.BaseURL = ai.GRSaiProductImageChinaBaseURL
		account.meta.Region = ai.GRSaiProductImageRegion(account.meta.BaseURL)
		account.meta = account.meta.WithIdentity()
		require.True(t, reg.Matches(account.meta))
		require.Empty(t, s.OwnedModelInventory(ctx, org, rows(), nil))
	})
	require.Equal(t, "CNY", describeTextAccount(m).Currency)
	_, err = s.TextTests.resolveOwned(ctx, m)
	require.ErrorIs(t, err, cred.ErrUnavailable)
	s.OwnedGRSaiImageRegistration = false
	_, err = s.ownedTextTarget(ctx, org, conn, model)
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	require.Zero(t, account.reads.Load())
}
