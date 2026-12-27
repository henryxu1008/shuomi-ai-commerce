package routeconfiguration

import (
	"context"
	"io"
	"net/http"
	"strings"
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
	t.Run("standalone public hint cannot survive credential rotation", func(t *testing.T) {
		worker := *s
		worker.TextTests = &TextTests{ownedCommerceProject: worker.ProjectID, rates: rates}
		account := f.scopedDirectoryStore[org]
		previous := account.meta
		defer func() { account.meta = previous }()
		require.True(t, worker.OwnedCommerceActionEnabled(org))
		hint := commerceHint{org, conn, "shared-model", "original-proof"}
		account.meta.Revision++
		account.meta = account.meta.WithIdentity()
		// The fixture transport fails on any request. A stale draft must be
		// rejected before accessing either the ledger or a public document.
		worker.refreshCommerceHint(t.Context(), hint)
	})
	t.Run("durable public facts without scoped hints or quotes", func(t *testing.T) {
		s.DirectoryHint = nil
		idx, err := d.ReadPublicCapabilities(t.Context(), reader, "openai")
		require.NoError(t, err)
		targets := s.publicTargets(t.Context())
		require.Contains(t, targets["openai"], "shared-model")
		require.Contains(t, targets["openai"], "image-only")
		require.NoError(t, idx.Update(t.Context(), writer, map[string]d.PublicAbilities{
			"image-only": {Generation: true}, "unregistered": {Text: true},
		}))
		head := reader.heads[d.PublicCapabilityScope("openai")]
		defer delete(reader.heads, head.Scope)
		calls := 0
		removeVision, removedResponses := false, false
		warm := *s
		transport := unifiedDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			require.Empty(t, r.Header.Get("Authorization"))
			require.Equal(t, "GET", r.Method)
			var body string
			switch r.URL.Path {
			case "/api/docs/pricing.md":
				body = `# Pricing

    Prices per 1M tokens.

Standard

### Standard pricing data

| Model | Short context input | Short context output | Short context cached input | Short context 30m write | Short context 12h write | Long context input | Long context output | Long context cached input | Long context 30m write | Long context 12h write |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| other | $2 | $10 | $0.10 | $2.5 | $5 | $4 | $15 | $0.2 | $5 | $10 |

| Model | Input | Output | Cached input |
| --- | --- | --- | --- |
| shared-model | $0.75 | $4.50 | $0.075 |
`
			case "/api/docs/models/shared-model.md":
				body = "Model ID: `shared-model`\n\n## Model details\n\n- Default snapshot: `shared-model-2026-01-01`\n- Input modalities: text, image\n- Output modalities: text\n- 400,000 context window\n- Maximum input tokens: 272,000\n- 128,000 max output tokens\n\n" +
					"## Pricing\n\n### Text tokens\n\n| Metric | Price | Unit |\n| --- | ---: | --- |\n| Input | $0.75 | 1M tokens |\n| Cached input | $0.075 | 1M tokens |\n| Output | $4.5 | 1M tokens |\n\n" +
					"## Endpoints\n\n| Endpoint | Route | Support |\n| --- | --- | --- |\n| Responses | `v1/responses` | Supported |\n\n## Supported features\n\n- structured_outputs\n"
			default:
				t.Fatalf("unconfirmed model name in request")
			}
			if removedResponses {
				body = strings.Replace(body, "| Supported |", "| Unsupported |", 1)
			}
			if removeVision {
				body = strings.Replace(body, "text, image", "text", 1)
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/markdown"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		})
		warm.TextTests = &TextTests{cfg: cfg, secrets: f, rates: testrates.New(transport)}
		warm.TextTests.ownedCommerceProject = warm.ProjectID
		next := capabilityChecks{}
		require.NoError(t, warm.refreshCapabilities(t.Context(), next))
		require.NoError(t, warm.refreshCapabilities(t.Context(), next))
		observed, ok := warm.TextTests.rates.CommerceObservation("shared-model", time.Now())
		require.True(t, ok, "startup refreshes registered model terms even before a settings visit")
		require.EqualValues(t, 400000, observed.CommerceLimits.Context)
		require.EqualValues(t, 750000, observed.Input)
		require.Equal(t, 4, calls)
		// The same anonymous verifier must work with the platform registration
		// alone, without first opening the model or an enterprise credential.
		warm.TextTests.cfg.OwnedText = false
		warm.TextTests.rates = testrates.New(transport)
		require.Equal(t, cred.PlatformOwner, warm.publicTargets(t.Context())["openai"]["shared-model"].meta.OrganizationID)
		require.NoError(t, warm.refreshCapabilities(t.Context(), capabilityChecks{}))
		_, ok = warm.TextTests.rates.CommerceObservation("shared-model", time.Now())
		require.True(t, ok)
		require.Equal(t, 8, calls, "image-only and unknown models are not separately requested")
		// A withdrawn endpoint can disappear from the category result. A
		// cold verifier must still learn that explicit change in the background.
		removedResponses = true
		warm.TextTests.rates = testrates.New(transport)
		require.NoError(t, warm.refreshCapabilities(t.Context(), capabilityChecks{}))
		require.True(t, warm.TextTests.rates.CommerceSnapshotChanged("shared-model", "shared-model", "shared-model-2026-01-01"))
		warm.TextTests.cfg.OwnedText = true
		removedResponses = false
		warm.TextTests.ownedCommerceProject = ""
		saved, err := d.ReadPublicCapabilities(t.Context(), reader, "openai")
		require.NoError(t, err)
		require.Equal(t, d.PublicAbilities{Text: true, Vision: true}, saved.Models["shared-model"])
		require.NotContains(t, saved.Models, "opaque")
		restarted := *s
		restarted.TextTests = &TextTests{cfg: cfg, secrets: f, rates: testrates.New(unifiedDirectoryRoundTrip(func(*http.Request) (*http.Response, error) {
			t.Fatal("cold lists must be local")
			return nil, nil
		}))}
		platform, err := restarted.List(t.Context())
		require.NoError(t, err)
		require.Equal(t, []ModelAbilities{{Model: "image-only", Abilities: []string{"generation"}}, {Model: "shared-model", Abilities: []string{"text", "vision", "editing"}}}, platform[0].ModelAbilities)
		owned, err := restarted.OwnedTextProviders(t.Context(), org, rows)
		require.NoError(t, err)
		require.Equal(t, []string{"text", "vision"}, owned[conn].Models[0].Abilities)
		require.False(t, owned[conn].Models[0].Ready)
		require.Empty(t, platform[0].VerifiedTextModels)
		// A prior detail request must not override a newer, complete public card.
		_, why := warm.TextTests.rates.Resolve(t.Context(), "openai", "shared-model", func(context.Context) bool { return true })
		require.Empty(t, why)
		removeVision = true
		require.NoError(t, warm.refreshCapabilities(t.Context(), capabilityChecks{}))
		for _, view := range []*PlatformChannels{&warm, &restarted} {
			updated, e := view.OwnedTextProviders(t.Context(), org, rows)
			require.NoError(t, e)
			require.Equal(t, []string{"text"}, updated[conn].Models[0].Abilities)
		}
		restarted.TextTests.cfg.Until = time.Now().Add(-time.Minute)
		require.Empty(t, restarted.publicTargets(t.Context()))
		require.Equal(t, []ModelAbilities{{Model: input.Model, Abilities: []string{"text"}}}, restarted.OwnedModelInventory(t.Context(), org, rows, nil)[conn])
	})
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
