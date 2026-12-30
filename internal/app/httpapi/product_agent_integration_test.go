package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/analysis"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/selection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/shopdiagnosis"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/httpfixture"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/googleinteractions"
	resourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	agentstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agent"
	configstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agentconfig"
	assetstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/asset"
	reviewstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/review"
	skillstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/skill"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/skillauth"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/knowledge"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/materials"
	productasset "github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/contentagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/contentagent/scriptcompute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing/tools/sourceevidenceinspect"
	skill "github.com/henryxu1008/shuomi-ai-commerce/internal/skill"
	skillhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/skill/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type agentFixtureGrants struct {
	base        *titleGrants
	replacement *atomic.Bool
}

func (g agentFixtureGrants) Load(ctx context.Context, source workbenchcontext.GrantSource, r workbenchcontext.GrantRequest) (workbenchcontext.GrantResult, error) {
	result, err := g.base.Load(ctx, source, r)
	for n := range result.Grants {
		if g.base.chatOnly.Load() && r.Subject == "admin" && result.Grants[n].OrganizationID == "B" {
			result.Grants[n].Roles = []string{authz.EnterpriseRoleKey("B", 2)}
		}
		if g.base.acquisitionOnly.Load() && r.Subject == "admin" && result.Grants[n].OrganizationID == "B" {
			result.Grants[n].Roles = []string{authz.EnterpriseRoleKey("B", 1)}
		}
		if r.Subject == "reviewer" && result.Grants[n].OrganizationID == "B" {
			result.Grants[n].Roles = []string{"listingkit_admin"}
		}
		result.Grants[n].AuthorizationID = "member-" + result.Grants[n].OrganizationID + "-" + r.Subject
		if g.replacement != nil && g.replacement.Load() {
			result.Grants[n].AuthorizationID += "-replacement"
		}
	}
	return result, err
}
func (g agentFixtureGrants) Invalidate(actor, project string) { g.base.Invalidate(actor, project) }

type agentReserveHook struct {
	ProductAgentInvocationLedger
	afterReserve func()
}

func (l agentReserveHook) ReserveAIInvocationUsage(ctx context.Context, org, member, invocation string, tokens int64, at time.Time) error {
	err := l.ProductAgentInvocationLedger.ReserveAIInvocationUsage(ctx, org, member, invocation, tokens, at)
	if err == nil {
		l.afterReserve()
	}
	return err
}

type agentReleaseFailure struct {
	aicapability.InvocationUsageSettler
	aicapability.InvocationUsageReservation
}

type agentReleaseHook struct{ ProductAgentInvocationLedger }

func (l agentReleaseHook) SetUsageSettler(s aicapability.InvocationUsageSettler) {
	l.ProductAgentInvocationLedger.SetUsageSettler(agentReleaseFailure{InvocationUsageSettler: s, InvocationUsageReservation: s.(aicapability.InvocationUsageReservation)})
}

func (agentReleaseFailure) ReleaseAIInvocationUsage(context.Context, string, string) error {
	return errors.New("isolated unconfirmed release")
}

func TestProductAgentUsagePending(t *testing.T) {
	for _, reason := range []agent.StopReason{agent.StopModelUnknown, agent.StopExecutionOutcomeUnknown, agent.StopUsageUnknown} {
		require.True(t, productAgentUsagePending(agent.State{Phase: agent.Stopped, StopReason: reason}))
	}
	require.True(t, productAgentUsagePending(agent.State{Phase: agent.Running}))
	require.True(t, productAgentUsagePending(agent.State{PendingInvocationID: "unresolved"}))
	require.False(t, productAgentUsagePending(agent.State{Phase: agent.Stopped}))
}

// Use the public preview just as a member would. Do not synthesize a server
// digest or pass a provider, connection or model as a routing instruction.
func previewAgentStart(t *testing.T, server *httptest.Server, path, body string) string {
	t.Helper()
	var start map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(body), &start))
	request := map[string]json.RawMessage{}
	for _, field := range []string{"expectedModeRevision", "targetPlatform", "contentSelection", "ownSource"} {
		if value, ok := start[field]; ok {
			request[field] = value
		}
	}
	encoded, err := json.Marshal(request)
	require.NoError(t, err)
	status, raw, err := acquisitionHTTPRequest(server, http.MethodPost, path+"/model-preview", "admin", "B", "", string(encoded))
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, status, string(raw))
	var preview map[string]string
	require.NoError(t, json.Unmarshal(raw, &preview))
	require.Len(t, preview, 3, "only the selected model, billing mode and precondition are public")
	require.NotEmpty(t, preview["modelId"])
	require.Contains(t, []string{"platform_points", "usage_only"}, preview["billingMode"])
	require.Len(t, preview["digest"], 64)
	start["expectedModelDigest"], err = json.Marshal(preview["digest"])
	require.NoError(t, err)
	encoded, err = json.Marshal(start)
	require.NoError(t, err)
	return string(encoded)
}

func requireMissingAgentStart(t *testing.T, server *httptest.Server, path, key string) {
	t.Helper()
	status, body, err := acquisitionHTTPRequest(server, http.MethodGet, path+"/"+key, "admin", "B", "", "")
	require.NoError(t, err)
	require.Equal(t, http.StatusNotFound, status, string(body))
	require.JSONEq(t, `{"code":"AGENT_RUN_NOT_FOUND"}`, string(body))
}

func TestProductAgentAcquisitionToReviewUsesRealOwners(t *testing.T) {
	for _, mode := range []string{"observed canonical", "configuration", "guessed without tool", "asset only", "no quota", "revoked before dispatch", "release failed"} {
		t.Run(mode, func(t *testing.T) { testProductAgentOwners(t, mode) })
	}
}

func TestContentRuntimeSharesCurrentOwnersWithItsOwnDefinitionAndRoute(t *testing.T) {
	testProductAgentOwners(t, "content assembly")
}

func TestContentHTTPRunSavesFullProposalThroughRealOwners(t *testing.T) {
	testProductAgentOwners(t, "content flow")
}

func TestContentTitleOnlyUsesSkillAndCurrentOwnersWithoutAsset(t *testing.T) {
	testProductAgentOwners(t, "title-only skill content flow default")
}

func TestContentTitleOnlyRetainsFrozenMultifieldReceiptWithoutResumingIt(t *testing.T) {
	testProductAgentOwners(t, "content flow frozen-title-only")
}

func TestContentTitleOnlyRejectsNewMultifieldReviewButRetainsHistory(t *testing.T) {
	testProductAgentOwners(t, "content flow frozen-review-title-only")
}

func TestContentTitleOnlyRetainsExistingReviewReplayAndAdoption(t *testing.T) {
	testProductAgentOwners(t, "content flow frozen-existing-review-title-only")
}

func TestContentHTTPNativeAdoptionAndReadOnlyUseCurrentModes(t *testing.T) {
	for _, mode := range []string{"full_access", "auto_approve", "read_only"} {
		t.Run(mode, func(t *testing.T) { testProductAgentOwners(t, "content flow "+mode) })
	}
}

func TestContentHTTPNewWritesRecheckModeConfigurationAndMember(t *testing.T) {
	for _, change := range []string{"mode changed", "disabled", "member replaced"} {
		t.Run(change, func(t *testing.T) { testProductAgentOwners(t, "content flow authority "+change) })
	}
}

func TestContentHTTPUnresolvedDiagnosticsRemainReadableWithoutAdoption(t *testing.T) {
	for _, mode := range []string{"default", "read_only", "auto_approve", "full_access"} {
		t.Run(mode, func(t *testing.T) { testProductAgentOwners(t, "content flow unresolved "+mode) })
	}
}

func TestContentHTTPWarningsRemainReadableWithoutAdoption(t *testing.T) {
	for _, mode := range []string{"default", "full_access"} {
		t.Run(mode, func(t *testing.T) { testProductAgentOwners(t, "content flow warnings "+mode) })
	}
}

const nativeTitleFixturePayer = "native-title-fixture-payer"

func TestNativeTitleConfirmationUsesWorkbenchAndDirectLedger(t *testing.T) {
	testProductAgentOwners(t, "full runtime content flow chat platform-mini")
}

func TestNativeBailianTitleConfirmationUsesWorkbenchAndDirectLedger(t *testing.T) {
	testProductAgentOwners(t, "content flow chat")
}

func TestNativeBailianTitleDiagnosticsUsesWorkbenchAndDirectLedger(t *testing.T) {
	testProductAgentOwners(t, "content flow chat")
	for _, scenario := range []string{"invalid tool", "contradictory usage", "settlement ack lost", "run checkpoint interrupted"} {
		t.Run(scenario, func(t *testing.T) { testProductAgentOwners(t, "content flow chat") })
	}
}

func TestPlatformChannelChatUsesConsumerLedger(t *testing.T) {
	testProductAgentOwners(t, "full runtime content flow chat platform-mini")
}

func TestProductAgentKeepsUnpriceableCacheUsageReserved(t *testing.T) {
	for _, scenario := range []string{"missing cache count", "cache without rate"} {
		t.Run(scenario, func(t *testing.T) {
			testProductAgentOwners(t, scenario)
		})
	}
}

func TestProductAgentFixtureReadsUploadBeforeReply(t *testing.T) {
	// The second supply-content POST includes the first tool's evidence. Split
	// it beyond the initial HTTP buffer and use the single-send connection mode.
	const prefix = `{"messages":[{"content":"`
	tail := strings.Repeat("x", 10<<10) + `"}]}`
	remaining := strings.NewReader(tail)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", io.MultiReader(strings.NewReader(prefix), remaining))
	req.Close = true
	req.ContentLength = int64(len(prefix) + len(tail))
	rec := httptest.NewRecorder()
	httpfixture.AfterUpload(func(w http.ResponseWriter, r *http.Request) {
		assert.Zero(t, remaining.Len(), "provider replied before the upload finished")
		raw, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.Equal(t, prefix+tail, string(raw), "request-inspecting fixtures still need the original body")
		w.WriteHeader(http.StatusOK)
	}).ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	// A truncated upload must not advance the fixture's scripted response.
	req = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(prefix))
	req.Close = true
	req.ContentLength += int64(len(tail))
	rec = httptest.NewRecorder()
	httpfixture.AfterUpload(func(http.ResponseWriter, *http.Request) {
		t.Error("incomplete request reached the provider")
	}).ServeHTTP(rec, req)
	require.Equal(t, http.StatusBadRequest, rec.Code)
}

func testProductAgentOwners(t *testing.T, mode string, imageProvider ...string) {
	testProductAgentOwnersWithTitleRehearsal(t, mode, nil, imageProvider...)
}

func testProductAgentOwnersWithTitleRehearsal(t *testing.T, mode string, rehearsal *titleRehearsal, imageProvider ...string) {
	testProductAgentOwnersWithPlanning(t, mode, rehearsal, nil, imageProvider...)
}

type productPlanningFixture func(*ProductAgentDependencies, *atomic.Int32) func(testing.TB, string)

func testProductAgentOwnersWithPlanning(t *testing.T, mode string, rehearsal *titleRehearsal, sharedPlanning productPlanningFixture, imageProvider ...string) {
	testProductAgentOwnersWithFixtures(t, mode, rehearsal, sharedPlanning, nil, imageProvider...)
}

func testProductAgentOwnersWithFixtures(t *testing.T, mode string, rehearsal *titleRehearsal, sharedPlanning productPlanningFixture,
	contentFixture *productContentHTTPFixture, imageProvider ...string,
) {
	mode, unifiedADK := strings.CutPrefix(mode, "unified adk ")
	mode, lowOwnTitleBudget := strings.CutSuffix(mode, " low task budget")
	mode, miniAllocation := strings.CutSuffix(mode, " mini budget allocation")
	mode, turnBudgetFixture := strings.CutSuffix(mode, " turn budget")
	mode, standaloneSkillBudget := strings.CutSuffix(mode, " standalone skill budget")
	mode, storeBudgetFixture := strings.CutSuffix(mode, " store route budget")
	mode, chatImageBudgetFixture := strings.CutSuffix(mode, " image question budget")
	ownedImageAnalysis := mode == "owned image analysis"
	ownedImageIntake := mode == "own intake" && len(imageProvider) > 0 && imageProvider[0] == "owned intake"
	if ownedImageAnalysis {
		mode = "image analysis"
	}
	unpriceableCache := mode == "missing cache count" || mode == "cache without rate"
	managedCompatible := mode == "content flow chat managed-compatible"
	platformRuntime := mode == "full runtime content flow chat platform-mini"
	nativeBailianDiagnostics := strings.HasPrefix(t.Name(), "TestNativeBailianTitleDiagnosticsUsesWorkbenchAndDirectLedger")
	nativeBailianTitle := nativeBailianDiagnostics || t.Name() == "TestNativeBailianTitleConfirmationUsesWorkbenchAndDirectLedger" || usesFormalAcquisitionTitleFixture(t)
	titleHistory := contentFixture != nil && contentFixture.titleHistory != nil
	nativeTitle := nativeBailianTitle || titleHistory || t.Name() == "TestNativeTitleConfirmationUsesWorkbenchAndDirectLedger"
	nativeSellingPoints := strings.HasPrefix(t.Name(), "TestNativeSellingPointsUsesWorkbenchAndDirectLedger/")
	nativeDescription := strings.HasPrefix(t.Name(), "TestNativeDescriptionUsesWorkbenchAndDirectLedger/")
	managedRuntime := mode == "full runtime content flow chat managed-mini" || managedCompatible || platformRuntime
	managedTemplate := ""
	if managedRuntime {
		managedTemplate = credential.OfficialMiniTemplate
	}
	if managedCompatible {
		managedTemplate = credential.CompatibleMiniTemplate
	}
	miniRuntime := mode == "full runtime content flow chat mini" || managedRuntime
	fullRuntime := strings.HasPrefix(mode, "full runtime ")
	mode = strings.TrimPrefix(mode, "full runtime ")
	if miniRuntime {
		mode = "content flow chat"
	}
	failure := ""
	if strings.HasPrefix(mode, "owned selection/") || strings.HasPrefix(mode, "owned research/") {
		mode, failure, _ = strings.Cut(mode, "/")
	}
	ownedDecision := mode == "owned research" || mode == "owned selection"
	if ownedDecision {
		mode = strings.TrimPrefix(mode, "owned ")
		managedTemplate = credential.OfficialMiniTemplate
	}
	zeroReferenceUsage := mode == "research zero"
	if zeroReferenceUsage {
		mode = "research"
	}
	frozenTitleOnly := mode == "content flow frozen-title-only"
	frozenReviewTitleOnly := mode == "content flow frozen-review-title-only"
	frozenExistingReviewTitleOnly := mode == "content flow frozen-existing-review-title-only"
	if frozenTitleOnly || frozenReviewTitleOnly || frozenExistingReviewTitleOnly {
		mode = "content flow"
	}
	mode, contentTitleOnly := strings.CutPrefix(mode, "title-only ")
	directOwnTitle := mode == "own content default"
	withSkill := strings.Contains(mode, "skill ")
	mode = strings.Replace(mode, "skill ", "", 1)
	withScript := strings.Contains(mode, "script ")
	mode = strings.Replace(mode, "script ", "", 1)
	qwenScript := strings.HasSuffix(mode, " qwen-script") || strings.HasSuffix(mode, " qwen-source")
	withQwenSource := strings.HasSuffix(mode, " qwen-source")
	mode = strings.TrimSuffix(strings.TrimSuffix(mode, " qwen-script"), " qwen-source")
	estimatedBudget := strings.HasSuffix(mode, " estimated budget")
	mode = strings.TrimSuffix(mode, " estimated budget")
	dynamicBudget := strings.HasSuffix(mode, " dynamic budget") || estimatedBudget
	mode = strings.TrimSuffix(mode, " dynamic budget")
	qwenShared := mode == "own content chat qwen shared planning"
	qwenDaily := nativeBailianTitle || mode == "own content chat qwen daily" || qwenShared
	chatTasks := mode == "content flow chat" || mode == "content flow chat scheduled" || strings.HasPrefix(mode, "own content chat")
	f := newAcquisitionHTTPFixture(t)
	if titleHistory {
		contentFixture.titleHistory.seed(t, f)
	}
	if usesDualTenantPlatformTextFixture(t) {
		f.grants.orgByActor = map[string]string{"admin": "B", "admin2": "A"}
	}
	if nativeBailianDiagnostics {
		provider := f.provider
		f.provider = acquisitionHTTPProviderFunc(func(ctx context.Context, source sourcing.AcquisitionSource) (sourcing.AcquisitionEvidence, error) {
			evidence, err := provider.Acquire(ctx, source)
			evidence.Warnings = append(evidence.Warnings, sourcing.SourceWarning{Code: "title_source_incomplete", Field: "title"})
			return evidence, err
		})
	}
	if unifiedADK && !lowOwnTitleBudget && !strings.HasPrefix(t.Name(), "TestUnifiedSavedProductContentHTTPConfirmedEvidence") {
		t.Cleanup(func() {
			if t.Failed() {
				return
			}
			var records []struct{ Payload []byte }
			require.NoError(t, f.owner.Table("product_agent_runs").Select("payload").Find(&records).Error)
			if proposalToDraftFixture(t) {
				expected := 1
				if continuousDraftBrowser(t) {
					expected += 2
				}
				require.Equal(t, expected, len(records), "only explicit material submissions may start a model run")
				return
			}
			if strings.Contains(t.Name(), "/own-proposal/") {
				expected := 6 // Two v1, three v2 and one failed manual retry.
				expected += 2 // One more invalid v2 and its claimed, but never dispatched, retry.
				if strings.Contains(t.Name(), "/frozen-output/") {
					expected++
				} // Manual recovery of a historical v2 failure.
				require.Equal(t, expected, len(records), "replays, reads and a revoked retry cannot start additional Runs")
				return
			}
			if strings.Contains(t.Name(), "/research-goal/") {
				require.Len(t, records, 1)
				var run agent.Record
				require.NoError(t, json.Unmarshal(records[0].Payload, &run))
				require.Equal(t, agent.MessageGoalContextKind, run.State.Request.Binding.ContextKind)
				return
			}
			if isChatOwnIntakeFixture(t) || strings.Contains(t.Name(), "/skip-all/natural-goal/") {
				require.Empty(t, records, "explicit product intake or skipping optional fields must not start a content run")
				return
			}
			require.NotEmpty(t, records, "the fixture must reach the Agent Run owner")
			for _, row := range records {
				var record agent.Record
				require.NoError(t, json.Unmarshal(row.Payload, &record))
				wantRuntime := agent.RuntimeADKV2
				if directOwnTitle {
					wantRuntime = agent.RuntimeADKFixedReadV2
				}
				require.Equal(t, wantRuntime, record.State.Request.RuntimeVersion, record.State.RunID)
			}
		})
	}
	if withSkill {
		pool, e := f.owner.DB()
		require.NoError(t, e)
		pool.SetMaxOpenConns(8)
	}
	fixtureActor := "admin"
	if strings.HasPrefix(mode, "supply ") || strings.HasPrefix(mode, "permission ") {
		fixtureActor = "admin"
	}
	googleTitle := mode == "google knowledge"
	canonicalMode := mode == "observed canonical" || mode == "image advice" || strings.HasPrefix(mode, "title historical ") || mode == "configuration" || mode == "knowledge" || googleTitle || strings.HasPrefix(mode, "supply ") || strings.HasPrefix(mode, "permission ")
	var kf *consumerKnowledgeFixture
	if mode == "knowledge" || googleTitle || qwenDaily {
		kf = newConsumerKnowledgeFixture(t, f.owner)
	}
	var op acquisitionResultDTO
	if rehearsal == nil {
		acquisitionServer := f.server(t)
		op = acquisitionHTTPCall(t, acquisitionServer, "POST", productAcquisitionBase, fixtureActor, "B", uuid.NewString(), `{"source":"https://detail.1688.com/offer/981645030344.html"}`, 200)
	}
	require.NoError(t, reviewstore.InstallSchema(f.owner))
	require.NoError(t, agentstore.InstallSchema(f.owner))
	require.NoError(t, configstore.InstallSchema(f.owner))
	if withSkill {
		require.NoError(t, skillstore.InstallSchema(context.Background(), f.owner))
	}
	configuration, configErr := configstore.New(f.owner)
	require.NoError(t, configErr)
	_, configErr = configuration.Execute(context.Background(), agentconfig.Command{Scope: agent.Scope{OrganizationID: "B", ActorID: "admin"}, Key: uuid.NewString(), AgentID: "product.title.agent", Operation: "enable", Absent: true})
	require.NoError(t, configErr)
	if !contentTitleOnly && (!chatTasks || fullRuntime) {
		require.NoError(t, assetstore.AutoMigrate(f.owner))
	}
	if !contentTitleOnly && (!chatTasks || fullRuntime) && rehearsal == nil {
		assets, err := assetstore.NewRepository(f.owner)
		require.NoError(t, err)
		version, err := strconv.ParseUint(op.CatalogVersion, 10, 64)
		require.NoError(t, err)
		_, err = assets.CommitApproval(context.Background(), productasset.ApprovalCommit{TenantID: "B", ProductKey: op.ProductKey, TargetPlatform: "shein", SourceSnapshotVersion: version, ActionID: "approved-for-shein", Assets: []productasset.ApprovedAsset{{ID: "approved-shein-main", RunID: "image-run", PlanRevision: 1, SlotID: "main", Attempt: 1, Role: productasset.RoleMain, URL: "https://cdn.example.test/shein.png"}}})
		require.NoError(t, err)
	}
	require.NoError(t, aistore.AutoMigrateInvocationLedger(f.owner))
	require.NoError(t, installHTTPChannelFixture(f.owner))
	require.NoError(t, resourceadapter.AutoMigrate(f.owner))
	now := time.Now().UTC()
	limit, err := resourceadapter.NewGormMemberLimitRepository(f.owner, resourceadapter.TransactionConfig{})
	require.NoError(t, err)
	pointBudget := int64(10_000_000)
	if miniRuntime {
		pointBudget = 24_005_694
	}
	if strings.HasPrefix(mode, "own content chat qwen pilot") {
		pointBudget = 30_000_000
	}
	if qwenDaily || qwenScript {
		pointBudget = 30_000_000
	}
	if mode == "own intake" {
		pointBudget = 30_000_000
	}
	if contentFixture != nil && contentFixture.commerceTaskFunds > 0 {
		pointBudget = contentFixture.commerceTaskFunds
	}
	if rehearsal != nil && rehearsal.pilot {
		pointBudget = 4_000_000_000
	}
	_, err = limit.SetMonthlyLimit(context.Background(), orgresource.SetMemberLimitExecution{UnitVersion: "ai-micropoint-v1", OrganizationID: "B", MemberID: "member-B-" + fixtureActor, ActorID: "admin", OperationID: "point-limit", Target: pointBudget})
	require.NoError(t, err)
	require.NoError(t, f.owner.Exec("INSERT INTO saas_organization_resource_buckets (quantity_unit,organization_id,resource_type,available,allocated,reserved,consumed,created_at,updated_at) VALUES ('ai-micropoint-v1',?,?,?,?,?,?,?,?)", "B", "ai_point", pointBudget, 0, 0, 0, now, now).Error)
	if usesDualTenantPlatformTextFixture(t) {
		_, err := limit.SetMonthlyLimit(context.Background(), orgresource.SetMemberLimitExecution{UnitVersion: "ai-micropoint-v1", OrganizationID: "A", MemberID: "member-A-admin2", ActorID: "admin2", OperationID: "point-limit", Target: pointBudget})
		require.NoError(t, err)
		require.NoError(t, f.owner.Exec("INSERT INTO saas_organization_resource_buckets (quantity_unit,organization_id,resource_type,available,allocated,reserved,consumed,created_at,updated_at) VALUES ('ai-micropoint-v1',?,?,?,?,?,?,?,?)", "A", "ai_point", pointBudget, 0, 0, 0, now, now).Error)
	}
	platformTitle := contentFixture != nil && contentFixture.setupPlatformTitle != nil
	ownedRuntime := managedRuntime && !platformRuntime && !platformTitle || ownedDecision
	if ownedRuntime && !(contentFixture != nil && contentFixture.commerceTaskFunds > 0) {
		require.NoError(t, f.owner.Exec("UPDATE saas_organization_resource_buckets SET available=0 WHERE organization_id='B' AND resource_type='ai_point'").Error)
		require.NoError(t, f.owner.Exec("INSERT INTO saas_member_ai_point_months (quantity_unit,organization_id,member_id,month_start,reserved,consumed) VALUES ('ai-micropoint-v1',?,?,?,?,?) ON CONFLICT (organization_id,member_id,month_start) DO UPDATE SET consumed=EXCLUDED.consumed",
			"B", "member-B-"+fixtureActor, time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC), 0, pointBudget).Error)
	}
	if mode == "no quota" {
		require.NoError(t, f.owner.Exec("UPDATE saas_member_ai_point_limits SET monthly_limit = 1 WHERE organization_id = 'B'").Error)
	}
	var calls, plannerCalls atomic.Int32
	provider := httptest.NewServer(httpfixture.AfterUpload(func(w http.ResponseWriter, r *http.Request) {
		if withScript {
			raw, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			require.NotContains(t, string(raw), "SCRIPT_PRIVATE_MARKER")
			require.NotContains(t, string(raw), "execution.json")
			r.Body = io.NopCloser(strings.NewReader(string(raw)))
		}
		if (fullRuntime || managedCompatible) && chatTasks {
			raw, e := io.ReadAll(r.Body)
			require.NoError(t, e)
			r.Body = io.NopCloser(strings.NewReader(string(raw)))
			if nativeTitle {
				require.Contains(t, string(raw), "Draft only the English title of the exact saved product", "this isolated Chat entry must never fall back to the legacy planner or executor")
				calls.Add(1)
				require.Contains(t, string(raw), "inspect_product_source")
				if titleHistory {
					contentFixture.titleHistory.requests <- raw
				}
				replyNativeTitleFixture(t, w, raw)
				return
			}
			if chatImageBudgetFixture && strings.Contains(string(raw), chatImageQuestionSystem) {
				calls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"chat-image-fixture","model":"gpt-5.4-mini-2026-03-17","choices":[{"message":{"content":"已按顺序查看两张图片。"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1200,"completion_tokens":10,"total_tokens":1210,"prompt_tokens_details":{"cached_tokens":0}}}`))
				return
			}
			allocationRequest := miniAllocation && (strings.Contains(string(raw), miniAllocationFixtureGoal) || strings.Contains(string(raw), miniDescriptionGoal))
			if miniRuntime {
				var wire map[string]json.RawMessage
				require.NoError(t, json.Unmarshal(raw, &wire))
				require.JSONEq(t, `"gpt-5.4-mini-2026-03-17"`, string(wire["model"]))
				if allocationRequest || turnBudgetFixture || storeBudgetFixture || standaloneSkillBudget {
					var output int
					require.NoError(t, json.Unmarshal(wire["max_completion_tokens"], &output))
					require.Positive(t, output)
					require.LessOrEqual(t, output, 512)
				} else {
					require.JSONEq(t, `512`, string(wire["max_completion_tokens"]))
				}
				require.NotContains(t, wire, "max_tokens")
				require.JSONEq(t, `"none"`, string(wire["reasoning_effort"]))
				require.JSONEq(t, `false`, string(wire["store"]))
			}
			if strings.Contains(string(raw), "Classify the user's current question only") {
				if storeBudgetFixture {
					calls.Add(1)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"route-fixture","model":"gpt-5.4-mini-2026-03-17","choices":[{"message":{"content":"{\"kind\":\"STORE_OVERVIEW\",\"status\":\"ALL_NON_DELETED\"}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30,"prompt_tokens_details":{"cached_tokens":0}}}`))
				return
			}
			if managedRuntime && strings.Contains(string(raw), "Identify the intent of the current Chat message") {
				if turnBudgetFixture {
					calls.Add(1)
				}
				decision := `{"kind":"STORE_OVERVIEW","status":"ALL_NON_DELETED"}`
				if strings.Contains(string(raw), "创建标题技能") {
					decision = `{"kind":"CREATE_TITLE_SKILL","status":""}`
					if turnBudgetFixture {
						var request struct{ Messages []struct{ Content string } }
						require.NoError(t, json.Unmarshal(raw, &request))
						require.NotEmpty(t, request.Messages)
						var facts struct {
							AvailableCreator *aiworkbench.ChatSkillReference
						}
						require.NoError(t, json.Unmarshal([]byte(request.Messages[len(request.Messages)-1].Content), &facts))
						if facts.AvailableCreator == nil {
							decision = `{"kind":"CLARIFY","status":""}`
						}
					}
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprintf(w, `{"id":"intent-fixture","model":"gpt-5.4-mini-2026-03-17","choices":[{"message":{"content":%q},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30,"prompt_tokens_details":{"cached_tokens":0}}}`, decision)
				return
			}
			if managedRuntime && (strings.Contains(string(raw), "Draft one personal product-title skill") ||
				strings.Contains(string(raw), "Draft one personal text skill")) {
				if turnBudgetFixture || standaloneSkillBudget {
					calls.Add(1)
				}
				draft := `{"name":"fixture-title","displayName":"模拟标题技能","description":"保留产品事实","instructions":"保留核实后的型号。"}`
				w.Header().Set("Content-Type", "application/json")
				_, _ = fmt.Fprintf(w, `{"id":"authoring-fixture","model":"gpt-5.4-mini-2026-03-17","choices":[{"message":{"content":%q},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30,"prompt_tokens_details":{"cached_tokens":0}}}`, draft)
				return
			}
			if standaloneSkillBudget && strings.Contains(string(raw), "Process only the supplied text using the personal skill") {
				calls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"text-skill-fixture","model":"gpt-5.4-mini-2026-03-17","choices":[{"message":{"content":"已核对商品备注"},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30,"prompt_tokens_details":{"cached_tokens":0}}}`))
				return
			}
			if allocationRequest {
				if contentFixture != nil && contentFixture.ownTitleWire != nil {
					contentFixture.ownTitleWire <- raw
				}
				goal, field := miniAllocationFixtureGoal, "title"
				if strings.Contains(string(raw), miniDescriptionGoal) {
					goal, field = miniDescriptionGoal, "description"
				}
				const reply = `{"id":"mini-allocation-fixture","model":"gpt-5.4-mini-2026-03-17","choices":[{"message":{"content":%q},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30,"prompt_tokens_details":{"cached_tokens":0}}}`
				w.Header().Set("Content-Type", "application/json")
				if strings.Contains(string(raw), "Plan one content suggestion for the exact server-selected subject") {
					plannerCalls.Add(1)
					_, _ = fmt.Fprintf(w, reply, `{"mode":"READY","assistant_text":"Review the planned content","goal_summary":"`+goal+`"}`)
				} else if calls.Add(1)%2 == 1 {
					_, _ = fmt.Fprintf(w, reply, `{"Kind":"tool","Tool":{"ID":"product.canonical.inspect","Version":"v2.0.0"}}`)
				} else {
					_, _ = fmt.Fprintf(w, reply, ownContentFixtureProposal(t, r, field))
				}
				return
			}
			if strings.Contains(string(raw), "Plan one content suggestion for the exact server-selected subject") {
				plannerCalls.Add(1)
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"id":"planner-fixture","model":"gpt-5.4-mini-2026-03-17","choices":[{"message":{"content":"{\"mode\":\"READY\",\"assistant_text\":\"请确认内容方案\",\"goal_summary\":\"整理商品内容\"}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30,"prompt_tokens_details":{"cached_tokens":0}}}`))
				return
			}
		}
		if rehearsal != nil {
			rehearsal.reply(w, r)
			return
		}
		if mode == "research" || mode == "selection" {
			raw, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			var request map[string]json.RawMessage
			require.NoError(t, json.Unmarshal(raw, &request))
			if ownedDecision {
				var format struct {
					Type       string
					JSONSchema struct {
						Name   string
						Strict bool
						Schema json.RawMessage
					} `json:"json_schema"`
				}
				assert.NoError(t, json.Unmarshal(request["response_format"], &format))
				assert.Equal(t, "json_schema", format.Type)
				assert.True(t, format.JSONSchema.Strict)
				assert.Contains(t, format.JSONSchema.Name, mode)
				if calls.Load() == 0 {
					assert.Contains(t, string(format.JSONSchema.Schema), "product."+mode+".inspect")
					assert.NotContains(t, string(format.JSONSchema.Schema), "DomainProposal")
				} else {
					assert.Contains(t, string(format.JSONSchema.Schema), "DomainProposal")
					assert.NotContains(t, string(format.JSONSchema.Schema), ".inspect")
				}
			} else {
				require.NotContains(t, request, "response_format")
				require.Equal(t, "false", string(request["enable_thinking"]))
				require.JSONEq(t, `"deepseek-v4.1-flash"`, string(request["model"]))
			}
			r.Body = io.NopCloser(strings.NewReader(string(raw)))
		}
		if withSkill {
			raw, e := io.ReadAll(r.Body)
			require.NoError(t, e)
			require.Contains(t, string(raw), "Normalize exact saved facts")
			require.Contains(t, string(raw), "references/style.md")
			r.Body = io.NopCloser(strings.NewReader(string(raw)))
		}
		step := calls.Add(1)
		resumeMaterials := strings.HasPrefix(mode, "supply materials") && strings.HasSuffix(mode, "resume-feedback")
		readMaterials := step == 1 || !resumeMaterials && step%2 == 1
		cycle := step
		if strings.HasPrefix(mode, "supply ") {
			cycle = (step-1)%4 + 1
		}
		var citationID string
		if kf != nil {
			var request struct {
				Input    string `json:"input"`
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
			if googleTitle {
				var prompt struct{ Knowledge *knowledge.ContextBundle }
				if json.Unmarshal([]byte(request.Input), &prompt) == nil && prompt.Knowledge != nil {
					require.Len(t, prompt.Knowledge.Entries, 1)
					citationID = prompt.Knowledge.Entries[0].Citation.ID
				}
			}
			for _, message := range request.Messages {
				var prompt struct{ Knowledge *knowledge.ContextBundle }
				if json.Unmarshal([]byte(message.Content), &prompt) == nil && prompt.Knowledge != nil {
					require.Len(t, prompt.Knowledge.Entries, 1)
					require.Equal(t, "Frozen brand text", prompt.Knowledge.Entries[0].Text)
					citationID = prompt.Knowledge.Entries[0].Citation.ID
				}
			}
			require.NotEmpty(t, citationID)
		}
		var content string
		switch {
		case mode == "diagnosis" && step == 1:
			content = `{"Kind":"tool","Tool":{"ID":"shop.operations-diagnosis.inspect","Version":"v1.0.0"}}`
		case mode == "diagnosis":
			var wire struct {
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&wire))
			var disclosure shopdiagnosis.Inspection
			for _, message := range wire.Messages {
				var prompt struct {
					Input struct {
						History []struct{ Output json.RawMessage }
					}
				}
				if json.Unmarshal([]byte(message.Content), &prompt) == nil {
					for _, observed := range prompt.Input.History {
						if got, err := shopdiagnosis.ParseInspection(observed.Output); err == nil {
							disclosure = got
						}
					}
				}
			}
			require.NotEmpty(t, disclosure.Facts)
			proposal := shopdiagnosis.Proposal{Overview: "根据保存经营事实核对成本", Recommendations: []shopdiagnosis.Recommendation{{Advice: "核对本期人工录入成本", EvidenceIDs: []string{disclosure.Facts[0].ID}}}}
			action, err := json.Marshal(agent.Action{Kind: "propose", DomainProposal: &agent.DomainProposal{Kind: agentconfig.DiagnosisProposalKind, Payload: mustSelectionJSON(t, proposal)}})
			require.NoError(t, err)
			content = string(action)
		case mode == "research" && step == 1:
			content = `{"Kind":"tool","Tool":{"ID":"product.research.inspect","Version":"v1.0.0"}}`
		case mode == "research":
			var wire struct {
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&wire))
			var disclosure analysis.Inspection
			for _, message := range wire.Messages {
				var prompt struct {
					Input struct {
						History []struct{ Output json.RawMessage }
					}
				}
				if json.Unmarshal([]byte(message.Content), &prompt) == nil {
					for _, observed := range prompt.Input.History {
						if got, err := analysis.ParseInspection(observed.Output); err == nil {
							disclosure = got
						}
					}
				}
			}
			require.Len(t, disclosure.Candidates, 2, "proposal must cite the actual tool disclosure")
			proposal := analysis.Proposal{Overview: "核对所选观察并补充缺项", OverviewEvidenceIDs: []string{disclosure.Candidates[0].Facts[0].ID}, RecommendedCandidateID: disclosure.Candidates[0].Research.CandidateID, Assessments: []analysis.Assessment{{CandidateID: disclosure.Candidates[0].Research.CandidateID, Recommendation: "RESEARCH_MORE", Advice: "核对完整成本后再决定", EvidenceIDs: []string{disclosure.Candidates[0].Facts[0].ID}}}}
			action, err := json.Marshal(agent.Action{Kind: "propose", DomainProposal: &agent.DomainProposal{Kind: agentconfig.ResearchProposalKind, Payload: mustSelectionJSON(t, proposal)}})
			require.NoError(t, err)
			content = string(action)
		case mode == "selection" && step == 1:
			content = `{"Kind":"tool","Tool":{"ID":"product.selection.inspect","Version":"v1.0.0"}}`
		case mode == "selection":
			var wire struct {
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&wire))
			var disclosure selection.Inspection
			for _, message := range wire.Messages {
				var prompt struct {
					Input struct {
						History []struct{ Output json.RawMessage }
					}
				}
				if json.Unmarshal([]byte(message.Content), &prompt) == nil {
					for _, observed := range prompt.Input.History {
						if got, err := selection.ParseInspection(observed.Output); err == nil {
							disclosure = got
						}
					}
				}
			}
			require.Len(t, disclosure.Products, 2, "proposal must cite the actual tool disclosure")
			proposal := selection.Proposal{Overview: "根据已保存资料，先核实完整成本", RecommendedItemID: disclosure.Products[0].Ref.ItemID, Assessments: []selection.Assessment{{ItemID: disclosure.Products[0].Ref.ItemID, Advice: "先核实今日供货条件", EvidenceIDs: []string{disclosure.Products[0].Facts[0].ID}}}}
			if wanted := selectionTraceCitation(t); wanted != "" {
				var cited []string
				for _, fact := range disclosure.Products[0].Facts {
					if fact.Path == wanted {
						cited = append(cited, fact.ID)
					}
				}
				require.Len(t, cited, 1)
				proposal.Assessments[0].EvidenceIDs = cited
			}
			if strings.HasPrefix(t.Name(), "TestSavedSelectionListingAdvice/no-winner") {
				proposal.RecommendedItemID = ""
			}
			if strings.HasPrefix(t.Name(), "TestSavedSelectionListingAdvice/non-own") {
				for _, p := range disclosure.Products {
					if p.SourceKind != "own" {
						proposal.RecommendedItemID = p.Ref.ItemID
						proposal.Assessments[0].ItemID = p.Ref.ItemID
						proposal.Assessments[0].EvidenceIDs = []string{p.Facts[0].ID}
					}
				}
			}
			if failure == "foreign-id" {
				proposal.RecommendedItemID = "outside"
			}
			if failure == "cross-evidence" {
				proposal.Assessments[0].EvidenceIDs[0] = disclosure.Products[1].Facts[0].ID
			}
			action, err := json.Marshal(agent.Action{Kind: "propose", DomainProposal: &agent.DomainProposal{Kind: agentconfig.SelectionProposalKind, Payload: mustSelectionJSON(t, proposal)}})
			require.NoError(t, err)
			content = string(action)
		case resumeMaterials && step == 2:
			content = `{"Kind":"interrupt","Unresolved":["请补充当前资料核对意见"]}`
		case strings.HasPrefix(mode, "supply materials") && strings.Contains(mode, "candidate-rules") && readMaterials:
			content = `{"Kind":"tool","Tool":{"ID":"listing.materials.rules.query","Version":"v1.0.0"}}`
		case strings.HasPrefix(mode, "supply materials") && strings.Contains(mode, "candidate-rules"):
			var wire struct {
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&wire))
			var observed materials.CandidateRulesDisclosure
			for _, message := range wire.Messages {
				var prompt struct {
					Input        struct{ History []agent.Observation }
					AllowedTools []commercetool.ToolRef
				}
				if json.Unmarshal([]byte(message.Content), &prompt) != nil || len(prompt.Input.History) == 0 {
					continue
				}
				require.Equal(t, []commercetool.ToolRef{materials.RulesToolRef()}, prompt.AllowedTools)
				for _, o := range prompt.Input.History {
					if d, e := materials.ParseCandidateRulesDisclosure(o.Output); e == nil {
						observed = d
					}
				}
			}
			require.NotEmpty(t, observed.EvidenceID)
			payload := materials.DomainResult{Purpose: materials.CategoryRulesPurpose, Explanation: &materials.RuleExplanation{SchemaVersion: materials.RuleExplanationSchema, Summary: "该候选类目基础模板可核对，具体属性关联条件仍未评价。", References: []materials.RuleExplanationRef{{EvidenceID: observed.EvidenceID, CallID: observed.Evidence.CallID, RuleDigest: observed.Evidence.RuleDigest}}, Unknowns: []string{"未检查实际图片或完整刊登条件"}}}
			content = string(mustMaterialsJSON(t, agent.Action{Kind: "propose", DomainProposal: &agent.DomainProposal{Kind: agentconfig.MaterialsProposalKind, Payload: mustMaterialsJSON(t, payload)}}))
		case strings.HasPrefix(mode, "supply materials") && readMaterials:
			content = `{"Kind":"tool","Tool":{"ID":"listing.materials.inspect","Version":"v3.0.0"}}`
		case strings.HasPrefix(mode, "supply materials"):
			var wire struct {
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			}
			require.NoError(t, json.NewDecoder(r.Body).Decode(&wire))
			var evidence string
			for _, message := range wire.Messages {
				var prompt struct {
					Input struct {
						History []struct {
							Output struct {
								EvidenceID string `json:"evidenceId"`
							}
						}
					}
				}
				if json.Unmarshal([]byte(message.Content), &prompt) == nil {
					for _, step := range prompt.Input.History {
						if step.Output.EvidenceID != "" {
							evidence = step.Output.EvidenceID
						}
					}
				}
			}
			require.NotEmpty(t, evidence, "proposal cites the actual bounded disclosure")
			content = `{"Kind":"propose","DomainProposal":{"Kind":"listing-materials-v2","Payload":{"purpose":"materials-edit","proposal":{"brandCode":"fixture-brand","evidenceIds":["` + evidence + `"]}}}}`
			if strings.Contains(mode, "receipt collision") {
				var action map[string]any
				require.NoError(t, json.Unmarshal([]byte(content), &action))
				notes := make([]string, 4096)
				action["Unresolved"] = notes
				encoded, err := json.Marshal(action)
				require.NoError(t, err)
				var admitted agent.Action
				require.NoError(t, json.Unmarshal(encoded, &admitted))
				require.NoError(t, (materials.ModelAdmission{}).ValidateAction(admitted))
				content = string(encoded)
			}
			if strings.Contains(mode, " qualified") {
				content = `{"Kind":"propose","DomainProposal":{"Kind":"listing-materials-v2","Payload":{"purpose":"materials-edit","proposal":{"images":[{"group":"skc","skc":0,"sku":0,"asset_id":"qualified-main","sort":1,"type":1},{"group":"skc","skc":0,"sku":0,"asset_id":"qualified-detail","sort":3,"type":2},{"group":"skc","skc":0,"sku":0,"asset_id":"qualified-square","sort":2,"type":5}],"evidenceIds":["` + evidence + `"]}}}}`
			}
		case directOwnTitle:
			wire, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			require.Contains(t, string(wire), "Use only the facts and source identifiers in the already-observed product history.")
			require.Contains(t, string(wire), "Propose only the title in OutputContract.targetLanguage")
			require.Contains(t, string(wire), `\"targetLanguage\":\"de-DE\"`)
			require.Contains(t, string(wire), `\"AllowedTools\":null`)
			require.Contains(t, string(wire), "diagnostics_partial")
			require.NotContains(t, string(wire), "requested_reference")
			r.Body = io.NopCloser(strings.NewReader(string(wire)))
			content = strings.Replace(ownContentFixtureProposal(t, r), "Reviewed own product title", "Gespeichertes Produkt", 1)
		case (strings.HasPrefix(mode, "content flow") || strings.HasPrefix(mode, "own content ") || mode == "supply content") && ((miniRuntime && (step-1)%2 == 0) || (!miniRuntime && (step-1)%3 == 0)):
			content = `{"Kind":"tool","Tool":{"ID":"product.canonical.inspect","Version":"v2.0.0"}}`
		case (strings.HasPrefix(mode, "content flow") || strings.HasPrefix(mode, "own content ") || mode == "supply content") && !miniRuntime && (step-1)%3 == 1:
			content = `{"Kind":"tool","Tool":{"ID":"product.source-evidence.inspect","Version":"v2.0.0"}}`
		case mode == "own content chat scheduled recovery":
			content = ownContentFixtureProposal(t, r, "title")
			if step == 3 {
				content = `{"Kind":"interrupt","Unresolved":["confirm the original title fields"]}`
			}
		case strings.HasPrefix(mode, "own content "):
			if chatTasks {
				content = ownContentFixtureProposal(t, r, "description", "selling_points")
			} else {
				content = ownContentFixtureProposal(t, r)
			}
		case strings.HasPrefix(mode, "content flow") || mode == "supply content":
			content = `{"Kind":"propose","Candidate":{"Changes":[{"Field":"title","Value":"Localized bottle title","EvidenceIDs":["981645030344"]},{"Field":"description","Value":"Localized bottle description","EvidenceIDs":["981645030344"]},{"Field":"selling_points","Value":"[\"Reusable bottle\"]","EvidenceIDs":["981645030344"]},{"Field":"seo_keywords","Value":"[\"bottle\"]","EvidenceIDs":["981645030344"]}]}}`
			if mode == "content flow chat" && !fullRuntime && !managedCompatible && step > 3 {
				content = strings.ReplaceAll(content, "Localized bottle", fmt.Sprintf("Project bottle %d", step))
			}
			if withSkill {
				content = `{"Kind":"propose","Candidate":{"Changes":[{"Field":"title","Value":"Localized bottle title","EvidenceIDs":["981645030344"]}]}}`
			}
		case strings.HasPrefix(mode, "supply ") && step > 4 && cycle == 1:
			content = `{"Kind":"tool","Tool":{"ID":"product.canonical.inspect","Version":"v2.0.0"}}`
		case strings.HasPrefix(mode, "supply ") && step > 4 && cycle == 2:
			content = `{"Kind":"tool","Tool":{"ID":"product.source-evidence.inspect","Version":"v2.0.0"}}`
		case mode == "guessed without tool":
			content = `{"Kind":"propose","Candidate":{"Changes":[{"Field":"title","Value":"Guessed title","EvidenceIDs":["981645030344"]}]}}`
		case cycle == 1:
			content = `{"Kind":"tool","Tool":{"ID":"product.asset.inspect","Version":"v1.0.0"}}`
			if mode == "image advice" {
				content = `{"Kind":"tool","Tool":{"ID":"product.image.analyze","Version":"v1.0.0"}}`
			}
		case cycle == 2 && canonicalMode:
			if kf == nil && step <= 4 {
				wire, readErr := io.ReadAll(r.Body)
				require.NoError(t, readErr)
				require.Contains(t, string(wire), "approved-shein-main", "model must see the selected platform's real inventory")
			}
			content = `{"Kind":"tool","Tool":{"ID":"product.canonical.inspect","Version":"v2.0.0"}}`
		case cycle == 3 && strings.HasPrefix(mode, "supply "):
			if step > 4 {
				content = `{"Kind":"propose","Candidate":{"Changes":[{"Field":"title","Value":"Reconstructed bottle title","EvidenceIDs":["invented"]}]}}`
			} else {
				content = `{"Kind":"tool","Tool":{"ID":"product.source-evidence.inspect","Version":"v2.0.0"}}`
			}
		case cycle == 3 && canonicalMode:
			content = `{"Kind":"propose","Candidate":{"Changes":[{"Field":"title","Value":"Reviewed bottle title","EvidenceIDs":["invented"]}]}}`
		default:
			content = `{"Kind":"propose","Candidate":{"Changes":[{"Field":"title","Value":"Reviewed bottle title","EvidenceIDs":["981645030344"]}]},"Confidence":[{"Field":"title","Value":0.8,"Known":true}]}`
		}
		if strings.HasPrefix(mode, "supply ") && step > 4 {
			content = strings.ReplaceAll(content, "Reviewed bottle title", "Reconstructed bottle title")
		}
		if frozenTitleOnly && step == 3 {
			content = `{"Kind":"interrupt","Unresolved":["confirm the original fields"]}`
		}
		if strings.HasPrefix(mode, "content flow imagecopy ") && strings.Contains(content, `"Kind":"propose"`) {
			content = `{"Kind":"propose","Candidate":{"Changes":[{"Field":"title","Value":"Bottle","EvidenceIDs":["981645030344"]},{"Field":"selling_points","Value":"[\"Bottle\"]","EvidenceIDs":["981645030344"]}]}}`
		}
		if strings.HasPrefix(mode, "content flow unresolved ") && strings.Contains(content, `"Kind":"propose"`) {
			content = strings.TrimSuffix(content, "}") + `,"Unresolved":["missing material specification"]}`
		}
		if strings.HasPrefix(mode, "content flow warnings ") && strings.Contains(content, `"Kind":"propose"`) {
			content = strings.Replace(content, `"Candidate":{"Changes":`, `"Candidate":{"Warnings":[{"Code":"missing_material","Field":"description","Message":"missing material specification","Metadata":null}],"Changes":`, 1)
		}
		if kf != nil && step >= 3 {
			content = strings.TrimSuffix(content, "}") + `,"ContextCitationIDs":["` + citationID + `"]}`
		}
		if googleTitle {
			googleTitleFixtureReply(t, w, content)
			return
		}
		if ownedDecision {
			var fixture agent.Action
			require.NoError(t, json.Unmarshal([]byte(content), &fixture))
			action := map[string]any{"Kind": fixture.Kind, "Unresolved": []string{}}
			if step == 2 && failure == "interrupt" || step == 1 && failure == "early-interrupt" {
				action["Kind"] = "interrupt"
				action["Unresolved"] = []string{"missing demand"}
			} else if step == 1 || failure == "wrong-stage" {
				action["Kind"] = "tool"
				action["Tool"] = map[string]string{"ID": "product." + mode + ".inspect", "Version": "v1.0.0"}
			} else {
				domain := map[string]any{"Kind": fixture.DomainProposal.Kind, "Payload": fixture.DomainProposal.Payload}
				if failure == "extra-field" {
					domain["overview"] = "wrong nesting"
				}
				action["DomainProposal"] = domain
			}
			content = string(mustSelectionJSON(t, map[string]any{"action": action}))
		}
		if failure == "malformed" && step == 2 {
			content = `{"Kind":"propose",`
		}
		if failure == "invalid" && step == 2 {
			content = "{}"
		}
		encoded, _ := json.Marshal(content)
		w.Header().Set("Content-Type", "application/json")
		if !ownedDecision && (mode == "research" || mode == "selection") {
			usage := `{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30}`
			if zeroReferenceUsage {
				usage = `{"prompt_tokens":0,"completion_tokens":0,"total_tokens":0}`
			}
			_, _ = w.Write([]byte(`{"id":"offline-deepseek","model":"deepseek-v4.1-flash","choices":[{"message":{"content":` + string(encoded) + `},"finish_reason":"stop"}],"usage":` + usage + `}`))
			return
		}
		if ownedDecision && step == 2 && (failure == "refusal" || failure == "truncated") {
			finish, refusal := "length", "null"
			if failure == "refusal" {
				finish, refusal = "stop", `"refused"`
			}
			_, _ = fmt.Fprintf(w, `{"id":"synthetic","model":"gpt-5.4-mini-2026-03-17","choices":[{"message":{"content":%s,"refusal":%s},"finish_reason":%q}],"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30,"prompt_tokens_details":{"cached_tokens":0}}}`, encoded, refusal, finish)
			return
		}
		if unpriceableCache {
			details := ""
			if mode == "cache without rate" {
				details = `,"prompt_tokens_details":{"cached_tokens":2}`
			}
			_, _ = fmt.Fprintf(w, `{"id":"isolated-grsai","model":"gemini-2.5-flash","choices":[{"message":{"content":%s},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30%s}}`, encoded, details)
			return
		}
		_, _ = w.Write([]byte(`{"id":"isolated-grsai","model":"gpt-5.4-mini-2026-03-17","choices":[{"message":{"content":` + string(encoded) + `},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":10,"total_tokens":30,"prompt_tokens_details":{"cached_tokens":0}}}`))
	}))
	defer provider.Close()
	credentials := newHTTPChannelFixture(f.owner)
	credential := httpModelFixture{TenantID: "B", ClientName: "default", APIKey: "isolated-fixture-key", BaseURL: provider.URL + "/v1", Model: "gemini-2.5-flash", APIStyle: "grsai", Enabled: true, TimeoutSecond: 3}
	if mode == "research" || mode == "selection" {
		credential.Model, credential.APIStyle = "deepseek-v4.1-flash", "openai-compatible"
	}
	if rehearsal != nil && rehearsal.pilot {
		credential.BaseURL, credential.Model, credential.APIStyle = governed.TitlePilotOpenAIEndpoint, aicapability.SingleImageMiniModel, "openai-compatible"
	}
	if googleTitle {
		credential.BaseURL, credential.Model, credential.APIStyle = googleinteractions.Origin, googleinteractions.Model, "google-interactions"
	}
	if mode == "image analysis" || mode == "own intake" {
		credential.BaseURL, credential.Model, credential.APIStyle = "https://api.openai.com/v1", aicapability.SingleImageMiniModel, "openai-compatible"
		if len(imageProvider) > 0 && !ownedImageIntake {
			credential.Model = "synthetic-eino-" + imageProvider[0]
			switch imageProvider[0] {
			case "gemini":
				credential.BaseURL, credential.APIStyle = "https://generativelanguage.googleapis.com", "google-generate-content"
			case "qwen":
				credential.BaseURL, credential.APIStyle = "https://dashscope.aliyuncs.com/compatible-mode/v1", "qwen-compatible"
			default:
				t.Fatal("unsupported synthetic image provider")
			}
		}
	}
	if ownedDecision {
		credential.Model = aicapability.SingleImageMiniModel
	}
	if miniRuntime || ownedDecision {
		credential.BaseURL = "https://api.openai.com/v1"
		_, err = credentials.owner.Publish(context.Background(), credentialcmdForFixture(credential))
		require.NoError(t, err)
	} else {
		require.NoError(t, credentials.seed(context.Background(), credential))
	}
	row, err := credentials.record(context.Background(), "B", "", "default")
	require.NoError(t, err)
	require.NotNil(t, row)
	ledger := aistore.NewGormInvocationRecorder(f.owner)
	if nativeTitle || nativeSellingPoints || nativeDescription {
		require.NoError(t, f.owner.Exec("ALTER TABLE ai_invocations ADD COLUMN settlement_due_at timestamptz").Error)
		require.NoError(t, f.owner.Exec("CREATE INDEX idx_ai_invocations_settlement_due ON ai_invocations (settlement_due_at, invocation_id) WHERE settlement_due_at IS NOT NULL").Error)
		require.NoError(t, f.owner.Exec("ALTER TABLE ai_invocations ADD COLUMN shared_dispatch_account text, ADD COLUMN shared_usage_observed_at timestamptz").Error)
		require.NoError(t, f.owner.Exec("CREATE INDEX idx_ai_invocations_shared_dispatch_account ON ai_invocations (shared_dispatch_account, shared_usage_observed_at) WHERE shared_dispatch_account IS NOT NULL").Error)
		ledger, err = aistore.NewDirectSettlementInvocationRecorder(f.owner)
		require.NoError(t, err)
	}
	deps := newRouteAuthDependencies()
	deps.workbenchVerifier = titleVerifier{}
	var memberReplaced atomic.Bool
	deps.organizationResolver = workbenchcontext.NewResolver(agentFixtureGrants{base: f.grants, replacement: &memberReplaced}, "project", "v1", nil)
	var platformUsers []string
	if mode == "content flow cross-admin configured-user roles revoked" || withSkill {
		platformUsers = []string{"admin"}
	}
	auth, err := authz.NewListingKitAuthorizer(platformUsers, nil)
	require.NoError(t, err)
	if nativeTitle || qwenShared || sharedPlanning != nil || contentFixture != nil && contentFixture.managedChatProduct != nil {
		auth.SetRolePolicyReader(acquisitionCurrentPolicies{})
	}
	deps.authorizer = auth
	// Keep the synthetic input bound below escapedBase's encoded prompt so the
	// pre-Claim envelope rejection remains observable under the frozen profile.
	settings := ProductAgentDependencies{ChannelCredentials: newHTTPChannelFixture(f.owner), Enabled: true, AllowedOrganizationIDs: []string{"B"}, RunDB: f.owner, PointAccountingDB: f.owner, AssetDB: f.owner, ReviewDB: f.owner, Ledger: ledger, TextPolicies: map[string]governed.RoutePolicy{"B": {AdmittedCredentialVersion: httpCredentialReference(*row), AdmittedEndpointIdentityDigest: governed.EndpointIdentityDigest(provider.URL + "/v1"), Profile: aicapability.ModelProfile{ConnectionID: "default", CredentialVersion: row.reference, ClientName: "default", ProviderID: "grsai", AdapterKind: "openai-compatible", ModelID: "gemini-2.5-flash", RoutingPolicyVersion: "route-v1", AdapterPolicyVersion: "adapter-v1", PromptVersion: "product-title-agent-v1", OutputSchemaVersion: "product-title-action-v1", UsageMappingVersion: "usage-v1", CostPricingVersion: "fixture-v1", OfficialTariff: aicapability.OfficialModelTariff{UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "synthetic-points-v1", FXVersion: "fixture-fx-identity", Currency: "CNY", CNYMicrosPerCurrencyUnit: 1000000, Model: "gemini-2.5-flash", Channel: "fixture-channel", UsageVersion: "openai-text-v1", Rates: aicapability.OfficialModelRates{InputText: 10000, OutputText: 20000}}, Currency: "CNY", InputMicrosPerMillion: 300000, OutputMicrosPerMillion: 2000000, MaximumPromptTokens: 1048576, MaximumCompletionTokens: 8192, MaximumInputBytes: 64 << 10, MaximumOutputBytes: 16 << 10, DeadlineBound: 3 * time.Second}}}, Limits: agent.Limits{Steps: 12, ModelCalls: 6, Tokens: 5000000, CostMicros: 5000000, Currency: "CNY", Runtime: time.Minute}}
	settings.CurrentTextPolicies = syntheticCurrentTextPolicies{settings: &settings}
	var scriptCreations *atomic.Int32
	if withScript {
		scriptCreations = configureScriptHTTPFixture(t, &settings)
	}
	if rehearsal != nil {
		if rehearsal.pilot {
			configureTitlePilotFixture(t, &settings, rehearsal)
		} else {
			settings.TextTransport = titleRehearsalLoopback(t, provider.URL)
		}
	}
	var publishOwnIntakeFX func(int64) error
	if mode == "image analysis" || mode == "own intake" {
		configureImageAnalysisFixture(&settings, *row, &calls)
		if mode == "own intake" {
			publishOwnIntakeFX = configureOwnIntakeFixture(t, &settings, &calls)
		}
		if len(imageProvider) > 0 && !ownedImageIntake {
			configureEinoImageAnalysisFixture(&settings, *row, &calls, imageProvider[0])
		}
	}
	if mode == "content assembly" || strings.HasPrefix(mode, "content flow") || strings.HasPrefix(mode, "own content ") || mode == "supply content" {
		policy := settings.TextPolicies["B"]
		policy.Profile.PromptVersion, policy.Profile.OutputSchemaVersion = agentconfig.ContentPromptVersion, agentconfig.ContentActionVersion
		if miniAllocation || turnBudgetFixture || qwenDaily {
			// The synthetic turn includes database work before the transport
			// is reached. Keep the credential and transaction timeouts unchanged.
			policy.Profile.DeadlineBound = 15 * time.Second
		}
		settings.ContentTextPolicies = map[string]governed.RoutePolicy{"B": policy}
	}
	if chatTasks && !fullRuntime {
		settings.ContentOnly = true
		settings.AssetDB = nil
		settings.TextPolicies = nil
	}
	if usesDualTenantPlatformTextFixture(t) {
		settings.AllowedOrganizationIDs = append(settings.AllowedOrganizationIDs, "A")
	} else if usesFormalAcquisitionTitleFixture(t) {
		settings.BailianAcquisitionTitle = formalAcquisitionTitleFixtureBinding()
	} else if nativeTitle {
		settings.nativeTitle = &isolatedNativeContentConfig{
			sendPolicy: func(context.Context, aicapability.TextInputIdentity) (aicapability.SharedPlatformSendPolicy, error) {
				return aicapability.SharedPlatformSendPolicy{
					Account: nativeTitleFixturePayer, Window: time.Hour, ActualLimitMicropoints: 1_000_000, MaxInFlight: 1,
				}, nil
			},
		}
	}
	if ownedDecision {
		content := settings.TextPolicies["B"]
		content.Profile.PromptVersion, content.Profile.OutputSchemaVersion = agentconfig.ContentPromptVersion, agentconfig.ContentActionVersion
		settings.ContentTextPolicies = map[string]governed.RoutePolicy{"B": content}
		settings.TextPolicies = nil
		settings.ContentOnly, settings.ContentImageConfigurationOnly, settings.OwnedResearchSelection = true, true, true
		settings.AssetDB = nil
		spy := &decisionCommercialSpy{ProductAgentInvocationLedger: ledger, failure: failure}
		settings.Ledger = spy
		t.Cleanup(func() { require.Zero(t, spy.calls.Load()) })
	}
	if chatTasks && miniRuntime || ownedDecision {
		settings.Limits.ModelCalls = 2
		settings.Limits.Tokens = 72000
		settings.Limits.CostMicros = 300000
		content := settings.ContentTextPolicies["B"]
		fixtureHost := "api.openai.com"
		if managedCompatible {
			fixtureHost = "fixture.compatible.example.test"
		}
		settings.TextTransport = acquisitionHTTPTransport(func(req *http.Request) (*http.Response, error) {
			if req.URL.Scheme != "https" || req.URL.Host != fixtureHost || req.URL.Path != "/v1/chat/completions" {
				return nil, errors.New("fixture refuses all non-synthetic destinations")
			}
			if ownedDecision && failure == "unknown" && calls.Load() == 1 {
				calls.Add(1)
				return nil, errors.New("lost response in fixture")
			}
			if managedRuntime || ownedDecision {
				require.Equal(t, "Bearer managed-fixture-key", req.Header.Get("Authorization"))
			}
			rec := httptest.NewRecorder()
			provider.Config.Handler.ServeHTTP(rec, req)
			return rec.Result(), nil
		})
		content.AdmittedEndpointIdentityDigest = governed.EndpointIdentityDigest("https://api.openai.com/v1")
		content.Profile.EndpointIdentityDigest = content.AdmittedEndpointIdentityDigest
		content.Profile.AdapterPolicyVersion = governed.OpenAIMiniTextAdapterPolicy
		content.Profile.UsageMappingVersion = "openai-text-v1"
		content.Profile.ProviderID = "openai"
		content.Profile.ModelID = "gpt-5.4-mini-2026-03-17"
		content.Profile.OfficialTariff.Model = content.Profile.ModelID
		content.Profile.InputMicrosPerMillion = 6000000
		content.Profile.OutputMicrosPerMillion = 36000000
		content.Profile.MaximumPromptTokens = 16000
		content.Profile.MaximumCompletionTokens = 512
		content.Profile.MaximumInputBytes = 64 << 10
		settings.ContentTextPolicies["B"] = content
		title := content
		title.Profile.AdapterPolicyVersion = governed.TitlePilotOpenAIAdapterPolicy
		title.Profile.MaximumPromptTokens = governed.TitlePilotPromptTokens
		title.Profile.MaximumCompletionTokens = governed.TitlePilotCompletionTokens
		title.Profile.PromptVersion = "product-title-agent-v1"
		title.Profile.OutputSchemaVersion = "product-title-action-v1"
		if contentFixture != nil && contentFixture.managedChatProduct != nil {
			settings.ContentOnly, settings.ContentImageConfigurationOnly, settings.OwnedTitleOptimization = true, true, true
			settings.TextPolicies = nil
		} else if fullRuntime {
			settings.TextPolicies["B"] = title
		}
		if ownedDecision {
			anchor := content
			p := &anchor.Profile
			p.AdapterPolicyVersion = governed.OwnedDecisionPolicy
			p.MaximumPromptTokens, p.MaximumCompletionTokens = 16384, 4096
			p.BillingMode = aicapability.ModelUsageOnly
			p.OfficialTariff = aicapability.OfficialModelTariff{}
			p.Currency, p.CostPricingVersion = "", ""
			p.InputMicrosPerMillion, p.OutputMicrosPerMillion = 0, 0
			p.PromptVersion, p.OutputSchemaVersion = agentconfig.SelectionPromptVersion, agentconfig.SelectionActionVersion
			settings.SelectionTextPolicies = map[string]governed.RoutePolicy{"B": anchor}
			p.PromptVersion, p.OutputSchemaVersion = agentconfig.ResearchPromptVersion, agentconfig.ResearchActionVersion
			settings.ResearchTextPolicies = map[string]governed.RoutePolicy{"B": anchor}
		}
		planner := settings.ContentTextPolicies["B"]
		planner.Profile.MaximumPromptTokens = 4096
		planner.Profile.PromptVersion = "ai-workbench-chat-plan-v3"
		planner.Profile.OutputSchemaVersion = "ai-workbench-plan-decision-v1"
		planner.Profile.MaximumInputBytes = 64 << 10
		planner.Profile.MaximumCompletionTokens = 512
		settings.CurrentTextPolicies = configuredChatSharedReader(t, &settings, f.owner, planner, managedTemplate, platformRuntime, storeBudgetFixture, standaloneSkillBudget, chatImageBudgetFixture)
		if platformTitle {
			contentFixture.setupPlatformTitle(t, &settings, f.owner)
		}
	}
	if chatTasks && fullRuntime && !miniRuntime {
		planner := settings.ContentTextPolicies["B"]
		planner.Profile.PromptVersion = "ai-workbench-chat-plan-v3"
		planner.Profile.OutputSchemaVersion = "ai-workbench-plan-decision-v1"
		planner.Profile.MaximumInputBytes = 128 << 10
		planner.Profile.MaximumCompletionTokens = 4096
		settings.CurrentTextPolicies = configuredChatSharedReader(t, &settings, f.owner, planner, "", false, false, false, false)
	}
	if strings.HasPrefix(mode, "own content chat qwen pilot") {
		configureDescriptionPilotFixture(t, &settings, &calls, strings.HasSuffix(mode, "insufficient"))
	}
	if qwenDaily || qwenScript {
		configureBailianDailyFixture(t, &settings, f.owner, &calls, qwenScript, withQwenSource, qwenShared, dynamicBudget, estimatedBudget)
	}
	if usesDualTenantPlatformTextFixture(t) {
		configureDualTenantTitleDefault(t, &settings, f.owner)
		if isSharedDescriptionAcceptance(t) {
			configureSharedDescriptionFixture(t, &settings)
		}
		if isSharedSellingPointsAcceptance(t) {
			configureSharedSellingPointsFixture(t, &settings)
		}
	}
	if nativeBailianTitle {
		settings.TextTransport = nativeBailianTitleFixtureTransport(t, f.owner, &calls, nativeBailianDiagnostics)
	}
	if isSharedDescriptionAcceptance(t) {
		settings.TextTransport = sharedDescriptionFixtureTransport(t, &calls)
	}
	if isSharedSellingPointsAcceptance(t) {
		settings.TextTransport = sharedSellingPointsFixtureTransport(t, &calls)
	}
	if contentFixture != nil && contentFixture.shopTitleReceipts != nil {
		settings.TextTransport = contentFixture.shopTitleReceipts.transport(settings.TextTransport)
	} else if contentFixture != nil && !titleHistory && contentFixture.ownTitleWire == nil && !nativeDescription {
		settings.TextTransport = contentFixture.transport(t, &calls)
	}
	if nativeSellingPoints {
		settings.nativeSellingPoints = nativeTextTestSettings()
		settings.TextTransport = nativeSellingPointsFixtureTransport(t, &calls)
	}
	if nativeDescription {
		settings.nativeDescription = nativeTextTestSettings()
		settings.TextTransport = nativeDescriptionFixtureTransport(t, &calls, contentFixture)
	}
	var selectSharedPlanning func(testing.TB, string)
	if sharedPlanning != nil {
		selectSharedPlanning = sharedPlanning(&settings, &calls)
	}
	if contentTitleOnly {
		settings.ContentTitleOnly, settings.AssetDB, settings.TextPolicies = true, nil, nil
	}
	if strings.HasPrefix(mode, "supply materials") {
		policy := settings.TextPolicies["B"]
		policy.Profile.PromptVersion, policy.Profile.OutputSchemaVersion = agentconfig.MaterialsPromptVersion, agentconfig.MaterialsActionVersion
		if strings.Contains(mode, "receipt collision") {
			policy.Profile.MaximumOutputBytes = agent.MaxModelOutputBytes
		}
		settings.MaterialsTextPolicies = map[string]governed.RoutePolicy{"B": policy}
	}
	if mode == "diagnosis" {
		policy := settings.TextPolicies["B"]
		policy.Profile.PromptVersion, policy.Profile.OutputSchemaVersion = agentconfig.DiagnosisPromptVersion, agentconfig.DiagnosisActionVersion
		settings.DiagnosisTextPolicies = map[string]governed.RoutePolicy{"B": policy}
		settings.TextPolicies = nil
	}

	if mode == "research" && !ownedDecision {
		policy := settings.TextPolicies["B"]
		policy.Profile.PromptVersion, policy.Profile.OutputSchemaVersion = agentconfig.ResearchPromptVersion, agentconfig.ResearchActionVersion
		settings.ResearchTextPolicies = map[string]governed.RoutePolicy{"B": policy}
		settings.TextPolicies = nil
	}
	if mode == "selection" && !ownedDecision {
		policy := settings.TextPolicies["B"]
		policy.Profile.PromptVersion, policy.Profile.OutputSchemaVersion = agentconfig.SelectionPromptVersion, agentconfig.SelectionActionVersion
		settings.SelectionTextPolicies = map[string]governed.RoutePolicy{"B": policy}
		settings.TextPolicies = nil
	}
	if kf != nil {
		settings.Knowledge = kf.service
	}
	if googleTitle {
		p := settings.TextPolicies["B"]
		p.AdmittedEndpointIdentityDigest = governed.EndpointIdentityDigest(googleinteractions.Origin)
		p.Profile.ProviderID, p.Profile.AdapterKind, p.Profile.ModelID = "google", "google-interactions", googleinteractions.Model
		p.Profile.OfficialTariff.Model = p.Profile.ModelID
		p.Profile.AdapterPolicyVersion, p.Profile.UsageMappingVersion = googleinteractions.AdapterPolicyVersion, googleinteractions.UsageMappingVersion
		settings.TextPolicies["B"] = p
		settings.TextTransport = isolatedGoogleTitleTransport(t, provider.URL)
	}
	if mode == "revoked before dispatch" || mode == "release failed" {
		if mode == "release failed" {
			settings.Ledger = agentReleaseHook{ProductAgentInvocationLedger: ledger}
		}
		settings.Ledger = agentReserveHook{ProductAgentInvocationLedger: settings.Ledger, afterReserve: func() { f.grants.revoked.Store(true) }}
	}
	if mode == "own content scheduled revoked-before-send" {
		settings.Ledger = agentReserveHook{ProductAgentInvocationLedger: settings.Ledger, afterReserve: func() { f.grants.revoked.Store(true) }}
	}
	if mode == "own content scheduled unknown" {
		settings.TextTransport = acquisitionHTTPTransport(func(*http.Request) (*http.Response, error) {
			calls.Add(1)
			return nil, errors.New("synthetic response lost after dispatch")
		})
	}
	if !ownedDecision && (mode == "research" || mode == "selection") {
		policies := settings.SelectionTextPolicies
		if mode == "research" {
			policies = settings.ResearchTextPolicies
		}
		p := policies["B"]
		p.Profile.ProviderID, p.Profile.ModelID, p.Profile.AdapterPolicyVersion = "DASHSCOPE", "deepseek-v4.1-flash", governed.DashScopeDeepSeekV41FlashNonThinkingPolicy
		p.Profile.OfficialTariff.Model, p.Profile.OfficialTariff.UsageVersion = p.Profile.ModelID, aicapability.ReferenceTextTotalsV1
		p.Profile.MaximumPromptTokens, p.Profile.MaximumCompletionTokens = 32000, 4000
		p.Profile.InputMicrosPerMillion, p.Profile.OutputMicrosPerMillion = 2000000, 8000000
		p.Profile.OfficialTariff.Rates = aicapability.OfficialModelRates{InputText: 2000000, OutputText: 8000000}
		policies["B"] = p
		settings.CurrentTextPolicies = configuredSelectionSharedReader(t, &settings, f.owner)
		retail, err := p.Profile.OfficialTariff.ReserveTextMicropoints(32000, 4000)
		require.NoError(t, err)
		require.EqualValues(t, 19200000, 2*retail)
		require.LessOrEqual(t, 2*retail, int64(20000000), "two-call retail reservation stays below the approved 20 points")
		cost, err := p.Profile.MaximumCost()
		require.NoError(t, err)
		require.LessOrEqual(t, 2*cost, int64(300000), "channel cost remains separately bounded by CNY 0.30")
	}
	var reviewIAM *contentReviewIAM
	if strings.HasPrefix(mode, "content flow cross-admin ") || strings.Contains(mode, "scheduled") {
		reviewIAM = newContentReviewIAM(t, &memberReplaced)
	}
	if !ownedDecision && (mode == "research" || mode == "selection" || mode == "diagnosis") {
		for _, limits := range [][2]int{{3, 2}, {4, 1}} {
			invalid := settings
			invalid.Limits.Steps, invalid.Limits.ModelCalls = limits[0], limits[1]
			_, admissionErr := buildProductAgentModule(context.Background(), f.db, deps, auth, invalid, reviewIAM.config())
			require.ErrorIs(t, admissionErr, agent.ErrUnavailable, "application admission must reject a deterministically incomplete flow")
			require.Zero(t, calls.Load())
		}
		settings.Limits.Steps, settings.Limits.ModelCalls = 4, 2
		profile := settings.SelectionTextPolicies["B"].ShapeProfile()
		if mode == "research" {
			profile = settings.ResearchTextPolicies["B"].ShapeProfile()
		}
		if mode == "diagnosis" {
			profile = settings.DiagnosisTextPolicies["B"].ShapeProfile()
		}
		cost, quoteErr := profile.MaximumCost()
		require.NoError(t, quoteErr)
		for _, short := range []string{"tokens", "cost"} {
			invalid := settings
			invalid.Limits.Tokens = 2 * (profile.MaximumPromptTokens + profile.MaximumCompletionTokens)
			invalid.Limits.CostMicros = 2 * cost
			if short == "tokens" {
				invalid.Limits.Tokens--
			} else {
				invalid.Limits.CostMicros--
			}
			_, admissionErr := buildProductAgentModule(context.Background(), f.db, deps, auth, invalid, reviewIAM.config())
			require.ErrorIs(t, admissionErr, agent.ErrUnavailable)
			require.Zero(t, calls.Load())
		}
		settings.Limits.Tokens = 2 * (profile.MaximumPromptTokens + profile.MaximumCompletionTokens)
		settings.Limits.CostMicros = 2 * cost
	}
	module, err := buildProductAgentModule(context.Background(), f.db, deps, auth, settings, reviewIAM.config())
	require.NoError(t, err)
	if rehearsal != nil {
		if rehearsal.operator {
			rehearsal.runPilotOperator(t, f.owner, module.(productAgentModule).application, deps)
		} else if rehearsal.pilot {
			rehearsal.runPilot(t, f.owner, module.(productAgentModule).application)
		} else {
			rehearsal.run(t, f.owner, module.(productAgentModule).application)
		}
		return
	}
	if mode == "image analysis" || mode == "own intake" {
		if ownedImageIntake {
			testOwnedIntakeThroughOwners(t, f, module.(productAgentModule).application, deps, auth, &calls)
			return
		}
		if mode == "own intake" {
			testOwnIntakeThroughOwners(t, f, module.(productAgentModule).application, deps, auth, &calls, publishOwnIntakeFX)
			return
		}
		expected := "31"
		if ownedImageAnalysis {
			configureOwnedProductVisionFixture(t, f, module.(productAgentModule).application, &calls, aicapability.OperationProductImageAnalysis,
				`{"observations":[],"suggestions":[],"unknowns":["Synthetic only."]}`)
			expected = "0"
		} else if len(imageProvider) > 0 {
			expected = "40"
		}
		testImageAnalysisHTTPThroughOwners(t, f, module.(productAgentModule).application, deps, auth, op.OperationID, &calls, expected)
		return
	}
	if contentTitleOnly {
		parent := module.(productAgentModule).application
		require.Nil(t, parent.model)
		require.Nil(t, parent.runtime)
		require.Nil(t, parent.assets)
		require.Nil(t, parent.readiness)
		require.False(t, f.owner.Migrator().HasTable("product_approved_assets"))
	}
	if mode == "diagnosis" {
		testDiagnosisHTTPThroughNativeOwners(t, f, module.(productAgentModule).application, deps, auth, &calls)
		return
	}
	if mode == "research" {
		testResearchHTTPThroughOwners(t, f, module.(productAgentModule).application, deps, auth, &calls, failure)
		if ownedDecision {
			var count int64
			require.NoError(t, f.owner.Table("ai_invocations").Where("billing_mode = ? AND operation = ?", aicapability.ModelUsageOnly, aicapability.OperationProductResearchDecision).Count(&count).Error)
			require.EqualValues(t, 2, count)
			return
		}
		assertSelectionMicropointAccounting(t, f.owner, aicapability.OperationProductResearchDecision, zeroReferenceUsage)
		return
	}
	if mode == "selection" {
		testSelectionHTTPThroughNativeOwners(t, f, module.(productAgentModule).application, deps, auth, &calls, failure, op.OperationID)
		if ownedDecision {
			var count int64
			require.NoError(t, f.owner.Table("ai_invocations").Where("billing_mode = ? AND operation = ?", aicapability.ModelUsageOnly, aicapability.OperationProductSelectionDecision).Count(&count).Error)
			if failure == "early-interrupt" {
				require.EqualValues(t, 1, count)
			} else {
				require.EqualValues(t, 2, count)
			}
			return
		}
		assertSelectionMicropointAccounting(t, f.owner, aicapability.OperationProductSelectionDecision, zeroReferenceUsage)
		return
	}
	if chatTasks {
		testChatContentThroughOwners(t, f, module.(productAgentModule), deps, auth, configuration, op.OperationID, &calls, &plannerCalls, strings.HasPrefix(mode, "own content chat"), strings.Contains(mode, "full_access"), fullRuntime, strings.Contains(mode, "chat scheduled"), managedCompatible, ownedRuntime, platformRuntime, strings.TrimPrefix(mode, "own content chat qwen pilot"), kf, qwenShared || sharedPlanning != nil, selectSharedPlanning, miniAllocation, turnBudgetFixture, storeBudgetFixture, standaloneSkillBudget, chatImageBudgetFixture, contentFixture)
		return
	}
	if strings.HasPrefix(mode, "own content ") {
		if strings.HasPrefix(mode, "own content scheduled ") {
			testScheduledContentThroughOwners(t, f, module.(productAgentModule), deps, auth, configuration, &calls, strings.TrimPrefix(mode, "own content scheduled "))
			return
		}
		testOwnContentThroughOwners(t, f, module.(productAgentModule), deps, auth, configuration, strings.TrimPrefix(mode, "own content "), &calls, scriptCreations, directOwnTitle, lowOwnTitleBudget)
		if directOwnTitle {
			require.Zero(t, plannerCalls.Load())
		}
		return
	}
	if strings.HasPrefix(mode, "content flow") {
		contentApp := module.(productAgentModule).application.content
		require.NotNil(t, contentApp)
		_, err := configuration.Execute(context.Background(), agentconfig.Command{Scope: agent.Scope{OrganizationID: "B", ActorID: "admin"}, Key: uuid.NewString(), AgentID: agentconfig.ContentAgentID, Operation: "enable", Absent: true})
		require.NoError(t, err)
		modeRevision := "0"
		selectedMode := strings.TrimPrefix(mode, "content flow ")
		if strings.HasPrefix(mode, "content flow imagecopy ") {
			selectedMode = strings.TrimPrefix(mode, "content flow imagecopy ")
		}
		if withSkill && mode == "content flow bff" {
			selectedMode = "default"
		}
		if strings.HasPrefix(mode, "content flow cross-admin ") {
			selectedMode = "default"
		}
		if strings.HasPrefix(mode, "content flow unresolved ") {
			selectedMode = strings.TrimPrefix(mode, "content flow unresolved ")
		}
		if strings.HasPrefix(mode, "content flow warnings ") {
			selectedMode = strings.TrimPrefix(mode, "content flow warnings ")
		}
		if mode != "content flow" && !strings.HasPrefix(mode, "content flow authority ") {
			receipt, err := configuration.ExecuteMode(context.Background(), agentconfig.ModeCommand{Identity: agent.ExecutionIdentity{OrganizationID: "B", ActorID: "admin", MemberID: "member-B-admin"}, Subject: contentApp.modeSubject(), Key: uuid.NewString(), Mode: agent.ExecutionMode(selectedMode)})
			require.NoError(t, err)
			modeRevision = receipt.Revision
		}
		routes := module.(productAgentModule).routes
		if withSkill {
			repo, e := skillstore.New(f.owner)
			require.NoError(t, e)
			access, e := skillauth.New(deps.organizationResolver, auth)
			require.NoError(t, e)
			service, e := skill.NewService(repo, access.Resolve)
			require.NoError(t, e)
			routes = append(routes, skillhttp.Routes(&skillhttp.Handler{Service: service, Policy: configuration, Bind: access.Bind})...)
		}
		app := buildCurrentApplicationHTTPServer(routes, deps)
		server := httptest.NewServer(app.Handler)
		defer server.Close()
		if strings.HasPrefix(mode, "content flow imagecopy ") {
			key := uuid.NewString()
			path := productAcquisitionBase + "/" + op.OperationID + "/content-agent/runs"
			before := calls.Load()
			translationStart := previewAgentStart(t, server, path, `{"expectedModeRevision":"`+modeRevision+`","targetPlatform":"product","manualReviewOnly":true,"contentSelection":{"targetLanguage":"en","title":true,"sellingPoints":true}}`)
			code, raw, e := acquisitionHTTPRequest(server, "POST", path, "admin", "B", key, translationStart)
			require.NoError(t, e)
			if selectedMode != "default" {
				require.Contains(t, []int{403, 409}, code, string(raw))
				require.Equal(t, before, calls.Load(), "manual-only mode denial must precede all paid calls")
				_, found, err := contentApp.store.LookupContext(context.Background(), agent.Scope{OrganizationID: "B", ActorID: "admin"}, "acquisition", op.OperationID, key)
				require.NoError(t, err)
				require.False(t, found, "must not claim an executable run")
			} else {
				require.Equal(t, 200, code, string(raw))
				var result map[string]any
				require.NoError(t, json.Unmarshal(raw, &result))
				require.Equal(t, "human_review_required", result["phase"])
				require.Nil(t, result["policyAdoption"])
				require.Nil(t, result["reviewId"], "manual result must not auto-create/adopt a Review")
				require.Greater(t, calls.Load(), before)
				paid := calls.Load()
				ordinary := strings.Replace(translationStart, `"manualReviewOnly":true,`, "", 1)
				require.NotEqual(t, translationStart, ordinary)
				code, raw, e = acquisitionHTTPRequest(server, "POST", path, "admin", "B", key, ordinary)
				require.NoError(t, e)
				require.Equal(t, http.StatusConflict, code, string(raw))
				require.Equal(t, paid, calls.Load())
				testConfirmedImageTextOwner(t, contentApp, server, path, key, &calls)
			}
			return
		}
		if contentTitleOnly {
			path := productAcquisitionBase + "/" + op.OperationID + "/content-agent/runs"
			code, raw, e := acquisitionHTTPRequest(server, "POST", path, "admin", "B", uuid.NewString(), `{"expectedModeRevision":"`+modeRevision+`","targetPlatform":"product","contentSelection":{"targetLanguage":"en-US","title":true,"description":true}}`)
			require.NoError(t, e)
			require.Equal(t, 400, code, string(raw))
			var runs, snapshots int64
			require.NoError(t, f.owner.Table("product_agent_runs").Count(&runs).Error)
			require.NoError(t, f.owner.Table("agent_configuration.start_snapshots").Count(&snapshots).Error)
			require.Zero(t, runs)
			require.Zero(t, snapshots)
			require.Zero(t, calls.Load())
			code, raw, e = acquisitionHTTPRequest(server, "POST", productAcquisitionBase+"/"+op.OperationID+"/product-agent/runs", "admin", "B", uuid.NewString(), `{}`)
			require.NoError(t, e)
			require.Equal(t, 404, code, string(raw))
		}
		if withSkill {
			if mode == "content flow bff" {
				testSkillBFFClient(t, f, server, op.OperationID, modeRevision)
				return
			}
			testSkillContentFlow(t, f, server, configuration, contentApp, op.OperationID, selectedMode, modeRevision, reviewIAM, &memberReplaced, &calls, strings.TrimPrefix(mode, "content flow cross-admin "), withScript)
			if qwenScript {
				require.EqualValues(t, settings.Limits.ModelCalls, calls.Load(), "the original run and all replays share one bounded set of text decisions")
			}
			if withScript {
				if selectedMode == "auto_approve" || selectedMode == "full_access" {
					require.Zero(t, scriptCreations.Load())
				} else {
					require.EqualValues(t, 1, scriptCreations.Load())
				}
			}
			return
		}
		key := uuid.NewString()
		path := productAcquisitionBase + "/" + op.OperationID + "/content-agent/runs"
		requireMissingAgentStart(t, server, path, key)
		contentStart := previewAgentStart(t, server, path, `{"expectedModeRevision":"`+modeRevision+`","targetPlatform":"product","contentSelection":{"targetLanguage":"en-US","title":true,"description":true,"sellingPoints":true,"seoKeywords":true}}`)
		code, raw, err := acquisitionHTTPRequest(server, "POST", path, "admin", "B", key, contentStart)
		require.NoError(t, err)
		require.Equal(t, 200, code, string(raw))
		var result productAgentResultDTO
		require.NoError(t, json.Unmarshal(raw, &result))
		if frozenTitleOnly {
			require.Equal(t, agent.Interrupted, result.Phase)
			beforeCalls := calls.Load()
			var before, after struct {
				Revision uint64
				Payload  []byte
			}
			require.NoError(t, f.owner.Table("product_agent_runs").Select("revision,payload").Where("run_id=?", result.RunID).Take(&before).Error)
			contentApp.config.ContentTitleOnly = true
			code, raw, err = acquisitionHTTPRequest(server, "GET", path+"/"+key, "admin", "B", "", "")
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			code, raw, err = acquisitionHTTPRequest(server, "POST", path+"/"+key+"/resume", "admin", "B", "", `{"revision":"`+result.Revision+`","feedback":"continue with the original fields"}`)
			require.NoError(t, err)
			require.Equal(t, 400, code, string(raw))
			for _, startKey := range []string{key, uuid.NewString()} {
				code, raw, err = acquisitionHTTPRequest(server, "POST", path, "admin", "B", startKey, `{"expectedModeRevision":"0","targetPlatform":"product","contentSelection":{"targetLanguage":"en-US","title":true,"description":true,"sellingPoints":true,"seoKeywords":true}}`)
				require.NoError(t, err)
				require.Equal(t, 400, code, string(raw))
			}
			require.NoError(t, f.owner.Table("product_agent_runs").Select("revision,payload").Where("run_id=?", result.RunID).Take(&after).Error)
			require.Equal(t, before, after)
			require.Equal(t, beforeCalls, calls.Load(), "a retained non-title request must not be resumed or requoted")
			return
		}
		require.Equal(t, agent.HumanReviewRequired, result.Phase)
		require.Len(t, result.Candidate.Changes, 4)
		if frozenReviewTitleOnly {
			contentApp.config.ContentTitleOnly = true
			var before, after struct {
				Revision uint64
				Payload  []byte
			}
			require.NoError(t, f.owner.Table("product_agent_runs").Select("revision,payload").Where("run_id=?", result.RunID).Take(&before).Error)
			counts := func() []int64 {
				var values []int64
				for _, table := range []string{"product_title_proposals", "product_title_operations", "product_snapshot_versions"} {
					var n int64
					require.NoError(t, f.owner.Table(table).Count(&n).Error)
					values = append(values, n)
				}
				return values
			}
			beforeCounts, beforeCalls := counts(), calls.Load()
			code, raw, err = acquisitionHTTPRequest(server, "GET", path+"/"+key, "admin", "B", "", "")
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			var historical productAgentResultDTO
			require.NoError(t, json.Unmarshal(raw, &historical))
			code, raw, err = acquisitionHTTPRequest(server, "POST", path+"/"+key+"/review", "admin", "B", "", `{}`)
			require.NoError(t, err)
			require.Equal(t, 400, code, string(raw))
			require.False(t, historical.CanSubmitReview)
			require.NoError(t, f.owner.Table("product_agent_runs").Select("revision,payload").Where("run_id=?", result.RunID).Take(&after).Error)
			require.Equal(t, before, after)
			require.Equal(t, beforeCounts, counts())
			require.Equal(t, beforeCalls, calls.Load())
			return
		}
		if strings.HasPrefix(mode, "content flow unresolved ") || strings.HasPrefix(mode, "content flow warnings ") {
			expected := []string{"missing material specification"}
			if strings.HasPrefix(mode, "content flow warnings ") {
				expected = []string{"missing_material: missing material specification"}
				require.Len(t, result.Candidate.Warnings, 1)
			}
			require.Equal(t, expected, result.Unresolved)
			require.False(t, result.CanSubmitReview, "content diagnostics with unresolved facts cannot be saved for adoption")
			require.Nil(t, result.PolicyAdoption)
			before := calls.Load()
			code, raw, err = acquisitionHTTPRequest(server, "GET", path+"/"+key, "admin", "B", "", "")
			require.NoError(t, err)
			require.Equal(t, http.StatusOK, code, string(raw))
			var read productAgentResultDTO
			require.NoError(t, json.Unmarshal(raw, &read))
			require.Equal(t, result.Unresolved, read.Unresolved)
			require.False(t, read.CanSubmitReview)
			code, raw, err = acquisitionHTTPRequest(server, "POST", path+"/"+key+"/review", "admin", "B", "", `{}`)
			require.NoError(t, err)
			require.Equal(t, http.StatusConflict, code, string(raw))
			var saved int64
			require.NoError(t, f.owner.Table("product_title_proposals").Count(&saved).Error)
			require.Zero(t, saved)
			require.Equal(t, before, calls.Load())
			return
		}
		if strings.HasPrefix(mode, "content flow authority ") {
			before := calls.Load()
			expectedStatus := http.StatusConflict
			switch strings.TrimPrefix(mode, "content flow authority ") {
			case "mode changed":
				_, err = configuration.ExecuteMode(context.Background(), agentconfig.ModeCommand{Identity: agent.ExecutionIdentity{OrganizationID: "B", ActorID: "admin", MemberID: "member-B-admin"}, Subject: contentApp.modeSubject(), Key: uuid.NewString(), Mode: agent.ModeReadOnly})
				require.NoError(t, err)
			case "disabled":
				_, err = configuration.Execute(context.Background(), agentconfig.Command{Scope: agent.Scope{OrganizationID: "B", ActorID: "admin"}, Key: uuid.NewString(), AgentID: agentconfig.ContentAgentID, Operation: "disable", Expected: 1})
				require.NoError(t, err)
			case "member replaced":
				memberReplaced.Store(true)
				expectedStatus = http.StatusForbidden
			}
			code, raw, err = acquisitionHTTPRequest(server, "POST", path+"/"+key+"/review", "admin", "B", "", `{}`)
			require.NoError(t, err)
			require.Equal(t, expectedStatus, code, string(raw))
			var saved int64
			require.NoError(t, f.owner.Table("product_title_proposals").Count(&saved).Error)
			require.Zero(t, saved, "a stale run cannot save a new suggestion")
			require.Equal(t, before, calls.Load(), "authority failure cannot resend the model")
			return
		}
		code, raw, err = acquisitionHTTPRequest(server, "POST", path+"/"+key+"/review", "admin", "B", "", `{}`)
		require.NoError(t, err)
		require.Equal(t, 200, code, string(raw))
		var response struct {
			ProposalID string `json:"proposalId"`
		}
		require.NoError(t, json.Unmarshal(raw, &response))
		if frozenExistingReviewTitleOnly {
			contentApp.config.ContentTitleOnly = true
			var beforeProposals, beforeOperations int64
			require.NoError(t, f.owner.Table("product_title_proposals").Count(&beforeProposals).Error)
			require.NoError(t, f.owner.Table("product_title_operations").Count(&beforeOperations).Error)
			code, replayed, e := acquisitionHTTPRequest(server, "POST", path+"/"+key+"/review", "admin", "B", "", `{}`)
			require.NoError(t, e)
			require.Equal(t, 200, code, string(replayed))
			require.JSONEq(t, string(raw), string(replayed))
			var proposals, operations int64
			require.NoError(t, f.owner.Table("product_title_proposals").Count(&proposals).Error)
			require.NoError(t, f.owner.Table("product_title_operations").Count(&operations).Error)
			require.Equal(t, beforeProposals, proposals)
			require.Equal(t, beforeOperations, operations)
		}
		view := titleCall(t, server, "GET", titleBasePath+"/"+response.ProposalID, "admin", "B", "", "", 200)
		require.NotNil(t, view.Content)
		require.Len(t, view.Content.After, 4)
		require.Equal(t, "en-US", view.Content.Selection.TargetLanguage)
		code, raw, err = acquisitionHTTPRequest(server, "GET", titleBasePath+"/"+response.ProposalID, "admin", "B", "", "")
		require.NoError(t, err)
		require.Equal(t, 200, code, string(raw))
		var wireView map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(raw, &wireView))
		var savedMode struct {
			Mode     string                `json:"mode"`
			Revision string                `json:"revision"`
			Snapshot agent.ModeSnapshotRef `json:"snapshot"`
		}
		require.NoError(t, json.Unmarshal(wireView["execution_mode"], &savedMode))
		expectedMode := selectedMode
		if mode == "content flow" {
			expectedMode = "default"
		}
		require.Equal(t, expectedMode, savedMode.Mode)
		require.Equal(t, modeRevision, savedMode.Revision)
		require.Equal(t, *result.ModeSnapshotRef, savedMode.Snapshot)
		if strings.HasPrefix(mode, "content flow cross-admin ") {
			testContentCrossAdministratorReview(t, strings.TrimPrefix(mode, "content flow cross-admin "), reviewIAM, &memberReplaced, view, server, &calls, f)
			return
		}
		if selectedMode != "full_access" {
			code, raw, err = acquisitionHTTPRequest(server, "GET", titleBasePath+"?view=actionable", "admin", "B", "", "")
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			var list struct {
				SchemaVersion int    `json:"schema_version"`
				Coverage      string `json:"coverage"`
				Items         []struct {
					Policy    string                          `json:"policy"`
					Selection reviewproposal.ContentSelection `json:"content_selection"`
				} `json:"items"`
			}
			require.NoError(t, json.Unmarshal(raw, &list))
			require.Equal(t, 2, list.SchemaVersion)
			require.Equal(t, "product-text-proposals", list.Coverage)
			require.Len(t, list.Items, 1)
			require.Equal(t, reviewproposal.ContentPolicyVersion, list.Items[0].Policy)
			require.Equal(t, result.ContentSelection, list.Items[0].Selection)
		}
		if selectedMode == "full_access" {
			require.Equal(t, "applied", view.State)
			require.NotNil(t, view.PolicyAdoption)
			require.Equal(t, review.ContentPolicyAdoptionVersion, view.PolicyAdoption.ActionVersion)
			require.Empty(t, view.Content.Decisions)
		} else if selectedMode == "read_only" {
			titleDecision(t, server, view, "accept", "admin", "", 403)
		} else {
			require.Equal(t, "pending", view.State)
			accepted := titleDecision(t, server, view, "accept", "admin", "", 200)
			applied := titleApply(t, server, accepted, uuid.NewString(), 200)
			require.Equal(t, "applied", applied.State)
			require.Len(t, applied.Content.After, 4)
			if mode == "content flow" && !frozenExistingReviewTitleOnly {
				before := calls.Load()
				code, raw, err = acquisitionHTTPRequest(server, "GET", path+"/"+key, "admin", "B", "", "")
				require.NoError(t, err)
				require.Equal(t, 200, code, string(raw))
				var original productAgentResultDTO
				require.NoError(t, json.Unmarshal(raw, &original))
				require.Equal(t, "1", original.CatalogVersion, "history retains the original frozen base")
				require.Equal(t, before, calls.Load())
				nextStart := previewAgentStart(t, server, path, `{"expectedModeRevision":"0","targetPlatform":"product","contentSelection":{"targetLanguage":"en-US","title":true,"description":true,"sellingPoints":true,"seoKeywords":true}}`)
				code, raw, err = acquisitionHTTPRequest(server, "POST", path, "admin", "B", uuid.NewString(), nextStart)
				require.NoError(t, err)
				require.Equal(t, 200, code, string(raw))
				var subsequent productAgentResultDTO
				require.NoError(t, json.Unmarshal(raw, &subsequent))
				require.Equal(t, "2", subsequent.CatalogVersion, "a new operation uses the actual adopted Product version")
				require.Equal(t, applied.Receipt.PublicationID, subsequent.PublicationID)
				require.Equal(t, agent.HumanReviewRequired, subsequent.Phase)
				require.True(t, subsequent.CanSubmitReview, "real adopted source lineage remains reviewable")
				var observedTools []string
				for _, step := range subsequent.Steps {
					if step.Tool != "" {
						observedTools = append(observedTools, step.Tool)
					}
				}
				require.Equal(t, []string{"product.canonical.inspect", "product.source-evidence.inspect"}, observedTools)
			}
		}
		return
	}
	if mode == "content assembly" {
		parent := module.(productAgentModule).application
		require.NotNil(t, parent.content)
		require.Equal(t, agentconfig.ContentAgentID, parent.content.definition.ID)
		// Only the fixed postprocessing step can use the script tool.
		modelTools := []commercetool.ToolRef{canonicalinspect.Definition().Ref, sourceevidenceinspect.Definition().Ref}
		require.ElementsMatch(t, modelTools, contentagent.ModelTools())
		require.ElementsMatch(t, append(modelTools, scriptcompute.Definition().Ref), parent.content.definition.AllowedTools)
		require.Equal(t, parent.store, parent.content.store)
		require.Equal(t, parent.configuration, parent.content.configuration)
		require.Equal(t, parent.reviews, parent.content.reviews)
		require.EqualValues(t, 0, calls.Load(), "runtime construction must not dispatch a model")
		return
	}
	if strings.HasPrefix(mode, "supply ") {
		testSupplyAgentOwners(t, mode, f, op, module.(productAgentModule).application, deps, auth, &calls)
		return
	}
	app := buildCurrentApplicationHTTPServer(module.(productAgentModule).routes, deps)
	server := httptest.NewServer(app.Handler)
	defer server.Close()
	if strings.HasPrefix(mode, "permission ") {
		selectedMode := strings.TrimPrefix(mode, "permission ")
		if strings.HasPrefix(selectedMode, "recovery ") {
			testWorkbenchTitlePolicyRecovery(t, strings.TrimPrefix(selectedMode, "recovery "), op.OperationID, configuration, module.(productAgentModule).application, server, &calls)
		} else {
			testTitlePermissionMode(t, selectedMode, f, op.OperationID, configuration, module.(productAgentModule).application, server, &calls)
		}
		return
	}
	key := uuid.NewString()
	path := productAcquisitionBase + "/" + op.OperationID + "/product-agent/runs"
	requireMissingAgentStart(t, server, path, key)
	startBody := `{"expectedModeRevision":"0","targetPlatform":"shein"}`
	var selectedTemplate agentconfig.Receipt
	if mode == "configuration" {
		selectedTemplate, err = configuration.Execute(context.Background(), agentconfig.Command{Scope: agent.Scope{OrganizationID: "B", ActorID: "admin"}, Key: uuid.NewString(), AgentID: "product.title.agent", Operation: "create-template", Input: agentconfig.TemplateInput{Name: "Exact v1", TargetPlatform: "amazon", DefaultKnowledgeBaseID: uuid.NewString()}})
		require.NoError(t, err)
		startBody = `{"expectedModeRevision":"0","targetPlatform":"shein","templateSelection":{"templateId":"` + selectedTemplate.TemplateID + `","revision":"1"}}`
	}
	var originalBundle struct{ ID, Digest string }
	if kf != nil {
		startBody = `{"expectedModeRevision":"0","targetPlatform":"shein","knowledgeSelection":{"knowledgeBaseId":"` + kf.base.ID + `"}}`
	}
	startBody = previewAgentStart(t, server, path, startBody)
	if kf != nil {
		for _, body := range []string{`{"expectedModeRevision":"0","targetPlatform":"shein","knowledgeSelection":null}`, `{"expectedModeRevision":"0","targetPlatform":"shein","knowledgeSelection":{"knowledgeBaseId":"` + kf.base.ID + `","revisionId":"` + kf.source.CurrentReadableRevision.ID + `"}}`} {
			code, raw, e := acquisitionHTTPRequest(server, "POST", path, "admin", "B", uuid.NewString(), body)
			require.NoError(t, e)
			require.Equal(t, 400, code, string(raw))
		}
		oversizedKey := uuid.NewString()
		tooLarge := previewAgentStart(t, server, path, `{"expectedModeRevision":"0","targetPlatform":"shein","knowledgeSelection":{"knowledgeBaseId":"`+kf.oversizedBase()+`"}}`)
		code, raw, e := acquisitionHTTPRequest(server, "POST", path, "admin", "B", oversizedKey, tooLarge)
		require.NoError(t, e)
		require.Equal(t, 409, code, string(raw))
		require.Contains(t, string(raw), knowledge.ErrContextTooLarge.Error())
		escaped := previewAgentStart(t, server, path, `{"expectedModeRevision":"0","targetPlatform":"shein","knowledgeSelection":{"knowledgeBaseId":"`+kf.escapedBase()+`"}}`)
		code, raw, e = acquisitionHTTPRequest(server, "POST", path, "admin", "B", uuid.NewString(), escaped)
		require.NoError(t, e)
		require.Equal(t, 409, code, string(raw))
		require.Contains(t, string(raw), knowledge.ErrContextTooLarge.Error(), "JSON re-escaping must reject before Agent Claim")
		var runs int64
		require.NoError(t, f.owner.Table("product_agent_runs").Count(&runs).Error)
		require.Zero(t, runs)
		for _, table := range []string{"ai_invocations", "saas_organization_resource_reservations"} {
			var count int64
			require.NoError(t, f.owner.Table(table).Count(&count).Error)
			require.Zero(t, count, "oversize rejection must not create model accounting facts")
		}
		require.Zero(t, calls.Load())
		var failClaim atomic.Bool
		failClaim.Store(true)
		require.NoError(t, f.owner.Callback().Create().Before("gorm:create").Register("test-knowledge-claim-failure", func(tx *gorm.DB) {
			if tx.Statement.Table == "product_agent_runs" && failClaim.Swap(false) {
				tx.AddError(errors.New("isolated claim failure"))
			}
		}))
		code, raw, e = acquisitionHTTPRequest(server, "POST", path, "admin", "B", key, startBody)
		require.NoError(t, e)
		require.Equal(t, 503, code, string(raw))
		require.Zero(t, calls.Load())
		require.NoError(t, f.owner.Table("knowledge_context_bundles").Select("id,digest").Where("request_key = ?", key).Take(&originalBundle).Error)
		require.NoError(t, f.owner.Table("product_agent_runs").Count(&runs).Error)
		require.Zero(t, runs)
		kf.replaceSource()
	}
	for _, body := range []string{`{}`, `{"expectedModeRevision":"0","targetPlatform":"product"}`, `{"expectedModeRevision":"0","targetPlatform":""}`} {
		code, raw, err := acquisitionHTTPRequest(server, "POST", path, "admin", "B", uuid.NewString(), body)
		require.NoError(t, err)
		require.Equal(t, 400, code, string(raw))
		require.Zero(t, calls.Load())
	}
	if kf != nil {
		type startResponse struct {
			code int
			raw  []byte
			err  error
		}
		responses := make(chan startResponse, 2)
		for range 2 {
			go func() {
				code, raw, err := acquisitionHTTPRequest(server, "POST", path, "admin", "B", key, startBody)
				responses <- startResponse{code, raw, err}
			}()
		}
		for range 2 {
			response := <-responses
			require.NoError(t, response.err)
			require.Equal(t, 200, response.code, string(response.raw))
		}
		require.EqualValues(t, 4, calls.Load(), "concurrent retry acquires one Agent run/model sequence")
	}
	code, raw, err := acquisitionHTTPRequest(server, "POST", path, "admin", "B", key, startBody)
	require.NoError(t, err)
	if mode == "revoked before dispatch" || mode == "release failed" {
		// Projection uses current membership even when the invocation has already
		// recorded a stopped/UNKNOWN run. Restore the grant only to inspect that
		// original immutable result; do not dispatch another invocation.
		require.Equal(t, 403, code, string(raw))
		require.Zero(t, calls.Load())
		f.grants.revoked.Store(false)
		code, raw, err = acquisitionHTTPRequest(server, "GET", path+"/"+key, "admin", "B", "", "")
		require.NoError(t, err)
	}
	require.Equal(t, 200, code, string(raw))
	var result productAgentResultDTO
	require.NoError(t, json.Unmarshal(raw, &result))
	if unpriceableCache {
		require.NotEmpty(t, result.RunID)
		for range 2 {
			code, raw, err = acquisitionHTTPRequest(server, "POST", path, "admin", "B", key, startBody)
			require.NoError(t, err)
			require.Equal(t, 200, code, string(raw))
			var replay productAgentResultDTO
			require.NoError(t, json.Unmarshal(raw, &replay))
			require.Equal(t, result.RunID, replay.RunID)
			require.Equal(t, agent.StopModelUnknown, replay.StopReason)
			require.Equal(t, "unknown_reserved", replay.UsageStatus)
		}
		require.EqualValues(t, 1, calls.Load())
		var ids []string
		require.NoError(t, f.owner.Table("ai_invocations").Where("tenant_id = ?", "B").Pluck("invocation_id", &ids).Error)
		require.Len(t, ids, 1)
		fact, err := ledger.ReadModelInvocation(t.Context(), "B", ids[0])
		require.NoError(t, err)
		require.Equal(t, aicapability.InvocationDispatched, fact.Outcome)
		require.False(t, fact.UsageKnown)
		var reserved, finalized int64
		require.NoError(t, f.owner.Table("saas_organization_resource_reservations").Where("owner_type = ? AND state = ?", "model_invocation_v1", "reserved").Count(&reserved).Error)
		require.EqualValues(t, 1, reserved)
		require.NoError(t, f.owner.Table("saas_organization_resource_operations").Where("organization_id = ? AND operation_type = ?", "B", "model_point_finalize").Count(&finalized).Error)
		require.Zero(t, finalized)
		return
	}
	if kf != nil {
		require.NotNil(t, result.Knowledge)
		require.Equal(t, "available", result.Knowledge.Status)
		require.Equal(t, "Frozen brand text", result.Knowledge.Citations[0].Excerpt)
		require.Equal(t, kf.source.CurrentReadableRevision.ID, result.Knowledge.Citations[0].RevisionID)
		var run struct{ Payload []byte }
		require.NoError(t, f.owner.Table("product_agent_runs").Select("payload").Take(&run).Error)
		require.NotContains(t, string(run.Payload), "Frozen brand text")
		require.Contains(t, string(run.Payload), originalBundle.ID)
		require.Contains(t, string(run.Payload), originalBundle.Digest)
		var bundles int64
		require.NoError(t, f.owner.Table("knowledge_context_bundles").Where("request_key = ?", key).Count(&bundles).Error)
		require.EqualValues(t, 1, bundles)
	}
	if mode == "configuration" {
		require.Equal(t, &agentconfig.TemplateRef{TemplateID: selectedTemplate.TemplateID, Revision: "1"}, result.TemplateSelection)
		require.Nil(t, result.Knowledge, "template default never opts into Knowledge")
		wrongProfile, profileErr := module.(productAgentModule).application.selectTitleProfile(context.Background(), "B")
		require.NoError(t, profileErr)
		wrongProfile.ModelID = "another-title-model"
		wrongProfile.OfficialTariff.Model = wrongProfile.ModelID
		require.NoError(t, wrongProfile.Validate())
		bound := agent.Binding{ContextKind: "acquisition", ContextID: op.OperationID, ProductKey: op.ProductKey,
			CatalogVersion: op.CatalogVersion, PublicationID: op.PublicationID, TargetPlatform: "shein"}
		requestCtx := authidentity.WithAuthenticatedIdentity(context.Background(), authidentity.AuthenticatedIdentity{TenantID: "B", EffectiveOrganizationID: "B", HomeOrganizationID: "A", UserID: "admin", EffectiveMemberID: "member-B-admin", TokenExpiresAt: time.Now().Add(time.Hour), Roles: []string{"listingkit_admin"}})
		requestCtx, err = (productReviewCapabilityBinder{now: time.Now}).Bind(requestCtx, "Bearer admin")
		require.NoError(t, err)
		_, err = module.(productAgentModule).application.startRequestWithProfile(requestCtx, bound, key, "", "", &agentconfig.TemplateRef{TemplateID: selectedTemplate.TemplateID, Revision: "1"}, wrongProfile, "", "0")
		require.ErrorIs(t, err, agentconfig.ErrConflict, "a Chat proposal cannot adopt a different frozen Agent model under a reused key")
		configurationScope := agent.Scope{OrganizationID: "B", ActorID: "admin"}
		_, err = configuration.Execute(context.Background(), agentconfig.Command{Scope: configurationScope, Key: uuid.NewString(), AgentID: "product.title.agent", Operation: "update-template", TemplateID: selectedTemplate.TemplateID, Expected: 1, Input: agentconfig.TemplateInput{Name: "new v2", TargetPlatform: "temu"}})
		require.NoError(t, err)
		_, err = configuration.Execute(context.Background(), agentconfig.Command{Scope: configurationScope, Key: uuid.NewString(), AgentID: "product.title.agent", Operation: "archive-template", TemplateID: selectedTemplate.TemplateID, Expected: 2})
		require.NoError(t, err)
		_, err = configuration.Execute(context.Background(), agentconfig.Command{Scope: configurationScope, Key: uuid.NewString(), AgentID: "product.title.agent", Operation: "disable", Expected: 1})
		require.NoError(t, err)
		// The committed run is an immutable receipt. A route or credential change
		// cannot turn an exact same-key retry into a new model selection.
		require.NoError(t, f.owner.Model(&channelstore.ConnectionRow{}).
			Where("organization_id = ? AND connection_id = ?", "B", "default").
			Update("enabled", false).Error)
		code, raw, err = acquisitionHTTPRequest(server, "POST", path, "admin", "B", key, startBody)
		require.NoError(t, err)
		require.Equal(t, 200, code, string(raw))
		require.Contains(t, string(raw), result.RunID)
		require.EqualValues(t, 4, calls.Load())
		newKey := uuid.NewString()
		code, raw, err = acquisitionHTTPRequest(server, "POST", path, "admin", "B", newKey, startBody)
		require.NoError(t, err)
		require.Equal(t, http.StatusPreconditionRequired, code, string(raw))
		require.JSONEq(t, `{"code":"PRECONDITION_REQUIRED"}`, string(raw))
		requireMissingAgentStart(t, server, path, newKey)
		require.EqualValues(t, 4, calls.Load())
		application := module.(productAgentModule).application
		recent, _, recentErr := configuration.Recent(context.Background(), agent.Scope{OrganizationID: "B", ActorID: "admin"}, "member-B-admin", "product.title.agent", "", 20, application.store, func(b agent.Binding) error { require.Equal(t, op.ProductKey, b.ProductKey); return nil })
		require.NoError(t, recentErr)
		require.Len(t, recent, 1)
		require.Equal(t, result.RunID, recent[0].RunID)
		for _, failure := range []error{agentconfig.ErrUnavailable, context.DeadlineExceeded, errors.New("fixture dependency outage")} {
			items, next, err := configuration.Recent(context.Background(), agent.Scope{OrganizationID: "B", ActorID: "admin"}, "member-B-admin", "product.title.agent", "", 20, application.store, func(agent.Binding) error { return failure })
			require.ErrorIs(t, err, failure, "an outage is not an empty authorized history")
			require.Empty(t, items)
			require.Empty(t, next)
		}
		denied, _, recentErr := configuration.Recent(context.Background(), agent.Scope{OrganizationID: "B", ActorID: "other"}, "member-B-other", "product.title.agent", "", 20, application.store, func(agent.Binding) error { return nil })
		require.NoError(t, recentErr)
		require.Empty(t, denied)
		denied, next, recentErr := configuration.Recent(context.Background(), agent.Scope{OrganizationID: "B", ActorID: "admin"}, "member-B-admin-replacement", "product.title.agent", "", 20, application.store, func(agent.Binding) error {
			t.Fatal("foreign member must be filtered before resource authorization")
			return nil
		})
		require.NoError(t, recentErr)
		require.Empty(t, denied)
		require.Empty(t, next)
		var originalSnapshot struct{ ID string }
		require.NoError(t, f.owner.Table("agent_configuration.start_snapshots").Select("id").Where("organization_id=? AND actor_id=? AND request_key=?", "B", "admin", key).Take(&originalSnapshot).Error)
		_, _, recentErr = configuration.Recent(context.Background(), agent.Scope{OrganizationID: "B", ActorID: "admin"}, "member-B-admin-replacement", "product.title.agent", originalSnapshot.ID, 20, application.store, func(agent.Binding) error { return nil })
		require.ErrorIs(t, recentErr, agentconfig.ErrInvalid, "another member's snapshot cannot act as a cursor")
	}
	if mode == "release failed" {
		require.Equal(t, agent.StopModelUnknown, result.StopReason)
		require.Positive(t, result.Tokens)
		require.Equal(t, "unknown_reserved", result.UsageStatus)
		require.Zero(t, calls.Load())
		var remaining int64
		require.NoError(t, f.owner.Table("saas_organization_resource_reservations").Where("owner_type = ? AND state = ?", "model_invocation_v1", "reserved").Count(&remaining).Error)
		require.EqualValues(t, 1, remaining, "failed release must not be acknowledged as zero usage")
		var terminal struct{ Outcome string }
		require.NoError(t, f.owner.Table("ai_invocations").Select("outcome").Take(&terminal).Error)
		require.Equal(t, string(aicapability.InvocationFailed), terminal.Outcome, "terminal fact alone does not confirm release")
		f.grants.revoked.Store(false)
		code, raw, err = acquisitionHTTPRequest(server, "POST", path, "admin", "B", key, `{"expectedModeRevision":"0","targetPlatform":"shein"}`)
		require.NoError(t, err)
		require.Equal(t, 200, code, string(raw))
		require.Zero(t, calls.Load())
		return
	}
	if mode == "no quota" || mode == "revoked before dispatch" {
		require.Equal(t, agent.Stopped, result.Phase, string(raw))
		require.Equal(t, agent.StopDependency, result.StopReason)
		require.Zero(t, result.Tokens)
		require.Zero(t, result.EstimatedCostMicros)
		require.Equal(t, "observed", result.UsageStatus)
		require.Zero(t, calls.Load())
		var remaining int64
		require.NoError(t, f.owner.Table("saas_organization_resource_reservations").Where("owner_type = ? AND state = ?", "model_invocation_v1", "reserved").Count(&remaining).Error)
		require.Zero(t, remaining, "no provider call must not occupy quota")
		var terminal struct{ Outcome string }
		require.NoError(t, f.owner.Table("ai_invocations").Select("outcome").Take(&terminal).Error)
		require.Equal(t, string(aicapability.InvocationFailed), terminal.Outcome)
		if mode == "revoked before dispatch" {
			require.NoError(t, f.owner.Table("saas_organization_resource_reservations").Where("owner_type = ? AND state = ?", "model_invocation_v1", "released").Count(&remaining).Error)
			require.EqualValues(t, 1, remaining)
		}
		return
	}
	if mode == "guessed without tool" || mode == "asset only" {
		require.False(t, result.CanSubmitReview, string(raw))
		require.Equal(t, agent.StopRepairLimit, result.StopReason)
		require.Equal(t, agent.HumanReviewRequired, result.Phase)
		before := calls.Load()
		code, raw, err = acquisitionHTTPRequest(server, "POST", path+"/"+key+"/review", "admin", "B", "", `{}`)
		require.NoError(t, err)
		require.Equal(t, 409, code, string(raw))
		require.Equal(t, before, calls.Load())
		return
	}
	require.Equal(t, agent.HumanReviewRequired, result.Phase, string(raw))
	require.True(t, result.CanSubmitReview)
	if mode == "image advice" {
		require.NotNil(t, result.ImageAdvice, "the actual audited Tool output must reach the fixed HTTP consumer")
		require.NoError(t, result.ImageAdvice.Verify())
		require.Equal(t, result.ProductKey, result.ImageAdvice.Binding.ProductKey)
		require.Equal(t, "product.image.analyze", result.ImageAdvice.Evidence.ToolID)
		require.Nil(t, result.ImageAdvice.Binding.Target, "generic facts do not acquire a Store or official-rule authority")
		require.NotEmpty(t, result.ImageAdvice.Facts)
	}
	if googleTitle {
		require.EqualValues(t, 136, result.Tokens)
	} else {
		require.EqualValues(t, 120, result.Tokens)
	}
	require.EqualValues(t, 4, calls.Load())
	// Replaying Start and reading after reconstructing its HTTP handler never
	// cause an extra model call. The same candidate enters existing Review.
	code, raw, err = acquisitionHTTPRequest(server, "POST", path, "admin", "B", key, startBody)
	require.NoError(t, err)
	require.Equal(t, 200, code, string(raw))
	require.EqualValues(t, 4, calls.Load())
	if kf != nil {
		code, raw, err = acquisitionHTTPRequest(server, "POST", path, "admin", "B", key, `{"expectedModeRevision":"0","targetPlatform":"shein"}`)
		require.NoError(t, err)
		require.Equal(t, 409, code, string(raw))
		require.EqualValues(t, 4, calls.Load())
		code, raw, err = acquisitionHTTPRequest(server, "POST", path, "admin", "B", key, `{"expectedModeRevision":"0","targetPlatform":"shein","knowledgeSelection":{"knowledgeBaseId":"`+uuid.NewString()+`"}}`)
		require.NoError(t, err)
		require.Equal(t, 409, code, string(raw))
		require.EqualValues(t, 4, calls.Load())
	}
	code, raw, err = acquisitionHTTPRequest(server, "POST", path, "admin", "B", key, `{"expectedModeRevision":"0","targetPlatform":"temu"}`)
	require.NoError(t, err)
	require.Equal(t, 409, code, string(raw))
	require.EqualValues(t, 4, calls.Load())
	code, raw, err = acquisitionHTTPRequest(server, "GET", path+"/"+key, "admin", "B", "", "")
	require.NoError(t, err)
	require.Equal(t, 200, code, string(raw))
	require.Contains(t, string(raw), `"targetPlatform":"shein"`)
	code, raw, err = acquisitionHTTPRequest(server, "POST", path+"/"+key+"/resume", "admin", "B", "", `{"revision":"2","feedback":"continue","targetPlatform":"temu"}`)
	require.NoError(t, err)
	require.Equal(t, 400, code, string(raw))
	code, raw, err = acquisitionHTTPRequest(server, "GET", path+"/"+key, "admin", "A", "", "")
	require.NoError(t, err)
	require.NotEqual(t, 200, code, string(raw))
	require.EqualValues(t, 4, calls.Load())
	if mode == "title historical pending" {
		testTitlePreviousRegistrationReadOnly(t, module.(productAgentModule).application, f.owner, server, key, path, startBody, "", &calls)
		return
	}
	code, raw, err = acquisitionHTTPRequest(server, "POST", path+"/"+key+"/review", "admin", "B", "", `{}`)
	require.NoError(t, err)
	if mode == "configuration" {
		// A readable frozen result is not authority for a new Review write after
		// its registered configuration was disabled/template archived above.
		require.Equal(t, 409, code, string(raw))
		require.EqualValues(t, 4, calls.Load())
		return
	}
	require.Equal(t, 200, code, string(raw))
	var link struct {
		ProposalID string `json:"proposalId"`
	}
	require.NoError(t, json.Unmarshal(raw, &link))
	view := titleCall(t, server, "GET", titleBasePath+"/"+link.ProposalID, "admin", "B", "", "", 200)
	require.Equal(t, "pending", view.State)
	require.Equal(t, "Reviewed bottle title", view.Title)
	if mode == "title historical committed" {
		testTitlePreviousRegistrationReadOnly(t, module.(productAgentModule).application, f.owner, server, key, path, startBody, view.ID, &calls)
		return
	}
	if kf != nil {
		code, raw, err = acquisitionHTTPRequest(server, "GET", titleBasePath+"/"+view.ID, "admin", "B", "", "")
		require.NoError(t, err)
		require.Equal(t, 200, code, string(raw))
		require.Contains(t, string(raw), "Frozen brand text")
		// A fresh Review handler reloads the durable opaque origin, not copied text.
		reloaded, buildErr := buildProductAgentModule(context.Background(), f.db, deps, auth, settings, nil)
		require.NoError(t, buildErr)
		app = buildCurrentApplicationHTTPServer(reloaded.(productAgentModule).routes, deps)
		reopened := httptest.NewServer(app.Handler)
		defer reopened.Close()
		code, raw, err = acquisitionHTTPRequest(reopened, "GET", titleBasePath+"/"+view.ID, "admin", "B", "", "")
		require.NoError(t, err)
		require.Equal(t, 200, code, string(raw))
		require.Contains(t, string(raw), kf.source.CurrentReadableRevision.ID)
		require.EqualValues(t, 4, calls.Load())
		f.grants.revoked.Store(true)
		code, raw, err = acquisitionHTTPRequest(reopened, "GET", titleBasePath+"/"+view.ID, "admin", "B", "", "")
		require.NoError(t, err)
		require.Equal(t, 403, code, string(raw))
		require.NotContains(t, string(raw), "Frozen brand text")
		require.NotContains(t, string(raw), "Brand wording")
		f.grants.revoked.Store(false)
		_, disableErr := kf.service.Mutate(context.Background(), knowledge.Command{Scope: knowledge.Scope{OrganizationID: "B", ActorID: "admin"}, Kind: "base_disable", Key: uuid.NewString(), BaseID: kf.base.ID, Version: kf.base.Version})
		require.NoError(t, disableErr)
		// An already claimed Start replays only its original opaque request. It
		// needs no disabled content and must not send another model request.
		code, raw, err = acquisitionHTTPRequest(reopened, "POST", path, "admin", "B", key, startBody)
		require.NoError(t, err)
		require.Equal(t, 200, code, string(raw))
		require.Contains(t, string(raw), result.RunID)
		require.Contains(t, string(raw), `"status":"unavailable"`)
		require.NotContains(t, string(raw), "Frozen brand text")
		require.NotContains(t, string(raw), "Brand wording")
		require.EqualValues(t, 4, calls.Load())
		for _, changed := range []string{`{"expectedModeRevision":"0","targetPlatform":"shein"}`, `{"expectedModeRevision":"0","targetPlatform":"shein","knowledgeSelection":{"knowledgeBaseId":"` + uuid.NewString() + `"}}`} {
			code, raw, err = acquisitionHTTPRequest(reopened, "POST", path, "admin", "B", key, changed)
			require.NoError(t, err)
			require.Equal(t, 409, code, string(raw))
		}
		code, raw, err = acquisitionHTTPRequest(reopened, "POST", path, "admin", "B", uuid.NewString(), startBody)
		require.NoError(t, err)
		require.Equal(t, 409, code, string(raw))
		require.EqualValues(t, 4, calls.Load(), "disabled context cannot authorize a new claim or dispatch")
		// A bundle without a claimed run cannot use the metadata-only replay
		// seam to pass disablement, even under its original command identity.
		unclaimedBase, createErr := kf.service.Mutate(context.Background(), knowledge.Command{Scope: knowledge.Scope{OrganizationID: "B", ActorID: "admin"}, Kind: "base_create", Key: uuid.NewString(), Name: "Unclaimed guide"})
		require.NoError(t, createErr)
		kf.addSource(unclaimedBase.Base.ID, "Never dispatched", "")
		unclaimedKey := uuid.NewString()
		unclaimedBody := `{"expectedModeRevision":"0","targetPlatform":"shein","knowledgeSelection":{"knowledgeBaseId":"` + unclaimedBase.Base.ID + `"}}`
		unclaimedBody = previewAgentStart(t, reopened, path, unclaimedBody)
		var failUnclaimed atomic.Bool
		failUnclaimed.Store(true)
		require.NoError(t, f.owner.Callback().Create().Before("gorm:create").Register("test-disable-unclaimed", func(tx *gorm.DB) {
			if tx.Statement.Table == "product_agent_runs" && failUnclaimed.Swap(false) {
				tx.AddError(errors.New("isolated unclaimed failure"))
			}
		}))
		code, raw, err = acquisitionHTTPRequest(reopened, "POST", path, "admin", "B", unclaimedKey, unclaimedBody)
		require.NoError(t, err)
		require.Equal(t, 503, code, string(raw))
		_, disableErr = kf.service.Mutate(context.Background(), knowledge.Command{Scope: knowledge.Scope{OrganizationID: "B", ActorID: "admin"}, Kind: "base_disable", Key: uuid.NewString(), BaseID: unclaimedBase.Base.ID, Version: unclaimedBase.Base.Version})
		require.NoError(t, disableErr)
		code, raw, err = acquisitionHTTPRequest(reopened, "POST", path, "admin", "B", unclaimedKey, unclaimedBody)
		require.NoError(t, err)
		require.Equal(t, 409, code, string(raw))
		require.Contains(t, string(raw), knowledge.ErrInactive.Error())
		var unclaimedRuns int64
		require.NoError(t, f.owner.Table("product_agent_runs").Where("request_key = ?", unclaimedKey).Count(&unclaimedRuns).Error)
		require.Zero(t, unclaimedRuns)
		require.EqualValues(t, 4, calls.Load())
		code, raw, err = acquisitionHTTPRequest(reopened, "GET", titleBasePath+"/"+view.ID, "admin", "B", "", "")
		require.NoError(t, err)
		require.Equal(t, 200, code, string(raw))
		require.Contains(t, string(raw), `"status":"unavailable"`)
		require.NotContains(t, string(raw), "Frozen brand text")
		require.NotContains(t, string(raw), "Brand wording")
		var activePermits int64
		require.NoError(t, f.owner.Table("knowledge_dispatch_permits").Where("state = ?", "ACTIVE").Count(&activePermits).Error)
		require.Zero(t, activePermits)
	}
	var callsCount int64
	require.NoError(t, f.owner.Table("product_agent_tool_calls").Count(&callsCount).Error)
	require.EqualValues(t, 2, callsCount)
	var usage struct{ Quantity int64 }
	require.NoError(t, f.owner.Table("saas_organization_resource_events").Select("SUM(consumed_delta) AS quantity").Where("source_type = ?", "model_invocation_v1").Scan(&usage).Error)
	if googleTitle {
		// Four calls: 20 input + 2*(10 visible + 4 thought) output points each.
		require.EqualValues(t, 192, usage.Quantity)
		assertGoogleTitleUsage(t, f.owner, ledger)
	} else {
		require.EqualValues(t, 160, usage.Quantity)
	}
	// The human, using the original Review endpoint, decides and applies.
	accepted := titleCall(t, server, "POST", titleBasePath+"/"+view.ID+"/decisions", "admin", "B", uuid.NewString(), `{"action":"accept","expected_revision":1}`, 200)
	_ = accepted
	code, raw, err = acquisitionHTTPRequest(server, "POST", titleBasePath+"/"+view.ID+"/apply", "admin", "B", uuid.NewString(), `{"expected_revision":2}`)
	require.NoError(t, err)
	require.Equal(t, 200, code, string(raw))
	require.Equal(t, "applied", decodeTitleView(t, raw).State)
	f.grants.revoked.Store(true)
	code, raw, err = acquisitionHTTPRequest(server, "GET", path+"/"+key, "admin", "B", "", "")
	require.NoError(t, err)
	require.NotEqual(t, 200, code, string(raw))
}

func credentialcmdForFixture(f httpModelFixture) credential.Command {
	return credential.Command{OrganizationID: f.TenantID, ActorID: "fixture", Key: uuid.NewString(), ConnectionID: f.ClientName, Provider: "openai", Channel: "openai-direct", Account: "fixture", Region: "global", BaseURL: f.BaseURL, Secret: f.APIKey, Enabled: true}
}

func TestOwnedDecisionHTTP(t *testing.T) {
	for _, mode := range []string{"owned selection", "owned research", "owned selection/early-interrupt", "owned selection/interrupt", "owned research/interrupt", "owned selection/unknown", "owned selection/invalid", "owned selection/extra-field", "owned selection/wrong-stage", "owned selection/refusal", "owned selection/truncated", "owned selection/foreign-id", "owned selection/malformed", "owned selection/cross-evidence", "owned selection/terminal", "owned selection/claim"} {
		t.Run(mode, func(t *testing.T) { testProductAgentOwners(t, mode) })
	}
}

type decisionCommercialSpy struct {
	ProductAgentInvocationLedger
	failure         string
	claims, records atomic.Int32
	calls           atomic.Int32
}

func (s *decisionCommercialSpy) SetUsageSettler(aicapability.InvocationUsageSettler) {
	s.ProductAgentInvocationLedger.SetUsageSettler(s)
}
func (s *decisionCommercialSpy) ReserveAIInvocationUsage(context.Context, string, string, string, int64, time.Time) error {
	s.calls.Add(1)
	return errors.New("commercial reserve")
}
func (s *decisionCommercialSpy) ReleaseAIInvocationUsage(context.Context, string, string) error {
	s.calls.Add(1)
	return errors.New("commercial release")
}
func (s *decisionCommercialSpy) SettleAIInvocationUsage(context.Context, string, string, string, int64, time.Time) error {
	s.calls.Add(1)
	return errors.New("commercial settlement")
}

func (s *decisionCommercialSpy) ClaimInvocation(ctx context.Context, record aicapability.InvocationRecord) (bool, error) {
	acquired, err := s.ProductAgentInvocationLedger.ClaimInvocation(ctx, record)
	if err == nil && acquired && s.claims.Add(1) == 2 && s.failure == "claim" {
		return false, errors.New("lost claim acknowledgement")
	}
	return acquired, err
}
func (s *decisionCommercialSpy) RecordInvocation(ctx context.Context, record aicapability.InvocationRecord) error {
	err := s.ProductAgentInvocationLedger.RecordInvocation(ctx, record)
	if err == nil && s.records.Add(1) == 2 && s.failure == "terminal" {
		return errors.New("lost terminal acknowledgement")
	}
	return err
}
