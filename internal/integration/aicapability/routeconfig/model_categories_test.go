package routeconfiguration

import (
	"context"
	"net/http"
	"testing"
	"time"

	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
	"github.com/stretchr/testify/require"
)

type categoryAccounts struct{ scopedDirectoryStore }

func (f categoryAccounts) Registrations(_ context.Context, org string) ([]cred.Registration, error) {
	return []cred.Registration{f.scopedDirectoryStore[org].reg}, nil
}

func TestRegisteredModelCategoriesAreScopedAndNeverFetch(t *testing.T) {
	const org, conn = "org", "uc-11111111-1111-8111-8111-111111111111"
	fixture := func(owner string) *scopedDirectoryAccount {
		meta := cred.Metadata{OrganizationID: owner, ConnectionID: conn, Revision: 5, Provider: "openai", Region: "global", Account: "default", Channel: cred.OfficialOpenAIChannel, BaseURL: cred.OfficialOpenAIBaseURL, Enabled: true, KeyPresent: true}.WithIdentity()
		return &scopedDirectoryAccount{meta: meta, reg: cred.Registration{OrganizationID: owner, ConnectionID: conn, Template: cred.OfficialMiniTemplate, Name: "account", Revision: 2}}
	}
	f := categoryAccounts{scopedDirectoryStore{org: fixture(org), cred.PlatformOwner: fixture(cred.PlatformOwner)}}
	reader := &bailianVerificationFixture{heads: map[d.Scope]d.Revision{}}
	head := func(scope d.Scope, payload d.Payload) {
		reader.heads[scope] = d.Revision{Scope: scope, ID: "v3", SchemaVersion: 1, Payload: payload}
	}
	pub := d.PlatformChannel{ConnectionID: conn}
	for i, id := range []string{"image-only", "shared-model", "opaque"} {
		require.NoError(t, pub.SetTextModel(d.PlatformTextModelInput{Model: id}, []string{"v1", "v2", "v3"}[i]))
	}
	head(d.PlatformRegisteredTextScope(conn), d.Payload{PlatformChannel: &pub, PlatformRegisteredTextCredentialRevision: 5})
	grant := d.ModelAbilityGrant{Model: "shared-model", Ability: "editing", Version: "publication", Organization: org, Proof: "exact-proof"}
	head(d.ModelAbilityScope(conn), d.Payload{ModelAbilities: &d.ModelAbilityPublication{ConnectionID: conn, Grants: []d.ModelAbilityGrant{grant}}})
	manager, err := cred.NewManagement(f, nil, nil)
	require.NoError(t, err)
	manager = manager.WithRegistrations(f, struct{ cred.RegistrationWriter }{})
	rates := testrates.New(unifiedDirectoryRoundTrip(func(*http.Request) (*http.Response, error) {
		t.Fatal("list tried to fetch an account directory or a public document")
		return nil, nil
	}))
	cfg := TextTestConfig{UnifiedText: true, OwnedText: true, OpenAIEnterpriseText: true, EnterpriseRates: true, From: time.Now().Add(-time.Hour), Until: time.Now().Add(time.Hour), Operator: PlatformOpenAITextProbeOperator{Project: "project"}}
	s := &PlatformChannels{Management: manager, Reader: reader, ProjectID: "project", FixedMiniPurposes: &FixedMiniPurposes{org, conn, 5, "price"}, Catalog: &SharedCatalog{Managed: &ManagedDefinitions{Metadata: f, Registrations: f}}, TextTests: &TextTests{cfg: cfg, secrets: f, rates: rates}}
	s.DirectoryHint = func(connection string, revision int64, model string) DirectoryHint {
		require.Equal(t, conn, connection)
		require.EqualValues(t, 5, revision)
		switch model {
		case "image-only":
			return DirectoryHint{Generation: true}
		case "shared-model":
			return DirectoryHint{Text: true, Vision: true}
		}
		return DirectoryHint{}
	}
	platform, err := s.List(t.Context())
	require.NoError(t, err)
	require.Len(t, platform, 1)
	require.Equal(t, []ModelAbilities{{Model: "image-only", Abilities: []string{"generation"}}, {Model: "shared-model", Abilities: []string{"text", "vision", "editing"}}}, platform[0].ModelAbilities)
	require.Empty(t, platform[0].VerifiedTextModels)
	require.Len(t, platform[0].RegisteredText.Models, 3)
	s.DirectoryHint = nil
	platform, err = s.List(t.Context())
	require.NoError(t, err)
	require.Equal(t, []ModelAbilities{{Model: "shared-model", Abilities: []string{"editing"}}}, platform[0].ModelAbilities)

	// Classification survives loss of test eligibility. Neither of these
	// states may produce an actionable provider or a new test receipt.
	s.TextTests.cfg.Until = time.Now().Add(-time.Minute)
	expired, err := s.List(t.Context())
	require.NoError(t, err)
	require.Nil(t, expired[0].TextProvider)
	require.Equal(t, platform[0].ModelAbilities, expired[0].ModelAbilities)
	s.TextTests.cfg = cfg
	disabled := platform[0]
	disabled.Connection.Enabled = false
	disabled.TextProvider = s.textProvider(disabled.Connection)
	require.Nil(t, disabled.TextProvider)
	require.Equal(t, platform[0].ModelAbilities, s.platformModelAbilities(t.Context(), disabled))

	input := &EnterpriseBailianDraftInput{ExpectedRevision: d.NoRevision, ExpectedCredentialRevision: 5, Model: "shared-model"}
	writer := &ownedGRSaiVersions{reader, f.scopedDirectoryStore[org]}
	s.Writer = writer
	_, err = s.OwnedTextDraft(t.Context(), org, "actor", "member", conn, "add", input, func(context.Context) error { return nil }, func() bool { return true })
	require.NoError(t, err)
	rows, err := manager.RegisteredConnections(t.Context(), org)
	require.NoError(t, err)
	s.DirectoryHint = func(string, int64, string) DirectoryHint { return DirectoryHint{Generation: true} }
	owned, err := s.OwnedTextProviders(t.Context(), org, rows)
	require.NoError(t, err)
	require.Len(t, owned[conn].Models, 1)
	require.Equal(t, []string{"generation"}, owned[conn].Models[0].Abilities)
	require.False(t, owned[conn].Models[0].Ready)
	require.Empty(t, s.OwnedModelInventory(t.Context(), org, rows, owned))
	account := f.scopedDirectoryStore[org]
	for _, state := range []string{"disabled", "no-key", "expired"} {
		t.Run(state, func(t *testing.T) {
			s.TextTests.cfg = cfg
			account.meta.Enabled, account.meta.KeyPresent = state != "disabled", state != "no-key"
			if state == "expired" {
				s.TextTests.cfg.Until = time.Now().Add(-time.Minute)
			}
			account.meta.Revision++
			account.meta = account.meta.WithIdentity()
			current, err := manager.RegisteredConnections(t.Context(), org)
			require.NoError(t, err)
			providers, err := s.OwnedTextProviders(t.Context(), org, current)
			require.NoError(t, err)
			require.Empty(t, providers)
			s.DirectoryHint = func(connection string, revision int64, model string) DirectoryHint {
				require.Equal(t, conn, connection)
				require.Equal(t, account.meta.Revision, revision)
				require.Equal(t, input.Model, model)
				return DirectoryHint{Vision: true, Text: true}
			}
			got := s.OwnedModelInventory(t.Context(), org, current, providers)
			require.Equal(t, []ModelAbilities{{Model: input.Model, Abilities: []string{"text", "vision"}}}, got[conn])
			s.DirectoryHint = nil
			require.Equal(t, []ModelAbilities{{Model: input.Model, Abilities: []string{}}}, s.OwnedModelInventory(t.Context(), org, current, nil)[conn])
			require.Empty(t, s.OwnedModelInventory(t.Context(), org, current, owned))
			require.Empty(t, s.OwnedModelInventory(t.Context(), "other", current, nil))
			require.Empty(t, s.OwnedModelInventory(t.Context(), org, rows, nil))
			_, err = s.ownedTextTarget(t.Context(), org, conn, input.Model)
			require.ErrorIs(t, err, d.ErrNeedsConfiguration)
			s.TextTests.cfg.OpenAIEnterpriseText = false
			require.Empty(t, s.OwnedModelInventory(t.Context(), org, current, nil))
		})
	}
	require.Zero(t, f.scopedDirectoryStore[org].reads.Load())
	require.Zero(t, f.scopedDirectoryStore[cred.PlatformOwner].reads.Load())
}

func TestModelCategoriesPreserveExistingNonUnifiedEvidence(t *testing.T) {
	const conn = "uc-11111111-1111-8111-8111-111111111111"
	s := &PlatformChannels{TextTests: &TextTests{}, DirectoryHint: func(string, int64, string) DirectoryHint {
		t.Fatal("must not inspect a non-unified directory")
		return DirectoryHint{}
	}}
	c := cred.ManagedConnection{OrganizationID: cred.PlatformOwner, ConnectionID: conn, Registration: &cred.Registration{Template: cred.OpenAIResponsesTemplate}}
	v := PlatformChannelView{Connection: c, Publication: &d.PlatformChannel{ConnectionID: conn, TextModels: []d.PlatformTextModel{
		{PlatformTextModelInput: d.PlatformTextModelInput{Model: "linked", PriceID: "actual-text-price"}},
		{PlatformTextModelInput: d.PlatformTextModelInput{Model: "verified"}},
		{PlatformTextModelInput: d.PlatformTextModelInput{Model: "unknown"}},
	}}, VerifiedTextModels: []string{"verified"}}
	text := func(id string) ModelAbilities { return ModelAbilities{Model: id, Abilities: []string{"text"}} }
	require.Equal(t, []ModelAbilities{text("linked"), text("verified")}, s.platformModelAbilities(t.Context(), v))
	for _, template := range []string{cred.OfficialMiniTemplate, cred.CompatibleMiniTemplate} {
		c.Registration.Template = template
		v = PlatformChannelView{Connection: c}
		require.Empty(t, s.platformModelAbilities(t.Context(), v), "template alone is not evidence")
		v.VerifiedOpenAITextProbes = []string{miniModel}
		require.Equal(t, []ModelAbilities{text(miniModel)}, s.platformModelAbilities(t.Context(), v))
		v.VerifiedOpenAITextProbes = nil
		v.Publication = &d.PlatformChannel{ConnectionID: conn, PriceID: "fixed-text-price"}
		require.Equal(t, []ModelAbilities{text(miniModel)}, s.platformModelAbilities(t.Context(), v))
	}
}
