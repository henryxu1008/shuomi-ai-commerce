//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	q "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	rs "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
)

type goalRouteAccounts struct {
	f                             responsesFixture
	platform, owned               string
	platformRef, ownedRef, legacy d.ModelBindingReference
	platformMeta, ownedMeta       cred.Metadata
}

// Seed the same registered accounts, witnessed tests, original rates, approvals
// and versioned references an operator configures; no ready boolean is seeded.
func newGoalRouteAccounts(t *testing.T, a *acquisitionHTTPFixture, app *aiWorkbenchApplication) goalRouteAccounts {
	t.Helper()
	return registeredGoalRouteAccounts(t, a, app.agent, false)
}

func registeredGoalRouteAccounts(t *testing.T, a *acquisitionHTTPFixture, agent *productAgentApplication, platformAction bool) goalRouteAccounts {
	t.Helper()
	ctx := t.Context()
	now := time.Now().UTC().Truncate(time.Second)
	service := agent.config.CurrentTextPolicies.(q.SharedTextReader).Service.(*d.SharedModelService)
	shared := service.Catalog.(*q.SharedCatalog)
	legacy, _, e := service.ReadCategory(ctx, "B", d.ModelCategoryText)
	require.NoError(t, e)
	repo := service.Repository.(*rs.Store)
	channels := newHTTPChannelFixture(a.owner).owner
	management, e := cred.NewManagement(channels, channels, nil)
	require.NoError(t, e)
	management = management.WithRegistrations(channels, channels)
	prices := &d.PlatformPricesService{Repository: repo}
	cf := &q.PlatformChannels{Reader: repo, Writer: repo, Catalog: shared, Management: management, OpenAIResponsesRegistration: true}
	shared.Platform, shared.Prices = cf, prices
	defs := fixedMiniPurposeDefinitions("B")
	c, e := q.NewCatalog(defs)
	require.NoError(t, e)
	shared.Catalog, shared.Managed.Catalog = c, c
	shared.PurposeEnabled = func(org string, _ ai.Operation) bool { return org == "B" }
	cf.DirectorySelection = func(_, _ string, _ int64, v string) bool { return v != "" }
	f := responsesFixture{db: a.owner, service: service, platform: cf, channels: channels, management: management, prices: prices}
	// Reconnect the two restricted roles to the fixture's *client* endpoint.
	// The database's own tcp port can differ when the test cluster is forwarded.
	dial, ok := a.owner.Dialector.(*postgres.Dialector)
	require.True(t, ok)
	client, err := pgx.ParseConfig(dial.Config.DSN)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", client.Host)
	f.postgresPort = int(client.Port)
	// The original caller, terminal writer and independent wallet witness may
	// have simultaneous connections, without borrowing any production pool.
	pool, err := a.owner.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(12)
	require.NoError(t, a.owner.Exec("DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname='model_route_config_writer') THEN CREATE ROLE model_route_config_writer; END IF; END $$").Error)
	var name string
	require.NoError(t, a.owner.Raw("SELECT current_database()").Scan(&name).Error)
	require.Regexp(t, "^issue398_http_[a-f0-9]{32}$", name)
	require.NoError(t, a.owner.Exec("GRANT CONNECT ON DATABASE "+name+" TO product_agent_runtime,model_route_config_writer").Error)
	require.NoError(t, a.owner.Exec("GRANT USAGE ON SCHEMA public TO product_agent_runtime,model_route_config_writer").Error)
	ledger := fixturePlatformTestLedger(t, &f)
	reg := func(org, key string) cred.ManagedConnection {
		r, e := management.CreateRegistration(ctx, org, "admin", uuid.NewString(), cred.RegistrationInput{Name: org + " research models", Template: cred.OfficialMiniTemplate, APIKey: key})
		require.NoError(t, e)
		return r.Connection
	}
	platform, owned := reg(cred.PlatformOwner, "synthetic-platform"), reg("B", "synthetic-owned")
	book := fixedMiniPriceBook(now, "base-price", platform.ConnectionID)
	_, e = prices.Publish(ctx, "platform", uuid.NewString(), book)
	require.NoError(t, e)
	cf.FixedMiniPurposes = &q.FixedMiniPurposes{OrganizationID: "B", ConnectionID: platform.ConnectionID, CredentialRevision: platform.Revision, PriceID: "base-price"}
	op := q.PlatformOpenAITextProbeOperator{Organization: "fixture-maintainer-org", Project: "fixture-project", Member: "fixture-maintainer-member", Actor: "fixture-maintainer"}
	cf.MaintainerOrganization, cf.ProjectID = op.Organization, op.Project
	r := goalRouteAccounts{f: f, platform: "future-openai", owned: "future-vendor-model", legacy: legacy.Reference}
	r.platformMeta, e = channels.Metadata(ctx, cred.PlatformOwner, platform.ConnectionID)
	require.NoError(t, e)
	r.ownedMeta, e = channels.Metadata(ctx, "B", owned.ConnectionID)
	require.NoError(t, e)
	cfg := q.TextTestConfig{Operator: op, Version: "isolated-route-v1", Source: "official-public-v1", From: now.Add(-time.Minute), Until: now.Add(time.Hour), EnterpriseRates: true, OwnedText: true, UnifiedText: true, OpenAIEnterpriseText: true, BailianEnterpriseText: true, Accounts: []q.TextTestAccount{{ConnectionID: platform.ConnectionID, Provider: "openai", CredentialRevision: platform.Revision}}}
	publish := q.PlatformPublishInput{ExpectedRevision: d.NoRevision, ExpectedConnectionRevision: platform.Revision, RegisteredText: true, ModelAction: "register", CapabilityProfile: cred.OpenAIResponsesTemplate, Channel: d.PlatformChannel{ConnectionID: platform.ConnectionID}, TextModel: &d.PlatformTextModelInput{Model: r.platform, Organizations: []string{}}}
	allow := func(context.Context) bool { return true }
	_, e = cf.PublishModel(ctx, op.Actor, uuid.NewString(), publish, allow)
	require.NoError(t, e)
	setup := func(model string) http.RoundTripper {
		docs := platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
			if req.Header.Get("Authorization") != "" {
				return nil, fmt.Errorf("credentials not allowed on public documents")
			}
			proxy := req.Clone(req.Context())
			proxy.URL.Path = strings.ReplaceAll(req.URL.Path, "/models/"+model+".md", "/models/future-openai.md")
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/markdown"}}, Body: io.NopCloser(strings.NewReader(strings.ReplaceAll(officialPricingFixture(t, proxy), "future-openai", model)))}, nil
		})
		wire := platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
			var b string
			switch req.URL.Path {
			case "/v1/models":
				b = fmt.Sprintf(`{"data":[{"id":%q,"object":"model"}]}`, model)
			case "/v1/responses/input_tokens":
				b = `{"object":"response.input_tokens","input_tokens":24}`
			case "/v1/responses":
				b = fmt.Sprintf(`{"id":"resp_fixture","object":"response","model":%q,"status":"completed","service_tier":"default","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"{\"reply\":\"OK\"}"}]}],"usage":{"input_tokens":24,"input_tokens_details":{"cached_tokens":2},"output_tokens":6,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":30}}`, model)
			default:
				return nil, fmt.Errorf("unrecognized synthetic verification request")
			}
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(b))}, nil
		})
		cf.TextTests, e = q.NewTextTests(cfg, ledger, channels, wire, docs)
		require.NoError(t, e)
		return docs
	}
	docs := setup(r.platform)
	k := uuid.NewString()
	v, e := cf.PlatformTextTest(ctx, op, platform.ConnectionID, r.platform, k, false, nil, allow)
	require.NoError(t, e)
	require.NotNil(t, v.Offer, "%+v", v)
	v, e = cf.PlatformTextTest(ctx, op, platform.ConnectionID, r.platform, k, false, &q.FixedMiniInput{PlatformOpenAITextProbeInput: q.PlatformOpenAITextProbeInput{Model: r.platform, ModelVersion: v.ModelVersion, CredentialRevision: v.CredentialRevision, OfferID: v.Offer.ID}, QuoteToken: v.Offer.QuoteToken}, allow)
	require.NoError(t, e)
	require.Equal(t, "verified", v.Status, "%+v", v)
	head, e := repo.Current(ctx, d.PlatformRegisteredTextScope(platform.ConnectionID))
	require.NoError(t, e)
	m := head.Payload.PlatformChannel.TextModels[0]
	require.NotEmpty(t, m.PriceID)
	publish.ExpectedRevision, publish.ModelAction, publish.CapabilityProfile = head.ID, "", ""
	publish.TextModel.PriceID, publish.TextModel.Organizations = m.PriceID, []string{"B"}
	_, e = cf.PublishRegisteredText(ctx, op.Actor, uuid.NewString(), publish, allow)
	require.NoError(t, e)
	r.platformRef = m.Reference(platform.ConnectionID)
	if platformAction {
		verifyPlatformCommerceFixture(t, f, cfg, ledger, r.platform, r.platform, platform.ConnectionID, "synthetic-platform", docs)
		return r
	}
	setup(r.owned)
	actor := q.PlatformOpenAITextProbeOperator{Organization: "B", Project: op.Project, Member: "member-B-admin", Actor: "admin"}
	request := newOwnedTextHTTPClient(t, f, actor, true)
	path := "/" + owned.ConnectionID
	request(200, "B", "POST", path+"/text-directory", "", map[string]any{"expectedMemberId": actor.Member, "expectedRevision": "1"})
	request(200, "B", "POST", path+"/text-drafts", uuid.NewString(), map[string]any{"expectedMemberId": actor.Member, "expectedCredentialRevision": "1", "expectedRevision": d.NoRevision, "model": r.owned})
	k = uuid.NewString()
	var offer struct{ Result q.TextTestView }
	require.NoError(t, json.Unmarshal([]byte(request(200, "B", "GET", path+"/text-test?offerKey="+k+"&model="+r.owned, "", nil)), &offer))
	require.NotNil(t, offer.Result.Offer)
	v = offer.Result
	require.NoError(t, json.Unmarshal([]byte(request(200, "B", "POST", path+"/text-test", k, map[string]any{"expectedMemberId": actor.Member, "model": r.owned, "credentialRevision": "1", "modelVersion": v.ModelVersion, "offerId": v.Offer.ID, "quoteToken": v.Offer.QuoteToken})), &offer))
	require.Equal(t, "verified", offer.Result.Status)
	view, e := service.ModelPurposes(ctx, "B", string(ai.OperationAIWorkbenchChatPlan))
	require.NoError(t, e)
	for _, o := range view.Options {
		if o.Model == r.owned && o.Source == "enterprise" {
			r.ownedRef = o.Reference
		}
	}
	require.NotEmpty(t, r.ownedRef.ID)
	require.NotEqual(t, r.platformRef, r.ownedRef)

	return r
}
