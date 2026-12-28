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
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	q "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	rs "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// No static model definitions, per-organization pilots, fake capacity, or
// existing business database. Every registered model goes through the same
// real configuration HTTP owner and restricted invocation-receipt writer.
func TestOwnedCommerceActionConfiguration(t *testing.T) {
	ctx := t.Context()
	a := newAcquisitionHTTPFixture(t)
	db := a.owner
	require.NoError(t, installHTTPChannelFixture(db))
	require.NoError(t, rs.InstallSchema(ctx, db))
	for _, role := range []string{"product_agent_runtime", "title_credential_writer", "model_route_config_writer"} {
		require.NoError(t, db.Exec("DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname='"+role+"') THEN CREATE ROLE "+role+" NOLOGIN; END IF; END $$").Error)
	}
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL ROLE product_agent_owner").Error; err != nil {
			return err
		}
		if err := rs.InstallManagedChannels(ctx, tx); err != nil {
			return err
		}
		_, err := channelstore.EnableOpenAIResponsesRegistration(ctx, tx)
		return err
	}))
	var name string
	require.NoError(t, db.Raw("SELECT current_database()").Scan(&name).Error)
	require.Regexp(t, "^issue398_http_[a-f0-9]{32}$", name)
	require.NoError(t, db.Exec("GRANT CONNECT ON DATABASE "+name+" TO product_agent_runtime,model_route_config_writer").Error)
	require.NoError(t, db.Exec("GRANT USAGE ON SCHEMA public TO product_agent_runtime,model_route_config_writer").Error)
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(12)
	client, err := pgx.ParseConfig(db.Dialector.(*postgres.Dialector).Config.DSN)
	require.NoError(t, err)
	require.Equal(t, "127.0.0.1", client.Host)
	repo, err := rs.New(db)
	require.NoError(t, err)
	channels := newHTTPChannelFixture(db).owner
	// Use the same independent bounded credential reader required by formal
	// startup. Metadata/receipt writers do not get this role's access.
	require.NoError(t, db.Exec("DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname='ai_channel_secret_reader') THEN CREATE ROLE ai_channel_secret_reader LOGIN CONNECTION LIMIT 2 PASSWORD 'synthetic-reader' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS; END IF; END $$").Error)
	require.NoError(t, db.Exec("REVOKE TEMP ON DATABASE "+name+" FROM PUBLIC; GRANT CONNECT ON DATABASE "+name+" TO ai_channel_secret_reader; GRANT USAGE ON SCHEMA public TO ai_channel_secret_reader; GRANT SELECT ON public.ai_channel_connections TO ai_channel_secret_reader").Error)
	readerDB, err := gorm.Open(postgres.Open(fmt.Sprintf("host=127.0.0.1 port=%d user=ai_channel_secret_reader password=synthetic-reader dbname=%s sslmode=disable", client.Port, name)), &gorm.Config{})
	require.NoError(t, err)
	readerPool, err := readerDB.DB()
	require.NoError(t, err)
	readerPool.SetMaxOpenConns(2)
	t.Cleanup(func() { require.NoError(t, readerPool.Close()) })
	require.NoError(t, channelstore.VerifySecretReader(ctx, readerDB))
	protection, err := channelstore.NewProtection("synthetic-http-v1", []byte(strings.Repeat("h", 32)))
	require.NoError(t, err)
	secretStore, err := channelstore.New(readerDB, protection)
	require.NoError(t, err)
	secrets := &witnessGoalSecrets{Store: secretStore}
	management, err := cred.NewManagement(channels, channels, nil)
	require.NoError(t, err)
	management = management.WithRegistrations(channels, channels)
	catalog, err := q.NewCatalog(nil)
	require.NoError(t, err)
	prices := &d.PlatformPricesService{Repository: repo}
	shared := &q.SharedCatalog{Catalog: catalog, Credentials: repo, Prices: prices, Managed: &q.ManagedDefinitions{Catalog: catalog, Bindings: repo, Registrations: channels, Metadata: channels}}
	platform := &q.PlatformChannels{ProjectID: "fixture-project", MaintainerOrganization: "fixture-maintainer", Reader: repo, Writer: repo, Catalog: shared, Management: management, OpenAIResponsesRegistration: true}
	shared.Platform = platform
	service := &d.SharedModelService{Repository: repo, Catalog: shared}
	f := responsesFixture{db: db, postgresPort: int(client.Port), prices: prices, service: service, platform: platform, channels: channels, management: management}
	ledger := fixturePlatformTestLedger(t, &f)
	service.Repository = platform.Writer // the actual restricted route-configuration CAS owner
	const first, second = "future-openai-a", "future-openai-b"
	models := []string{first, second}
	var count, sends, directory, documentReads int
	mode := "valid"
	snapshotMode := "absent-first"
	capacityMode := "absent-first"
	priceMode := "original"
	keyValue, credentialRevision := "synthetic-owned", "1"
	docs := platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
		documentReads++
		require.Empty(t, req.Header.Get("Authorization"))
		proxy := req.Clone(req.Context())
		for _, model := range models {
			if strings.HasSuffix(req.URL.Path, "/"+model+".md") {
				proxy.URL.Path = strings.ReplaceAll(req.URL.Path, model, "future-openai")
				body := strings.ReplaceAll(officialPricingFixture(t, proxy), "future-openai", model)
				if model == first && snapshotMode == "absent-first" {
					body = strings.ReplaceAll(body, "- Default snapshot: `"+model+"`\n", "")
				} else if model == first && snapshotMode == "dated-first" {
					body = strings.ReplaceAll(body, "- Default snapshot: `"+model+"`", "- Default snapshot: `"+model+"-2026-01-01`")
				}
				if model != first || capacityMode != "absent-first" {
					limits := "\n- 400,000 context window\n- Maximum input tokens: 272,000\n- 128,000 max output tokens\n"
					if model == second {
						limits = "\n- 128,000 context window\n- Maximum input tokens: 96,000\n- 32,000 max output tokens\n"
					}
					body = strings.Replace(body, "- Output modalities: text\n", "- Output modalities: text"+limits, 1) + "\n## Supported features\n\n- structured_outputs\n"
				}
				if priceMode == "changed" {
					body = strings.Replace(body, "| Input | $1 |", "| Input | $1.25 |", 1)
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/markdown"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
			}
		}
		body := strings.ReplaceAll(officialPricingFixture(t, proxy), "| future-openai |", "| "+first+" | $1 | $2 | $0.1 |\n| "+second+" |")
		if priceMode == "changed" {
			body = strings.ReplaceAll(body, "| $1 | $2 | $0.1 |", "| $1.25 | $2 | $0.1 |")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/markdown"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	strict := `{"action":{"kind":"tool","tool":{"id":"fixture.read","version":"v1"},"from":{"callId":"fixture-observation","refs":["r1"]}}}`
	var schema []byte
	wire := platformProbeRoundTrip(func(req *http.Request) (*http.Response, error) {
		require.Equal(t, "api.openai.com", req.URL.Host)
		require.Equal(t, "Bearer "+keyValue, req.Header.Get("Authorization"))
		var body string
		switch req.URL.Path {
		case "/v1/models":
			directory++
			body = fmt.Sprintf(`{"data":[{"id":%q,"object":"model"},{"id":%q,"object":"model"}]}`, first, second)
		case "/v1/responses/input_tokens", "/v1/responses":
			var input map[string]json.RawMessage
			require.NoError(t, json.NewDecoder(req.Body).Decode(&input))
			var model string
			require.NoError(t, json.Unmarshal(input["model"], &model))
			require.Contains(t, models, model)
			require.Contains(t, string(input["text"]), `"strict":true`)
			require.JSONEq(t, ai.CommerceDecisionFormat, string(input["text"]))
			require.Empty(t, input["tools"])
			require.NotContains(t, input, "stream", "historical paid qualification remains nonstream")
			if req.URL.Path == "/v1/responses/input_tokens" {
				count++
				schema = input["text"]
				body = `{"object":"response.input_tokens","input_tokens":24}`
				break
			}
			sends++
			require.JSONEq(t, string(schema), string(input["text"]))
			require.Equal(t, "256", string(input["max_output_tokens"]))
			answer := strict
			if mode == "malformed-action" {
				answer = `{"reply":"OK"}`
			}
			body = fmt.Sprintf(`{"id":"resp_fixture","object":"response","model":%q,"status":"completed","service_tier":"default","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}]`, model, answer)
			if mode != "missing-usage" {
				body += `,"usage":{"input_tokens":24,"input_tokens_details":{"cached_tokens":2},"output_tokens":6,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":30}`
			}
			body += `}`
		default:
			t.Fatal("unexpected synthetic request")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	platform.TextTests, err = q.NewOwnedCommerceActionTests(platform.ProjectID, ledger, secrets, wire, docs)
	require.NoError(t, err)
	actor := q.PlatformOpenAITextProbeOperator{Organization: "enterprise-fixture", Project: platform.ProjectID, Member: "fixture-member", Actor: "fixture-admin"}
	// A fresh enterprise reaches the real purpose handler before registering
	// any model. The empty response must not invent a disabled Mini candidate.
	blank := newPurposeHTTPClient(t, service, &imagePurposeLiveResolver{})("GET", "/enterprise/model-purposes/options/"+string(ai.OperationCommerceGoalDecision), actor.Organization, "", "")
	require.Equal(t, 200, blank.Code, blank.Body.String())
	var blankPayload struct{ View d.ModelPurposeView }
	require.NoError(t, json.Unmarshal(blank.Body.Bytes(), &blankPayload))
	require.Empty(t, blankPayload.View.Options)
	require.Len(t, blankPayload.View.Rows, 1)
	require.Nil(t, blankPayload.View.Rows[0].Default)
	require.Nil(t, blankPayload.View.Rows[0].Current)
	require.Zero(t, secrets.reads.Load())
	require.Zero(t, directory)
	require.Zero(t, sends)
	require.Zero(t, documentReads)
	request := newOwnedTextHTTPClient(t, f, actor, true)
	revoked := newOwnedTextHTTPClient(t, f, actor, false)
	var registration struct{ Result cred.RegistrationResult }
	require.NoError(t, json.Unmarshal([]byte(request(200, actor.Organization, "POST", "/create", uuid.NewString(), map[string]any{"expectedMemberId": actor.Member, "input": cred.RegistrationInput{Name: "Owned models", Template: cred.OfficialMiniTemplate, APIKey: "synthetic-owned"}})), &registration))
	conn := registration.Result.Connection.ConnectionID
	require.NotEmpty(t, conn)
	path := "/" + conn
	draftRev := d.NoRevision
	directoryBody := map[string]any{"expectedMemberId": actor.Member, "expectedRevision": "1", "ability": ai.CommerceActionTestAbility}
	request(200, actor.Organization, "POST", path+"/text-directory", "", directoryBody)
	for _, model := range models {
		request(200, actor.Organization, "POST", path+"/text-drafts", uuid.NewString(), map[string]any{"expectedMemberId": actor.Member, "expectedCredentialRevision": "1", "expectedRevision": draftRev, "model": model})
		current, e := repo.Current(ctx, d.OwnedTextDraftScope(actor.Organization, conn, cred.OfficialMiniTemplate))
		require.NoError(t, e)
		draftRev = current.ID
	}
	require.Equal(t, 1, directory)
	require.Zero(t, sends)
	require.EqualValues(t, 1, secrets.reads.Load(), "only the explicit directory read")
	request(403, actor.Organization, "GET", path+"/text-test?offerKey="+uuid.NewString()+"&model="+first, "", nil)
	require.EqualValues(t, 1, secrets.reads.Load(), "the ordinary test stays outside the new owner")
	purpose := string(ai.OperationCommerceGoalDecision)
	pending := func(model, reason string) d.ModelOption {
		view, err := service.ModelPurposes(ctx, actor.Organization, purpose)
		require.NoError(t, err)
		for _, o := range view.Options {
			if o.Model != model {
				continue
			}
			require.Equal(t, reason, o.Reason)
			require.False(t, o.Ready)
			require.Empty(t, o.Quote)
			_, err := service.ChooseModelPurpose(ctx, actor.Organization, actor.Actor, uuid.NewString(), d.ModelPurposeInput{Purpose: purpose, ExpectedRevision: view.Revision, Reference: &o.Reference, Quote: "fake-quote"}, func(context.Context) error { return nil })
			require.Error(t, err)
			return o
		}
		t.Fatal("missing saved model in purpose")
		return d.ModelOption{}
	}
	pending(first, "MODEL_EVIDENCE_MISSING")
	pending(second, "MODEL_EVIDENCE_MISSING")
	t.Run("Chat omits known image-only drafts but retains mixed and unknown models", func(t *testing.T) {
		// Directory preview just loaded text prices for both fixtures. Start
		// cold so only the explicitly supplied capabilities classify them.
		warm, old := platform.TextTests, platform.DirectoryHint
		defer func() { platform.TextTests, platform.DirectoryHint = warm, old }()
		cold, err := q.NewOwnedCommerceActionTests(platform.ProjectID, ledger, secrets, wire, docs)
		require.NoError(t, err)
		platform.TextTests = cold
		reads := documentReads
		unknown, err := service.ModelPurposes(ctx, actor.Organization, purpose)
		require.NoError(t, err)
		require.Len(t, unknown.Options, 2)
		platform.DirectoryHint = func(_ string, _ int64, model string) q.DirectoryHint {
			return q.DirectoryHint{Generation: true, Text: model == second}
		}
		v, err := service.ModelPurposes(ctx, actor.Organization, purpose)
		require.NoError(t, err)
		require.Len(t, v.Options, 1)
		require.Equal(t, second, v.Options[0].Model)
		require.Equal(t, reads, documentReads)
		require.Zero(t, sends)
		require.EqualValues(t, 1, secrets.reads.Load())
	})
	var withoutSnapshot struct{ Result q.TextTestView }
	require.NoError(t, json.Unmarshal([]byte(request(200, actor.Organization, "GET", path+"/text-test?ability="+ai.CommerceActionTestAbility+"&offerKey="+uuid.NewString()+"&model="+first, "", nil)), &withoutSnapshot))
	require.Equal(t, "unsupported-protocol", withoutSnapshot.Result.Reason)
	require.Nil(t, withoutSnapshot.Result.Offer)
	require.EqualValues(t, 1, secrets.reads.Load())
	require.Zero(t, sends)
	snapshotMode = "same"
	// A new catalog is used here only to simulate a refreshed public fact, not
	// to replay a real provider request or change an existing durable receipt.
	platform.TextTests, err = q.NewOwnedCommerceActionTests(platform.ProjectID, ledger, secrets, wire, docs)
	require.NoError(t, err)
	test := func(model, status string) q.TextTestView {
		key := uuid.NewString()
		query := path + "/text-test?ability=" + ai.CommerceActionTestAbility + "&offerKey=" + key + "&model=" + model
		var v struct{ Result q.TextTestView }
		keyReads := secrets.reads.Load()
		revoked(403, actor.Organization, "GET", query, "", nil)
		require.NoError(t, json.Unmarshal([]byte(request(200, actor.Organization, "GET", query, "", nil)), &v))
		require.NotNil(t, v.Result.Offer, "%+v", v.Result)
		offer := v.Result
		body := map[string]any{"expectedMemberId": actor.Member, "ability": ai.CommerceActionTestAbility, "model": model, "credentialRevision": credentialRevision, "modelVersion": offer.ModelVersion, "offerId": offer.Offer.ID, "quoteToken": offer.Offer.QuoteToken}
		revoked(403, actor.Organization, "POST", path+"/text-test", key, body)
		require.Equal(t, keyReads, secrets.reads.Load(), "offer/revoked request does not read credential")
		before := sends
		result := request(200, actor.Organization, "POST", path+"/text-test", key, body)
		require.NoError(t, json.Unmarshal([]byte(result), &v))
		require.Equal(t, status, v.Result.Status, "%+v", v.Result)
		require.Equal(t, before+1, sends)
		require.Equal(t, keyReads+1, secrets.reads.Load())
		require.JSONEq(t, result, request(200, actor.Organization, "POST", path+"/text-test", key, body))
		require.JSONEq(t, result, request(200, actor.Organization, "GET", strings.Replace(query, "offerKey=", "requestKey=", 1), "", nil))
		revoked(403, actor.Organization, "GET", strings.Replace(query, "offerKey=", "requestKey=", 1), "", nil)
		require.Equal(t, before+1, sends)
		return v.Result
	}
	// A good protocol response on an incomplete official card remains
	// protocol-only. Recover missing capacity anonymously from the
	// supplier without making the member purchase a second test.
	firstResult := test(first, "verified")
	pending(first, "MODEL_CAPACITY_MISSING")
	protocolOnly := request(200, actor.Organization, "GET", path+"/text-test?ability="+ai.CommerceActionTestAbility+"&offerKey="+uuid.NewString()+"&model="+first, "", nil)
	require.Contains(t, protocolOnly, "already-verified")
	require.NotContains(t, protocolOnly, "quoteToken", "missing supplier limits cannot justify another paid action test")
	capacityMode = "complete"
	platform.TextTests, err = q.NewOwnedCommerceActionTests(platform.ProjectID, ledger, secrets, wire, docs)
	require.NoError(t, err)
	// Even on cold startup a conflicting image hint must not bury a real
	// action receipt that is waiting for its public capacity documents.
	priorHint := platform.DirectoryHint
	platform.DirectoryHint = func(string, int64, string) q.DirectoryHint { return q.DirectoryHint{Editing: true} }
	pending(first, "MODEL_CAPACITY_MISSING")
	platform.DirectoryHint = priorHint
	purposeLive := &imagePurposeLiveResolver{}
	purposeRequest := newPurposeHTTPClient(t, service, purposeLive)
	const purposePath = "/enterprise/model-purposes"
	chooseReady := func(model string, contextTokens int64, cold ...bool) d.ModelOption {
		docsBefore, keyBefore, sendBefore := documentReads, secrets.reads.Load(), sends
		res := purposeRequest("GET", purposePath+"/options/"+purpose, actor.Organization, "", "")
		require.Equal(t, 200, res.Code, res.Body.String())
		var payload struct{ View d.ModelPurposeView }
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &payload))
		for _, opt := range payload.View.Options {
			if opt.Model != model {
				continue
			}
			require.True(t, opt.Ready, "%+v", opt)
			require.True(t, opt.ConfigurationOnly)
			require.Equal(t, ai.ModelUsageOnly, opt.BillingMode)
			require.Nil(t, opt.Price)
			require.NotEmpty(t, opt.Quote)
			in := d.ModelPurposeInput{ExpectedRevision: payload.View.Revision, Purpose: purpose, Reference: &opt.Reference, Quote: opt.Quote}
			body, _ := json.Marshal(struct {
				d.ModelPurposeInput
				ExpectedMemberID string `json:"expectedMemberId"`
			}{in, "member-a"})
			foreign := purposeRequest("POST", purposePath+"/select", "another-enterprise", uuid.NewString(), string(body))
			require.GreaterOrEqual(t, foreign.Code, 400)
			forged := in
			forged.Quote = "not-the-offer"
			badBody, _ := json.Marshal(struct {
				d.ModelPurposeInput
				ExpectedMemberID string `json:"expectedMemberId"`
			}{forged, "member-a"})
			res = purposeRequest("POST", purposePath+"/select", actor.Organization, uuid.NewString(), string(badBody))
			require.Equal(t, 409, res.Code, res.Body.String())
			purposeLive.revoked = true
			res = purposeRequest("POST", purposePath+"/select", actor.Organization, uuid.NewString(), string(body))
			require.Equal(t, 403, res.Code, res.Body.String())
			purposeLive.revoked = false
			key := uuid.NewString()
			res = purposeRequest("POST", purposePath+"/select", actor.Organization, key, string(body))
			require.Equal(t, 200, res.Code, res.Body.String())
			receipt := purposeRequest("GET", purposePath+"/receipts/"+key, actor.Organization, "", "")
			require.Equal(t, 200, receipt.Code, receipt.Body.String())
			require.JSONEq(t, res.Body.String(), receipt.Body.String())
			read, digest, e := service.ReadModelPurpose(ctx, actor.Organization, ai.OperationCommerceGoalDecision, "")
			require.NoError(t, e)
			require.True(t, read.Ready)
			require.Equal(t, opt.Reference, read.Reference)
			require.NotEmpty(t, digest)
			require.NotNil(t, read.CommerceConfiguration)
			require.Equal(t, contextTokens, read.CommerceConfiguration.Capacity.ContextTokens)
			require.Equal(t, model, read.CommerceConfiguration.Capacity.Snapshot)
			require.Nil(t, read.Text)
			require.Empty(t, read.TextProfiles)
			runtime, runtimeDigest, e := service.CommerceDecisionRoute(ctx, actor.Organization)
			if len(cold) > 0 && cold[0] {
				require.ErrorIs(t, e, d.ErrNeedsConfiguration)
				require.Nil(t, runtime.Text)
				policy, _ := (q.SharedTextReader{Service: service}).ReadPolicy(ctx, governed.RouteKey{OrganizationID: actor.Organization, Operation: ai.OperationCommerceGoalDecision})
				require.False(t, policy.Profile.CountedCommerceAction())
			} else {
				require.NoError(t, e)
				require.Nil(t, runtime.CommerceConfiguration)
				require.Equal(t, digest, runtimeDigest)
				require.Equal(t, model, runtime.Text.ModelID)
				require.True(t, runtime.Text.CountedCommerceAction())
				require.Equal(t, read.CommerceConfiguration.ReceiptProof, runtime.Text.OwnedCommerceAction.ReceiptProof)
				policy, e := (q.SharedTextReader{Service: service}).ReadPolicy(ctx, governed.RouteKey{OrganizationID: actor.Organization, Operation: ai.OperationCommerceGoalDecision})
				require.NoError(t, e)
				require.Equal(t, *runtime.Text, policy.Profile)
			}
			_, _, e = service.ReadCategory(ctx, actor.Organization, d.ModelCategoryText)
			require.Error(t, e)
			_, e = service.ChooseModelPurpose(ctx, actor.Organization, actor.Actor, uuid.NewString(), d.ModelPurposeInput{Purpose: string(ai.OperationAIWorkbenchChatPlan), ExpectedRevision: payload.View.Revision, Reference: &opt.Reference, Quote: opt.Quote}, func(context.Context) error { return nil })
			require.Error(t, e)
			require.Equal(t, docsBefore, documentReads, "purpose read and selection must not fetch documents")
			require.Equal(t, keyBefore, secrets.reads.Load())
			require.Equal(t, sendBefore, sends)
			return opt
		}
		t.Fatal("missing qualified purpose model")
		return d.ModelOption{}
	}
	// In the standalone strict-action mode no legacy pilot or selected
	// purpose can discover the target. The scoped list reader must share
	// its pending work with the original background service.
	recoverFromList := func(model string) {
		t.Helper()
		selected, err := service.CommerceDecisionSelection(ctx, actor.Organization)
		require.NoError(t, err)
		require.False(t, selected)
		read := func() q.OwnedTextModel {
			t.Helper()
			var view struct {
				TextProviders map[string]q.OwnedTextProvider
			}
			require.NoError(t, json.Unmarshal([]byte(request(200, actor.Organization, "GET", "", "", nil)), &view))
			provider := view.TextProviders[conn]
			require.True(t, provider.CommerceActionTestOnly)
			for _, row := range provider.Models {
				if row.Model == model {
					return row
				}
			}
			t.Fatal("missing registered model")
			return q.OwnedTextModel{}
		}
		beforeDocs, beforeCounts, beforeDirectory := documentReads, count, directory
		cold := read()
		require.True(t, cold.CommerceActionVerified)
		require.True(t, cold.CommerceDocumentsPending)
		require.False(t, cold.CommerceCapacityVerified)
		require.Equal(t, beforeDocs, documentReads, "a list read cannot fetch public documents")
		var warned bool
		func() {
			worker, cancel := context.WithCancel(ctx)
			done := make(chan struct{})
			go func() {
				defer close(done)
				platform.MaintainPublicCapabilities(worker, func() { warned = true })
			}()
			// Join before reading fixture counters or changing the transport.
			defer func() { cancel(); <-done }()
			require.Eventually(t, func() bool {
				view, err := service.ModelPurposes(worker, actor.Organization, purpose)
				if err != nil {
					return false
				}
				for _, o := range view.Options {
					if o.Model == model {
						return o.Ready
					}
				}
				return false
			}, 10*time.Second, 50*time.Millisecond, "the background verifier must recover the unselected model")
		}()
		require.False(t, warned)
		require.Greater(t, documentReads, beforeDocs)
		warm := read()
		require.True(t, warm.CommerceActionVerified)
		require.True(t, warm.CommerceCapacityVerified)
		require.False(t, warm.CommerceDocumentsPending)
		require.Equal(t, beforeCounts, count)
		require.Equal(t, beforeDirectory, directory)
	}
	for _, model := range models {
		v := firstResult
		if model == first {
			beforeKeys, beforeSends := secrets.reads.Load(), sends
			recoverFromList(model)
			skipped := request(200, actor.Organization, "GET", path+"/text-test?ability="+ai.CommerceActionTestAbility+"&offerKey="+uuid.NewString()+"&model="+model, "", nil)
			require.Contains(t, skipped, "already-verified")
			require.Equal(t, beforeKeys, secrets.reads.Load())
			require.Equal(t, beforeSends, sends)
		} else {
			v = test(model, "verified")
		}
		require.NotNil(t, v.Usage)
		require.EqualValues(t, 30, v.Usage.Total)
		require.Positive(t, v.CostMicros)
		require.Equal(t, "USD", v.Currency)
		proof, err := platform.OwnedCommerceActionProof(ctx, actor.Organization, conn, model)
		require.NoError(t, err)
		require.NotEmpty(t, proof)
		limit := int64(400000)
		if model == second {
			limit = 128000
		}
		chooseReady(model, limit)
		if model == first {
			beforeKeys, beforeSends := secrets.reads.Load(), sends
			recorded, rev, err := service.ReadModelPurpose(ctx, actor.Organization, ai.OperationCommerceGoalDecision, "")
			require.NoError(t, err)
			require.True(t, recorded.CommerceConfiguration.OriginWithoutCapacity)
			// A current receipt for this version must not authorize another
			// organization or a different supplier snapshot.
			current := recorded.CommerceConfiguration
			for _, other := range []d.ModelBindingReference{
				d.CommerceActionReference("another-enterprise", conn, model, current.ModelVersion, current.CredentialReference, model),
				d.CommerceActionReference(actor.Organization, conn, model, current.ModelVersion, current.CredentialReference, model+"-2026-01-01"),
			} {
				require.Equal(t, recorded.Reference.Version, other.Version)
				require.NotEqual(t, recorded.Reference.ID, other.ID)
				missing, e := shared.QualifyOwnedCommerceAction(ctx, actor.Organization, other)
				require.NoError(t, e)
				require.False(t, missing.Ready)
				require.Nil(t, missing.CommerceConfiguration)
				require.Empty(t, missing.BoundEvidenceVersion)
			}
			platform.TextTests, err = q.NewOwnedCommerceActionTests(platform.ProjectID, ledger, secrets, wire, docs)
			require.NoError(t, err)
			_, _, err = service.CommerceDecisionRoute(ctx, actor.Organization)
			require.ErrorIs(t, err, d.ErrCommerceDocumentsRefresh)
			require.Equal(t, rev, service.RefreshCommerceDecisionDocuments(ctx, actor.Organization, func(context.Context) bool { return true }))
			restored, stable, err := service.CommerceDecisionRoute(ctx, actor.Organization)
			require.NoError(t, err)
			require.Equal(t, rev, stable)
			require.Equal(t, proof, restored.Text.OwnedCommerceAction.ReceiptProof)
			require.Equal(t, beforeKeys, secrets.reads.Load())
			require.Equal(t, beforeSends, sends)
		}
	}
	view := request(200, actor.Organization, "GET", "", "", nil)
	require.Contains(t, view, `"commerceActionVerified":true`)
	require.Contains(t, view, `"commerceActionTestOnly":true`)
	require.Contains(t, view, `"commerceActionTestEnabled":true`)
	require.Contains(t, view, `"commerceCapacityVerified":true`)
	// The saved selection still resolves metadata after a fresh route owner;
	// neither the purpose read nor resolution authorizes an external request.
	platform.TextTests, err = q.NewOwnedCommerceActionTests(platform.ProjectID, ledger, secrets, wire, docs)
	require.NoError(t, err)
	// A durable valid configuration remains visible after restart, but
	// execution requires refreshed anonymous official facts, not a paid test.
	chooseReady(second, 128000, true)
	beforeRefreshKeys, beforeRefreshSends := secrets.reads.Load(), sends
	request(200, actor.Organization, "GET", path+"/text-test?ability="+ai.CommerceActionTestAbility+"&offerKey="+uuid.NewString()+"&model="+second, "", nil)
	require.Equal(t, beforeRefreshKeys, secrets.reads.Load())
	require.Equal(t, beforeRefreshSends, sends)
	chooseReady(second, 128000)
	assertExecutionAbsent := func(org string) {
		beforeKeys, beforeSends := secrets.reads.Load(), sends
		profile, _, e := service.CommerceDecisionRoute(ctx, org)
		require.False(t, e == nil && profile.Ready && profile.Text != nil && profile.Text.CountedCommerceAction())
		policy, _ := (q.SharedTextReader{Service: service}).ReadPolicy(ctx, governed.RouteKey{OrganizationID: org, Operation: ai.OperationCommerceGoalDecision})
		require.False(t, policy.Profile.CountedCommerceAction())
		require.Equal(t, beforeKeys, secrets.reads.Load())
		require.Equal(t, beforeSends, sends)
	}
	assertExecutionAbsent("other-enterprise")
	original, digest, err := service.ReadModelPurpose(ctx, actor.Organization, ai.OperationCommerceGoalDecision, "")
	require.NoError(t, err)
	now := time.Now()
	shared.Now = func() time.Time { return now.Add(ai.CommerceModelCapacityLifetime + time.Second) }
	durable, stable, err := service.ReadModelPurpose(ctx, actor.Organization, ai.OperationCommerceGoalDecision, "")
	require.NoError(t, err)
	require.Equal(t, digest, stable)
	require.Equal(t, original.CommerceConfiguration, durable.CommerceConfiguration)
	_, _, err = service.CommerceDecisionRoute(ctx, actor.Organization)
	require.ErrorIs(t, err, d.ErrCommerceDocumentsRefresh)
	assertExecutionAbsent(actor.Organization)
	shared.Now = nil
	priceMode = "changed"
	keyReadsBefore := secrets.reads.Load()
	sendBefore := sends
	platform.TextTests, err = q.NewOwnedCommerceActionTests(platform.ProjectID, ledger, secrets, wire, docs)
	require.NoError(t, err)
	assertExecutionAbsent(actor.Organization)
	require.Empty(t, service.RefreshCommerceDecisionDocuments(ctx, actor.Organization, func(context.Context) bool { return false }))
	assertExecutionAbsent(actor.Organization)
	require.Equal(t, digest, service.RefreshCommerceDecisionDocuments(ctx, actor.Organization, func(context.Context) bool { return true }))
	runtime, current, err := service.CommerceDecisionRoute(ctx, actor.Organization)
	require.NoError(t, err)
	require.Equal(t, digest, current)
	require.Equal(t, int64(1250000), runtime.Text.OwnedCommerceAction.InputMicros)
	require.Equal(t, int64(1000000), original.CommerceConfiguration.InputMicros)
	require.NotEqual(t, original.CommerceConfiguration.Capacity.PriceDocumentSHA, runtime.Text.OwnedCommerceAction.Capacity.PriceDocumentSHA)
	skipChanged := request(200, actor.Organization, "GET", path+"/text-test?ability="+ai.CommerceActionTestAbility+"&offerKey="+uuid.NewString()+"&model="+second, "", nil)
	require.Contains(t, skipChanged, "already-verified")
	require.Equal(t, keyReadsBefore, secrets.reads.Load())
	require.Equal(t, sendBefore, sends)
	priceMode = "original"
	// Coexisting legacy pilot must not obtain the new strict test's directory
	// admission outside its own window. Explicit new action intent uses only
	// the new current-member test owner, even for the same registered account.
	legacyAccount, err := management.CreateRegistration(ctx, cred.PlatformOwner, "fixture-admin", uuid.NewString(), cred.RegistrationInput{Name: "Synthetic legacy payer", Template: cred.OfficialMiniTemplate, APIKey: "synthetic-platform"})
	require.NoError(t, err)
	platform.FixedMiniPurposes = &q.FixedMiniPurposes{OrganizationID: actor.Organization, ConnectionID: legacyAccount.Connection.ConnectionID, CredentialRevision: 1, PriceID: "fixture-price"}
	setupOverlap := func(active bool) {
		now := time.Now().UTC()
		cfg := q.TextTestConfig{Operator: q.PlatformOpenAITextProbeOperator{Organization: platform.MaintainerOrganization, Project: platform.ProjectID, Member: "maintainer-member", Actor: "maintainer-actor"}, Version: "fixture-legacy", Source: "official-public-v1", From: now.Add(-time.Minute), Until: now.Add(time.Hour), EnterpriseRates: true, OwnedText: true, UnifiedText: true, OpenAIEnterpriseText: true, BailianEnterpriseText: true, Accounts: []q.TextTestAccount{{ConnectionID: legacyAccount.Connection.ConnectionID, Provider: "openai", CredentialRevision: 1}}}
		if !active {
			cfg.From, cfg.Until = now.Add(-2*time.Hour), now.Add(-time.Hour)
		}
		platform.TextTests, err = q.NewTextTests(cfg, ledger, secrets, wire, docs)
		require.NoError(t, err)
		require.NoError(t, platform.TextTests.EnableOwnedCommerceActionTests(platform.ProjectID))
	}
	setupOverlap(true)
	view = request(200, actor.Organization, "GET", "", "", nil)
	require.Contains(t, view, `"commerceActionTestEnabled":true`)
	require.Contains(t, view, `"commerceActionVerified":true`)
	require.NotContains(t, view, `"commerceActionTestOnly"`)
	require.NotContains(t, revoked(200, actor.Organization, "GET", "", "", nil), `"commerceActionTestEnabled"`)
	legacyDirectory := map[string]any{"expectedMemberId": actor.Member, "expectedRevision": "1"}
	request(200, actor.Organization, "POST", path+"/text-directory", "", legacyDirectory)
	// An overlapping enrollment cannot cause a second charge for an
	// already current receipt on the same protocol and registered key.
	skipped := request(200, actor.Organization, "GET", path+"/text-test?ability="+ai.CommerceActionTestAbility+"&offerKey="+uuid.NewString()+"&model="+second, "", nil)
	require.Contains(t, skipped, "already-verified")
	chooseReady(second, 128000)
	setupOverlap(false)
	keyReads := secrets.reads.Load()
	oldDirectory := directory
	request(409, actor.Organization, "POST", path+"/text-directory", "", legacyDirectory)
	revoked(403, actor.Organization, "POST", path+"/text-directory", "", directoryBody)
	require.Equal(t, keyReads, secrets.reads.Load())
	require.Equal(t, oldDirectory, directory)
	request(200, actor.Organization, "POST", path+"/text-directory", "", directoryBody)
	require.Equal(t, keyReads+1, secrets.reads.Load())
	require.Equal(t, oldDirectory+1, directory)
	require.Contains(t, request(200, actor.Organization, "GET", "", "", nil), `"commerceActionTestOnly":true`)
	// A structurally correct alias response still cannot attest an explicitly
	// different snapshot; usage can be known without a successful proof.
	snapshotMode = "dated-first"
	setupOverlap(false)
	mismatch := test(first, "failed")
	require.NotNil(t, mismatch.Usage)
	require.EqualValues(t, 30, mismatch.Usage.Total)
	pending(first, "MODEL_EVIDENCE_MISSING")
	snapshotMode = "same"
	setupOverlap(false)
	mode = "malformed-action"
	bad := test(first, "failed")
	require.NotNil(t, bad.Usage)
	require.EqualValues(t, 30, bad.Usage.Total)
	require.Positive(t, bad.CostMicros)
	pending(first, "MODEL_EVIDENCE_MISSING")
	chooseReady(second, 128000, true)
	// Rotate the actual credential while the second model has a valid proof.
	_, err = management.Publish(ctx, actor.Organization, actor.Actor, conn, uuid.NewString(), cred.ManagementInput{Action: "set-key", ExpectedRevision: 1, APIKey: "synthetic-rotated"})
	require.NoError(t, err)
	keyValue, credentialRevision = "synthetic-rotated", "2"
	pending(first, "MODEL_EVIDENCE_MISSING")
	pending(second, "MODEL_EVIDENCE_MISSING")
	assertExecutionAbsent(actor.Organization)
	mode = "valid"
	test(second, "verified")
	chooseReady(second, 128000)
	mode = "missing-usage"
	// A different credential still needs its own proof. An unresolved
	// attempt must not inherit an earlier credential's qualification.
	_, err = management.Publish(ctx, actor.Organization, actor.Actor, conn, uuid.NewString(), cred.ManagementInput{Action: "set-key", ExpectedRevision: 2, APIKey: "synthetic-replaced"})
	require.NoError(t, err)
	keyValue, credentialRevision = "synthetic-replaced", "3"
	setupOverlap(false)
	unknown := test(second, "unknown")
	require.Nil(t, unknown.Usage)
	pending(second, "MODEL_EVIDENCE_MISSING")
	assertExecutionAbsent(actor.Organization)
	require.Equal(t, 6, sends)
	require.Equal(t, 6, count)
	// Another authenticated enterprise may manage its own accounts, not
	// this account or its receipt. No credential or model dispatch is read.
	other := actor
	other.Organization, other.Member = "other-enterprise", "other-member"
	otherRequest := newOwnedTextHTTPClient(t, f, other, true)
	otherRequest(404, other.Organization, "GET", path+"/text-test?ability="+ai.CommerceActionTestAbility+"&offerKey="+uuid.NewString()+"&model="+first, "", nil)
	require.Equal(t, 6, sends)
	require.EqualValues(t, 9, secrets.reads.Load(), "no read on proof projection, original receipt, malformed/cross-tenant choice")
}
