//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func installManagedTitleGrant(t *testing.T, p *ProductAgentDependencies, db *gorm.DB) {
	t.Helper()
	ctx := t.Context()
	service := p.CurrentTextPolicies.(qualified.SharedTextReader).Service.(*d.SharedModelService)
	catalog := service.Catalog.(*qualified.SharedCatalog)
	repo := service.Repository.(*routestore.Store)
	c, err := qualified.NewCatalog(fixedMiniPurposeDefinitions("B"))
	require.NoError(t, err)
	catalog.Managed.Catalog, catalog.Catalog = c, c
	p.Limits.Tokens, p.Limits.CostMicros, p.Limits.Currency = 40960, 61440, "USD"
	catalog.TitleMaximumTokens, catalog.TitleMaximumCostMicros, catalog.TitleCurrency = p.Limits.Tokens, p.Limits.CostMicros, p.Limits.Currency
	content := p.ContentTextPolicies["B"]
	content.Profile.Currency = "USD"
	content.Profile.InputMicrosPerMillion, content.Profile.OutputMicrosPerMillion = 750000, 4500000
	content.Profile.OfficialTariff = ai.OfficialModelTariff{}
	p.ContentTextPolicies["B"] = content
	channels := newHTTPChannelFixture(db).owner
	manager, err := cred.NewManagement(channels, channels, nil)
	require.NoError(t, err)
	manager = manager.WithRegistrations(channels, channels)
	reg, err := manager.CreateRegistration(ctx, cred.PlatformOwner, "platform", uuid.NewString(), cred.RegistrationInput{Name: "Platform Mini", Template: cred.OfficialMiniTemplate, APIKey: "fixture-platform-key"})
	require.NoError(t, err)
	conn := reg.Connection.ConnectionID
	const price = "mini-account-price"
	catalog.Prices = &d.PlatformPricesService{Repository: repo}
	_, err = catalog.Prices.Publish(ctx, "platform", uuid.NewString(), fixedMiniPriceBook(time.Now().UTC().Truncate(time.Second), price, conn))
	require.NoError(t, err)
	platform := &qualified.PlatformChannels{Reader: repo, Writer: repo, Catalog: catalog, Management: manager,
		FixedMiniPurposes: &qualified.FixedMiniPurposes{OrganizationID: "B", ConnectionID: conn, CredentialRevision: reg.Connection.Revision, PriceID: price}}
	catalog.Platform = platform
	pub := d.PlatformChannel{ConnectionID: conn, PriceID: price, Organizations: []string{"B"}}
	_, err = platform.Publish(ctx, "platform", uuid.NewString(), qualified.PlatformPublishInput{ExpectedRevision: d.NoRevision, Channel: pub})
	require.NoError(t, err)
	// Pin both title consumers to the platform while keeping the owned default.
	ref, purpose := pub.Reference(), d.ProductTitlePurpose
	view, err := service.ModelPurposes(ctx, "B", purpose)
	require.NoError(t, err)
	for _, opt := range view.Options {
		if opt.Reference == ref {
			_, err = service.ChooseModelPurpose(ctx, "B", "admin", uuid.NewString(), d.ModelPurposeInput{Purpose: purpose, ExpectedRevision: view.Revision, Reference: &ref, Quote: opt.Quote}, func(context.Context) error { return nil })
			require.NoError(t, err)
			copyTitle, _, err := service.ReadModelPurpose(ctx, "B", ai.OperationProductContentDecision, ai.ContentTitle)
			require.NoError(t, err)
			require.Equal(t, ref, copyTitle.Reference)
			return
		}
	}
	t.Fatal("missing platform title grant")
}

func TestManagedAcquisitionTitleThroughChat(t *testing.T) {
	startIsolatedChatPostgres(t)
	for _, scenario := range []string{"managed-mini", "platform-mini"} {
		t.Run(scenario, func(t *testing.T) {
			var grant func(*testing.T, *ProductAgentDependencies, *gorm.DB)
			authorization := "Bearer managed-fixture-key"
			if scenario == "platform-mini" {
				grant = installManagedTitleGrant
				authorization = "Bearer fixture-platform-key"
			}
			testProductAgentOwnersWithFixtures(t, "full runtime content flow chat managed-mini", nil, nil, &productContentHTTPFixture{
				setupPlatformTitle: grant,
				transport: func(t *testing.T, calls *atomic.Int32) http.RoundTripper {
					return acquisitionHTTPTransport(func(req *http.Request) (*http.Response, error) {
						raw, err := io.ReadAll(req.Body)
						require.NoError(t, err)
						require.Equal(t, "/v1/chat/completions", req.URL.Path)
						require.Equal(t, authorization, req.Header.Get("Authorization"))
						require.Contains(t, string(raw), "981645030344")
						require.NotContains(t, string(raw), `"tools"`)
						calls.Add(1)
						rec := httptest.NewRecorder()
						replyNativeTitleFixture(t, rec, raw)
						return rec.Result(), nil
					})
				},
				managedChatProduct: func(t *testing.T, f *acquisitionHTTPFixture, app *aiWorkbenchApplication, server *httptest.Server, binding agent.Binding, calls, plans *atomic.Int32) {
					profile, err := app.agent.currentManagedAcquisitionTitle(t.Context(), "B")
					require.NoError(t, err)
					app.allowedOrganizationIDs = []string{"B", "A"}
					app.agent.config.AllowedOrganizationIDs = []string{"A", "B"}
					dedicated := formalAcquisitionTitleFixtureBinding()
					require.True(t, dedicated.Valid())
					app.agent.config.BailianAcquisitionTitle = dedicated
					_, _, err = app.agent.currentFormalTitle(t.Context(), "B")
					require.ErrorIs(t, err, aiworkbench.ErrUnavailable, "two senders for the same organization")
					dedicated.OrganizationID = "A"
					require.True(t, dedicated.Valid())
					require.False(t, app.agent.managedAcquisitionTitle("A"))
					current, _, err := app.agent.currentFormalTitle(t.Context(), "B")
					require.NoError(t, err, "another organization's dedicated title must not disable this selection")
					require.Equal(t, profile, current)
					if scenario == "managed-mini" {
						require.Equal(t, ai.ModelUsageOnly, profile.BillingMode)
					} else {
						require.Equal(t, ai.ModelPlatformPoints, profile.BillingMode)
					}
					call := func(method, path, key, body string) []byte {
						status, raw, e := acquisitionHTTPRequest(server, method, path, "admin", "B", key, body)
						require.NoError(t, e)
						require.Equal(t, 200, status, string(raw))
						return raw
					}
					create := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
					var opened struct{ Conversation aiworkbench.Conversation }
					require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), create), &opened))
					chat := workbenchChatBase + "/" + opened.Conversation.ID
					require.Contains(t, string(call("GET", chat, "", "")), `"nativeAcquisitionTitleAvailable":true`)
					body, err := json.Marshal(workbenchMessageBody{
						Content: "Write an English title. Keep the original product name.",
						TaskSelection: &aiworkbench.TaskSelection{
							Subject:    aiworkbench.Subject{Kind: binding.ContextKind, ID: binding.ContextID, CatalogVersion: binding.CatalogVersion, PublicationID: binding.PublicationID},
							Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true},
						},
					})
					require.NoError(t, err)
					before := snapshotOwnedChannelPointLedger(t, f.owner)
					var prepared struct {
						ProposalID string
						Proposal   workbenchProposalCard
					}
					require.NoError(t, json.Unmarshal(call("POST", chat+"/messages", uuid.NewString(), string(body)), &prepared))
					require.True(t, prepared.Proposal.ExecutionAuthorized, prepared.Proposal.ModeUnavailableReason)
					require.Equal(t, profile.ModelID, prepared.Proposal.ModelID)
					require.Equal(t, scenario == "managed-mini", prepared.Proposal.UsageOnly, "show the payer of the frozen native title before dispatch")
					require.Zero(t, calls.Load())
					require.Equal(t, before, snapshotOwnedChannelPointLedger(t, f.owner))
					confirm, key := chat+"/proposals/"+prepared.ProposalID+"/confirm", uuid.NewString()
					var result struct{ Task workbenchTaskView }
					require.NoError(t, json.Unmarshal(call("POST", confirm, key, ""), &result))
					require.True(t, result.Task.CanReview, result.Task.Reason)
					require.Contains(t, string(call("POST", confirm, key, "")), result.Task.ID)
					var task struct{ Task workbenchTaskView }
					path := workbenchTaskBase + "/" + result.Task.ID
					require.NoError(t, json.Unmarshal(call("GET", path, "", ""), &task))
					require.Len(t, task.Task.UsageReceipts, 1)
					require.True(t, task.Task.UsageReceipts[0].SettlementConfirmed)
					require.Equal(t, 30, task.Task.UsageReceipts[0].Tokens)
					require.EqualValues(t, 1, calls.Load())
					require.Zero(t, plans.Load())
					if scenario == "managed-mini" {
						require.Equal(t, before, snapshotOwnedChannelPointLedger(t, f.owner))
					} else {
						var amounts struct{ Consumed, Reserved int64 }
						require.NoError(t, f.owner.Raw("SELECT consumed, reserved FROM saas_organization_resource_buckets WHERE organization_id='B' AND resource_type='ai_point'").Scan(&amounts).Error)
						require.Positive(t, amounts.Consumed)
						require.Zero(t, amounts.Reserved)
					}
					require.NoError(t, json.Unmarshal(call("POST", path+"/review", uuid.NewString(), ""), &task))
					title := titleCall(t, server, "GET", titleBasePath+"/"+task.Task.ReviewID, "admin", "B", "", "", 200)
					require.Equal(t, "pending", title.State)
					require.Nil(t, title.Receipt)
					require.Equal(t, "Synthetic Product B", title.Content.After[0].Value)
				},
			})
		})
	}
}
