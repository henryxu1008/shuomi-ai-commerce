//go:build integration

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/httpfixture"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
)

func TestRegisteredChatSwitchesLiveProtocolAtOriginalDispatchBoundary(t *testing.T) {
	exerciseRegisteredChatAccounts(t, false)
}

func TestRegisteredChatExplicitCompatibleAccount(t *testing.T) {
	exerciseRegisteredChatAccounts(t, true)
}

func exerciseRegisteredChatAccounts(t *testing.T, compatible bool) {
	startIsolatedChatPostgres(t)
	aModel, bModel, secondA := "fixture-first-2026-03-17", "fixture-second-2026-03-17", "fixture-third-2026-03-17"
	if compatible {
		bModel = "fixture-second-compatible"
	}
	const aHost, bHost = "api.openai.com", "compatible.fixture.example.test"
	const aKey, bKey = "fixture-a-key", "fixture-b-key"
	type seen struct {
		endpoint, key, model string
		messages             []aicapability.PlainReplyMessage
		tokens               string
	}
	var sent []seen
	var mu sync.Mutex
	var rejectB atomic.Bool
	stub := func(host, key string) *httptest.Server {
		return httptest.NewTLSServer(httpfixture.AfterUpload(func(w http.ResponseWriter, r *http.Request) {
			var wire struct {
				Model               string                           `json:"model"`
				Messages            []aicapability.PlainReplyMessage `json:"messages"`
				MaxTokens           int                              `json:"max_tokens"`
				MaxCompletionTokens int                              `json:"max_completion_tokens"`
				Format              json.RawMessage                  `json:"response_format"`
				Stream              bool                             `json:"stream"`
				Options             map[string]bool                  `json:"stream_options"`
				Tools               json.RawMessage                  `json:"tools"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&wire))
			require.Equal(t, "/v1/chat/completions", r.URL.Path)
			if compatible {
				require.Equal(t, host, r.Host)
			} else {
				require.Equal(t, aHost, r.Host)
			}
			legacy := host == aHost && wire.Model == aicapability.SingleImageMiniModel && len(wire.Format) > 0
			activeKey := key
			if legacy {
				activeKey = "managed-fixture-key"
			} else {
				require.Empty(t, wire.Format)
			}
			require.Equal(t, "Bearer "+activeKey, r.Header.Get("Authorization"))
			require.Empty(t, wire.Tools)
			name := "max_tokens"
			n := wire.MaxTokens
			if !compatible || host == aHost {
				name = "max_completion_tokens"
				n = wire.MaxCompletionTokens
				require.Zero(t, wire.MaxTokens)
			} else {
				require.Zero(t, wire.MaxCompletionTokens)
			}
			require.Positive(t, n)
			mu.Lock()
			sent = append(sent, seen{host, key, wire.Model, wire.Messages, name})
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			if host == bHost && rejectB.Load() {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":{"message":"fixture-denied"}}`))
				return
			}
			answer := "Text from " + wire.Model
			if legacy {
				answer = `{"answer":"Original default restored","listingRequest":false,"revisionHint":"none"}`
			}
			if wire.Stream {
				require.True(t, legacy)
				require.Equal(t, "text/event-stream", r.Header.Get("Accept"))
				require.Equal(t, map[string]bool{"include_usage": true}, wire.Options)
				w.Header().Set("Content-Type", "text/event-stream")
				writeMiniReplyChunk(w, wire.Model, fmt.Sprintf(`[{"index":0,"delta":{"role":"assistant","content":%q},"finish_reason":"stop"}]`, answer), "null")
				writeMiniReplyChunk(w, wire.Model, "[]", `{"prompt_tokens":14,"completion_tokens":6,"total_tokens":20,"prompt_tokens_details":{"cached_tokens":0}}`)
				_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "isolated-response", "object": "chat.completion", "model": wire.Model, "choices": []any{map[string]any{"index": 0, "message": map[string]any{"role": "assistant", "content": answer}, "finish_reason": "stop"}},
				"usage": map[string]any{"prompt_tokens": 14, "completion_tokens": 6, "total_tokens": 20, "prompt_tokens_details": map[string]any{"cached_tokens": 0}},
			})
		}))
	}
	a, b := stub(aHost, aKey), stub(bHost, bKey)
	defer a.Close()
	defer b.Close()
	transport := func(_ *testing.T, calls *atomic.Int32) http.RoundTripper {
		return acquisitionHTTPTransport(func(req *http.Request) (*http.Response, error) {
			srv := map[string]*httptest.Server{aHost: a, bHost: b}[req.URL.Host]
			if !compatible {
				if req.URL.Host != aHost {
					return nil, fmt.Errorf("expected official host")
				}
				if req.Header.Get("Authorization") == "Bearer "+bKey {
					srv = b
				}
			}
			if srv == nil || req.URL.Scheme != "https" {
				return nil, fmt.Errorf("fixture denied unknown origin")
			}
			dst, err := url.Parse(srv.URL)
			if err != nil {
				return nil, err
			}
			original := req.URL.Host
			r := req.Clone(req.Context())
			r.URL.Host = dst.Host
			r.Host = original
			calls.Add(1)
			return srv.Client().Transport.RoundTrip(r)
		})
	}
	var directory *qualified.ModelQuery
	var secrets credential.SecretReader
	var choices *directoryChoices
	testProductAgentOwnersWithFixtures(t, "full runtime content flow chat managed-mini", nil, nil, &productContentHTTPFixture{
		plainReply: true, registeredChat: true, transport: transport,
		registeredDirectory: func(q *qualified.ModelQuery, s credential.SecretReader, d *directoryChoices) {
			directory, secrets, choices = q, s, d
		},
		exercise: func(t *testing.T, ctx context.Context, f *acquisitionHTTPFixture, app *aiWorkbenchApplication, server *httptest.Server, _ *collection.Service, calls, plans *atomic.Int32) {
			reader := app.agent.config.CurrentTextPolicies.(qualified.SharedTextReader)
			service := reader.Service.(*d.SharedModelService)
			settings := service.RegisteredChat
			require.NotNil(t, settings)
			settings.AllowManualChatCompletions = compatible
			for _, model := range []string{aModel, bModel, secondA} {
				if !compatible || model != bModel {
					settings.OfficialResponsesModels = append(settings.OfficialResponsesModels, d.RegisteredOfficialResponsesModel{
						Model: model, TextOnly: true, Streaming: true, ChatCompletions: true, Reasoning: aicapability.RegisteredResponsesReasoningOmit, EvidenceRevision: "synthetic-both",
					})
				}
			}
			create := func(name, template, base, token string) credential.ManagedConnection {
				value, err := settings.Management.CreateRegistration(ctx, "B", "admin", uuid.NewString(), credential.RegistrationInput{Name: name, Template: template, BaseURL: base, APIKey: token})
				require.NoError(t, err)
				return value.Connection
			}
			accountA := create("Synthetic first provider", credential.OfficialMiniTemplate, "", aKey)
			template, base := credential.OfficialMiniTemplate, ""
			if compatible {
				template, base = credential.CompatibleMiniTemplate, "https://"+bHost+"/v1"
			}
			accountB := create("Synthetic second provider", template, base, bKey)
			var directoryCalls atomic.Int32
			if compatible {
				require.NoError(t, directory.SetCompatibleModelDirectory("B", qualified.CompatibleModelDirectoryGrant{ConnectionID: accountB.ConnectionID, Revision: accountB.Revision}, secrets, acquisitionHTTPTransport(func(req *http.Request) (*http.Response, error) {
					directoryCalls.Add(1)
					require.Equal(t, "GET", req.Method)
					require.Equal(t, base+"/models", req.URL.String())
					require.Equal(t, "Bearer "+bKey, req.Header.Get("Authorization"))
					res := httptest.NewRecorder()
					res.Header().Set("Content-Type", "application/json")
					_ = json.NewEncoder(res).Encode(map[string]any{"object": "list", "data": []any{map[string]string{"object": "model", "id": bModel}}})
					return res.Result(), nil
				})))
			}
			if !compatible && os.Getenv("SHUOMI_REGISTERED_CHAT_BROWSER") == "1" {
				runRegisteredChatBrowserFixture(t, server.URL)
				require.EqualValues(t, 4, calls.Load())
				require.Len(t, sent, 4)
				require.Equal(t, aHost, sent[0].endpoint)
				require.Equal(t, aHost, sent[1].endpoint)
				require.Equal(t, bHost, sent[2].endpoint)
				require.Len(t, sent[0].messages, 2)
				require.Len(t, sent[1].messages, 4)
				require.Len(t, sent[2].messages, 2)
				require.NotEqual(t, sent[0].model, sent[2].model)
				require.Equal(t, aicapability.SingleImageMiniModel, sent[3].model)
				require.Len(t, sent[3].messages, 2)
				return
			}
			plainRoute := governed.RouteKey{OrganizationID: "B", Operation: aicapability.OperationAIWorkbenchChatPlan, ChatPlainReply: true}
			oldPlain, err := reader.ReadPolicy(ctx, plainRoute)
			require.NoError(t, err)
			oldPlan, err := reader.ReadPolicy(ctx, governed.RouteKey{OrganizationID: "B", Operation: aicapability.OperationAIWorkbenchChatPlan})
			require.NoError(t, err)
			oldTitle, err := reader.ReadPolicy(ctx, governed.RouteKey{OrganizationID: "B", Operation: aicapability.OperationProductAgentDecision})
			require.NoError(t, err)
			request := func(method, path, actor, org, key string, body any, status int) []byte {
				raw := ""
				if body != nil {
					data, e := json.Marshal(body)
					require.NoError(t, e)
					raw = string(data)
				}
				code, result, e := acquisitionHTTPRequest(server, method, path, actor, org, key, raw)
				require.NoError(t, e)
				require.Equal(t, status, code, string(result))
				return result
			}
			own := func(method, path, key string, body any, status int) []byte {
				return request(method, path, "admin", "B", key, body, status)
			}
			path := modelRouteBase + "/enterprise/registered-chat"
			current := func() d.RegisteredChatView {
				var r struct{ View d.RegisteredChatView }
				require.NoError(t, json.Unmarshal(own("GET", path, "", nil, 200), &r))
				return r.View
			}
			choose := func(c credential.ManagedConnection, model string) string {
				before := current()
				input := map[string]any{"connectionId": c.ConnectionID, "model": model, "protocol": d.PlainChatCompletions,
					"expectedRevision": before.Revision, "expectedCredentialRevision": fmt.Sprint(c.Revision), "expectedMemberId": "member-B-admin"}
				key := uuid.NewString()
				res := own("POST", path+"/select", key, input, 200)
				require.JSONEq(t, string(res), string(own("GET", path+"/receipts/"+key, "", nil, 200)))
				require.JSONEq(t, string(res), string(own("POST", path+"/select", key, input, 200)))
				require.Equal(t, model, current().Current.Model)
				return key
			}
			initial := current()
			if compatible {
				// Exercise the exact directory projection without ever making an official request.
				require.NoError(t, directory.SetOfficialModelDirectory(qualified.OfficialModelDirectoryGrant{Scope: "enterprise", OrganizationID: "B", ConnectionID: accountA.ConnectionID, Revision: accountA.Revision, Template: credential.OfficialMiniTemplate}, &directoryScopeStore{}))
				evidence := settings.OfficialResponsesModels
				for _, declaration := range [][]d.RegisteredOfficialResponsesModel{nil, {{Model: "invalid"}}, evidence} {
					settings.OfficialResponsesModels = declaration
					var offered []string
					for _, c := range current().Channels {
						if c.OfficialDirectory {
							offered = append(offered, c.ConnectionID)
						}
					}
					if len(declaration) == 0 {
						require.Equal(t, []string{accountA.ConnectionID}, offered)
					} else {
						require.Empty(t, offered)
					}
				}
			}
			require.Equal(t, d.NoRevision, initial.Revision)
			require.GreaterOrEqual(t, len(initial.Channels), 2)
			request("GET", path, "admin", "A", "", nil, 404)
			require.Zero(t, calls.Load())
			choose(accountA, aModel)
			require.Zero(t, calls.Load(), "configuration is never a supplier call")
			var created struct{ Conversation aiworkbench.Conversation }
			body := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
			code, data, err := acquisitionHTTPRequest(server, "POST", workbenchChatBase, "admin", "B", uuid.NewString(), body)
			require.NoError(t, err)
			require.Equal(t, 200, code, string(data))
			require.NoError(t, json.Unmarshal(data, &created))
			chat := workbenchChatBase + "/" + created.Conversation.ID
			send := func(message string) (string, []byte) {
				key := uuid.NewString()
				data := own("POST", chat+"/messages", key, map[string]any{"plainReply": aiworkbench.PlainReplyVersion, "content": message}, 200)
				return key, data
			}
			var emitted bytes.Buffer
			logger := logrus.New()
			logger.SetOutput(&emitted)
			logger.SetLevel(logrus.DebugLevel)
			app.plan.text.Logger = logrus.NewEntry(logger)
			firstA, resultA := send("private A turn")
			if !strings.Contains(string(resultA), "COMPLETE") {
				t.Logf("isolated calls=%d diagnostics:\n%s", calls.Load(), emitted.String())
			}
			require.Contains(t, string(resultA), "COMPLETE")
			_, a2 := send("safe follow-up A")
			require.Contains(t, string(a2), "COMPLETE")
			choose(accountA, secondA)
			require.Len(t, current().Models, 2)
			_, a3 := send("same account new model")
			require.Contains(t, string(a3), "COMPLETE")
			if compatible {
				attempt := map[string]any{"connectionId": accountB.ConnectionID, "model": bModel, "protocol": d.PlainChatCompletions, "expectedRevision": current().Revision, "expectedCredentialRevision": "1", "expectedMemberId": "member-B-admin"}
				own("POST", path+"/select", uuid.NewString(), attempt, 409)
				require.Zero(t, directoryCalls.Load())
				read := own("POST", modelRouteBase+"/managed-channels/"+accountB.ConnectionID+"/compatible-model-directory", "", map[string]any{"expectedRevision": "1", "expectedMemberId": "member-B-admin"}, 200)
				require.Contains(t, string(read), bModel)
				attempt["model"] = "not-in-list"
				own("POST", path+"/select", uuid.NewString(), attempt, 409)
			}
			choose(accountB, bModel)
			if compatible {
				require.EqualValues(t, 1, directoryCalls.Load())
			}
			require.Len(t, current().Models, 3)
			firstB, b1 := send("first B turn")
			require.Contains(t, string(b1), "COMPLETE")
			_, b2 := send("safe follow-up B")
			require.Contains(t, string(b2), "COMPLETE")
			require.EqualValues(t, 5, calls.Load())
			require.Zero(t, plans.Load())
			require.Len(t, sent, 5)
			require.Equal(t, aModel, sent[0].model)
			require.Equal(t, aHost, sent[0].endpoint)
			require.Equal(t, bModel, sent[3].model)
			require.Equal(t, bHost, sent[3].endpoint)
			require.Equal(t, secondA, sent[2].model)
			require.Equal(t, "max_completion_tokens", sent[0].tokens)
			if compatible {
				require.Equal(t, "max_tokens", sent[3].tokens)
				settings.AllowManualChatCompletions = false
				require.False(t, current().Current.Ready)
				_, e := reader.ReadPolicy(ctx, plainRoute)
				require.Error(t, e)
				settings.AllowManualChatCompletions = true
			} else {
				require.Equal(t, "max_completion_tokens", sent[3].tokens)
			}
			require.Len(t, sent[0].messages, 2)
			require.Len(t, sent[1].messages, 4)
			require.Equal(t, "private A turn", sent[1].messages[1].Content)
			require.Len(t, sent[2].messages, 2)
			require.Len(t, sent[3].messages, 2)
			require.Len(t, sent[4].messages, 4)
			require.Equal(t, "first B turn", sent[4].messages[1].Content)
			require.JSONEq(t, string(resultA), string(own("GET", chat+"/plain-replies/"+firstA, "", nil, 200)))
			require.JSONEq(t, string(resultA), string(own("POST", chat+"/messages", firstA, map[string]any{"plainReply": aiworkbench.PlainReplyVersion, "content": "private A turn"}, 200)))
			owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
			for key, expected := range map[string]string{firstA: aModel, firstB: bModel} {
				command, e := app.store.GetCommand(ctx, owner, key)
				require.NoError(t, e)
				usage, e := app.agent.config.Ledger.ReadModelInvocation(ctx, "B", command.PlannerInvocationID)
				require.NoError(t, e)
				require.Equal(t, expected, usage.ModelID)
				require.Equal(t, aicapability.ModelUsageOnly, usage.BillingMode)
				require.EqualValues(t, 20, usage.TotalTokens)
			}
			rejectB.Store(true)
			failed, reply := send("a single provider failure")
			require.NotContains(t, string(reply), "COMPLETE")
			require.JSONEq(t, string(reply), string(own("POST", chat+"/messages", failed, map[string]any{"plainReply": aiworkbench.PlainReplyVersion, "content": "a single provider failure"}, 200)))
			require.EqualValues(t, 6, calls.Load())
			rotated, err := settings.Management.Publish(ctx, "B", "admin", accountB.ConnectionID, uuid.NewString(), credential.ManagementInput{
				Action: "set-key", ExpectedRevision: accountB.Revision, APIKey: "fixture-rotated-key",
			})
			require.NoError(t, err)
			require.Equal(t, accountB.Revision+1, rotated.Connection.Revision)
			require.False(t, current().Current.Ready)
			own("POST", chat+"/messages", uuid.NewString(), map[string]any{"plainReply": aiworkbench.PlainReplyVersion, "content": "never sent after rotation"}, 409)
			require.EqualValues(t, 6, calls.Load())
			currentPlan, err := reader.ReadPolicy(ctx, governed.RouteKey{OrganizationID: "B", Operation: aicapability.OperationAIWorkbenchChatPlan})
			require.NoError(t, err)
			require.Equal(t, oldPlan, currentPlan)
			currentTitle, err := reader.ReadPolicy(ctx, governed.RouteKey{OrganizationID: "B", Operation: aicapability.OperationProductAgentDecision})
			require.NoError(t, err)
			require.Equal(t, oldTitle, currentTitle)
			beforeDefault := current()
			restoreKey := uuid.NewString()
			restore := map[string]any{"useDefault": true, "expectedRevision": beforeDefault.Revision, "expectedMemberId": "member-B-admin"}
			savedDefault := own("POST", path+"/select", restoreKey, restore, 200)
			require.Contains(t, string(savedDefault), `"useDefault":true`)
			require.JSONEq(t, string(savedDefault), string(own("GET", path+"/receipts/"+restoreKey, "", nil, 200)))
			require.JSONEq(t, string(savedDefault), string(own("POST", path+"/select", restoreKey, restore, 200)))
			require.Equal(t, beforeDefault.Models, current().Models)
			require.Nil(t, current().Current)
			reverted, err := reader.ReadPolicy(ctx, plainRoute)
			require.NoError(t, err)
			require.Equal(t, oldPlain, reverted)
			require.EqualValues(t, 6, calls.Load(), "restoring a setting cannot send")
			_, finalReply := send("A new message after restoring the original default")
			require.Contains(t, string(finalReply), `"state":"COMPLETE"`)
			require.Len(t, sent, 7)
			require.Equal(t, aicapability.SingleImageMiniModel, sent[6].model)
			require.Len(t, sent[6].messages, 2, "earlier accounts are not sent to the default")
			require.JSONEq(t, string(resultA), string(own("GET", chat+"/plain-replies/"+firstA, "", nil, 200)))
			if compatible {
				settings.OfficialResponsesModels = nil
				admin := authidentity.AuthenticatedIdentity{EffectiveOrganizationID: "B", UserID: "admin", EffectiveMemberID: "member-B-admin"}
				input := map[string]any{"connectionId": accountA.ConnectionID, "model": qualified.OpenAIQueryModel, "protocol": d.PlainChatCompletions,
					"expectedRevision": current().Revision, "expectedCredentialRevision": "1", "expectedMemberId": "member-B-admin"}
				choices.beginCompatible(admin, accountA.ConnectionID, 1)("empty", nil)
				own("POST", path+"/select", uuid.NewString(), input, 409)
				choices.begin(admin, enterpriseOpenAI, accountA.ConnectionID, 1, 1)("listed", []string{qualified.OpenAIQueryModel})
				choose(accountA, qualified.OpenAIQueryModel)
				choices.begin(admin, enterpriseOpenAI, accountA.ConnectionID, 1, 1)("empty", nil)
				choose(accountA, qualified.OpenAIQueryModel)
			}
			raceAccount := create("Synthetic contention account", credential.OfficialMiniTemplate, "", "fixture-race-key")
			testRegisteredChatSelectionLock(t, ctx, f, settings, raceAccount)
			require.EqualValues(t, 7, calls.Load(), "settings/rotation never send a model request")
		},
	})
}

func testRegisteredChatSelectionLock(t *testing.T, ctx context.Context, f *acquisitionHTTPFixture, settings *d.RegisteredChatSettings, account credential.ManagedConnection) {
	t.Helper()
	// One isolated session holds the lock, two queue, and another observes.
	// The ordinary fixture is sequential and otherwise opens only two.
	pool, err := f.owner.DB()
	require.NoError(t, err)
	previousMax := pool.Stats().MaxOpenConnections
	pool.SetMaxOpenConns(6)
	defer pool.SetMaxOpenConns(previousMax)
	// PostgreSQL observation, not sleeps, determines each queue order.
	for _, rotateFirst := range []bool{true, false} {
		view, err := settings.View(ctx, "B", nil)
		require.NoError(t, err)
		rev := account.Revision
		model := fmt.Sprintf("fixture-contention-%d-2026-03-17", rev)
		settings.OfficialResponsesModels = append(settings.OfficialResponsesModels, d.RegisteredOfficialResponsesModel{Model: model, TextOnly: true, Streaming: true, ChatCompletions: true, Reasoning: aicapability.RegisteredResponsesReasoningOmit, EvidenceRevision: "synthetic-contention"})
		input := d.RegisteredChatInput{RegisteredChatSelection: d.RegisteredChatSelection{RegisteredChatProfile: &d.RegisteredChatProfile{
			ConnectionID: account.ConnectionID, Model: model, Protocol: d.PlainChatCompletions,
		}}, ExpectedRevision: view.Revision, ExpectedCredentialRevision: rev}
		lock := f.owner.WithContext(ctx).Begin()
		require.NoError(t, lock.Error)
		defer lock.Rollback()
		require.NoError(t, lock.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?,0))", "channel-current:B:"+account.ConnectionID).Error)
		var blocker int
		require.NoError(t, lock.Raw("SELECT pg_backend_pid()").Scan(&blocker).Error)
		readWaiting := func(want int) {
			require.Eventually(t, func() bool {
				var n int
				return f.owner.WithContext(ctx).Raw(`SELECT count(*) FROM pg_locks waiting JOIN pg_locks holder
				 ON waiting.locktype=holder.locktype AND waiting.database=holder.database AND waiting.classid=holder.classid AND waiting.objid=holder.objid AND waiting.objsubid=holder.objsubid
				 WHERE holder.pid=? AND holder.granted AND holder.locktype='advisory' AND NOT waiting.granted`, blocker).Scan(&n).Error == nil && n == want
			}, 2*time.Second, 20*time.Millisecond, "expected %d waiters; rotation first: %v", want, rotateFirst)
		}
		results, rotates := make(chan error, 1), make(chan error, 1)
		key := uuid.NewString()
		save := func() {
			_, e := settings.Save(ctx, "B", "admin", key, input, func(context.Context) error { return nil }, nil)
			results <- e
		}
		rotate := func() {
			_, e := settings.Management.Publish(ctx, "B", "admin", account.ConnectionID, uuid.NewString(), credential.ManagementInput{
				Action: "set-key", ExpectedRevision: rev, APIKey: "fixture-key-change-" + uuid.NewString(),
			})
			rotates <- e
		}
		if rotateFirst {
			go rotate()
		} else {
			go save()
		}
		readWaiting(1)
		if rotateFirst {
			go save()
		} else {
			go rotate()
		}
		readWaiting(2)
		require.NoError(t, lock.Commit().Error)
		require.NoError(t, <-rotates)
		if rotateFirst {
			require.ErrorIs(t, <-results, d.ErrConflict)
			_, _, e := settings.Receipt(ctx, "B", "admin", key)
			require.ErrorIs(t, e, d.ErrNotFound)
		} else {
			require.NoError(t, <-results)
			v, e := settings.View(ctx, "B", nil)
			require.NoError(t, e)
			require.NotNil(t, v.Current)
			require.False(t, v.Current.Ready, "after the valid save, the separate rotation makes it stale")
			_, item, e := settings.Receipt(ctx, "B", "admin", key)
			require.NoError(t, e)
			require.Equal(t, input.Model, item.Model)
		}
		account.Revision++
	}
}
