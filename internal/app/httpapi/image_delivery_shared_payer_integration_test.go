//go:build integration

package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	imagetemporal "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/temporal"
)

type offlineSharedImagePayerCase struct {
	db                  *gorm.DB
	queue               productImagePlanningQueue
	scope               aiworkbench.Scope
	fixture             *offlineImageChain
	start               deliveryRequestBody
	request             func(string, string, deliveryRequestBody) *httptest.ResponseRecorder
	readView            func(*httptest.ResponseRecorder) imageDeliveryTaskView
	payer               aicapability.SharedPlatformSendPolicy
	route               aicapability.ModelProfile
	visionCharge, total int64
	visionID            string
}

func runSharedImagePayerCases(t *testing.T, test offlineSharedImagePayerCase) {
	t.Helper()
	ctx := t.Context()
	app := test.fixture.runtime.app.imageTasks
	ledger := app.agent.config.Ledger.(*aistore.GormInvocationRecorder)
	tariff := test.route.OfficialTariff
	tariff.Model = "qwen4-max"
	text := aicapability.InvocationRecord{
		InvocationID: "offline-shared-text", AgentRunID: "offline-shared-text-run",
		TenantID: test.scope.OrganizationID, UserID: "actor", MemberID: "member", InputHash: offlineHash([]byte("fixture text request")),
		Capability: aicapability.CapabilityDecision, Operation: aicapability.OperationProductContentDecision,
		ProviderID: "bailian", ModelID: tariff.Model, CredentialReference: test.route.CredentialVersion,
		ConfigurationVersion: "offline-text-route", PolicyVersion: tariff.PriceVersion, Currency: tariff.Currency,
		OfficialTariff: tariff, MaximumPromptTokens: 4096, MaximumCompletionTokens: 1024,
		StartedAt: time.Now().UTC(), Attempt: 1, Outcome: aicapability.InvocationDispatched,
		BillingMode: aicapability.ModelPlatformPoints, SettlementVersion: aicapability.InvocationDirectSettlementV1,
	}
	claimText := func(fact aicapability.InvocationRecord, payer aicapability.SharedPlatformSendPolicy) (bool, error) {
		return ledger.ClaimSharedPlatformDispatch(ctx, fact, payer, func(context.Context) (aicapability.SharedPlatformSendPolicy, error) {
			return payer, nil
		})
	}
	start := func() aiworkbench.BusinessTask {
		body := test.start
		body.TaskKey = uuid.NewString()
		view := test.readView(test.request(http.MethodPost, "/start", body))
		task, err := app.store.ReadImageTask(ctx, test.scope, view.TaskID)
		require.NoError(t, err)
		return task
	}
	waitBlocked := func(task aiworkbench.BusinessTask) {
		intent, _, err := aiworkbench.DecodeImageTaskIntent(task.ExecutionRequest)
		require.NoError(t, err)
		require.Eventually(t, func() bool {
			state, err := test.queue.Read(ctx, productImagePlanningJob(task, intent))
			return err == nil && state == imagetemporal.ProductImagePlanningBlocked
		}, 8*time.Second, 100*time.Millisecond)
	}
	assertObserved := func(id string) {
		var account string
		var observed bool
		require.NoError(t, test.db.Raw("SELECT shared_dispatch_account, shared_usage_observed_at IS NOT NULL FROM ai_invocations WHERE invocation_id=?",
			id).Row().Scan(&account, &observed))
		require.Equal(t, test.payer.Account, account)
		require.True(t, observed)
	}
	assertObserved(test.visionID)

	assertNoNewVision := func(t *testing.T, task aiworkbench.BusinessTask) {
		t.Helper()
		exists, err := ledger.HasInvocationID(ctx, aiworkbench.ImagePlanningInvocationID(task.ID))
		require.NoError(t, err)
		require.False(t, exists, "an explicitly refused shared claim must not create a vision invocation")
		require.EqualValues(t, 1, test.fixture.vision.Load())
		require.EqualValues(t, 1, test.fixture.sends.Load())
		assertOfflineImageDebits(t, test.db, test.scope.OrganizationID, 2, test.total)
	}

	t.Run("shared usage threshold ends the task without a vision claim", func(t *testing.T) {
		test.fixture.sharedUsageLimit.Store(test.visionCharge)
		defer test.fixture.sharedUsageLimit.Store(test.payer.ActualLimitMicropoints)
		task := start()
		waitBlocked(task)
		assertNoNewVision(t, task)
	})

	t.Run("temporarily busy payer resumes the same photo delivery task", func(t *testing.T) {
		claimed, err := claimText(text, test.payer)
		require.NoError(t, err)
		require.True(t, claimed)
		task := start()
		intent, _, err := aiworkbench.DecodeImageTaskIntent(task.ExecutionRequest)
		require.NoError(t, err)
		require.Eventually(t, func() bool {
			return test.fixture.planningAttempt(task.ID) >= 2
		}, 8*time.Second, 100*time.Millisecond, "the same authorized task must keep waiting")
		state, err := test.queue.Read(ctx, productImagePlanningJob(task, intent))
		require.NoError(t, err)
		require.Equal(t, imagetemporal.ProductImagePlanningPending, state)
		assertNoNewVision(t, task)
		// This synthetic sibling never reached a provider.
		closed := text
		closed.Outcome, closed.UsageKnown, closed.FinishedAt = aicapability.InvocationFailed, true, time.Now().UTC()
		closed.ErrorCode = "rejected_before_dispatch"
		require.NoError(t, ledger.RecordInvocation(ctx, closed))
		var ready imageDeliveryTaskView
		require.Eventually(t, func() bool {
			ready = test.readView(test.request(http.MethodGet, "/tasks/"+task.ID, deliveryRequestBody{}))
			return ready.Progress == "ready"
		}, 30*time.Second, 150*time.Millisecond)
		require.Equal(t, task.ID, ready.TaskID)
		require.NotNil(t, ready.Plan)
		require.Len(t, ready.Plan.Slots, 4)
		require.NotNil(t, ready.Plan.Slots[3].Material.Candidate)
		run, accepted := test.fixture.providerTasks.Load("offline-flare-desk-2")
		require.True(t, accepted)
		require.Equal(t, ready.Plan.Slots[3].Material.Candidate.RunID, run)
		id := aiworkbench.ImagePlanningInvocationID(task.ID)
		fact, err := ledger.ReadModelInvocation(ctx, test.scope.OrganizationID, id)
		require.NoError(t, err)
		require.Equal(t, task.ID, fact.BusinessTaskID)
		require.Equal(t, aicapability.InvocationSucceeded, fact.Outcome)
		assertObserved(id)
		reviewOfflineImageDelivery(t, task.ID, ready, test.fixture, test.request, test.readView)
		assertOfflineImageTaskActions(t, test.db, task.ID, intent.Key)
		require.EqualValues(t, 2, test.fixture.vision.Load())
		require.EqualValues(t, 2, test.fixture.sends.Load())
		assertOfflineImageDebits(t, test.db, test.scope.OrganizationID, 4, 2*test.total)
	})

	t.Run("trusted bad vision output settles and counts toward the same payer", func(t *testing.T) {
		test.fixture.planVariant.Store(offlinePlanInvalidJSON)
		defer test.fixture.planVariant.Store(offlinePlanDefault)
		task := start()
		waitBlocked(task)
		id := aiworkbench.ImagePlanningInvocationID(task.ID)
		fact, err := ledger.ReadModelInvocation(ctx, test.scope.OrganizationID, id)
		require.NoError(t, err)
		require.Equal(t, aicapability.InvocationUsageObservedFailed, fact.Outcome)
		require.True(t, fact.UsageKnown)
		require.NoError(t, app.agent.points.ConfirmDirectModelSettlement(ctx, test.scope.OrganizationID, id))
		assertObserved(id)
		_, err = app.store.ReadImagePlanningReceipt(ctx, task)
		require.ErrorIs(t, err, aiworkbench.ErrNotFound)
		advanced := test.readView(test.request(http.MethodPost, "/tasks/"+task.ID+"/advance", deliveryRequestBody{}))
		require.Equal(t, task.ID, advanced.TaskID)
		require.EqualValues(t, 3, test.fixture.vision.Load())
		require.EqualValues(t, 2, test.fixture.sends.Load())
		assertOfflineImageDebits(t, test.db, test.scope.OrganizationID, 5, 2*test.total+test.visionCharge)
		atLimit := test.payer
		atLimit.ActualLimitMicropoints = 3 * test.visionCharge
		next := text
		next.InvocationID = "offline-shared-next-after-usage"
		claimed, err := claimText(next, atLimit)
		require.ErrorIs(t, err, aicapability.ErrSharedPlatformSendStopped)
		require.False(t, claimed)
	})

	t.Run("missing vision usage stops same payer and keeps original task key", func(t *testing.T) {
		test.fixture.planVariant.Store(offlinePlanMissingUsage)
		defer test.fixture.planVariant.Store(offlinePlanDefault)
		task := start()
		require.Eventually(t, func() bool {
			return test.fixture.planningAttempt(task.ID) >= 2
		}, 12*time.Second, 100*time.Millisecond)
		id := aiworkbench.ImagePlanningInvocationID(task.ID)
		fact, err := ledger.ReadModelInvocation(ctx, test.scope.OrganizationID, id)
		require.NoError(t, err)
		require.Equal(t, aicapability.InvocationDispatched, fact.Outcome)
		require.False(t, fact.UsageKnown)
		_, err = app.store.ReadImagePlanningReceipt(ctx, task)
		require.ErrorIs(t, err, aiworkbench.ErrNotFound)
		claimed, err := ledger.ClaimSharedPlatformDispatch(ctx, fact, test.payer, func(context.Context) (aicapability.SharedPlatformSendPolicy, error) {
			t.Error("an existing key must return before asking for a new authorization")
			return test.payer, nil
		})
		require.NoError(t, err)
		require.False(t, claimed)
		advanced := test.readView(test.request(http.MethodPost, "/tasks/"+task.ID+"/advance", deliveryRequestBody{}))
		require.Equal(t, task.ID, advanced.TaskID)
		require.EqualValues(t, 4, test.fixture.vision.Load())
		require.EqualValues(t, 2, test.fixture.sends.Load())
		assertOfflineImageDebits(t, test.db, test.scope.OrganizationID, 5, 2*test.total+test.visionCharge)

		next := text
		next.InvocationID = "offline-shared-next-while-unknown"
		claimed, err = claimText(next, test.payer)
		require.ErrorIs(t, err, aicapability.ErrSharedPlatformSendStopped)
		require.False(t, claimed)
		independent := test.payer
		independent.Account = "offline-independent-payer"
		next.InvocationID = "offline-independent-text"
		claimed, err = claimText(next, independent)
		require.NoError(t, err)
		require.True(t, claimed)
	})
}
