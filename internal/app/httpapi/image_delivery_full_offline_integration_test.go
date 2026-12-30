//go:build integration

package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	logtest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity/aiidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/assetpublication"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/objectstore"
	imagestore "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/store"
	imagetemporal "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/temporal"
	chain1temporal "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/temporal/acceptancetest"
	imagetools "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/tools"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	resourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	assetstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/asset"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
)

const offlineDeskDirection = "Show the actual cable clip holding two charging cables on the edge of a home-office desk."
const offlinePrivateResponse = "synthetic-private-response-field"

const (
	offlinePlanDefault int32 = iota
	offlinePlanTwoFills
	offlinePlanDifferentScene
	offlinePlanUncertainOriginal
	offlinePlanIncompleteResponse
	offlinePlanInvalidJSON
	offlinePlanInvalidCoverage
	offlinePlanMissingUsage
)

type offlineImagePlanningQueue struct {
	productImagePlanningQueue
	starts          atomic.Int32
	lostStartAck    atomic.Bool
	failBeforeStart atomic.Bool
	unsubmitted     atomic.Pointer[imagetemporal.ProductImagePlanningJob]
}

func (q *offlineImagePlanningQueue) Start(ctx context.Context, job imagetemporal.ProductImagePlanningJob) error {
	q.starts.Add(1)
	if q.failBeforeStart.CompareAndSwap(true, false) {
		q.unsubmitted.Store(&job)
		return errors.New("fixture could not reach Temporal")
	}
	if err := q.productImagePlanningQueue.Start(ctx, job); err != nil {
		return err
	}
	if q.lostStartAck.CompareAndSwap(false, true) {
		return errors.New("fixture lost the Temporal start acknowledgment")
	}
	return nil
}

type offlineImageChain struct {
	t                  *testing.T
	source             asset.SourceSelection
	photos             map[string][]byte
	preparation        imageagent.ImageSetPreparation
	runtime            *autonomousImageRuntime
	vision             atomic.Int32
	workerVision       atomic.Int32
	beforeVisionSend   func(context.Context)
	sharedUsageLimit   atomic.Int64
	visionTimeout      atomic.Bool
	planVariant        atomic.Int32
	planningAttempts   sync.Map
	sends              atomic.Int32
	lookups            atomic.Int32
	providerTasks      sync.Map
	onFirstImageLookup func()
	output             []byte
}

func (f *offlineImageChain) planningAttempt(taskID string) int32 {
	value, _ := f.planningAttempts.Load(taskID)
	attempt, _ := value.(int32)
	return attempt
}

type offlineImageSource struct{ asset.SourceSelection }

func (s offlineImageSource) ReadSourceSelection(_ context.Context, req asset.SourceSelectionRequest) (asset.SourceSelection, error) {
	if req.ItemID != s.ItemID || req.OriginalPublicationID != s.OriginalPublicationID || req.ContextKind != s.ContextKind {
		return asset.SourceSelection{}, asset.ErrSourceApprovalForbidden
	}
	return s.SourceSelection, nil
}

type offlineImagePublication struct{ fact sourcing.PersistedPublication }

func (p offlineImagePublication) Read(context.Context, string, string) (sourcing.PersistedPublication, error) {
	return p.fact, nil
}

func offlinePhoto(t *testing.T, value uint8) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 1024, 1024))
	img.SetNRGBA(512, 512, color.NRGBA{R: value, A: 255})
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, img))
	return b.Bytes()
}
func offlineHash(b []byte) string { sum := sha256.Sum256(b); return hex.EncodeToString(sum[:]) }

func newOfflineImageChain(t *testing.T, organization string, input asset.SourceSelectionRequest) *offlineImageChain {
	t.Helper()
	source := asset.SourceSelection{TenantID: organization, ActorID: "actor", MemberID: "member", ProductKey: "product",
		ContextKind: input.ContextKind, ItemID: input.ItemID, OriginalPublicationID: input.OriginalPublicationID,
		OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product", OwnProduct: true}
	f := &offlineImageChain{t: t, source: source, photos: make(map[string][]byte), output: offlinePhoto(t, 99)}
	var observed []imageagent.ImageSourceObservation
	cat := imageagent.AssetCatalog{ProductContext: imageagent.ProductContextRef{ProductID: source.ProductKey, Title: "Black cable clip", SourceSnapshotVersion: 1}}
	for i, id := range []string{"front", "adhesive", "size"} {
		b := offlinePhoto(t, uint8(i+1))
		f.photos[id] = b
		if id != "front" {
			continue
		}
		cat.Assets = append(cat.Assets, imageagent.ManagedProductOriginal(id, offlineHash(b), 1024, 1024))
		observed = append(observed, imageagent.ImageSourceObservation{AssetID: id, MediaType: "image/png", Width: 1024, Height: 1024, Bytes: int64(len(b)), SHA256: offlineHash(b)})
	}
	normalized, err := imageagent.NormalizeAssetCatalog(cat)
	require.NoError(t, err)
	f.preparation = imageagent.ImageSetPreparation{
		OwnProduct: true, Catalog: normalized, Observations: observed, Target: imageagent.ImageTarget{Platform: "product"},
		Source: imageagent.ImageSourceBinding{ContextKind: imageagent.ImageSourceOwnProduct, ProductID: source.ProductKey, OperationID: source.ItemID,
			OriginalPublicationID: source.OriginalPublicationID, OriginalVersion: 1, EffectiveVersion: 1, CatalogHash: normalized.Manifest.Hash, OwnProduct: true},
	}
	return f
}
func (f *offlineImageChain) ResolveImageSet(context.Context, imageagent.ExecutionIdentity, imageagent.PrepareImageSetInput) (imageagent.ImageSetPreparation, error) {
	return f.preparation, nil
}
func (f *offlineImageChain) RevalidateImageSet(context.Context, imageagent.ExecutionIdentity, imageagent.RunProjection) error {
	return nil
}
func (f *offlineImageChain) AuthorizeAutonomousImageRun(ctx context.Context, id imageagent.ExecutionIdentity, run imageagent.RunProjection) error {
	return f.runtime.AuthorizeAutonomousImageRun(ctx, id, run)
}
func (f *offlineImageChain) authorizeGeneration(_ context.Context, id imageagent.ExecutionIdentity) error {
	if id.TenantID != f.source.TenantID || id.UserID != f.source.ActorID || id.MemberID != f.source.MemberID || id.BusinessTaskID != f.source.ItemID {
		return imageagent.ErrIdentityRequired
	}
	return nil
}
func (f *offlineImageChain) AuthorizeExecution(ctx context.Context, id imageagent.ExecutionIdentity) error {
	return f.authorizeGeneration(ctx, id)
}
func (f *offlineImageChain) AuthorizeImageGeneration(_ context.Context, intent imageagent.GenerationIntent) error {
	if intent.Identity.TenantID != f.source.TenantID || intent.Identity.OwnerUserID != f.source.ActorID || intent.MemberID != f.source.MemberID {
		return imageagent.ErrIdentityRequired
	}
	return nil
}

func (f *offlineImageChain) AuthorizeAcceptedImageLookup(ctx context.Context, input imageagent.SlotExecutionInput, fact imageagent.GenerationFact) error {
	id := input.OrganizationIdentity
	if err := f.authorizeGeneration(ctx, id); err != nil {
		return err
	}
	effect := imageagent.SlotExternalEffectIdentity{
		RunScope:     imageagent.RunScope{TenantID: id.TenantID, OwnerUserID: id.UserID, RunID: input.RunID},
		PlanRevision: input.PlanRevision, SlotID: input.Slot.ID, Attempt: input.Attempt,
	}
	run, accepted := f.providerTasks.Load(fact.ProviderTask.ID)
	if fact.Intent.Identity != effect || fact.Intent.MemberID != id.MemberID ||
		!accepted || run != input.RunID || fact.TerminalProofDigest() != "" {
		return imageagent.ErrRevisionConflict
	}
	return nil
}

type offlineImageConfig struct {
	imageMemberConfigurationReader
	interruptFirstHandoff atomic.Bool
	snapshots             sync.Map
	receipts              sync.Map
}

func (*offlineImageConfig) ReadAgent(context.Context, agent.Scope, string) (agentconfig.OrganizationAgent, error) {
	return agentconfig.OrganizationAgent{Activation: "ENABLED"}, nil
}
func (*offlineImageConfig) ReadExecutionMode(context.Context, agent.ExecutionIdentity, agentconfig.ResolvedModeSubject) (agentconfig.ExecutionModeRecord, error) {
	return agentconfig.ExecutionModeRecord{Mode: agent.ModeDefault, Revision: "0"}, nil
}
func (c *offlineImageConfig) PrepareImageConfiguration(_ context.Context, input agentconfig.ImageStartCommand) (agentconfig.ImageConfigurationSnapshot, error) {
	if c.interruptFirstHandoff.CompareAndSwap(false, true) {
		return agentconfig.ImageConfigurationSnapshot{}, context.DeadlineExceeded
	}
	encoded, err := json.Marshal(input.Derived.Parameters)
	if err != nil {
		return agentconfig.ImageConfigurationSnapshot{}, err
	}
	snapshot := agentconfig.ImageConfigurationSnapshot{ID: uuid.NewString(), Digest: strings.Repeat("a", 64), Scope: input.Scope, MemberID: input.MemberID,
		RequestKey: input.RequestKey, ContextID: input.ContextID, RunID: input.RunID, TargetPlatform: input.TargetPlatform, SourceDigest: input.SourceDigest, InputDigest: input.InputDigest,
		Parameters: input.Derived.Parameters, ParametersDigest: offlineHash(encoded), Epoch: "1", AgentVersion: agentconfig.ImageAgentVersion, HardLimits: input.HardLimits,
		ExpectedModeRevision: input.ExpectedModeRevision, Derived: input.Derived, ModeSnapshotRef: agent.ModeSnapshotRef{Kind: agent.ExecutionModeSnapshotKind, ID: input.RequestKey, Digest: strings.Repeat("c", 64)}}
	c.snapshots.Store(snapshot.Ref(), snapshot)
	return snapshot, nil
}
func (c *offlineImageConfig) LoadImageConfiguration(_ context.Context, scope agent.Scope, ref agent.ConfigurationSnapshotRef) (agentconfig.ImageConfigurationSnapshot, error) {
	snapshot, found := c.snapshots.Load(ref)
	if !found || snapshot.(agentconfig.ImageConfigurationSnapshot).Scope != scope {
		return agentconfig.ImageConfigurationSnapshot{}, agentconfig.ErrNotFound
	}
	return snapshot.(agentconfig.ImageConfigurationSnapshot), nil
}
func (c *offlineImageConfig) ReadImageRunAdmission(_ context.Context, scope agent.Scope, ref agent.ConfigurationSnapshotRef) (agentconfig.ImageRunAdmissionReceipt, error) {
	receipt, found := c.receipts.Load(ref)
	if !found || receipt.(agentconfig.ImageRunAdmissionReceipt).Command.Scope != scope {
		return agentconfig.ImageRunAdmissionReceipt{}, agentconfig.ErrNotFound
	}
	return receipt.(agentconfig.ImageRunAdmissionReceipt), nil
}
func (c *offlineImageConfig) AdmitImageRun(_ context.Context, cmd agentconfig.ImageRunAdmissionCommand, _ agentconfig.ImageRunLimits) (agentconfig.ImageRunAdmissionReceipt, error) {
	now := time.Now().UTC().Truncate(time.Microsecond)
	receipt := agentconfig.ImageRunAdmissionReceipt{ID: uuid.NewString(), Command: cmd, AdmittedAt: now, Deadline: now.Add(time.Duration(cmd.Limits.ElapsedSeconds) * time.Second)}
	raw, err := json.Marshal(receipt)
	if err != nil {
		return receipt, err
	}
	receipt.Digest = offlineHash(raw)
	original, _ := c.receipts.LoadOrStore(cmd.Snapshot, receipt)
	return original.(agentconfig.ImageRunAdmissionReceipt), nil
}

type offlineVisionRoute struct {
	policy    governed.RoutePolicy
	purposes  *routeconfig.SharedModelService
	published *offlineImagePurposeCatalog
	secret    credential.Secret
}

func (r offlineVisionRoute) ReadPolicy(ctx context.Context, k governed.RouteKey) (governed.RoutePolicy, error) {
	if k.Operation != aicapability.OperationProductImagePlanning {
		return governed.RoutePolicy{}, routeconfig.ErrNotFound
	}
	var pair routeconfig.ImagePurposePair
	var err error
	if r.published != nil {
		pair, err = r.published.readPublications(k.OrganizationID)
	} else {
		pair, err = r.purposes.ResolveImagePurposePair(ctx, k.OrganizationID)
	}
	if err != nil {
		return governed.RoutePolicy{}, err
	}
	policy := r.policy
	policy.Profile = *pair.Planning.Text
	policy.Profile.RoutingPolicyVersion = pair.Planning.ProfileVersion
	return policy, nil
}
func (r offlineVisionRoute) Resolve(_ context.Context, org, conn, revision string) (credential.Secret, error) {
	if org != r.secret.Metadata.OrganizationID || conn != r.secret.Metadata.ConnectionID || revision != r.secret.Metadata.Reference {
		return credential.Secret{}, credential.ErrChanged
	}
	return r.secret, nil
}
func newOfflineVisionRoute() offlineVisionRoute {
	const endpoint = "https://fixture.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
	const reference = "channel-credential-v1:fixture"
	id := aicapability.ScopedCommandID("uc-", "offline-vision", credential.PlatformOwner, "admin", "fixture")
	profile := aicapability.ModelProfile{ClientName: routeconfig.PlatformProductImagePlanningDefaultBinding, ConnectionID: id, CredentialVersion: reference,
		ProviderID: "bailian", ModelID: aicapability.BailianProductVisionModel, AdapterKind: "openai-compatible", AdapterPolicyVersion: aicapability.BailianProductVisionPolicy,
		EndpointIdentityDigest: governed.EndpointIdentityDigest(endpoint), RoutingPolicyVersion: "offline-route", PromptVersion: aicapability.GRSaiPublicProductImagePromptVersion,
		OutputSchemaVersion: aicapability.ProductImageEvidenceSchemaVersion, UsageMappingVersion: "openai-text-v1", CostPricingVersion: "offline-vision-tariff",
		Currency: "CNY", InputMicrosPerMillion: 800_000, OutputMicrosPerMillion: 2_700_000, MaximumPromptTokens: aicapability.BailianProductVisionInputTokens,
		MaximumCompletionTokens: aicapability.BailianProductVisionOutputTokens, MaximumInputBytes: aicapability.MaximumChatImageWire, MaximumOutputBytes: 16 << 10, DeadlineBound: 15 * time.Second,
		BillingMode: aicapability.ModelPlatformPoints,
		OfficialTariff: aicapability.OfficialModelTariff{UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "offline-vision-tariff",
			FXVersion: "fixture-cny", Currency: "CNY", CNYMicrosPerCurrencyUnit: 1_000_000, Model: aicapability.BailianProductVisionModel, Channel: aicapability.BailianProductVisionChannel,
			UsageVersion: "openai-text-v1", Rates: aicapability.OfficialModelRates{InputText: 800_000, CachedInputText: 100_000, OutputText: 2_700_000}}}
	return offlineVisionRoute{policy: governed.RoutePolicy{Profile: profile, CredentialOwner: credential.PlatformOwner, AdmittedCredentialVersion: reference,
		AdmittedEndpointIdentityDigest: profile.EndpointIdentityDigest, TextPurposeSpendLimits: aicapability.TextPurposeSpendLimits{MaximumCostMicros: 1_000_000, MaximumMicropoints: 100_000_000}},
		secret: credential.Secret{APIKey: "synthetic-only", Metadata: credential.Metadata{OrganizationID: credential.PlatformOwner, ConnectionID: id,
			Provider: credential.BailianResponsesProvider, Channel: credential.BailianResponsesChannel, Region: credential.BailianResponsesRegion, Enabled: true, KeyPresent: true, Reference: reference,
			BaseURL: endpoint, EndpointDigest: profile.EndpointIdentityDigest}}}
}
func (f *offlineImageChain) RoundTrip(req *http.Request) (*http.Response, error) {
	f.vision.Add(1)
	if f.beforeVisionSend != nil {
		f.beforeVisionSend(req.Context())
	}
	if _, onImageQueue := chain1temporal.OrganizationActivityAttempt(req.Context()); onImageQueue {
		f.workerVision.Add(1)
	}
	require.Equal(f.t, "fixture.cn-beijing.maas.aliyuncs.com", req.URL.Host)
	raw, err := io.ReadAll(req.Body)
	require.NoError(f.t, err)
	require.Equal(f.t, 3, strings.Count(string(raw), `"type":"image_url"`))
	for _, id := range []string{"front", "adhesive", "size"} {
		require.Contains(f.t, string(raw), id)
	}
	if f.visionTimeout.Load() {
		return nil, context.DeadlineExceeded
	}
	goals := imageagent.FlexibleImageGoals(4)
	plan := imageagent.ProductImagePlan{Version: aicapability.ProductImageEvidenceSchemaVersion}
	gap := imageagent.PlannedImageSlot{GoalID: goals[3].ID, Action: "generate", Group: "detail", Purpose: "use_scenario", Composition: offlineDeskDirection, References: []string{"front"}}
	for i, id := range []string{"front", "adhesive", "size"} {
		purpose := []string{"product_identity", "detail_evidence", "structure"}[i]
		plan.Slots = append(plan.Slots, imageagent.PlannedImageSlot{GoalID: goals[i].ID, Action: "reuse", Group: "carousel", Purpose: purpose, SourceID: id,
			Reason: "Existing view covers this purpose.", Coverage: []imageagent.PlanningCoverage{{SourceID: id, Fit: "reuse"}}})
		gap.Coverage = append(gap.Coverage, imageagent.PlanningCoverage{SourceID: id, Fit: "unsuitable"})
	}
	plan.Slots = append(plan.Slots, gap)
	finishReason := "stop"
	usage := `{"prompt_tokens":3513,"total_tokens":4773,"completion_tokens":1260,"prompt_tokens_details":{"cached_tokens":0,"image_tokens":2178,"text_tokens":1335},"completion_tokens_details":{"text_tokens":1260}}`
	variant := f.planVariant.Load()
	switch variant {
	case offlinePlanTwoFills:
		extra := gap
		extra.GoalID, extra.Group, extra.Purpose = goals[2].ID, "carousel", "structure"
		extra.Composition = "Add a different view of the mounting mechanism."
		plan.Slots[2] = extra
	case offlinePlanDifferentScene:
		plan.Slots[3].Composition = "Show the clip in a vehicle dashboard."
	case offlinePlanUncertainOriginal:
		plan.Slots[2] = imageagent.PlannedImageSlot{GoalID: goals[2].ID, Action: "check", Reason: "The back is not visible."}
	case offlinePlanIncompleteResponse:
		finishReason = "length"
	case offlinePlanInvalidCoverage:
		plan.Slots[3].Coverage[0].SourceID = offlinePrivateResponse
	case offlinePlanMissingUsage:
		usage = "null"
	}
	data, err := json.Marshal(plan)
	require.NoError(f.t, err)
	if variant == offlinePlanInvalidJSON {
		data = []byte(`{"` + offlinePrivateResponse + `":`)
	}
	content, err := json.Marshal(string(data))
	require.NoError(f.t, err)
	response := fmt.Sprintf(`{"id":"offline-clip-vision","object":"chat.completion","model":"qwen3.8-flash","choices":[{"index":0,"message":{"role":"assistant","content":%s},"finish_reason":%q}],"usage":%s}`, content, finishReason, usage)
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(response))}, nil
}

func (f *offlineImageChain) StartProductImage(ctx context.Context, prompt string, sources ...[]byte) (string, error) {
	_, onImageQueue := chain1temporal.OrganizationActivityAttempt(ctx)
	require.True(f.t, onImageQueue)
	require.Contains(f.t, prompt, offlineDeskDirection)
	require.Equal(f.t, [][]byte{f.photos["front"]}, sources)
	id := fmt.Sprintf("offline-flare-desk-%d", f.sends.Add(1))
	run := aiidentity.FromContext(ctx).AgentRunID
	require.NotEmpty(f.t, run)
	f.providerTasks.Store(id, run)
	return id, nil
}
func (f *offlineImageChain) LookupProductImage(ctx context.Context, id string) (imageagent.ProviderUsageImageResult, error) {
	run, known := f.providerTasks.Load(id)
	require.True(f.t, known)
	require.Equal(f.t, aiidentity.FromContext(ctx).AgentRunID, run)
	if f.lookups.Add(1) == 1 {
		if f.onFirstImageLookup != nil {
			f.onFirstImageLookup()
		}
		return imageagent.ProviderUsageImageResult{}, context.DeadlineExceeded
	}
	return imageagent.ProviderUsageImageResult{TaskID: id, Status: "succeeded", ResultURL: "https://provider.invalid/desk.png", Digest: offlineHash(f.output)}, nil
}

type offlineImageExecutor struct {
	*imageagent.GenerationExecution
	*imagetools.ImageResultBuilder
}

func (offlineImageExecutor) GenerateSlot(context.Context, imageagent.SlotExecutionInput) (imageagent.SlotGeneratedOutput, error) {
	return imageagent.SlotGeneratedOutput{}, imageagent.ErrCommandBlocked
}
func offlineImageQuotes(routeBinding string) (publicImagePlanningTestQuotes, imageagent.GenerationProviderMetadata) {
	binding := aicapability.ScopedCommandID("uc-", "offline-desk", credential.PlatformOwner, "admin", "flare")
	route := imageagent.ImageRouteSelection{BindingID: routeBinding, RevisionID: strings.Repeat("d", 64)}
	m := imageagent.GenerationProviderMetadata{Provider: "grsai", Model: aicapability.GRSaiFlareProductImageModel, Protocol: aicapability.GRSaiProductImageProtocol,
		BillingMode: aicapability.ModelPlatformPoints, ConnectionID: binding, ConfiguredMaximumReferences: 3, RouteReference: routeconfig.PlatformGRSaiProductImageRouteReference(binding),
		CredentialReference: "offline-flare-fixture", ConfigurationVersion: route.RevisionID, PromptVersion: imageagent.ImageSetSchema, PriceVersion: "offline-flare-tariff", Points: 13_000_000,
		Billing: imageagent.ImageBilling{OfficialTariff: aicapability.OfficialModelTariff{UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "offline-flare-tariff",
			FXVersion: "fixture-cny", Currency: "CNY", CNYMicrosPerCurrencyUnit: 1_000_000, Model: aicapability.GRSaiFlareProductImageModel,
			Channel: aicapability.GRSaiPlatformImageChannel, UsageVersion: aicapability.GRSaiImageCountV1, Rates: aicapability.OfficialModelRates{OutputImagePerItem: 130_000}},
			BoundEvidenceVersion: aicapability.GRSaiProductImageProtocol,
			UsageBound:           aicapability.BillableModelUsage{MappingVersion: aicapability.GRSaiImageCountV1, Complete: true, OutputImageItems: 1}}}
	optionRoute := route
	availableQuotes := map[imageagent.ImageRouteSelection]imageagent.ImageGenerationQuote{route: m.ImageQuote()}
	if routeBinding == routeconfig.PlatformGRSaiAutoFillBinding {
		optionRoute = imageagent.ImageRouteSelection{BindingID: routeconfig.PlatformGRSaiProductImageBinding, RevisionID: strings.Repeat("c", 64)}
		manual := m
		manual.ConnectionID = aicapability.ScopedCommandID("uc-", "offline-manual-flare", credential.PlatformOwner, "admin", "flare")
		manual.RouteReference = routeconfig.PlatformGRSaiProductImageRouteReference(manual.ConnectionID)
		manual.CredentialReference = "offline-manual-only"
		manual.ConfigurationVersion = optionRoute.RevisionID
		availableQuotes[optionRoute] = manual.ImageQuote()
	}
	return publicImagePlanningTestQuotes{options: []imageagent.ImageGenerationOption{{Route: &optionRoute, UnitVersion: aicapability.AIPointMicrounitV1}},
		quotes: availableQuotes}, m
}

type offlineImageDeliveryStorage struct{ objects *chain1ObjectStore }

func (s offlineImageDeliveryStorage) ReserveDelivery(context.Context, asset.DeliveryRecord) error {
	return nil
}
func (s offlineImageDeliveryStorage) ConfirmDeliveryStored(context.Context, asset.DeliveryRecord) error {
	return nil
}
func (s offlineImageDeliveryStorage) CloseUnstartedDelivery(context.Context, asset.DeliveryRecord) error {
	return nil
}
func (s offlineImageDeliveryStorage) ReadDeliveryArchive(ctx context.Context, r asset.DeliveryRecord) ([]byte, error) {
	b, _, err := s.objects.ReadObject(ctx, r.ObjectKey(), 10<<20)
	return b, err
}
func (s offlineImageDeliveryStorage) PublishDelivery(ctx context.Context, r asset.DeliveryRecord, b []byte) error {
	return s.objects.PutImmutable(ctx, objectstore.ImmutableObjectPut{Key: r.ObjectKey(), Data: b, SizeBytes: int64(len(b)), SHA256: offlineHash(b), ContentType: "application/zip"})
}

func (f *offlineImageChain) newGeneration(commercial *gorm.DB, repo imageagent.Repository, limits *resourceadapter.GormMemberLimitRepository, m imageagent.GenerationProviderMetadata,
	beforeDirectAdmission func(),
) (*imageagent.GenerationExecution, imageagent.GenerationRecovery) {
	t := f.t
	facts := repo.(imageagent.GenerationFactRepository)
	resources, err := resourceadapter.NewGormImageGenerationRepository(commercial, resourceadapter.TransactionConfig{}, facts, f)
	require.NoError(t, err)
	engine, err := imageagent.NewGenerationExecution(imageagent.GenerationExecutionDependencies{Facts: facts, Resources: resources, Authorizer: f, MaxSourceBytes: 3 << 20,
		AuthorizeDirectImageGeneration: func(ctx context.Context, intent imageagent.GenerationIntent) error {
			p, err := repo.GetProjection(ctx, intent.Identity.RunScope)
			if err != nil {
				return err
			}
			identity := imageagent.ExecutionIdentity{ScopeProtocol: p.Run.ScopeProtocol, TenantID: p.Run.TenantID, UserID: p.Run.UserID, MemberID: p.Run.MemberID, BusinessTaskID: p.Run.BusinessTaskID, RunID: p.Run.ID}
			beforeDirectAdmission()
			if err := f.AuthorizeAutonomousImageRun(ctx, identity, p); err != nil {
				return err
			}
			return resources.CheckGenerationDirectSpend(ctx, intent)
		},
		ReadMemberLimit: func(ctx context.Context, org, member string) (imageagent.GenerationMemberLimit, error) {
			got, err := limits.ReadMonthlyLimit(ctx, org, member)
			return imageagent.GenerationMemberLimit{Version: got.Version, MonthStart: got.MonthStart}, err
		},
		ReadSourceBytes: func(_ context.Context, in imageagent.SlotExecutionInput) ([]byte, error) {
			if len(in.Slot.SourceAssetIDs) != 1 {
				return nil, imageagent.ErrValidation
			}
			b, ok := f.photos[in.Slot.SourceAssetIDs[0]]
			if !ok {
				return nil, imageagent.ErrIdentityRequired
			}
			return b, nil
		},
		PrepareProvider: func(context.Context, imageagent.SlotExecutionInput, func(context.Context, imageagent.GenerationSuccess) error) (imageagent.PreparedGenerationProvider, error) {
			return imageagent.PreparedGenerationProvider{Metadata: m, ProviderUsage: f}, nil
		},
		RevalidateProvider: func(context.Context, imageagent.SlotExecutionInput, imageagent.GenerationProviderMetadata) error {
			return nil
		},
		ReadAcceptedGRSaiImage: func(ctx context.Context, intent imageagent.GenerationIntent, task string) (imageagent.ProviderUsageImageResult, error) {
			require.True(t, m.ImageQuote().MatchesGenerationIntent(intent))
			return f.LookupProductImage(ctx, task)
		},
		ReadProviderOutput: func(_ context.Context, in imageagent.SlotExecutionInput, fact imageagent.GenerationFact) (imageagent.SlotGeneratedOutput, error) {
			run, accepted := f.providerTasks.Load(fact.ProviderTask.ID)
			require.True(t, accepted)
			require.Equal(t, in.RunID, run)
			require.Equal(t, imageagent.GenerationSucceeded, fact.State)
			return imageagent.SlotGeneratedOutput{SlotID: in.Slot.ID, Attempt: in.Attempt, SourceAssetID: in.Slot.SourceAssetIDs[0],
				Assets: []imageagent.GeneratedAsset{{Bytes: f.output, ContentType: "image/png", Width: 1024, Height: 1024,
					Operations: []string{"render_source_edit"}, ProviderReceiptID: fact.ProviderTask.ID}}}, nil
		},
	})
	require.NoError(t, err)
	recovery, err := imageagent.NewGenerationRecovery(repo.(imageagent.GenerationRecoveryFacts), resources)
	require.NoError(t, err)
	return engine, recovery
}

func TestProductImageOfflineFullDeliveryFromFirstHTTPAuthorization(t *testing.T) {
	address := offlineImageTemporalAddress(t)
	t.Run("enterprise selects current publications", func(t *testing.T) {
		runOfflineProductImageDelivery(t, address, "org-image-selected", true, false, routeconfig.PlatformGRSaiProductImageBinding)
	})
	t.Run("enterprise uses platform defaults", func(t *testing.T) {
		runOfflineProductImageDelivery(t, address, "org-image-default", false, false, routeconfig.PlatformGRSaiProductImageBinding)
	})
}

func TestProductImageOfflineSharedPayerThroughOriginalWorker(t *testing.T) {
	address := offlineImageTemporalAddress(t)
	runOfflineProductImageDelivery(t, address, "org-image-shared-payer", true, true, routeconfig.PlatformGRSaiProductImageBinding)
}

func TestProductImageOfflineEnterprisePurposeDefaultsThroughOriginalWorker(t *testing.T) {
	address := offlineImageTemporalAddress(t)
	runOfflineProductImageDelivery(t, address, "org-image-purpose-default", false, true, routeconfig.PlatformGRSaiProductImageBinding)
}

func TestProtectedFlareFromProductDetailsThroughOriginalWorker(t *testing.T) {
	address := offlineImageTemporalAddress(t)
	runOfflineProductImageDelivery(t, address, "org-image-auto-fill", false, true, routeconfig.PlatformGRSaiAutoFillBinding)
}

func offlineImageTemporalAddress(t *testing.T) string {
	t.Helper()
	address := os.Getenv("CHAIN1_TEMPORAL_ADDRESS")
	if address == "" {
		t.Skip("requires a test-owned loopback Temporal server")
	}
	require.True(t, strings.HasPrefix(address, "127.0.0.1:"))
	return address
}

func runOfflineProductImageDelivery(t *testing.T, address, organization string, explicitSelection, shared bool, fillBinding string) {
	t.Helper()
	ctx := t.Context()
	var db *gorm.DB
	if fillBinding == routeconfig.PlatformGRSaiAutoFillBinding {
		db = isolatedFlarePostgres(t)
	} else {
		db, _ = commercialPostgres(t, "postgres:17-alpine")
	}
	require.NoError(t, workstore.InstallSchema(db))
	require.NoError(t, aistore.AutoMigrateInvocationLedger(db))
	require.NoError(t, db.Exec("ALTER TABLE ai_invocations ADD COLUMN settlement_due_at timestamptz").Error)
	require.NoError(t, db.Exec("CREATE INDEX idx_ai_invocations_settlement_due ON ai_invocations (settlement_due_at, invocation_id) WHERE settlement_due_at IS NOT NULL").Error)
	if shared {
		require.NoError(t, db.Exec("ALTER TABLE ai_invocations ADD COLUMN shared_dispatch_account text, ADD COLUMN shared_usage_observed_at timestamptz").Error)
		require.NoError(t, db.Exec("CREATE INDEX idx_ai_invocations_shared_dispatch_account ON ai_invocations (shared_dispatch_account, shared_usage_observed_at) WHERE shared_dispatch_account IS NOT NULL").Error)
	}
	require.NoError(t, resourceadapter.AutoMigrate(db))
	require.NoError(t, imagestore.AutoMigrateOrganizationScope(db))
	require.NoError(t, assetstore.InstallSourceApprovalSchema(db))
	require.NoError(t, assetstore.InstallImageDeliverySchema(ctx, db))
	funding := int64(20_000_000)
	if explicitSelection {
		// Leave enough points to prove that a changed publication stops an affordable send.
		funding = 35_000_000
	}
	require.NoError(t, db.Exec("INSERT INTO saas_organization_resource_buckets (quantity_unit,organization_id,resource_type,available,reserved,consumed,created_at,updated_at) VALUES ('ai-micropoint-v1',?,'ai_point',?,0,0,now(),now())", organization, funding).Error)
	limits, err := resourceadapter.NewGormMemberLimitRepository(db, resourceadapter.TransactionConfig{})
	require.NoError(t, err)
	_, err = limits.SetMonthlyLimit(ctx, orgresource.SetMemberLimitExecution{OrganizationID: organization, MemberID: "member", ActorID: "actor", OperationID: "offline-member-limit", UnitVersion: aicapability.AIPointMicrounitV1, Target: funding})
	require.NoError(t, err)
	store, err := workstore.New(db)
	require.NoError(t, err)
	ledger, err := aistore.NewDirectSettlementInvocationRecorder(db)
	require.NoError(t, err)
	cfg := &offlineImageConfig{}
	assetRepo, err := assetstore.NewRepository(db)
	require.NoError(t, err)
	approvals := assetRepo.(asset.ApprovalCommitReader)
	inventory := assetRepo.(asset.ImageSetInventoryReader)
	deliveryRepo, err := assetstore.NewImageDeliveryRepository(ctx, db)
	require.NoError(t, err)
	repo := imagestore.NewOrganizationRepository(db)
	source := asset.SourceSelectionRequest{ContextKind: asset.ImageDeliveryCollectionSource, ItemID: uuid.NewString(), OriginalPublicationID: "publication", OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product"}
	fixture := newOfflineImageChain(t, organization, source)
	route := newOfflineVisionRoute()
	quotes, metadata := offlineImageQuotes(fillBinding)
	require.NoError(t, installHTTPChannelFixture(db))
	require.NoError(t, routestore.InstallSchema(ctx, db))
	selectionRepo, err := routestore.New(db)
	require.NoError(t, err)
	currentPair := routeconfig.ImagePurposePair{
		Planning: routeconfig.ModelQualification{OrganizationID: organization, Ready: true, Model: route.policy.Profile.ModelID,
			ProfileVersion: route.policy.Profile.RoutingPolicyVersion,
			Reference:      routeconfig.ModelBindingReference{ID: routeconfig.PlatformProductImagePlanningDefaultBinding, Version: "fixture-vision-v1"},
			Text:           &route.policy.Profile},
		SingleFill: routeconfig.ModelQualification{OrganizationID: organization, Ready: true, Model: metadata.Model,
			ProfileVersion: metadata.ConfigurationVersion,
			Reference:      routeconfig.ModelBindingReference{ID: fillBinding, Version: "fixture-fill-v1"},
			Image:          &routeconfig.ImageProfile{ConnectionID: metadata.ConnectionID, ConfigurationVersion: metadata.ConfigurationVersion}},
	}
	selectionCatalog := &offlineImagePurposeCatalog{}
	selectionCatalog.current.Store(&currentPair)
	selectionCatalog.consumerReady.Store(true)
	replacementPlanning := currentPair
	planningProfile := *currentPair.Planning.Text
	planningProfile.RoutingPolicyVersion = "fixture-vision-v2"
	replacementPlanning.Planning.Text = &planningProfile
	replacementPlanning.Planning.Reference.Version = planningProfile.RoutingPolicyVersion
	replacementPlanning.Planning.ProfileVersion = planningProfile.RoutingPolicyVersion

	replacementFill := currentPair
	fillProfile := *currentPair.SingleFill.Image
	fillProfile.ConfigurationVersion = strings.Repeat("e", 64)
	replacementFill.SingleFill.Image = &fillProfile
	replacementFill.SingleFill.Reference.Version = "fixture-fill-v2"
	replacementFill.SingleFill.ProfileVersion = fillProfile.ConfigurationVersion
	route.purposes = &routeconfig.SharedModelService{Repository: selectionRepo, Catalog: selectionCatalog}
	if explicitSelection {
		fixture.onFirstImageLookup = func() { selectionCatalog.current.Store(&replacementFill) }
		saveOfflineImagePurposeChoices(t, route.purposes, organization)
	} else {
		view, err := route.purposes.ImagePurposeChoices(ctx, organization)
		require.NoError(t, err)
		require.Equal(t, routeconfig.NoRevision, view.Revision)
	}
	picked, err := route.purposes.ResolveImagePurposePair(ctx, organization)
	require.NoError(t, err)
	require.Equal(t, currentPair, picked)
	checkedQuotes := offlineImagePurposeQuotes{current: route.purposes, base: quotes}
	var runtimeQuotes imageagent.ImageSetQuoteReader = checkedQuotes
	if shared {
		// These are provider-route fixtures. Only the production task and
		// worker checks consult the enterprise purpose authority.
		route.published = selectionCatalog
		runtimeQuotes = quotes
	}
	routes, err := governed.NewManagedOrganizationRouteResolver(route, route)
	require.NoError(t, err)
	identity := authidentity.AuthenticatedIdentity{UserID: "actor", TenantID: organization, EffectiveOrganizationID: organization, EffectiveMemberID: "member", HomeOrganizationID: organization,
		Roles: []string{"listingkit_admin"}, TokenExpiresAt: time.Now().Add(time.Hour)}
	authorizer, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	logger, logHook := logtest.NewNullLogger()
	vision := &productAgentApplication{resolver: offlineFixedResolver{value: identity}, authorizer: authorizer,
		config: ProductAgentDependencies{Ledger: ledger, PointAccountingDB: db, TextTransport: fixture, TextLogger: logrus.NewEntry(logger),
			Limits: agent.Limits{Steps: 3, ModelCalls: 1, Tokens: 32768, CostMicros: 1_000_000, Currency: "CNY", Runtime: time.Minute}}, textAdmission: governed.NewBoundedAdmission()}
	points, err := resourceadapter.NewGormModelInvocationRepository(db, resourceadapter.TransactionConfig{}, ledger, vision)
	require.NoError(t, err)
	vision.points = points
	ledger.SetUsageSettler(points)

	objects := newChain1ObjectStore()
	artifacts, err := objectstore.NewDurableArtifactStore(objects, objectstore.DurableArtifactStoreConfig{MaxArtifactBytes: 1 << 20, OperationTimeout: 5 * time.Second})
	require.NoError(t, err)
	candidates, err := assetpublication.NewImageSetCandidateReader(repo, repo.(imageagent.GenerationFactRepository), repo.(assetpublication.ImageMaterializationReader), artifacts)
	require.NoError(t, err)
	materialReader := imageapp.GeneratedMaterialReader{PublicBase: "https://cdn.example.test", Objects: objects}
	sourceReader := offlineImageSource{fixture.source}
	materialTarget := imageapp.ImageSetMaterialTargetResolver{ReadBytes: func(context.Context, imageagent.AuthorizedAsset, int64) ([]byte, error) {
		return nil, asset.ErrSourceApprovalForbidden
	}, ReadGeneratedBytes: materialReader.Read}
	selections, err := asset.NewImageSetService(sourceReader, assetRepo, inventory, approvals, candidates, materialTarget)
	require.NoError(t, err)
	publisher, err := assetpublication.NewImageSetPublisher(repo, selections)
	require.NoError(t, err)
	var replaceFillBeforeSend atomic.Bool
	engine, recovery := fixture.newGeneration(db, repo, limits, metadata, func() {
		if replaceFillBeforeSend.CompareAndSwap(true, false) {
			selectionCatalog.current.Store(&replacementFill)
		}
	})
	activity, err := imagetemporal.NewActivities(imagetemporal.ActivityDependencies{
		ProductImagePlanning: func(ctx context.Context, job imagetemporal.ProductImagePlanningJob) (imagetemporal.ProductImagePlanningState, error) {
			attempt, onImageQueue := chain1temporal.OrganizationActivityAttempt(ctx)
			require.True(t, onImageQueue)
			fixture.planningAttempts.Store(job.TaskID, attempt)
			return fixture.runtime.processWorkerImagePlanning(ctx, job)
		},
		Repository: repo, ExecutionAuthorizer: fixture, StagedSlotExecutor: offlineImageExecutor{engine, imagetools.NewImageSetResultBuilder()}, ArtifactStore: artifacts,
		ImageSetPublisher: publisher, ImageSetApprovals: approvals, GenerationRecovery: recovery, GenerationOutputRecovery: engine.ReadGenerationOutput,
	})
	require.NoError(t, err)
	driver := chain1TemporalDriver(t, address)
	t.Cleanup(func() { _ = driver.Close() })
	service, err := imageagent.NewService(repo, driver.OrganizationClient(), closedImageSetCatalog{}, imageagent.WithOrganizationScope(),
		imageagent.WithImageSetDependencies(imageagent.ImageSetDependencies{PlatformDefaultEnabled: true, Configuration: cfg, Contexts: fixture, Quotes: checkedQuotes,
			HardLimits: agentconfig.ImageRunLimits{UnitVersion: aicapability.AIPointMicrounitV1, Images: 32, Points: 100_000_000, ElapsedSeconds: 3600}}))
	require.NoError(t, err)
	materials := imageapp.DeliveryMaterials{Sources: sourceReader, WriteSources: sourceReader,
		Publications: offlineImagePublication{fact: sourcing.PersistedPublication{Receipt: sourcing.PublicationReceipt{OrganizationID: organization, ActorID: "actor",
			ProductKey: "product", CatalogPublicationID: "publication", CatalogVersion: 1, Producer: sourcing.ProducerDescriptor{Kind: "own_product", Version: "v1"}}}},
		IdentifyOriginals: func(catalog.PublishedSnapshot) []asset.SourceImage {
			var out []asset.SourceImage
			for _, id := range []string{"front", "adhesive", "size"} {
				out = append(out, asset.SourceImage{ID: id, URL: "https://originals.invalid/" + id, Width: 1024, Height: 1024})
			}
			return out
		},
		LocalAdmission: func(context.Context, asset.SourceSelection) error { return nil },
		OwnedSource: func(_ context.Context, _ string, url string, _ int64) ([]byte, bool, error) {
			b, ok := fixture.photos[strings.TrimPrefix(url, "https://originals.invalid/")]
			return b, ok, nil
		}, Candidates: candidates, MethodUse: candidates, Generated: materialReader.Read, Approvals: approvals, Inventory: inventory,
		RunAdmission: func(context.Context, asset.SourceSelection, asset.ImageSetCommand) error { return nil },
	}
	delivery := &asset.ImageDeliveryService{Materials: materials, Repository: deliveryRepo, Storage: offlineImageDeliveryStorage{objects}, BatchEnabled: true}
	capacity, _ := imageapp.NewConfigurationCapacity(8)
	// Content-task Workbench binds a specialized copy of the original Product Agent.
	contentRuntime := *vision
	app := &fullImageApplication{service: service, capacity: capacity,
		delivery: delivery, deliveryTaskStartEnabled: true, platformDefaultEnabled: true, imageTasks: &aiWorkbenchApplication{store: store, plan: &workbenchPlanner{routes: routes}, agent: &contentRuntime},
		quotes: runtimeQuotes, selections: selections, inventories: inventory, approvals: approvals, memberConfiguration: cfg}
	fixture.runtime = &autonomousImageRuntime{app: app}
	app.autonomous = fixture.runtime
	payer := aicapability.SharedPlatformSendPolicy{Account: "offline-beijing-payer", Window: time.Hour,
		ActualLimitMicropoints: 20_000_000, MaxInFlight: 1}
	var sharedPlanningPolicy func(context.Context, aicapability.TextInputIdentity) (aicapability.SharedPlatformSendPolicy, error)
	if shared {
		fixture.sharedUsageLimit.Store(payer.ActualLimitMicropoints)
		sharedPlanningPolicy = func(ctx context.Context, input aicapability.TextInputIdentity) (aicapability.SharedPlatformSendPolicy, error) {
			qualified, err := route.ReadPolicy(ctx, governed.RouteKey{OrganizationID: input.OrganizationID, Operation: input.Operation})
			if err != nil || !input.DirectImagePlanning || qualified.Profile != input.Profile ||
				qualified.CredentialOwner != credential.PlatformOwner || !qualified.Profile.BailianProductVisionProfile() {
				return aicapability.SharedPlatformSendPolicy{}, aicapability.ErrSharedPlatformSendStopped
			}
			current := payer
			current.ActualLimitMicropoints = fixture.sharedUsageLimit.Load()
			return current, nil
		}
		// Inspect the committed claim in the synthetic provider call itself.
		fixture.beforeVisionSend = func(ctx context.Context) {
			job, ok := ctx.Value(imagePlanningWorkerJobKey{}).(imagetemporal.ProductImagePlanningJob)
			require.True(t, ok)
			id := aiworkbench.ImagePlanningInvocationID(job.TaskID)
			var outcome, account string
			var unobserved bool
			require.NoError(t, db.WithContext(ctx).Raw(`SELECT outcome, shared_dispatch_account, shared_usage_observed_at IS NULL
				 FROM ai_invocations WHERE invocation_id=?`, id).Row().Scan(&outcome, &account, &unobserved))
			require.Equal(t, string(aicapability.InvocationDispatched), outcome)
			require.Equal(t, payer.Account, account)
			require.True(t, unobserved)
		}
	}
	queue, err := driver.ProductImagePlanningClient()
	require.NoError(t, err)
	planningQueue := &offlineImagePlanningQueue{productImagePlanningQueue: queue}
	fixture.runtime.planningWorkerQueue = planningQueue
	var revoked atomic.Bool
	fixture.runtime.authorizePlanningWorker = func(_ context.Context, scope collection.Scope) error {
		if scope != (collection.Scope{OrganizationID: organization, ActorID: "actor", MemberID: "member"}) {
			return collection.ErrForbidden
		}
		if revoked.Load() {
			return collection.ErrForbidden
		}
		return nil
	}
	if !shared {
		unexpectedPolicy := func(context.Context, aicapability.TextInputIdentity) (aicapability.SharedPlatformSendPolicy, error) {
			return payer, nil
		}
		require.ErrorIs(t, fixture.runtime.enableDirectPlanning(ctx, unexpectedPolicy), aiworkbench.ErrUnavailable)
		require.Nil(t, fixture.runtime.sharedImagePlanningPolicy)
		require.Nil(t, fixture.runtime.authorizeDirectPlanning)
	}
	require.NoError(t, fixture.runtime.enableDirectPlanning(ctx, sharedPlanningPolicy))
	if shared {
		fixture.runtime.imagePurposes = route.purposes
		fixture.runtime.imagePurposeConsumer = true
	}

	module := fullImageModule{ownProduct: true, application: app, bind: (productReviewCapabilityBinder{now: time.Now}).Bind}
	router := gin.New()
	for _, r := range module.deliveryRoutes() {
		router.Handle(r.Method, r.Path, r.Handler)
	}
	path := "/api/v1/workbench/collections/items/" + source.ItemID + "/images/delivery"
	authctx := authidentity.WithAuthenticatedIdentity(ctx, identity)
	request := func(method, suffix string, body deliveryRequestBody) *httptest.ResponseRecorder {
		t.Helper()
		var b []byte
		if method == http.MethodGet {
			suffix += "?publicationId=publication&originalVersion=1&effectiveVersion=1"
		} else {
			var err error
			body.Source = deliverySourceBody{PublicationID: "publication", OriginalVersion: "1", EffectiveVersion: "1"}
			b, err = json.Marshal(body)
			require.NoError(t, err)
		}
		req := httptest.NewRequest(method, path+suffix, bytes.NewReader(b)).WithContext(authctx)
		req.Header.Set("Authorization", "Bearer synthetic-image-task")
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		return res
	}
	readView := func(res *httptest.ResponseRecorder) imageDeliveryTaskView {
		t.Helper()
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		var view imageDeliveryTaskView
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &view))
		return view
	}

	count, basis := 4, asset.DeliveryReuseOriginals
	taskKey := uuid.NewString()
	start := deliveryRequestBody{TaskKey: taskKey, Count: &count, Basis: &basis,
		Consent: &aiworkbench.AutonomousImageConsent{UseAvailablePoints: true, SingleFill: true, Brief: offlineDeskDirection}}
	if shared && explicitSelection && !t.Run("cold runtime cannot ignore saved image purposes", func(t *testing.T) {
		policy := fixture.runtime.sharedImagePlanningPolicy
		defer func() {
			fixture.runtime.imagePurposeConsumer, fixture.runtime.sharedImagePlanningPolicy = true, policy
			planningQueue.failBeforeStart.Store(false)
		}()
		fixture.runtime.imagePurposeConsumer, fixture.runtime.sharedImagePlanningPolicy = false, nil
		planningQueue.failBeforeStart.Store(true)
		denied := start
		denied.TaskKey = uuid.NewString()
		require.Equal(t, http.StatusServiceUnavailable, request(http.MethodPost, "/start", denied).Code)
		var tasks int64
		require.NoError(t, db.Table("ai_workbench.business_tasks").
			Where("organization_id = ? AND owner_user_id = ? AND execution_request_key = ?", organization, identity.UserID, denied.TaskKey).
			Count(&tasks).Error)
		require.Zero(t, tasks)
		require.Nil(t, planningQueue.unsubmitted.Load())
		require.Zero(t, fixture.vision.Load())
		require.Zero(t, fixture.sends.Load())
		assertOfflineImageDebits(t, db, organization, 0, 0)
	}) {
		t.FailNow()
	}
	if shared && !explicitSelection {
		t.Run("cold runtime keeps the original default for a tenant without choices", func(t *testing.T) {
			policy := fixture.runtime.sharedImagePlanningPolicy
			defer func() {
				fixture.runtime.imagePurposeConsumer, fixture.runtime.sharedImagePlanningPolicy = true, policy
				planningQueue.failBeforeStart.Store(false)
				planningQueue.unsubmitted.Store(nil)
			}()
			fixture.runtime.imagePurposeConsumer, fixture.runtime.sharedImagePlanningPolicy = false, nil
			planningQueue.failBeforeStart.Store(true)
			original := start
			original.TaskKey = uuid.NewString()
			require.Equal(t, http.StatusServiceUnavailable, request(http.MethodPost, "/start", original).Code)
			job := planningQueue.unsubmitted.Load()
			require.NotNil(t, job)
			created, err := store.ReadImageTask(ctx, aiworkbench.Scope{OrganizationID: organization, ActorID: identity.UserID}, job.TaskID)
			require.NoError(t, err)
			intent, _, err := aiworkbench.DecodeImageTaskIntent(created.ExecutionRequest)
			require.NoError(t, err)
			require.Equal(t, aiworkbench.AutonomousImageTaskIntentVersion, intent.Version)
			require.Equal(t, routeconfig.PlatformGRSaiProductImageBinding, intent.Autonomous.Route.BindingID)
			require.Zero(t, fixture.vision.Load())
			require.Zero(t, fixture.sends.Load())
		})
	}
	if fillBinding == routeconfig.PlatformGRSaiAutoFillBinding && !t.Run("withdrawn platform auto fill stops cold product authorization", func(t *testing.T) {
		policy := fixture.runtime.sharedImagePlanningPolicy
		fixture.runtime.imagePurposeConsumer, fixture.runtime.sharedImagePlanningPolicy = false, nil
		selectionCatalog.autoFillConfigured.Store(true)
		planningQueue.failBeforeStart.Store(true)
		defer func() {
			fixture.runtime.imagePurposeConsumer, fixture.runtime.sharedImagePlanningPolicy = true, policy
			selectionCatalog.autoFillConfigured.Store(false)
			planningQueue.failBeforeStart.Store(false)
			planningQueue.unsubmitted.Store(nil)
		}()
		denied := start
		denied.TaskKey = uuid.NewString()
		response := request(http.MethodPost, "/start", denied)
		require.Equal(t, http.StatusServiceUnavailable, response.Code, response.Body.String())
		require.Nil(t, planningQueue.unsubmitted.Load(), response.Body.String())
		var tasks int64
		require.NoError(t, db.Table("ai_workbench.business_tasks").
			Where("organization_id = ? AND owner_user_id = ? AND execution_request_key = ?", organization, identity.UserID, denied.TaskKey).
			Count(&tasks).Error)
		require.Zero(t, tasks)
		require.Zero(t, fixture.vision.Load())
		require.Zero(t, fixture.sends.Load())
		assertOfflineImageDebits(t, db, organization, 0, 0)
	}) {
		t.FailNow()
	}
	if !t.Run("missing image purpose consumer closes new authorizations", func(t *testing.T) {
		selectionCatalog.consumerReady.Store(false)
		defer selectionCatalog.consumerReady.Store(true)
		planningQueue.failBeforeStart.Store(true)
		defer planningQueue.failBeforeStart.Store(false)
		denied := start
		denied.TaskKey = uuid.NewString()
		status := http.StatusNotFound
		if shared {
			status = http.StatusServiceUnavailable
		}
		require.Equal(t, status, request(http.MethodPost, "/start", denied).Code)
		var tasks int64
		require.NoError(t, db.Table("ai_workbench.business_tasks").
			Where("organization_id = ? AND owner_user_id = ? AND execution_request_key = ?", organization, identity.UserID, denied.TaskKey).
			Count(&tasks).Error)
		require.Zero(t, tasks)
		require.Nil(t, planningQueue.unsubmitted.Load())
		require.Zero(t, fixture.vision.Load())
		require.Zero(t, fixture.sends.Load())
		assertOfflineImageDebits(t, db, organization, 0, 0)
	}) {
		t.FailNow()
	}
	require.Equal(t, http.StatusServiceUnavailable, request(http.MethodPost, "/start", start).Code)
	// An uncertain handoff must be recoverable without queuing or planning.
	beforeLookup := planningQueue.starts.Load()
	require.Equal(t, http.StatusNotFound, request(http.MethodGet, "/starts/"+uuid.NewString(), deliveryRequestBody{}).Code)
	status := request(http.MethodGet, "/starts/"+taskKey, deliveryRequestBody{})
	require.Equal(t, http.StatusOK, status.Code, status.Body.String())
	var recovered struct {
		TaskID    string              `json:"taskId"`
		ContextID string              `json:"contextId"`
		Request   deliveryRequestBody `json:"request"`
	}
	require.NoError(t, json.Unmarshal(status.Body.Bytes(), &recovered))
	require.NotEmpty(t, recovered.TaskID)
	require.Equal(t, source.ItemID, recovered.ContextID)
	expected := start
	expected.Source = deliverySourceBody{PublicationID: "publication", OriginalVersion: "1", EffectiveVersion: "1"}
	require.Equal(t, expected, recovered.Request)
	require.Equal(t, beforeLookup, planningQueue.starts.Load())
	require.Zero(t, fixture.vision.Load())
	require.Zero(t, fixture.sends.Load())
	started := readView(request(http.MethodPost, "/start", start))
	require.Equal(t, recovered.TaskID, started.TaskID)
	require.NotEmpty(t, started.TaskID)
	require.Equal(t, "planning", started.Progress)
	require.Zero(t, fixture.vision.Load(), "the HTTP request must not execute vision while the worker is offline")
	scope := aiworkbench.Scope{OrganizationID: organization, ActorID: "actor"}
	task, err := store.ReadImageTask(ctx, scope, started.TaskID)
	require.NoError(t, err)
	frozen, _, err := aiworkbench.DecodeImageTaskIntent(task.ExecutionRequest)
	require.NoError(t, err)
	require.True(t, frozen.Autonomous.UsesDirectSettlement())
	if shared {
		require.Equal(t, aiworkbench.PurposeBoundImageTaskIntentVersion, frozen.Version)
	} else {
		require.Equal(t, aiworkbench.AutonomousImageTaskIntentVersion, frozen.Version)
	}
	require.Zero(t, frozen.AuthorizedImageMicropoints())
	pickedProfile := *picked.Planning.Text
	pickedProfile.RoutingPolicyVersion = picked.Planning.ProfileVersion
	planningDigest, err := pickedProfile.Digest()
	require.NoError(t, err)
	require.Equal(t, planningDigest, frozen.Autonomous.ProfileDigest)
	require.Equal(t, imageagent.ImageRouteSelection{
		BindingID: picked.SingleFill.Reference.ID, RevisionID: picked.SingleFill.ProfileVersion,
	}, frozen.Autonomous.Route)
	invalid := productImagePlanningJob(task, frozen)
	invalid.IntentDigest = strings.Repeat("f", 64)
	state, err := fixture.runtime.processWorkerImagePlanning(ctx, invalid)
	require.NoError(t, err)
	require.Equal(t, imagetemporal.ProductImagePlanningBlocked, state)
	require.Zero(t, fixture.vision.Load())
	if !t.Run("loss of image purpose consumer stops a queued task before claim", func(t *testing.T) {
		selectionCatalog.consumerReady.Store(false)
		defer selectionCatalog.consumerReady.Store(true)
		state, err := fixture.runtime.processWorkerImagePlanning(ctx, productImagePlanningJob(task, frozen))
		require.Empty(t, state)
		require.ErrorIs(t, err, errWorkerImagePlanningRetry)
		exists, err := ledger.HasInvocationID(ctx, aiworkbench.ImagePlanningInvocationID(task.ID))
		require.NoError(t, err)
		require.False(t, exists)
		require.Zero(t, fixture.vision.Load())
		require.Zero(t, fixture.sends.Load())
		assertOfflineImageDebits(t, db, organization, 0, 0)
	}) {
		t.FailNow()
	}
	if shared {
		t.Run("purpose-bound task cannot fall back when the runtime authority or publication changes", func(t *testing.T) {
			purposes, policy := fixture.runtime.imagePurposes, fixture.runtime.sharedImagePlanningPolicy
			defer func() {
				fixture.runtime.imagePurposes, fixture.runtime.sharedImagePlanningPolicy = purposes, policy
				selectionCatalog.current.Store(&currentPair)
			}()
			job := productImagePlanningJob(task, frozen)
			fixture.runtime.imagePurposes = nil
			_, err := fixture.runtime.processWorkerImagePlanning(ctx, job)
			require.ErrorIs(t, err, errWorkerImagePlanningRetry)
			fixture.runtime.imagePurposes, fixture.runtime.sharedImagePlanningPolicy = purposes, nil
			_, err = fixture.runtime.processWorkerImagePlanning(ctx, job)
			require.ErrorIs(t, err, errWorkerImagePlanningRetry)
			fixture.runtime.sharedImagePlanningPolicy = policy
			selectionCatalog.current.Store(&replacementFill)
			_, err = fixture.runtime.processWorkerImagePlanning(ctx, job)
			require.ErrorIs(t, err, errWorkerImagePlanningRetry)
			exists, err := ledger.HasInvocationID(ctx, aiworkbench.ImagePlanningInvocationID(task.ID))
			require.NoError(t, err)
			require.False(t, exists)
			require.Zero(t, fixture.vision.Load())
			require.Zero(t, fixture.sends.Load())
			assertOfflineImageDebits(t, db, organization, 0, 0)
		})
	}
	chain1StartWorker(t, driver, activity)
	var run imageagent.RunProjection
	var last string
	ready := assert.Eventually(t, func() bool {
		current, err := service.GetPreparedImageSet(authctx, imageagent.ImageSourceOwnProduct, source.ItemID, frozen.Autonomous.GenerationKey)
		if err != nil {
			last = err.Error()
			return false
		}
		run = current
		last = string(run.Run.Status)
		return run.Run.Status == imageagent.RunStatusAwaitingFinalApproval
	}, 30*time.Second, 150*time.Millisecond, "no Worker result")
	if !ready {
		fact, factErr := ledger.ReadModelInvocation(ctx, organization, aiworkbench.ImagePlanningInvocationID(task.ID))
		_, receiptErr := store.ReadImagePlanningReceipt(ctx, task)
		t.Fatalf("run=%s vision=%d sends=%d lookups=%d invocation=%s/%s/%s (%v) receipt=%v task=%s",
			last, fixture.vision.Load(), fixture.sends.Load(), fixture.lookups.Load(), fact.Outcome, fact.ErrorCategory, fact.ErrorCode, factErr, receiptErr,
			request(http.MethodGet, "/tasks/"+task.ID, deliveryRequestBody{}).Body.String())
	}
	// The accepted GRSai request must recover after its selected publication
	// was replaced, even though the first lookup did not return a result.
	if explicitSelection {
		require.Same(t, &replacementFill, selectionCatalog.current.Load())
		_, err = route.purposes.ResolveImagePurposePair(ctx, organization)
		require.ErrorIs(t, err, routeconfig.ErrNeedsConfiguration)
		if shared {
			// An accepted request recovered above. A fresh send for the same
			// frozen route still requires the current qualified pair.
			id := imageagent.ExecutionIdentity{TenantID: organization, UserID: "actor", MemberID: "member"}
			require.ErrorIs(t, fixture.runtime.AuthorizeAutonomousImageRun(authctx, id, run), aiworkbench.ErrUnavailable)
		}
	}
	require.NotNil(t, run.Plan.Set)
	require.Equal(t, &imageagent.ImageRouteSelection{BindingID: fillBinding, RevisionID: metadata.ConfigurationVersion}, run.Plan.Set.Route)
	require.NotNil(t, run.Plan.Set.Autonomous)
	require.Equal(t, task.ID, run.Plan.Set.Autonomous.TaskID)
	require.Equal(t, task.ExecutionRequestDigest, run.Plan.Set.Autonomous.IntentDigest)
	require.Len(t, run.Plan.Slots, 1)
	slot := run.Plan.Slots[0]
	require.Equal(t, offlineDeskDirection, slot.Recipe.Composition)
	view := readView(request(http.MethodGet, "/tasks/"+task.ID, deliveryRequestBody{}))
	require.Equal(t, "ready", view.Progress)
	require.Len(t, view.Plan.Slots, 4)
	for i, id := range []string{"front", "adhesive", "size"} {
		require.Equal(t, id, view.Plan.Slots[i].Material.SourceID)
	}
	require.NotNil(t, view.Plan.Slots[3].Material.Candidate)
	require.Equal(t, run.Run.ID, view.Plan.Slots[3].Material.Candidate.RunID)
	require.Equal(t, slot.ID, view.Plan.Slots[3].Material.Candidate.SlotID)
	advanced := readView(request(http.MethodPost, "/tasks/"+task.ID+"/advance", deliveryRequestBody{}))
	require.Equal(t, "ready", advanced.Progress)
	require.Equal(t, view.Plan.Slots, advanced.Plan.Slots)

	reviewed := reviewOfflineImageDelivery(t, task.ID, view, fixture, request, readView)

	visionFact, err := ledger.ReadModelInvocation(ctx, organization, aiworkbench.ImagePlanningInvocationID(task.ID))
	require.NoError(t, err)
	require.Equal(t, task.ID, visionFact.BusinessTaskID)
	require.Equal(t, "offline-clip-vision", visionFact.ProviderRequestID)
	require.EqualValues(t, 4773, visionFact.TotalTokens)
	receipt, err := store.ReadImagePlanningReceipt(ctx, task)
	require.NoError(t, err)
	visionCharge, err := points.ReadProductImagePlanningSettlement(ctx, organization, "actor", "member", task.ID, visionFact.InvocationID, receipt.InputHash, receipt.OutputDigest())
	require.NoError(t, err)
	generationFact, err := repo.(imageagent.GenerationFactRepository).ReadGenerationFact(ctx, imageagent.SlotExternalEffectIdentity{RunScope: imageagent.ScopeForRun(run.Run), PlanRevision: run.Plan.Revision, SlotID: slot.ID, Attempt: 1})
	require.NoError(t, err)
	require.Equal(t, "offline-flare-desk-1", generationFact.ProviderTask.ID)
	require.Equal(t, metadata.ConfigurationVersion, generationFact.Intent.ConfigurationVersion)
	require.Equal(t, metadata.PriceVersion, generationFact.Intent.PriceVersion)
	require.EqualValues(t, 1, generationFact.Success.BillableUsage.OutputImageItems)
	require.EqualValues(t, 621240, visionCharge)
	require.True(t, generationFact.Intent.UsesDirectSettlement())
	require.Equal(t, "committed", generationFact.Settlement.State)
	require.True(t, visionFact.ReserveBeforeSend)
	require.True(t, generationFact.Intent.ReserveBeforeSend)
	require.NotEmpty(t, generationFact.Settlement.ReservationID)
	require.EqualValues(t, 13_000_000, generationFact.Settlement.ReservedMicropoints)
	require.EqualValues(t, 13_000_000, generationFact.Settlement.Points)
	require.Equal(t, int32(1), fixture.vision.Load())
	require.Equal(t, int32(1), fixture.workerVision.Load(), "vision must execute as an activity of the image worker")
	require.EqualValues(t, 2, fixture.planningAttempt(task.ID), "the lost handoff must retry without a second vision send")
	require.Equal(t, int32(1), fixture.sends.Load())
	require.EqualValues(t, 2, fixture.lookups.Load())
	total := visionCharge + generationFact.Settlement.Points
	assertOfflineImageDebits(t, db, organization, 2, total)
	assertOfflineImageTaskActions(t, db, task.ID, taskKey)
	t.Logf("task %s, image run %s, delivery %s, download SHA-256 %s", task.ID, run.Run.ID, reviewed.Delivery.ActionID, reviewed.Delivery.Manifest.SHA256)

	if !explicitSelection {
		return
	}
	selectionCatalog.current.Store(&currentPair)
	t.Run("revocation stops before vision", func(t *testing.T) {
		revoked.Store(true)
		defer revoked.Store(false)
		start.TaskKey = uuid.NewString()
		planningQueue.failBeforeStart.Store(true)
		require.Equal(t, http.StatusServiceUnavailable, request(http.MethodPost, "/start", start).Code)
		job := planningQueue.unsubmitted.Load()
		require.NotNil(t, job)
		state, err := queue.Read(ctx, *job)
		require.NoError(t, err)
		require.Empty(t, state)
		denied := readView(request(http.MethodPost, "/tasks/"+job.TaskID+"/advance", deliveryRequestBody{}))
		require.Equal(t, job.TaskID, denied.TaskID)
		require.Eventually(t, func() bool {
			return readView(request(http.MethodGet, "/tasks/"+denied.TaskID, deliveryRequestBody{})).Progress == "attention"
		}, 8*time.Second, 100*time.Millisecond)
		require.EqualValues(t, 1, fixture.vision.Load())
		require.EqualValues(t, 1, fixture.sends.Load())
		assertOfflineImageDebits(t, db, organization, 2, total)
	})

	if shared {
		runSharedImagePayerCases(t, offlineSharedImagePayerCase{
			db: db, queue: queue, scope: scope, fixture: fixture, start: start,
			request: request, readView: readView, payer: payer, route: route.policy.Profile,
			visionCharge: visionCharge, total: total, visionID: visionFact.InvocationID,
		})
		return
	}

	t.Run("unknown vision never sends again", func(t *testing.T) {
		fixture.visionTimeout.Store(true)
		defer fixture.visionTimeout.Store(false)
		start.TaskKey = uuid.NewString()
		unknown := readView(request(http.MethodPost, "/start", start))
		require.Eventually(t, func() bool {
			return fixture.planningAttempt(unknown.TaskID) >= 2
		}, 8*time.Second, 100*time.Millisecond)
		continued := readView(request(http.MethodPost, "/tasks/"+unknown.TaskID+"/advance", deliveryRequestBody{}))
		require.NotEmpty(t, continued.Progress)
		require.EqualValues(t, 2, fixture.vision.Load(), "the unknown call may send once")
		var holds int64
		require.NoError(t, db.Raw("SELECT count(*) FROM saas_organization_resource_reservations WHERE organization_id=? AND owner_attempt_id=? AND state='reserved'", organization, aiworkbench.ImagePlanningInvocationID(unknown.TaskID)).Scan(&holds).Error)
		require.EqualValues(t, 1, holds)
		require.EqualValues(t, 1, fixture.sends.Load())
		assertOfflineImageDebits(t, db, organization, 2, total)
	})

	for index, test := range []struct {
		name    string
		variant int32
		message string
	}{
		{"two missing images", offlinePlanTwoFills, "未能确认只缺一张图。"},
		{"different scene", offlinePlanDifferentScene, "补图方案与已授权场景不符。"},
		{"uncertain original", offlinePlanUncertainOriginal, "未能确认只缺一张图。"},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture.planVariant.Store(test.variant)
			start.TaskKey = uuid.NewString()
			started := readView(request(http.MethodPost, "/start", start))
			attempted, err := store.ReadImageTask(ctx, scope, started.TaskID)
			require.NoError(t, err)
			intent, _, err := aiworkbench.DecodeImageTaskIntent(attempted.ExecutionRequest)
			require.NoError(t, err)
			require.Eventually(t, func() bool {
				state, err := queue.Read(ctx, productImagePlanningJob(attempted, intent))
				return err == nil && state == imagetemporal.ProductImagePlanningBlocked
			}, 8*time.Second, 100*time.Millisecond)
			continued := readView(request(http.MethodPost, "/tasks/"+started.TaskID+"/advance", deliveryRequestBody{}))
			require.Equal(t, "attention", continued.Progress)
			require.Contains(t, strings.Join(continued.NeedsAttention, " "), test.message)
			preserved, err := store.ReadImagePlanningReceipt(ctx, attempted)
			require.NoError(t, err)
			require.NotEmpty(t, preserved.Output)
			_, err = service.GetPreparedImageSet(authctx, imageagent.ImageSourceOwnProduct, source.ItemID, intent.Autonomous.GenerationKey)
			require.ErrorIs(t, err, imageagent.ErrRunNotFound)
			require.EqualValues(t, index+3, fixture.vision.Load())
			require.EqualValues(t, 1, fixture.sends.Load())
			assertOfflineImageDebits(t, db, organization, int64(index+3), total+int64(index+1)*visionCharge)
		})
	}

	for index, test := range []struct {
		name, stage, field, reason string
		variant                    int32
		slot                       int
	}{
		{"incomplete response", "response", "", "incomplete_response", offlinePlanIncompleteResponse, 0},
		{"plan is not JSON", "plan_validation", "output", "invalid_json_or_shape", offlinePlanInvalidJSON, 0},
		{"gap evidence rejected", "plan_validation", "coverage", "invalid_slot_field", offlinePlanInvalidCoverage, 4},
		{"receipt storage failed", "receipt_store", "", "store_error", offlinePlanDefault, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			if test.stage == "receipt_store" {
				// Fail only the validated-plan write in the test-owned database.
				require.NoError(t, db.Exec(`CREATE FUNCTION ai_workbench.reject_offline_image_plan() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN IF NEW.image_payload->>'version' = 'workbench-product-image-plan-v1' THEN RAISE EXCEPTION 'synthetic receipt failure'; END IF; RETURN NEW; END $$`).Error)
				require.NoError(t, db.Exec(`CREATE TRIGGER reject_offline_image_plan BEFORE INSERT ON ai_workbench.task_action_receipts
FOR EACH ROW EXECUTE FUNCTION ai_workbench.reject_offline_image_plan()`).Error)
				t.Cleanup(func() {
					require.NoError(t, db.Exec("DROP TRIGGER reject_offline_image_plan ON ai_workbench.task_action_receipts").Error)
					require.NoError(t, db.Exec("DROP FUNCTION ai_workbench.reject_offline_image_plan()").Error)
				})
			}
			fixture.planVariant.Store(test.variant)
			start.TaskKey = uuid.NewString()
			started := readView(request(http.MethodPost, "/start", start))
			attempted, err := store.ReadImageTask(ctx, scope, started.TaskID)
			require.NoError(t, err)
			intent, _, err := aiworkbench.DecodeImageTaskIntent(attempted.ExecutionRequest)
			require.NoError(t, err)
			require.Eventually(t, func() bool {
				state, err := queue.Read(ctx, productImagePlanningJob(attempted, intent))
				return err == nil && state == imagetemporal.ProductImagePlanningBlocked
			}, 8*time.Second, 100*time.Millisecond)
			_, err = store.ReadImagePlanningReceipt(ctx, attempted)
			require.ErrorIs(t, err, aiworkbench.ErrNotFound)
			invocation := aiworkbench.ImagePlanningInvocationID(started.TaskID)
			taskHash := fmt.Sprintf("%x", sha256.Sum256([]byte(started.TaskID)))
			invocationHash := fmt.Sprintf("%x", sha256.Sum256([]byte(invocation)))
			var diagnostics []logrus.Fields
			for _, entry := range logHook.AllEntries() {
				if entry.Message == "product_image_planning_diagnostic" && entry.Data["task_id_hash"] == taskHash {
					diagnostics = append(diagnostics, entry.Data)
				}
			}
			require.Len(t, diagnostics, 1)
			want := logrus.Fields{"task_id_hash": taskHash, "invocation_id_hash": invocationHash, "stage": test.stage, "reason": test.reason}
			if test.field != "" {
				want["field"] = test.field
			}
			if test.slot != 0 {
				want["slot"] = test.slot
			}
			require.Equal(t, want, diagnostics[0], "only static diagnostics and hashed identifiers may be logged")
			continued := readView(request(http.MethodPost, "/tasks/"+started.TaskID+"/advance", deliveryRequestBody{}))
			require.Equal(t, "attention", continued.Progress)
			require.EqualValues(t, index+6, fixture.vision.Load())
			require.EqualValues(t, 1, fixture.sends.Load())
			assertOfflineImageDebits(t, db, organization, int64(index+6), total+int64(index+4)*visionCharge)
		})
	}

	t.Run("clearing stale choice cannot retarget an existing task", func(t *testing.T) {
		start.TaskKey = uuid.NewString()
		planningQueue.failBeforeStart.Store(true)
		require.Equal(t, http.StatusServiceUnavailable, request(http.MethodPost, "/start", start).Code)
		job := planningQueue.unsubmitted.Load()
		require.NotNil(t, job)
		priorVisionCalls, priorFillCalls := fixture.vision.Load(), fixture.sends.Load()

		verifyUnsent := func() {
			t.Helper()
			// Exercise the real worker handler without rearming the rejected job.
			state, err := fixture.runtime.processWorkerImagePlanning(ctx, *job)
			require.Empty(t, state)
			require.ErrorIs(t, err, errWorkerImagePlanningRetry)
			exists, err := ledger.HasInvocationID(ctx, aiworkbench.ImagePlanningInvocationID(job.TaskID))
			require.NoError(t, err)
			require.False(t, exists)
			require.Equal(t, priorVisionCalls, fixture.vision.Load())
			require.Equal(t, priorFillCalls, fixture.sends.Load())
		}

		selectionCatalog.current.Store(&replacementPlanning)
		verifyUnsent()

		// Clearing restores the current default for new work only. The original
		// task still carries the digest of the previous planning publication.
		view, err := route.purposes.ImagePurposeChoices(ctx, organization)
		require.NoError(t, err)
		_, err = route.purposes.ChooseImagePurpose(ctx, organization, "actor", "offline-image-purpose-clear",
			routeconfig.ImagePurposeChoiceInput{Purpose: routeconfig.ProductImagePlanningPurpose, ExpectedRevision: view.Revision, Clear: true},
			func(context.Context) error { return nil })
		require.NoError(t, err)
		pair, err := route.purposes.ResolveImagePurposePair(ctx, organization)
		require.NoError(t, err)
		require.Equal(t, replacementPlanning.Planning.Reference, pair.Planning.Reference)
		verifyUnsent()
		assertOfflineImageDebits(t, db, organization, 9, total+7*visionCharge)
	})

	t.Run("changed fill publication stops before the first generation send", func(t *testing.T) {
		selectionCatalog.current.Store(&currentPair)
		priorVision, priorFills, priorLookups := fixture.vision.Load(), fixture.sends.Load(), fixture.lookups.Load()
		replaceFillBeforeSend.Store(true)
		start.TaskKey = uuid.NewString()
		started := readView(request(http.MethodPost, "/start", start))
		task, err := store.ReadImageTask(ctx, scope, started.TaskID)
		require.NoError(t, err)
		intent, _, err := aiworkbench.DecodeImageTaskIntent(task.ExecutionRequest)
		require.NoError(t, err)
		require.Equal(t, currentPair.SingleFill.ProfileVersion, intent.Autonomous.Route.RevisionID)

		var fact imageagent.GenerationFact
		require.Eventually(t, func() bool {
			run, err := service.GetPreparedImageSet(authctx, imageagent.ImageSourceOwnProduct, source.ItemID, intent.Autonomous.GenerationKey)
			if err != nil || len(run.Plan.Slots) != 1 {
				return false
			}
			fact, err = repo.(imageagent.GenerationFactRepository).ReadGenerationFact(ctx, imageagent.SlotExternalEffectIdentity{
				RunScope: imageagent.ScopeForRun(run.Run), PlanRevision: run.Plan.Revision, SlotID: run.Plan.Slots[0].ID, Attempt: 1,
			})
			return err == nil && (fact.State == imageagent.GenerationNoEffect || fact.ProviderTask.ID != "")
		}, 15*time.Second, 100*time.Millisecond)
		require.Same(t, &replacementFill, selectionCatalog.current.Load())
		require.Equal(t, imageagent.GenerationNoEffect, fact.State)
		require.Empty(t, fact.ProviderTask.ID)
		require.Zero(t, fact.Settlement.ActualMicropoints)
		require.Equal(t, priorVision+1, fixture.vision.Load())
		require.Equal(t, priorFills, fixture.sends.Load())
		require.Equal(t, priorLookups, fixture.lookups.Load())
		receipt, err := store.ReadImagePlanningReceipt(ctx, task)
		require.NoError(t, err)
		settled, err := points.ReadProductImagePlanningSettlement(ctx, organization, "actor", "member", task.ID,
			aiworkbench.ImagePlanningInvocationID(task.ID), receipt.InputHash, receipt.OutputDigest())
		require.NoError(t, err)
		require.Equal(t, visionCharge, settled)
		assertOfflineImageDebits(t, db, organization, 10, total+8*visionCharge)
	})
}

func saveOfflineImagePurposeChoices(t *testing.T, service *routeconfig.SharedModelService, organization string) {
	t.Helper()
	ctx := t.Context()
	for i, purpose := range []routeconfig.ImageModelPurpose{routeconfig.ProductImagePlanningPurpose, routeconfig.ProductImageSingleFillPurpose} {
		view, err := service.ImagePurposeChoices(ctx, organization)
		require.NoError(t, err)
		require.Len(t, view.Choices, 2)
		row := view.Choices[i]
		require.Equal(t, purpose, row.Purpose)
		require.NotNil(t, row.Option)
		_, err = service.ChooseImagePurpose(ctx, organization, "actor", "offline-image-purpose-"+string(purpose),
			routeconfig.ImagePurposeChoiceInput{Purpose: purpose, ExpectedRevision: view.Revision, Reference: &row.Option.Reference, Qualification: row.Qualification},
			func(context.Context) error { return nil })
		require.NoError(t, err)
	}
}

func reviewOfflineImageDelivery(t *testing.T, taskID string, view imageDeliveryTaskView, fixture *offlineImageChain,
	request func(string, string, deliveryRequestBody) *httptest.ResponseRecorder,
	readView func(*httptest.ResponseRecorder) imageDeliveryTaskView,
) imageDeliveryTaskView {
	t.Helper()
	require.Len(t, view.Plan.Slots, 4)
	var previews []string
	for index := range view.Plan.Slots {
		res := request(http.MethodPost, "/preview", deliveryRequestBody{Spec: asset.ImageDeliveryBatchSpec, Slots: view.Plan.Slots, Slot: &index})
		require.Equal(t, http.StatusOK, res.Code)
		require.Equal(t, "image/png", res.Header().Get("Content-Type"))
		digest := res.Header().Get("X-Image-Delivery-Preview")
		require.NotEmpty(t, digest)
		previews = append(previews, digest)
	}
	reviewed := readView(request(http.MethodPost, "/tasks/"+taskID+"/review", deliveryRequestBody{PreviewDigests: previews}))
	require.True(t, reviewed.ReviewRecorded)
	require.NotNil(t, reviewed.Delivery)
	require.Equal(t, asset.DeliveryReady, reviewed.Delivery.State)
	require.Len(t, reviewed.Delivery.Manifest.Files, 4)
	after := readView(request(http.MethodGet, "/tasks/"+taskID, deliveryRequestBody{}))
	require.Equal(t, reviewed.Delivery, after.Delivery)
	download := request(http.MethodGet, "/actions/"+reviewed.Delivery.ActionID+"/download", deliveryRequestBody{})
	require.Equal(t, http.StatusOK, download.Code)
	require.Equal(t, "application/zip", download.Header().Get("Content-Type"))
	require.Equal(t, reviewed.Delivery.Manifest.SHA256, offlineHash(download.Body.Bytes()))
	for index, id := range []string{"front", "adhesive", "size"} {
		require.Equal(t, offlineHash(fixture.photos[id]), reviewed.Delivery.Manifest.Files[index].InputSHA256)
	}
	require.Equal(t, offlineHash(fixture.output), reviewed.Delivery.Manifest.Files[3].InputSHA256)
	return reviewed
}

func assertOfflineImageDebits(t *testing.T, db *gorm.DB, organization string, debitCount, total int64) {
	t.Helper()
	var unreserved, committed int64
	require.NoError(t, db.Raw("SELECT count(*) FROM saas_organization_resource_events WHERE organization_id=? AND consumed_delta>0 AND (reservation_id IS NULL OR reserved_delta>=0)", organization).Scan(&unreserved).Error)
	require.Zero(t, unreserved)
	require.NoError(t, db.Raw("SELECT count(*) FROM saas_organization_resource_reservations WHERE organization_id=? AND state='committed'", organization).Scan(&committed).Error)
	require.Equal(t, debitCount, committed)
	var debits, consumed int64
	require.NoError(t, db.Raw("SELECT count(*),COALESCE(sum(consumed_delta),0) FROM saas_organization_resource_events WHERE organization_id=? AND consumed_delta>0", organization).Row().Scan(&debits, &consumed))
	require.Equal(t, debitCount, debits)
	require.Equal(t, total, consumed)
}

func assertOfflineImageTaskActions(t *testing.T, db *gorm.DB, task, authorizationKey string) {
	t.Helper()
	receipts := db.Table("ai_workbench.task_action_receipts").Where("task_id=?", task)
	var starts, reviews []string
	// Planning receipts also use action=start. Only the user's submitted key is a consent.
	require.NoError(t, receipts.Session(&gorm.Session{}).
		Where("action=? AND idempotency_key=?", aiworkbench.TaskActionStart, authorizationKey).
		Pluck("state", &starts).Error)
	require.NoError(t, receipts.Session(&gorm.Session{}).Where("action=?", aiworkbench.TaskActionReview).Pluck("state", &reviews).Error)
	require.Equal(t, []string{string(aiworkbench.TaskActionComplete)}, starts)
	require.Equal(t, []string{string(aiworkbench.TaskActionComplete)}, reviews)
}

type offlineImagePurposeCatalog struct {
	httpSharedCatalogFixture
	current            atomic.Pointer[routeconfig.ImagePurposePair]
	autoFillConfigured atomic.Bool
	// Test availability of the trusted consumer independently of publication changes.
	consumerReady atomic.Bool
}

func (c *offlineImagePurposeCatalog) HasDedicatedGRSaiAutoFill(context.Context) (bool, error) {
	return c.autoFillConfigured.Load(), nil
}

func (c *offlineImagePurposeCatalog) QualifiedImagePurposePair(_ context.Context, org string) (routeconfig.ImagePurposePair, error) {
	if !c.consumerReady.Load() {
		return routeconfig.ImagePurposePair{}, routeconfig.ErrNeedsConfiguration
	}
	return c.readPublications(org)
}

func (c *offlineImagePurposeCatalog) readPublications(org string) (routeconfig.ImagePurposePair, error) {
	pair := c.current.Load()
	if pair == nil || pair.Planning.OrganizationID != org || pair.SingleFill.OrganizationID != org {
		return routeconfig.ImagePurposePair{}, routeconfig.ErrNeedsConfiguration
	}
	return *pair, nil
}

type offlineImagePurposeQuotes struct {
	current *routeconfig.SharedModelService
	base    publicImagePlanningTestQuotes
}

func (q offlineImagePurposeQuotes) ReadImageGenerationOptions(ctx context.Context, id imageagent.ExecutionIdentity) ([]imageagent.ImageGenerationOption, error) {
	pair, err := q.current.ResolveImagePurposePair(ctx, id.TenantID)
	if err != nil {
		return nil, err
	}
	route := imageagent.ImageRouteSelection{BindingID: pair.SingleFill.Reference.ID, RevisionID: pair.SingleFill.ProfileVersion}
	return []imageagent.ImageGenerationOption{{Route: &route, UnitVersion: aicapability.AIPointMicrounitV1}}, nil
}

func (q offlineImagePurposeQuotes) ReadImageGenerationQuote(ctx context.Context, id imageagent.ExecutionIdentity, route *imageagent.ImageRouteSelection) (imageagent.ImageGenerationQuote, error) {
	pair, err := q.current.ResolveImagePurposePair(ctx, id.TenantID)
	if err != nil {
		return imageagent.ImageGenerationQuote{}, err
	}
	if route == nil || route.BindingID != pair.SingleFill.Reference.ID || route.RevisionID != pair.SingleFill.ProfileVersion {
		return imageagent.ImageGenerationQuote{}, routeconfig.ErrNeedsConfiguration
	}
	return q.base.ReadImageGenerationQuote(ctx, id, route)
}
