package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	assetstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type analysisFixtureTransport func(*http.Request) (*http.Response, error)

type analysisReadbackFailureLedger struct {
	ProductAgentInvocationLedger
	reads atomic.Int32
}

func (l *analysisReadbackFailureLedger) ReadModelInvocation(ctx context.Context, org, id string) (aicapability.InvocationRecord, error) {
	// First read is the actual domain validator; the second is HTTP readback
	// after the Run/provider/settlement has already completed.
	if l.reads.Add(1) == 2 {
		return aicapability.InvocationRecord{}, agent.ErrUnavailable
	}
	return l.ProductAgentInvocationLedger.ReadModelInvocation(ctx, org, id)
}

func (f analysisFixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func configureImageAnalysisFixture(s *ProductAgentDependencies, row httpModelFixture, calls *atomic.Int32) {
	p := s.TextPolicies["B"]
	p.Profile.ConnectionID = row.ClientName
	p.Profile.CredentialVersion = row.reference
	p.AdmittedCredentialVersion = httpCredentialReference(row)
	p.AdmittedEndpointIdentityDigest = governed.EndpointIdentityDigest(row.BaseURL)
	p.Profile.ProviderID = "openai"
	p.Profile.ModelID = aicapability.SingleImageMiniModel
	p.Profile.AdapterPolicyVersion = aicapability.SingleImageMiniAdapterPolicy
	p.Profile.UsageMappingVersion = "openai-text-v1"
	p.Profile.PromptVersion = agentconfig.ImageAnalysisPromptVersion
	p.Profile.OutputSchemaVersion = agentconfig.ImageAnalysisResultVersion
	p.Profile.MaximumPromptTokens = 16000
	p.Profile.MaximumCompletionTokens = 1024
	p.Profile.OfficialTariff.Model = p.Profile.ModelID
	p.Profile.OfficialTariff.Channel = "openai-direct"
	p.Profile.OfficialTariff.Rates.CachedInputText = 1000
	p.TextPurposeSpendLimits = aicapability.TextPurposeSpendLimits{MaximumCostMicros: 3_000, MaximumMicropoints: 100_000}
	s.ImageAnalysisPolicies = map[string]governed.RoutePolicy{"B": p}
	s.TextTransport = analysisFixtureTransport(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "data:image/png;base64,") {
			return nil, fmt.Errorf("expected original typed single-image wire")
		}
		opinion := `{"observations":[],"suggestions":[],"unknowns":["Synthetic fixture only; visual quality not evaluated."]}`
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"id":"fixture","object":"chat.completion","created":1,"model":%q,"choices":[{"index":0,"message":{"role":"assistant","content":%q},"finish_reason":"stop"}],"usage":{"prompt_tokens":30,"completion_tokens":5,"total_tokens":35,"prompt_tokens_details":{"cached_tokens":10}}}`, aicapability.SingleImageMiniModel, opinion)))}, nil
	})
}

func TestImageAnalysisHTTPConfirmationAndOriginalReadonlyHistory(t *testing.T) {
	testProductAgentOwners(t, "image analysis")
}

func TestImageAnalysisOwnedHTTPConfirmationAndReadonlyHistory(t *testing.T) {
	testProductAgentOwners(t, "owned image analysis")
}

// Only the published selection and provider response are synthetic. Exercise
// the registered credential, authorization, Run, usage ledger and readback.
func configureOwnedProductVisionFixture(t *testing.T, f *acquisitionHTTPFixture, app *productAgentApplication, calls *atomic.Int32, op aicapability.Operation, output string) {
	t.Helper()
	require.NoError(t, f.owner.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL ROLE product_agent_owner").Error; err != nil {
			return err
		}
		return channelstore.InstallRegistrations(t.Context(), tx)
	}))
	store := newHTTPChannelFixture(f.owner).owner
	cmd, err := credential.NewRegistrationCommand("B", "admin", uuid.NewString(), credential.RegistrationInput{Template: credential.OfficialMiniTemplate, Name: "Analysis", APIKey: "isolated-analysis-only"})
	require.NoError(t, err)
	result, err := store.CreateRegistration(t.Context(), cmd)
	require.NoError(t, err)
	meta, err := store.Metadata(t.Context(), "B", result.Registration.ConnectionID)
	require.NoError(t, err)
	p := aicapability.ModelProfile{
		ProviderID: "openai", ModelID: aicapability.SingleImageMiniModel, AdapterKind: "openai-compatible",
		UsageMappingVersion: "openai-text-v1", RoutingPolicyVersion: "fixture-owned-v1",
		MaximumPromptTokens: 8_000, MaximumCompletionTokens: 512, MaximumInputBytes: 1 << 20, MaximumOutputBytes: 16 << 10, DeadlineBound: 3 * time.Second,
		PromptVersion: agentconfig.ImageAnalysisPromptVersion, OutputSchemaVersion: agentconfig.ImageAnalysisResultVersion,
	}
	if op == aicapability.OperationOwnProductIntake {
		p.PromptVersion, p.OutputSchemaVersion = agentconfig.OwnIntakePromptVersion, agentconfig.OwnIntakeActionVersion
	}
	p.ClientName = aicapability.ScopedCommandID("um-vision-", aicapability.SharedChatVisionPolicy, "B", meta.ConnectionID, p.ModelID)
	p.ConnectionID, p.CredentialVersion, p.EndpointIdentityDigest = meta.ConnectionID, meta.Reference, meta.EndpointDigest
	p.AdapterPolicyVersion, p.VisionSnapshot = aicapability.SharedProductVisionPolicy, p.ModelID
	p.BillingMode = aicapability.ModelUsageOnly
	p.DirectVisionCurrency, p.DirectVisionMaxCostMicros = "USD", 2_000
	app.config.ContentOnly, app.config.ContentImageConfigurationOnly, app.config.OwnedTitleOptimization = true, true, true
	app.config.ProductVisionOrganization = "B"
	app.config.ImageAnalysisPolicies = nil
	app.config.Limits.Currency, app.config.Limits.CostMicros, app.config.Limits.Tokens = "USD", 61_440, 40_960
	app.config.ChannelCredentials = store
	app.config.CurrentTextPolicies = protectedTextLegacyPolicy{governed.RoutePolicy{Profile: p, AdmittedCredentialVersion: meta.Reference, AdmittedEndpointIdentityDigest: meta.EndpointDigest, PlatformTextOrganization: "B"}}
	app.config.TextTransport = analysisFixtureTransport(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		body, err := io.ReadAll(r.Body)
		if err != nil || r.URL.Path != "/v1/responses" || bytes.Count(body, []byte("data:image/png;base64,")) != 1 || !bytes.Contains(body, []byte(`"max_output_tokens":512`)) {
			return nil, fmt.Errorf("missing analysis wire")
		}
		raw := fmt.Sprintf(`{"id":"resp_fixture","object":"response","model":%q,"service_tier":"default","status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":30,"input_tokens_details":{"cached_tokens":2},"output_tokens":5,"total_tokens":35}}`, p.ModelID, output)
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(raw))}, nil
	})
}

func testImageAnalysisHTTPThroughOwners(t *testing.T, f *acquisitionHTTPFixture, parent *productAgentApplication, deps routeAuthDependencies, auth *authz.ListingKitAuthorizer, operation string, calls *atomic.Int32, expectedPoints string) {
	t.Helper()
	a, err := buildImageAnalysisApplication(parent, nil, nil, nil)
	require.NoError(t, err)
	require.NotNil(t, a)
	var pngBytes bytes.Buffer
	require.NoError(t, png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	reads := 0
	a.materials.ReadPublic = func(context.Context, imageagent.AuthorizedAsset, int64) ([]byte, error) {
		reads++
		return pngBytes.Bytes(), nil
	}
	// Reuse the existing API route/auth/PG fixture; no retained instance or provider.
	_, err = parent.configuration.Execute(context.Background(), agentconfig.Command{Scope: agent.Scope{OrganizationID: "B", ActorID: "admin"}, AgentID: agentconfig.ImageAgentID, Operation: "enable", Key: uuid.NewString(), Absent: true})
	require.NoError(t, err)
	app := buildCurrentApplicationHTTPServer(imageAnalysisRoutes(a), deps)
	server := httptest.NewServer(app.Handler)
	defer server.Close()
	base := productAcquisitionBase + "/" + operation + "/images/analysis"
	call := func(method, path, key string, body any, status int) []byte {
		t.Helper()
		raw := ""
		if body != nil {
			b, e := json.Marshal(body)
			require.NoError(t, e)
			raw = string(b)
		}
		code, b, e := acquisitionHTTPRequest(server, method, path, "admin", "B", key, raw)
		require.NoError(t, e)
		require.Equal(t, status, code, string(b))
		return b
	}
	var source imageAnalysisSourceDTO
	require.NoError(t, json.Unmarshal(call("GET", base, "", nil, 200), &source))
	require.True(t, source.Ready, source.Reason)
	require.NotEmpty(t, source.Choices)
	key := uuid.NewString()
	intent := imageAnalysisPrepareBody{Version: imageAnalysisSendVersion, Kind: "source", ImageID: source.Choices[0].ID, CatalogVersion: source.CatalogVersion, PublicationID: source.PublicationID, ExpectedModeRevision: "0"}
	// A second tab can have an older, still valid preparation for exactly
	// this image. It must not replace the pending confirmation on recovery.
	olderKey := uuid.NewString()
	var older imageAnalysisResultDTO
	require.NoError(t, json.Unmarshal(call("POST", base+"/prepare", olderKey, intent, 200), &older))
	require.Equal(t, "prepared", older.Status)
	var prepared imageAnalysisResultDTO
	require.NoError(t, json.Unmarshal(call("POST", base+"/prepare", key, intent, 200), &prepared))
	require.Equal(t, "prepared", prepared.Status)
	require.NotEqual(t, older.RequestKey, prepared.RequestKey)
	require.Equal(t, older.ContentSHA256, prepared.ContentSHA256)
	require.Equal(t, older.ModelID, prepared.ModelID)
	require.Zero(t, calls.Load())
	before := reads
	call("GET", base+"/by-key/"+key, "", nil, 200)
	require.Equal(t, before, reads, "pre-claim receipt read does not download images")
	consent := imageAnalysisConfirmBody{PreparationID: prepared.PreparationID, ConfigurationDigest: prepared.ConfigurationDigest, SelectionDigest: prepared.SelectionDigest, ContentSHA256: prepared.ContentSHA256, ModelID: prepared.ModelID}
	call("POST", base+"/by-key/"+key+"/confirm", "", consent, 400)
	require.Zero(t, calls.Load())
	require.True(t, prepared.SendAvailable)
	originalLedger := snapshotOwnedChannelPointLedger(t, f.owner)
	require.Equal(t, pngBytes.Bytes(), call("GET", base+"/by-key/"+key+"/preview", "", nil, 200))
	require.Zero(t, calls.Load())
	consent.Version = imageAnalysisSendVersion
	parent.config.Ledger = &analysisReadbackFailureLedger{ProductAgentInvocationLedger: parent.config.Ledger}
	var uncertain struct {
		Code string `json:"code"`
	}
	require.NoError(t, json.Unmarshal(call("POST", base+"/by-key/"+key+"/confirm", "", consent, 503), &uncertain))
	require.Equal(t, "OUTCOME_UNKNOWN", uncertain.Code, "submitted execution cannot become an ordinary rejection when its readback fails")
	require.EqualValues(t, 1, calls.Load())
	snapshot, found, err := parent.configuration.FindImageAnalysisPreparation(t.Context(), agent.Scope{OrganizationID: "B", ActorID: "admin"}, key)
	require.NoError(t, err)
	require.True(t, found)
	record, found, err := parent.store.Lookup(t.Context(), snapshot.Scope, snapshot.Request.Binding, key)
	require.NoError(t, err)
	require.True(t, found)
	var invocations []string
	for _, step := range record.State.History {
		if step.InvocationID != "" {
			invocations = append(invocations, step.InvocationID)
		}
	}
	require.Len(t, invocations, 1)
	if expectedPoints == "0" {
		require.Equal(t, aicapability.ModelUsageOnly, prepared.BillingMode)
		require.Equal(t, "0", prepared.MaximumMicropoints)
		fact, err := parent.config.Ledger.ReadModelInvocation(t.Context(), "B", invocations[0])
		require.NoError(t, err)
		require.Equal(t, aicapability.ModelUsageOnly, fact.BillingMode)
		require.Equal(t, 35, fact.TotalTokens)
		require.False(t, fact.EstimatedCostKnown)
	} else {
		settlement, err := parent.points.InspectModelInvocationReservation(t.Context(), "B", invocations[0])
		require.NoError(t, err)
		require.Equal(t, "committed", settlement.State)
		require.NotEmpty(t, settlement.SettlementOperationID)
	}
	ledger := snapshotOwnedChannelPointLedger(t, f.owner)
	var previous imageAnalysisResultDTO
	require.NoError(t, json.Unmarshal(call("GET", base+"/by-key/"+olderKey, "", nil, 200), &previous))
	require.Equal(t, older, previous)
	require.True(t, previous.SendAvailable)
	require.EqualValues(t, 1, calls.Load())
	var result imageAnalysisResultDTO
	require.NoError(t, json.Unmarshal(call("GET", base+"/by-key/"+key, "", nil, 200), &result))
	require.Equal(t, "completed", result.Status)
	require.Equal(t, record.State.RunID, result.RunID)
	require.NotNil(t, result.Opinion)
	require.Equal(t, expectedPoints, result.ActualMicropoints)
	require.EqualValues(t, 1, calls.Load())
	before = reads
	call("POST", base+"/by-key/"+key+"/confirm", "", consent, 200)
	// Both pages may recover the same original key concurrently. Neither
	// should produce another run or change the recorded settlement.
	encoded, err := json.Marshal(consent)
	require.NoError(t, err)
	type replay struct {
		code int
		body []byte
		err  error
	}
	start, replies := make(chan struct{}), make(chan replay, 2)
	for range cap(replies) {
		go func() {
			<-start
			code, body, err := acquisitionHTTPRequest(server, "POST", base+"/by-key/"+key+"/confirm", "admin", "B", "", string(encoded))
			replies <- replay{code, body, err}
		}()
	}
	close(start)
	for range cap(replies) {
		response := <-replies
		require.NoError(t, response.err)
		require.Equal(t, 200, response.code, string(response.body))
		var recovered imageAnalysisResultDTO
		require.NoError(t, json.Unmarshal(response.body, &recovered))
		require.Equal(t, result, recovered)
	}
	require.Equal(t, before, reads)
	require.EqualValues(t, 1, calls.Load())
	require.Equal(t, ledger, snapshotOwnedChannelPointLedger(t, f.owner), "no additional point settlement on reads or concurrent replays")
	// A separately identified approved source uses the actual inventory Tool
	// and original source provenance, never an untyped URL or generated ID.
	version, err := strconv.ParseUint(source.CatalogVersion, 10, 64)
	require.NoError(t, err)
	repository, err := assetstore.NewRepository(f.owner)
	require.NoError(t, err)
	selected := source.Choices[0]
	_, err = repository.CommitApproval(context.Background(), asset.ApprovalCommit{TenantID: "B", ProductKey: source.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: version, ActionID: uuid.NewString(), Assets: []asset.ApprovedAsset{{ID: "approved-native-source", Role: asset.RoleMain, URL: selected.URL, SourceAssetID: selected.ID, SourceApproval: &asset.SourceApprovalProvenance{ActorID: "admin", MemberID: snapshot.MemberID, OriginalPublicationID: source.PublicationID, OriginalSnapshotVersion: version, ReferenceHash: asset.ReferenceHash(selected.ID, selected.URL)}}}})
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(call("GET", base, "", nil, 200), &source))
	require.Equal(t, "READY", source.InventoryStatus)
	approvedKey := uuid.NewString()
	approvedIntent := imageAnalysisPrepareBody{Version: imageAnalysisSendVersion, Kind: "approved", ImageID: "approved-native-source", CatalogVersion: source.CatalogVersion, PublicationID: source.PublicationID, InventoryDigest: source.InventoryDigest, ExpectedModeRevision: "0"}
	var approved imageAnalysisResultDTO
	require.NoError(t, json.Unmarshal(call("POST", base+"/prepare", approvedKey, approvedIntent, 200), &approved))
	approvedConsent := imageAnalysisConfirmBody{Version: imageAnalysisSendVersion, PreparationID: approved.PreparationID, ConfigurationDigest: approved.ConfigurationDigest, SelectionDigest: approved.SelectionDigest, ContentSHA256: approved.ContentSHA256, ModelID: approved.ModelID}
	require.NoError(t, json.Unmarshal(call("POST", base+"/by-key/"+approvedKey+"/confirm", "", approvedConsent, 200), &approved))
	if approved.Status != "completed" {
		s, _, _ := parent.configuration.FindImageAnalysisPreparation(context.Background(), agent.Scope{OrganizationID: "B", ActorID: "admin"}, approvedKey)
		r, _, _ := parent.store.Lookup(context.Background(), s.Scope, s.Request.Binding, approvedKey)
		for _, h := range r.State.History {
			t.Logf("approved stop=%s tool=%s audit=%s", approved.StopReason, h.Tool.ID, h.AuditStatus)
		}
	}
	require.Equal(t, "completed", approved.Status)
	require.Equal(t, expectedPoints, approved.ActualMicropoints)
	if expectedPoints == "0" {
		require.Equal(t, aicapability.ModelUsageOnly, approved.BillingMode)
		require.Equal(t, originalLedger, snapshotOwnedChannelPointLedger(t, f.owner))
	}
	require.EqualValues(t, 2, calls.Load())

	expectedHistory := 2
	if snapshot.ExecutionModelProfile.SupportsImageAnalysisAllocation() {
		// The current task cost limit excludes even a one-token response at the
		// qualified rate. The existing point balance still permits previous runs.
		formerLimits := a.limits
		a.limits.CostMicros = 1
		limitedKey := uuid.NewString()
		var limited imageAnalysisResultDTO
		require.NoError(t, json.Unmarshal(call("POST", base+"/prepare", limitedKey, intent, 200), &limited))
		limitedPath := base + "/by-key/" + limitedKey
		limitedConsent := imageAnalysisConfirmBody{Version: imageAnalysisSendVersion, PreparationID: limited.PreparationID,
			ConfigurationDigest: limited.ConfigurationDigest, SelectionDigest: limited.SelectionDigest, ContentSHA256: limited.ContentSHA256, ModelID: limited.ModelID}
		require.NoError(t, json.Unmarshal(call("POST", limitedPath+"/confirm", "", limitedConsent, 200), &limited))
		require.Equal(t, "not_sent", limited.Status)
		require.Equal(t, "0", limited.ActualMicropoints)
		require.EqualValues(t, 2, calls.Load())
		require.JSONEq(t, string(call("GET", limitedPath, "", nil, 200)), string(call("POST", limitedPath+"/confirm", "", limitedConsent, 200)))
		require.EqualValues(t, 2, calls.Load())
		a.limits = formerLimits
		expectedHistory++
	}
	before = reads
	_, err = parent.configuration.Execute(context.Background(), agentconfig.Command{Scope: agent.Scope{OrganizationID: "B", ActorID: "admin"}, AgentID: agentconfig.ImageAgentID, Operation: "disable", Key: uuid.NewString(), Expected: 1})
	require.NoError(t, err)
	delete(parent.config.ImageAnalysisPolicies, "B")
	call("GET", base+"/by-key/"+key, "", nil, 200)
	call("POST", base+"/prepare", key, intent, 200)
	var recent struct {
		Items []struct {
			RequestKey string `json:"requestKey"`
		} `json:"items"`
	}
	require.NoError(t, json.Unmarshal(call("GET", base+"/runs", "", nil, 200), &recent))
	require.Len(t, recent.Items, expectedHistory)
	require.Equal(t, before, reads, "disabled/current model removal does not refresh original history or preparation")
	require.EqualValues(t, 2, calls.Load())
}
