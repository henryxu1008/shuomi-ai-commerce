package routeconfiguration

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
	"github.com/stretchr/testify/require"
)

type unifiedDirectoryRoundTrip func(*http.Request) (*http.Response, error)

func (f unifiedDirectoryRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestUnifiedDirectoryCodec(t *testing.T) {
	for _, tc := range []struct {
		provider, raw, status string
		models                []string
	}{
		{"google", `{"models":[{"name":"models/gemini-opaque","supportedGenerationMethods":["generateContent"]},{"name":"models/no","supportedGenerationMethods":["embedContent"]}],"nextPageToken":"x"}`, "partial", []string{"gemini-opaque"}},
		{"anthropic", `{"data":[{"type":"model","id":"next-model"}],"has_more":false}`, "listed", []string{"next-model"}},
		{"siliconflow", `{"data":[{"id":"abc/test-name"},{"id":"abc/test-name"}]}`, "listed", []string{"abc/test-name"}},
		{"deepseek", `{"data":[{"id":"a","id":"b"}]}`, "unavailable", nil},
		{"openai", `{"data":[{"id":"ft:private"},{"id":"gpt-new","object":"model"}]}`, "listed", []string{"gpt-new"}},
		{"zhipu", `{"data":[{"id":"my-private-key"}]}`, "unavailable", nil},
		{"moonshot", `{"data":[]}`, "empty", nil},
	} {
		got, status := unifiedDirectoryIDs(tc.provider, []byte(tc.raw), "private-key", map[string][]string{})
		if status != tc.status || !slices.Equal(got, tc.models) {
			t.Fatalf("%s: %q %v", tc.provider, status, got)
		}
	}
}
func TestUnifiedDirectoryRequest(t *testing.T) {
	for _, p := range []string{"google", "anthropic", "deepseek", "openrouter"} {
		sent := 0
		transport := unifiedDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
			sent++
			if r.Method != "GET" || r.Body != nil || r.URL.Scheme != "https" || strings.Contains(r.URL.String(), "private-key") {
				t.Fatal("bad wire")
			}
			want := map[string]string{"google": "X-Goog-Api-Key", "anthropic": "X-Api-Key"}[p]
			if want != "" && (r.Header.Get(want) != "private-key" || r.Header.Get("Authorization") != "") || want == "" && r.Header.Get("Authorization") != "Bearer private-key" {
				t.Fatal("wrong auth")
			}
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://other.invalid"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
		})
		if _, status := readUnifiedDirectory(context.Background(), transport, p, "private-key", map[string][]string{}); status != "unavailable" || sent != 1 {
			t.Fatal(status, sent)
		}
	}
}

func TestUnifiedCapabilitiesRequireStructuredEvidence(t *testing.T) {
	tc := []struct {
		provider, raw string
		want          []string
	}{
		{"openrouter", `{"data":[{"id":"future","architecture":{"input_modalities":["text","image"],"output_modalities":["text","image"]}}]}`, []string{"text", "vision", "generation", "editing"}},
		{"openrouter", `{"data":[{"id":"future","architecture":{"input_modalities":["text"],"output_modalities":["image"]}}]}`, []string{"generation"}},
		{"anthropic", `{"data":[{"id":"future","type":"model","capabilities":{"image_input":{"supported":true}}}]}`, []string{"text", "vision"}},
		{"openai", `{"data":[{"id":"future","object":"model","capabilities":{"image_input":{"supported":true}}}]}`, nil},
	}
	for _, v := range tc {
		dst := map[string][]string{}
		ids, status := unifiedDirectoryIDs(v.provider, []byte(v.raw), "private-key", dst)
		if status != "listed" || !slices.Equal(ids, []string{"future"}) || !slices.Equal(dst["future"], v.want) {
			t.Fatalf("%s: %v %s %+v", v.provider, ids, status, dst)
		}
	}
}

func TestDirectoryHintsNeverGrantAbilitiesOrTreatImageAsText(t *testing.T) {
	for _, tc := range []struct {
		h    DirectoryHint
		text bool
		want []string
	}{
		{DirectoryHint{Generation: true}, false, []string{"generation"}},
		{DirectoryHint{Editing: true, Generation: true}, false, []string{"generation", "editing"}},
		{DirectoryHint{Text: true, Vision: true}, true, []string{"vision"}},
		{DirectoryHint{Text: true, Generation: true, Editing: true, Vision: true}, true, []string{"generation", "editing", "vision"}},
		{DirectoryHint{}, true, nil},
	} {
		v := AccountAbilities{Text: true}
		v.projectHints(tc.h)
		if v.Text != tc.text || len(v.Abilities) != len(tc.want) {
			t.Fatalf("%+v -> %+v", tc, v)
		}
		for j, a := range v.Abilities {
			if a.Ability != tc.want[j] || a.Reason != "unsupported-protocol" || a.Verified || a.Proof != "" || a.Organizations == nil || len(a.Organizations) != 0 || a.Input != 0 || a.Image != 0 {
				t.Fatalf("%+v", a)
			}
		}
	}
}

func TestDetailKeepsOnlyConfirmedEndpointAndExistingGrants(t *testing.T) {
	unconfirmed := AccountAbilities{Abilities: []AccountAbility{{Ability: "editing", Reason: "unsupported-protocol"}, {Ability: "generation", Reason: "price-missing"}}}
	unconfirmed.projectHints(DirectoryHint{})
	require.Empty(t, unconfirmed.Abilities)
	pending := AccountAbility{Ability: "vision", Reason: "price-missing", PricePending: true, Organizations: []string{}}
	confirmed := AccountAbilities{Abilities: []AccountAbility{pending}}
	confirmed.projectHints(DirectoryHint{Editing: true})
	require.Contains(t, confirmed.Abilities, pending)
	for _, orgs := range [][]string{{}, {"org"}} {
		v := AccountAbilities{Abilities: []AccountAbility{
			{Ability: "generation", Reason: "unsupported-protocol", Organizations: orgs},
			{Ability: "editing", Verified: true},
		}}
		v.projectHints(DirectoryHint{Editing: true})
		require.Len(t, v.Abilities, 1+len(orgs))
		require.Equal(t, "editing", v.Abilities[len(orgs)].Ability)
	}
}

func TestAccountAbilitiesRetainsUnpricedBailianImageOnlyDirectoryHint(t *testing.T) {
	const owner, model = cred.PlatformOwner, "future"
	conn := ai.ScopedCommandID("uc-", "fixture", owner, "operator", "one")
	m := cred.Metadata{OrganizationID: owner, ConnectionID: conn, Provider: "bailian", Region: "cn-beijing", Account: "default", Channel: providerpreset.PlatformBailianTextSetup, BaseURL: cred.EnterpriseBailianInferenceBase(cred.EnterpriseBailianCatalogBase("llm-fixture")), Enabled: true, KeyPresent: true, Revision: 1}.WithIdentity()
	account := &scopedDirectoryAccount{meta: m, reg: cred.Registration{OrganizationID: owner, ConnectionID: conn, Template: m.Channel, Name: "fixture", Revision: 1}}
	accounts := scopedDirectoryStore{owner: account}
	rev := d.Revision{ID: "model-v1", SchemaVersion: 1, Scope: d.PlatformBailianChatDraftScope(conn)}
	rev.Payload.PlatformBailianChatDrafts = &d.PlatformBailianChatDrafts{ConnectionID: conn, Models: []d.PlatformBailianChatDraft{{Model: model, Version: rev.ID, CredentialRevision: 1}}}
	op := PlatformOpenAITextProbeOperator{"ops", "project", "actor", "member"}
	docs := unifiedDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
		require.Empty(t, r.Header.Get("Authorization"))
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/markdown"}}, Body: io.NopCloser(strings.NewReader("# Empty"))}, nil
	})
	s := PlatformChannels{ProjectID: op.Project, MaintainerOrganization: op.Organization, Reader: &bailianVerificationFixture{heads: map[d.Scope]d.Revision{rev.Scope: rev}},
		Catalog: &SharedCatalog{Managed: &ManagedDefinitions{Metadata: accounts, Registrations: accounts}}, TextTests: &TextTests{cfg: TextTestConfig{Operator: op}, rates: testrates.New(docs)}}
	s.DirectoryHint = func(connection string, version int64, name string) DirectoryHint {
		require.Equal(t, conn, connection)
		require.Equal(t, m.Revision, version)
		require.Equal(t, model, name)
		return DirectoryHint{Generation: true}
	}
	v, err := s.AccountAbilities(t.Context(), op, conn, model, false, func(context.Context) bool { return true })
	require.NoError(t, err)
	require.False(t, v.Text)
	require.Equal(t, []AccountAbility{{Ability: "generation", Reason: "unsupported-protocol", Organizations: []string{}}}, v.Abilities)
	// Losing a hint is not evidence for a text or vision endpoint.
	s.DirectoryHint = nil
	v, err = s.AccountAbilities(t.Context(), op, conn, model, false, func(context.Context) bool { return true })
	require.NoError(t, err)
	require.False(t, v.Text)
	require.Empty(t, v.Abilities)
	s.TextTests.rates = testrates.New(unifiedDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
		require.Empty(t, r.Header.Get("Authorization"))
		return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(""))}, nil
	}))
	v, err = s.AccountAbilities(t.Context(), op, conn, model, false, func(context.Context) bool { return true })
	require.NoError(t, err)
	require.True(t, v.PriceUnavailable)
	require.False(t, v.Text)
	require.Empty(t, v.Abilities)
	require.Zero(t, account.reads.Load())
}

func TestPresetDetailOnlyUsesPublicSourcesForCurrentApprovedAccounts(t *testing.T) {
	const owner, model, template = cred.PlatformOwner, "next-model", "google-gemini-content-v1"
	profile, ok := providerpreset.PlatformTextProfile(template)
	require.True(t, ok)
	conn := ai.ScopedCommandID("uc-", "approved", owner, "operator", "id")
	m := cred.Metadata{OrganizationID: owner, ConnectionID: conn, Account: "default", Provider: profile.BillingService, Channel: template, Region: profile.Region, BaseURL: profile.BaseURL(), Enabled: true, KeyPresent: true, Revision: 1}.WithIdentity()
	account := &scopedDirectoryAccount{meta: m, reg: cred.Registration{OrganizationID: owner, ConnectionID: conn, Template: template, Name: "fixture", Revision: 1}}
	accounts := &scopedDirectoryStore{owner: account}
	rev := d.Revision{Scope: d.PlatformRegisteredTextScope(conn), ID: "model-v1", SchemaVersion: 1}
	rev.Payload.PlatformRegisteredTextCredentialRevision = 1
	rev.Payload.PlatformChannel = &d.PlatformChannel{ConnectionID: conn, TextModels: []d.PlatformTextModel{{PlatformTextModelInput: d.PlatformTextModelInput{Model: model}, Version: rev.ID, PublicationVersion: "published"}}}
	op := PlatformOpenAITextProbeOperator{"ops", "project", "actor", "member"}
	now := time.Now()
	cfg := TextTestConfig{Operator: op, UnifiedText: true, EnterpriseRates: true, From: now.Add(-time.Hour), Until: now.Add(time.Hour)}
	reads := 0
	docs := unifiedDirectoryRoundTrip(func(r *http.Request) (*http.Response, error) {
		reads++
		require.Empty(t, r.Header.Get("Authorization"))
		require.Empty(t, r.Header.Get("X-Goog-Api-Key"))
		return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	s := PlatformChannels{ProjectID: op.Project, MaintainerOrganization: op.Organization, Reader: &bailianVerificationFixture{heads: map[d.Scope]d.Revision{rev.Scope: rev}},
		Catalog: &SharedCatalog{Managed: &ManagedDefinitions{Metadata: accounts, Registrations: accounts}, Now: func() time.Time { return now }}, TextTests: &TextTests{cfg: cfg, rates: testrates.New(docs)}}
	read := func() {
		_, err := s.AccountAbilities(t.Context(), op, conn, model, false, func(context.Context) bool { return true })
		require.NoError(t, err)
	}
	read()
	require.Zero(t, reads, "not enrolled")
	s.FixedMiniPurposes = &FixedMiniPurposes{"enterprise", conn, 1, "mini"}
	now = cfg.Until
	read()
	require.Zero(t, reads, "expired")
	now = cfg.From
	read()
	require.Positive(t, reads)
	require.Zero(t, account.reads.Load())
}
