package store

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	resourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type offlineVisionTransport func(*http.Request) (*http.Response, error)

func (f offlineVisionTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type offlineVisionTaskAuthority struct{ org, actor, member, task string }

func (a offlineVisionTaskAuthority) AuthorizeModelInvocation(_ context.Context, fact aicapability.InvocationRecord) error {
	if fact.Operation != aicapability.OperationProductImagePlanning || fact.TenantID != a.org || fact.UserID != a.actor ||
		fact.MemberID != a.member || fact.BusinessTaskID != a.task || fact.InvocationID != aiworkbench.ImagePlanningInvocationID(a.task) {
		return fmt.Errorf("unrelated offline invocation")
	}
	return nil
}

// settleBailianForOriginalImageTask binds the real vision adapter, invocation
// recorder and direct usage receipt to the same autonomous grant the worker
// consumes. Only the upstream response and authorized source images are fixtures.
func settleBailianForOriginalImageTask(t *testing.T, commercial *gorm.DB, id imageagent.SlotExternalEffectIdentity,
	member string, grant *imageagent.AutonomousImageGrant, gap imageagent.Slot) int64 {
	t.Helper()
	ctx := t.Context()
	native := generationTestDatabase(t)
	require.NoError(t, aistore.AutoMigrateInvocationLedger(native))
	require.NoError(t, native.Exec("ALTER TABLE ai_invocations ADD COLUMN settlement_due_at timestamptz").Error)
	require.NoError(t, native.Exec("CREATE INDEX idx_ai_invocations_settlement_due ON ai_invocations (settlement_due_at, invocation_id) WHERE settlement_due_at IS NOT NULL").Error)
	recorder, err := aistore.NewDirectSettlementInvocationRecorder(native)
	require.NoError(t, err)
	authority := offlineVisionTaskAuthority{id.TenantID, id.OwnerUserID, member, grant.TaskID}
	resource, err := resourceadapter.NewGormModelInvocationRepository(commercial, resourceadapter.TransactionConfig{}, recorder, authority)
	require.NoError(t, err)
	recorder.SetUsageSettler(resource)

	const endpoint = "https://fixture.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
	profile := aicapability.ModelProfile{
		ClientName: "platform-product-image-planning-default", ProviderID: "bailian", AdapterKind: "openai-compatible",
		ConnectionID: aicapability.ScopedCommandID("uc-", "offline-vision", channelcredential.PlatformOwner, "admin", "fixture"),
		ModelID:      aicapability.BailianProductVisionModel, EndpointIdentityDigest: governed.EndpointIdentityDigest(endpoint), CredentialVersion: "synthetic-vision",
		RoutingPolicyVersion: "offline-route", AdapterPolicyVersion: aicapability.BailianProductVisionPolicy, PromptVersion: aicapability.GRSaiPublicProductImagePromptVersion,
		OutputSchemaVersion: aicapability.ProductImageEvidenceSchemaVersion, UsageMappingVersion: "openai-text-v1", CostPricingVersion: "offline-vision-tariff",
		Currency: "CNY", InputMicrosPerMillion: 800_000, OutputMicrosPerMillion: 2_700_000,
		MaximumPromptTokens: aicapability.BailianProductVisionInputTokens, MaximumCompletionTokens: aicapability.BailianProductVisionOutputTokens,
		MaximumInputBytes: aicapability.MaximumChatImageWire, MaximumOutputBytes: 16 << 10, DeadlineBound: 5 * time.Second,
		BillingMode: aicapability.ModelPlatformPoints,
		OfficialTariff: aicapability.OfficialModelTariff{UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "offline-vision-tariff",
			FXVersion: "fixture-cny", Currency: "CNY", CNYMicrosPerCurrencyUnit: 1_000_000, Model: aicapability.BailianProductVisionModel,
			Channel: aicapability.BailianProductVisionChannel, UsageVersion: "openai-text-v1",
			Rates: aicapability.OfficialModelRates{InputText: 800_000, CachedInputText: 100_000, OutputText: 2_700_000}},
	}
	in := aicapability.TextInputIdentity{Operation: aicapability.OperationProductImagePlanning, DirectImagePlanning: true,
		BusinessTaskID: grant.TaskID, TaskBinding: grant.IntentDigest, InvocationID: aiworkbench.ImagePlanningInvocationID(grant.TaskID),
		OrganizationID: id.TenantID, ActorID: id.OwnerUserID, MemberID: member, System: "Inspect only the frozen original photos.", Profile: profile}
	var basis imageagent.ProductImagePlanningBasis
	reply := imageagent.ProductImagePlan{Version: aicapability.ProductImageEvidenceSchemaVersion}
	missing := imageagent.PlannedImageSlot{GoalID: gap.ID, Action: "generate", Composition: gap.Recipe.Composition, References: gap.SourceAssetIDs}
	for n := 1; n <= 3; n++ {
		source, goal := fmt.Sprintf("source-%d", n), fmt.Sprintf("original-view-%d", n)
		basis.Originals = append(basis.Originals, imageagent.PlanningOriginal{ID: source})
		basis.Goals = append(basis.Goals, imageagent.ProductImageGoal{ID: goal, Group: "carousel", Purpose: "structure"})
		reply.Slots = append(reply.Slots, imageagent.PlannedImageSlot{GoalID: goal, Action: "reuse", SourceID: source,
			Reason: "The original shows the requested detail.", Coverage: []imageagent.PlanningCoverage{{SourceID: source, Fit: "reuse"}}})
		missing.Coverage = append(missing.Coverage, imageagent.PlanningCoverage{SourceID: source, Fit: "unsuitable"})
		var raw bytes.Buffer
		require.NoError(t, png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, n+2, n+2))))
		digest := sha256.Sum256(raw.Bytes())
		in.Images = append(in.Images, aicapability.SingleImageInput{SelectionDigest: strings.Repeat(fmt.Sprint(n), 64), ContentSHA256: hex.EncodeToString(digest[:]),
			MediaType: "image/png", ByteLength: raw.Len(), Width: n + 2, Height: n + 2})
		in.ImageContents = append(in.ImageContents, raw.Bytes())
	}
	basis.Goals = append(basis.Goals, imageagent.ProductImageGoal{ID: gap.ID, Group: "detail", Purpose: "product_overview"})
	reply.Slots = append(reply.Slots, missing)
	prompt, err := json.Marshal(struct {
		Basis imageagent.ProductImagePlanningBasis `json:"basis"`
	}{basis})
	require.NoError(t, err)
	in.Prompt = string(prompt)
	encoded, err := json.Marshal(reply)
	require.NoError(t, err)
	content, err := json.Marshal(string(encoded))
	require.NoError(t, err)
	response := fmt.Sprintf(`{"id":"offline-bailian-vision-original","object":"chat.completion","model":"qwen3.8-flash","choices":[{"index":0,"message":{"role":"assistant","content":%s},"finish_reason":"stop"}],"usage":{"prompt_tokens":3513,"total_tokens":4773,"completion_tokens":1260,"prompt_tokens_details":{"cached_tokens":0,"image_tokens":2178,"text_tokens":1335},"completion_tokens_details":{"text_tokens":1260}}}`, content)
	quote, err := aicapability.QuoteText(in)
	require.NoError(t, err)
	require.Positive(t, quote.MaximumCostMicros)
	require.Positive(t, quote.EffectiveBudget.MaximumMicropoints)
	var sends int
	exec := governed.Executor{Ledger: recorder, Admission: governed.NewBoundedAdmission(),
		Authorize:                    func(context.Context, aicapability.TextInputIdentity) error { return nil },
		AuthorizeDirectImagePlanning: authority.AuthorizeModelInvocation,
		Resolve: func(context.Context, aicapability.TextInputIdentity) (governed.QualifiedRoute, error) {
			return governed.QualifiedRoute{Profile: profile, Endpoint: endpoint, APIKey: "offline-fixture", CredentialOwner: channelcredential.PlatformOwner}, nil
		},
		BaseTransport: offlineVisionTransport(func(req *http.Request) (*http.Response, error) {
			sends++
			require.Equal(t, endpoint+"/chat/completions", req.URL.String())
			raw, err := io.ReadAll(req.Body)
			require.NoError(t, err)
			require.Equal(t, 3, strings.Count(string(raw), `"type":"image_url"`))
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(response))}, nil
		}),
	}
	send := func() (governed.TextOutput, error) {
		return exec.GenerateWithGates(ctx, in, quote, func(output string) error {
			parsed, err := imageagent.DecodeProductImagePlanForVersion([]byte(output), basis, aicapability.ProductImageEvidenceSchemaVersion)
			if err != nil {
				return err
			}
			if gaps := parsed.GenerationSlots(); len(gaps) != 1 || gaps[0].GoalID != gap.ID ||
				gaps[0].Composition != gap.Recipe.Composition || !slices.Equal(gaps[0].References, gap.SourceAssetIDs) {
				return fmt.Errorf("offline response must grant only the original gap")
			}
			digest := sha256.Sum256([]byte(output))
			grant.PlanOutputDigest = hex.EncodeToString(digest[:])
			return nil
		}, func(context.Context) error { return nil }, func(context.Context) (func(), error) { return func() {}, nil })
	}
	_, err = send()
	require.NoError(t, err)
	_, err = send()
	require.ErrorIs(t, err, governed.ErrOutcomeUnknown)
	require.Equal(t, 1, sends)
	fact, err := recorder.ReadModelInvocation(ctx, id.TenantID, in.InvocationID)
	require.NoError(t, err)
	require.Equal(t, grant.TaskID, fact.BusinessTaskID)
	require.Equal(t, grant.PlanOutputDigest, fact.OutputHash)
	require.EqualValues(t, 4773, fact.TotalTokens)
	require.Equal(t, "offline-bailian-vision-original", fact.ProviderRequestID)
	points, err := resource.ReadProductImagePlanningSettlement(ctx, id.TenantID, id.OwnerUserID, member, grant.TaskID, in.InvocationID, quote.InputHash, grant.PlanOutputDigest)
	require.NoError(t, err)
	want, err := profile.OfficialTariff.SettlementMicropoints(*fact.BillableUsage)
	require.NoError(t, err)
	require.Equal(t, want, points)
	return points
}
