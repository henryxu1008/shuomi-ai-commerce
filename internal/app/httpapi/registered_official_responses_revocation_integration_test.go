//go:build integration

package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/responsewire"
	"github.com/stretchr/testify/require"
)

type plainReplyCredentialAudit struct {
	secretReads, metadataReads atomic.Int32
}
type plainReplyAuditedSecretReader struct {
	credential.SecretReader
	audit *plainReplyCredentialAudit
}

func (m plainReplyAuditedSecretReader) Resolve(ctx context.Context, org, connection, ref string) (credential.Secret, error) {
	m.audit.secretReads.Add(1)
	return m.SecretReader.Resolve(ctx, org, connection, ref)
}

type plainReplyAuditedMetadataReader struct {
	credential.MetadataReader
	audit *plainReplyCredentialAudit
}

func (m plainReplyAuditedMetadataReader) Metadata(ctx context.Context, org, connection string) (credential.Metadata, error) {
	m.audit.metadataReads.Add(1)
	return m.MetadataReader.Metadata(ctx, org, connection)
}

func TestRegisteredOfficialResponsesPreviewStopsAtCurrentGate(t *testing.T) {
	if os.Getenv("ISSUE398_TEST_DSN") == "" {
		startIsolatedChatPostgres(t)
	}
	const model = "gpt-5.4-mini-2026-03-17"
	const text = "first safe text. late-only hidden"
	releases := make(chan chan struct{}, 4)
	testProductAgentOwnersWithFixtures(t, "full runtime content flow chat managed-mini", nil, nil, &productContentHTTPFixture{
		plainReply: true, registeredChat: true,
		transport: func(t *testing.T, calls *atomic.Int32) http.RoundTripper {
			return acquisitionHTTPTransport(func(r *http.Request) (*http.Response, error) {
				calls.Add(1)
				require.Equal(t, "https://api.openai.com/v1/responses", r.URL.String())
				require.Equal(t, "text/event-stream", r.Header.Get("Accept"))
				require.Equal(t, "Bearer synthetic-revocation-key", r.Header.Get("Authorization"))
				var frames strings.Builder
				payload, _ := json.Marshal(text)
				require.NoError(t, responsewire.WriteMiniPlainFixtureStream(&frames, []byte(fmt.Sprintf(`{"id":"resp_local_revoke","object":"response","model":%q,"service_tier":"default","status":"completed","output":[{"id":"msg_local_revoke","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%s}]}],"usage":{"input_tokens":20,"output_tokens":10,"total_tokens":30}}`, model, payload))))
				all := frames.String()
				marker := "event: response.output_text.delta"
				first := strings.Index(all, marker)
				require.GreaterOrEqual(t, first, 0)
				split := strings.Index(all[first+len(marker):], marker)
				require.Positive(t, split)
				split += first + len(marker)
				release := make(chan struct{})
				reader, writer := io.Pipe()
				stop := context.AfterFunc(r.Context(), func() { _ = writer.CloseWithError(r.Context().Err()) })
				releases <- release
				go func() {
					defer stop()
					defer writer.Close()
					if _, err := io.WriteString(writer, all[:split]); err != nil {
						return
					}
					select {
					case <-release:
						_, _ = io.WriteString(writer, all[split:])
					case <-r.Context().Done():
					}
				}()
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"text/event-stream"}}, Body: reader}, nil
			})
		},
		exercise: func(t *testing.T, ctx context.Context, f *acquisitionHTTPFixture, app *aiWorkbenchApplication, server *httptest.Server, _ *collection.Service, calls, plans *atomic.Int32) {
			audit := &plainReplyCredentialAudit{}
			cfg := app.agent.config
			cfg.ChannelCredentials = plainReplyAuditedSecretReader{cfg.ChannelCredentials, audit}
			routes, err := newProductTextRouteResolver(cfg, nil)
			require.NoError(t, err)
			metadata, err := channelstore.New(cfg.RunDB, nil)
			require.NoError(t, err)
			app.plan.routes = routes.WithPlainReplyMetadata(plainReplyAuditedMetadataReader{metadata, audit})
			app.plan.text.Resolve = app.plan.routes.Resolve
			settings := cfg.CurrentTextPolicies.(qualified.SharedTextReader).Service.(*d.SharedModelService).RegisteredChat
			require.NotNil(t, settings)
			settings.Metadata = plainReplyAuditedMetadataReader{settings.Metadata, audit}
			settings.OfficialResponsesModels = []d.RegisteredOfficialResponsesModel{{Model: model, TextOnly: true, Streaming: true, Reasoning: aicapability.RegisteredResponsesReasoningNone, EvidenceRevision: "synthetic-revoke-v1"}}
			account, err := settings.Management.CreateRegistration(ctx, "B", "admin", uuid.NewString(), credential.RegistrationInput{Name: "Private fixture", Template: credential.OfficialMiniTemplate, APIKey: "synthetic-revocation-key"})
			require.NoError(t, err)
			do := func(method, path, key, body string) (int, string) {
				status, data, err := acquisitionHTTPRequest(server, method, path, "admin", "B", key, body)
				require.NoError(t, err)
				return status, string(data)
			}
			path := modelRouteBase + "/enterprise/registered-chat"
			status, payload := do("GET", path, "", "")
			require.Equal(t, 200, status, payload)
			var view struct{ View d.RegisteredChatView }
			require.NoError(t, json.Unmarshal([]byte(payload), &view))
			selectBody, _ := json.Marshal(map[string]any{"connectionId": account.Connection.ConnectionID, "model": model, "protocol": d.PlainChatResponses, "expectedRevision": view.View.Revision, "expectedCredentialRevision": fmt.Sprint(account.Connection.Revision), "expectedMemberId": "member-B-admin"})
			status, payload = do("POST", path+"/select", uuid.NewString(), string(selectBody))
			require.Equal(t, 200, status, payload)
			spec := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
			status, payload = do("POST", workbenchChatBase, uuid.NewString(), spec)
			require.Equal(t, 200, status, payload)
			var conversation struct{ Conversation aiworkbench.Conversation }
			require.NoError(t, json.Unmarshal([]byte(payload), &conversation))
			path = workbenchChatBase + "/" + conversation.Conversation.ID
			audit.secretReads.Store(0)
			audit.metadataReads.Store(0)
			status, payload = do("GET", path, "", "")
			require.Equal(t, 200, status, payload)
			require.Contains(t, payload, `"plainReplyStreamingAvailable":true`)
			require.Zero(t, audit.secretReads.Load(), "readiness may not read key material")
			require.Positive(t, audit.metadataReads.Load())
			const body = `{"plainReply":"chat-plain-reply-v2","content":"synthetic only"}`
			open := func(id string) *http.Response {
				request, err := http.NewRequestWithContext(ctx, "POST", server.URL+path+"/messages", strings.NewReader(body))
				require.NoError(t, err)
				request.Header.Set("Authorization", "Bearer admin")
				request.Header.Set("X-Requested-Organization-ID", "B")
				request.Header.Set("Content-Type", "application/json")
				request.Header.Set("Accept", "text/event-stream")
				request.Header.Set("Idempotency-Key", id)
				client := server.Client()
				client.Timeout = 10 * time.Second
				response, err := client.Do(request)
				require.NoError(t, err)
				return response
			}
			f.grants.revoked.Store(true)
			beforeMeta := audit.metadataReads.Load()
			blocked := open(uuid.NewString())
			require.GreaterOrEqual(t, blocked.StatusCode, 400)
			require.NotContains(t, blocked.Header.Get("Content-Type"), "text/event-stream")
			blocked.Body.Close()
			require.Equal(t, beforeMeta, audit.metadataReads.Load(), "reject before any route or revision check")
			require.Zero(t, audit.secretReads.Load())
			require.Zero(t, calls.Load())
			f.grants.revoked.Store(false)

			continued := func(id string) (*http.Response, *bufio.Reader, chan struct{}) {
				response := open(id)
				require.Equal(t, 200, response.StatusCode)
				require.Contains(t, response.Header.Get("Content-Type"), "text/event-stream")
				t.Cleanup(func() { _ = response.Body.Close() })
				input := bufio.NewReader(response.Body)
				event, err := input.ReadString('\n')
				require.NoError(t, err)
				require.Equal(t, "event: answer_delta\n", event)
				head, err := input.ReadString('\n')
				require.NoError(t, err)
				require.Contains(t, head, "first safe")
				return response, input, <-releases
			}
			original := uuid.NewString()
			response, input, release := continued(original)
			beforeSecrets := audit.secretReads.Load()
			require.EqualValues(t, 3, beforeSecrets, "only the three original authorized send-path key reads")
			beforeMeta = audit.metadataReads.Load()
			f.grants.revoked.Store(true)
			close(release)
			tail, err := io.ReadAll(input)
			response.Body.Close()
			require.NoError(t, err)
			require.NotContains(t, string(tail), "late-only")
			require.NotContains(t, string(tail), "event: committed")
			require.Equal(t, beforeSecrets, audit.secretReads.Load(), "no API Key lookup after the provider started, even after revocation")
			require.Equal(t, beforeMeta, audit.metadataReads.Load(), "current membership refusal must precede the next metadata lookup")
			require.EqualValues(t, 1, calls.Load())
			f.grants.revoked.Store(false)
			status, payload = do("POST", path+"/messages", original, body)
			require.Equal(t, 200, status, payload)
			require.NotContains(t, payload, `"state":"COMPLETE"`)
			require.EqualValues(t, 1, calls.Load(), "the original key can only recover; never send twice")

			drift := uuid.NewString()
			response, input, release = continued(drift)
			beforeSecrets = audit.secretReads.Load()
			require.EqualValues(t, 6, beforeSecrets)
			_, err = settings.Management.Publish(ctx, "B", "admin", account.Connection.ConnectionID, uuid.NewString(), credential.ManagementInput{Action: "set-key", ExpectedRevision: account.Connection.Revision, APIKey: "different-local-synthetic-key"})
			require.NoError(t, err)
			beforeMeta = audit.metadataReads.Load()
			close(release)
			tail, err = io.ReadAll(input)
			response.Body.Close()
			require.NoError(t, err)
			require.NotContains(t, string(tail), "late-only")
			require.NotContains(t, string(tail), "event: committed")
			require.Greater(t, audit.metadataReads.Load(), beforeMeta, "authorized metadata-only revalidation detected credential revision drift")
			require.Equal(t, beforeSecrets, audit.secretReads.Load(), "credential revision drift cannot fetch the rotated key")
			require.EqualValues(t, 2, calls.Load())
			require.Zero(t, plans.Load())
		},
	})
}
