package orgresourceadapter

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einorouter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type sharedChoiceTestTransport func(*http.Request) (*http.Response, error)

func (f sharedChoiceTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestSharedPlatformStoreRouteChoicePostgres(t *testing.T) {
	testSharedPlatformStoreRouteChoicePostgres(t, false)
}

func TestSharedPlatformStoreRouteSystemOneChoicePostgres(t *testing.T) {
	testSharedPlatformStoreRouteChoicePostgres(t, true)
}

func testSharedPlatformStoreRouteChoicePostgres(t *testing.T, systemOne bool) {
	t.Helper()
	resource, native := rejectionPostgresDatabases(t)
	ctx := t.Context()
	started := time.Now().UTC()
	_, _, _, authorizer, product := modelPointFixtureWithDatabases(t, resource, native, started)
	for _, ddl := range []string{
		"ALTER TABLE public.ai_invocations ADD COLUMN settlement_due_at timestamptz, ADD COLUMN shared_dispatch_account text, ADD COLUMN shared_usage_observed_at timestamptz",
		"CREATE INDEX idx_ai_invocations_settlement_due ON public.ai_invocations (settlement_due_at, invocation_id) WHERE settlement_due_at IS NOT NULL",
		"CREATE INDEX idx_ai_invocations_shared_dispatch_account ON public.ai_invocations (shared_dispatch_account, shared_usage_observed_at) WHERE shared_dispatch_account IS NOT NULL",
	} {
		require.NoError(t, native.Exec(ddl).Error)
	}
	newRecorder := func() *aistore.GormInvocationRecorder {
		db, err := gorm.Open(native.Dialector, &gorm.Config{Logger: native.Logger})
		require.NoError(t, err)
		pool, err := db.DB()
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, pool.Close()) })
		recorder, err := aistore.NewStartupInvocationRecorder(ctx, db)
		require.NoError(t, err)
		return recorder
	}
	left, right := newRecorder(), newRecorder()
	repo, err := NewGormModelInvocationRepository(resource, TransactionConfig{}, left, authorizer)
	require.NoError(t, err)
	left.SetUsageSettler(repo)
	right.SetUsageSettler(repo)
	limits, err := NewGormMemberLimitRepository(resource, TransactionConfig{})
	require.NoError(t, err)
	_, err = limits.SetMonthlyLimit(ctx, orgresource.SetMemberLimitExecution{
		UnitVersion: aicapability.AIPointMicrounitV1, OrganizationID: "org", MemberID: "member",
		ActorID: "admin", OperationID: "shared-test-limit", Target: 600_000, ExpectedVersion: 1,
	})
	require.NoError(t, err)
	_, err = limits.SetMonthlyLimit(ctx, orgresource.SetMemberLimitExecution{
		UnitVersion: aicapability.AIPointMicrounitV1, OrganizationID: "other-org", MemberID: "member",
		ActorID: "admin", OperationID: "shared-test-limit", Target: 600_000,
	})
	require.NoError(t, err)
	require.NoError(t, resource.Omit("Reservations", "Debts").Create(&organizationResourceBucketRow{
		QuantityUnit: resourceQuantityUnit("ai_point"), OrganizationID: "other-org", ResourceType: "ai_point", Available: 600_000,
	}).Error)
	setAvailable := func(points int64) {
		require.NoError(t, resource.Model(&organizationResourceBucketRow{}).Where("organization_id = ?", "org").Update("available", points).Error)
	}
	setAvailable(600_000)
	tariff := aicapability.OfficialModelTariff{
		UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "test-choice-price", FXVersion: "test-fx",
		Model: "synthetic-choice", Channel: "synthetic-platform", Currency: "CNY", CNYMicrosPerCurrencyUnit: 1_000_000,
		UsageVersion: aicapability.DecisionChoiceUsageV1,
		Rates:        aicapability.OfficialModelRates{InputText: 20_000, CachedInputText: 5_000, CacheWriteInputText: 40_000},
	}
	profile := aicapability.ModelProfile{
		BillingMode: aicapability.ModelPlatformPoints, ClientName: "fixture-choice", ConnectionID: "fixture-alias-a", ProviderID: "openai", ModelID: tariff.Model,
		AdapterKind: aicapability.StoreRouteDecisionAdapter, EndpointIdentityDigest: governed.EndpointIdentityDigest(credential.OfficialOpenAIBaseURL),
		CredentialVersion: "test-credential", RoutingPolicyVersion: "test-route-version", AdapterPolicyVersion: "test-adapter",
		PromptVersion: einorouter.DecisionPromptVersion, OutputSchemaVersion: einorouter.DecisionSchemaVersion,
		UsageMappingVersion: tariff.UsageVersion, CostPricingVersion: tariff.PriceVersion, OfficialTariff: tariff, Currency: tariff.Currency,
		MaximumPromptTokens: 16_384, MaximumInputBytes: 8192, MaximumOutputBytes: 8192, DeadlineBound: 20 * time.Second,
	}
	baseURL, operationPath := credential.OfficialOpenAIBaseURL, "/decisions"
	validAnswer := `{"type":"choice","name":"intent","choice":"STORE_OVERVIEW_ACTIVE","confidence":0.7,"probabilities":[{"value":"STORE_OVERVIEW_ACTIVE","probability":0.7},{"value":"STORE_OVERVIEW_ALL_NON_DELETED","probability":0.1},{"value":"PRODUCT_TASK","probability":0.1},{"value":"CLARIFY","probability":0.1}]}`
	validUsage := `{"input_tokens":120,"input_tokens_details":{"cached_tokens":10,"cache_write_tokens":20},"output_tokens":6,"output_tokens_details":{"reasoning_tokens":5},"total_tokens":126}`
	if systemOne {
		baseURL, operationPath = "https://fixture-c2.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", "/systemone"
		tariff.Model, tariff.Channel = aicapability.BailianSystemOneChoiceModel, aicapability.BailianSystemOneChoiceAdapter
		tariff.UsageVersion = aicapability.BailianSystemOneChoiceUsageV1
		tariff.Rates = aicapability.OfficialModelRates{InputText: 300_000}
		profile.ProviderID, profile.ModelID, profile.AdapterKind = "bailian", tariff.Model, aicapability.BailianSystemOneChoiceAdapter
		profile.AdapterPolicyVersion = aicapability.BailianSystemOneChoiceAdapter
		profile.EndpointIdentityDigest, profile.UsageMappingVersion, profile.OfficialTariff = governed.EndpointIdentityDigest(baseURL), tariff.UsageVersion, tariff
		validAnswer = `{"type":"choice","choice":"STORE_OVERVIEW_ACTIVE","confidence":0.7,"probabilities":{"STORE_OVERVIEW_ACTIVE":0.7,"CLARIFY":0.3}}`
		validUsage = `{"input_tokens":125}`
	}
	policy := aicapability.SharedPlatformSendPolicy{Account: "fixture-same-payer", Window: time.Hour, ActualLimitMicropoints: 1_000_000, MaxInFlight: 1}
	input := func(org, id, alias string) aicapability.DecisionChoiceIdentity {
		p := profile
		p.ConnectionID = alias
		result, err := einorouter.PrepareStoreDecision(aiworkbench.Scope{OrganizationID: org, ActorID: "actor"}, "member", id, "How many active stores?", p)
		require.NoError(t, err)
		return result
	}
	digest := func(identity aicapability.DecisionChoiceIdentity) string {
		hash, err := governed.PrepareStoreRouteChoice(identity, baseURL)
		require.NoError(t, err)
		return hash
	}
	admission := func(identity aicapability.DecisionChoiceIdentity, p aicapability.SharedPlatformSendPolicy) governed.StoreRouteChoiceAdmission {
		return governed.StoreRouteChoiceAdmission{
			Resolve: func(context.Context) (governed.QualifiedRoute, aicapability.SharedPlatformSendPolicy, error) {
				return governed.QualifiedRoute{Profile: identity.Profile, Endpoint: baseURL,
					APIKey: "synthetic-never-sent", CredentialOwner: credential.PlatformOwner}, p, nil
			},
			Authorize: func(gate context.Context) error {
				var bucket organizationResourceBucketRow
				if err := resource.WithContext(gate).Where("organization_id = ?", identity.OrganizationID).Take(&bucket).Error; err != nil {
					return err
				}
				if bucket.Available <= 0 {
					return orgresource.ErrInsufficientBalance
				}
				limit, err := limits.ReadMonthlyLimit(gate, identity.OrganizationID, identity.MemberID)
				if err != nil {
					return err
				}
				if limit.MonthlyLimit-limit.Consumed-limit.Reserved <= 0 {
					return orgresource.ErrMemberLimitExceeded
				}
				return nil
			},
			BeforeSend: func(context.Context) error { return nil },
			OutputDigest: func(answer aicapability.DecisionChoiceAnswer) (string, error) {
				_, hash, err := einorouter.NormalizeStoreDecision(answer)
				return hash, err
			},
		}
	}
	response := func(answer, usage string) *http.Response {
		answers := "[" + answer + "]"
		if systemOne {
			answers = `{"intent":` + answer + `}`
		}
		body := `{"model":"` + tariff.Model + `","request_id":"fixture-systemone","answers":` + answers + `,"usage":` + usage + `}`
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}, "X-Request-Id": {"req_fixture"}}, Body: io.NopCloser(strings.NewReader(body))}
	}
	var sends atomic.Int64
	handoff, release := make(chan struct{}), make(chan struct{})
	var hold atomic.Bool
	hold.Store(true)
	leftRuntime := governed.Executor{Ledger: left, Admission: governed.NewBoundedAdmission(), BaseTransport: sharedChoiceTestTransport(func(req *http.Request) (*http.Response, error) {
		sends.Add(1)
		raw, err := io.ReadAll(req.Body)
		if err != nil || !json.Valid(raw) || req.URL.String() != baseURL+operationPath {
			return nil, governed.ErrOutcomeUnknown
		}
		if hold.CompareAndSwap(true, false) {
			close(handoff)
			<-release
		}
		return response(validAnswer, validUsage), nil
	})}
	rightRuntime := governed.Executor{Ledger: right, Admission: governed.NewBoundedAdmission(), BaseTransport: leftRuntime.BaseTransport}
	first, other := input("org", "store-choice-first", "fixture-alias-a"), input("other-org", "store-choice-other", "fixture-alias-b")
	firstHash := digest(first)
	undersized := first
	undersized.Profile.MaximumPromptTokens = 1
	_, err = governed.PrepareStoreRouteChoice(undersized, baseURL)
	require.ErrorIs(t, err, aicapability.ErrTextInputLimit)
	disabled := leftRuntime
	disabled.Admission = nil
	_, err = disabled.GenerateStoreRouteChoice(ctx, first, firstHash, admission(first, policy))
	require.ErrorIs(t, err, governed.ErrNotDispatched)
	admissionInput := aicapability.TextInputIdentity{OrganizationID: first.OrganizationID, Profile: first.Profile}
	var releases []func()
	for range 10 {
		release, err := leftRuntime.Admission.Acquire(ctx, admissionInput)
		require.NoError(t, err)
		releases = append(releases, release)
	}
	shortCtx, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
	_, denied := leftRuntime.GenerateStoreRouteChoice(shortCtx, first, firstHash, admission(first, policy))
	cancel()
	for _, release := range releases {
		release()
	}
	require.ErrorIs(t, denied, governed.ErrNotDispatched)

	slow := input("org", "store-choice-timed-admission", "fixture-alias-b")
	slowAdmission := admission(slow, policy)
	slowAdmission.Authorize = func(bounded context.Context) error {
		<-bounded.Done()
		return bounded.Err()
	}
	began := time.Now()
	_, err = rightRuntime.GenerateStoreRouteChoice(ctx, slow, digest(slow), slowAdmission)
	require.Error(t, err)
	require.Less(t, time.Since(began), 5*time.Second)
	slowClaimed, err := right.HasInvocationID(ctx, slow.InvocationID)
	require.NoError(t, err)
	require.False(t, slowClaimed)
	require.Zero(t, sends.Load())
	unapprovedParallelism := policy
	unapprovedParallelism.MaxInFlight = 2
	_, err = leftRuntime.GenerateStoreRouteChoice(ctx, first, firstHash, admission(first, unapprovedParallelism))
	require.ErrorIs(t, err, governed.ErrNotDispatched)
	require.Zero(t, sends.Load())
	type result struct {
		answer aicapability.DecisionChoiceAnswer
		err    error
	}
	done := make(chan result, 1)
	locked, allowCommit := make(chan struct{}), make(chan struct{})
	firstAdmission := admission(first, policy)
	var firstCheck atomic.Bool
	firstAdmission.Authorize = func(ctx context.Context) error {
		if firstCheck.CompareAndSwap(false, true) {
			close(locked)
			select {
			case <-allowCommit:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return admission(first, policy).Authorize(ctx)
	}
	go func() {
		answer, err := leftRuntime.GenerateStoreRouteChoice(ctx, first, firstHash, firstAdmission)
		done <- result{answer, err}
	}()
	select {
	case <-locked:
	case premature := <-done:
		close(release)
		t.Fatalf("first runtime did not obtain the scope lock: %v", premature.err)
	case <-time.After(6 * time.Second):
		close(allowCommit)
		close(release)
		t.Fatal("first runtime did not obtain the scope lock")
	}
	type processResult struct {
		output []byte
		err    error
	}
	processDone := make(chan processResult, 1)
	processIdentity := input("other-org", "store-choice-separate-process", "fixture-alias-b")
	go func() {
		output, err := runSharedChoiceProcess(ctx, native, resource, baseURL, processIdentity, policy)
		processDone <- processResult{output, err}
	}()
	var waitingForScope bool
	waitDeadline := time.Now().Add(2500 * time.Millisecond)
	for time.Now().Before(waitDeadline) && !waitingForScope {
		err = native.Raw("SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE datname = current_database() AND application_name = ? AND wait_event_type = 'Lock' AND wait_event = 'advisory')",
			sharedChoiceProbeAppName).Scan(&waitingForScope).Error
		if err != nil || waitingForScope {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	close(allowCommit)
	select {
	case <-handoff:
	case premature := <-done:
		close(release)
		t.Fatalf("original invocation did not reach transport: %v", premature.err)
	case <-time.After(6 * time.Second):
		close(release)
		t.Fatal("original invocation did not reach transport before expiry")
	}
	process := <-processDone
	_, busyErr := rightRuntime.GenerateStoreRouteChoice(ctx, other, digest(other), admission(other, policy))
	product.Operation, product.BillingMode = aicapability.OperationProductContentDecision, aicapability.ModelPlatformPoints
	product.SettlementVersion = aicapability.InvocationDirectSettlementV1
	product.TenantID, product.InvocationID, product.InputHash = "other-org", "shared-ordinary-title", "title-input"
	productAllowed, productErr := right.ClaimSharedPlatformDispatch(ctx, product, policy, func(context.Context) (aicapability.SharedPlatformSendPolicy, error) {
		return policy, nil
	})
	var expectedReceipts int64 = 3
	if systemOne {
		// The original payer still has an in-flight request. A distinct payer
		// on the same database can observe an explicit zero and settle it.
		separate := rightRuntime
		separateSends := 0
		separate.BaseTransport = sharedChoiceTestTransport(func(*http.Request) (*http.Response, error) {
			separateSends++
			return response(validAnswer, `{"input_tokens":0}`), nil
		})
		separatePolicy := policy
		separatePolicy.Account = "fixture-independent-payer"
		identity := input("other-org", "store-choice-separate-payer", "fixture-independent-alias")
		hash := digest(identity)
		answer, err := separate.GenerateStoreRouteChoice(ctx, identity, hash, admission(identity, separatePolicy))
		if err != nil {
			close(release)
			t.Fatalf("isolated payer was stopped: %v", err)
		}
		require.Equal(t, 1, separateSends)
		_, outputHash, err := einorouter.NormalizeStoreDecision(answer)
		require.NoError(t, err)
		charged, err := repo.ReadStoreRouteDecisionSettlement(ctx, "other-org", "actor", "member", identity.InvocationID, hash, outputHash)
		require.NoError(t, err)
		require.Zero(t, charged)
		expectedReceipts++
	}
	close(release)
	require.ErrorIs(t, busyErr, governed.ErrNotDispatched)
	require.NoError(t, process.err, "%s", process.output)
	require.Contains(t, string(process.output), "cross-process shared account stopped before SDK handoff")
	require.True(t, waitingForScope, "the competing process must wait before the original invocation is committed")
	require.ErrorIs(t, productErr, aicapability.ErrSharedPlatformSendStopped)
	require.False(t, productAllowed)
	firstResult := <-done
	require.NoError(t, firstResult.err)
	_, outputHash, err := einorouter.NormalizeStoreDecision(firstResult.answer)
	require.NoError(t, err)
	points, err := repo.ReadStoreRouteDecisionSettlement(ctx, "org", "actor", "member", first.InvocationID, firstHash, outputHash)
	require.NoError(t, err)
	observed, err := left.ReadModelInvocation(ctx, "org", first.InvocationID)
	require.NoError(t, err)
	require.True(t, observed.ReserveBeforeSend)
	held, err := repo.InspectModelInvocationReservation(ctx, "org", first.InvocationID)
	require.NoError(t, err)
	require.Equal(t, "committed", held.State)
	if systemOne {
		require.EqualValues(t, 491_520, held.Quantity)
	} else {
		require.EqualValues(t, 65_536, held.Quantity, "costliest input partition is a cache write")
	}
	require.Empty(t, observed.AgentRunID)
	require.Empty(t, observed.BusinessTaskID)
	if systemOne {
		require.EqualValues(t, 125, observed.BillableUsage.InputText)
		require.Zero(t, observed.BillableUsage.OutputText)
	} else {
		require.EqualValues(t, 20, observed.BillableUsage.CacheWriteInputText)
	}
	expected, err := tariff.SettlementMicropoints(*observed.BillableUsage)
	require.NoError(t, err)
	require.Positive(t, expected)
	require.Equal(t, expected, points)
	_, err = repo.ReadStoreRouteDecisionSettlement(ctx, "org", "actor", "other-member", first.InvocationID, firstHash, outputHash)
	require.Error(t, err)
	_, err = rightRuntime.GenerateStoreRouteChoice(ctx, first, firstHash, admission(first, policy))
	require.ErrorIs(t, err, governed.ErrOutcomeUnknown)
	require.EqualValues(t, 1, sends.Load())

	stoppedByUsage := policy
	stoppedByUsage.ActualLimitMicropoints = expected
	_, err = rightRuntime.GenerateStoreRouteChoice(ctx, other, digest(other), admission(other, stoppedByUsage))
	require.ErrorIs(t, err, governed.ErrNotDispatched)
	require.EqualValues(t, 1, sends.Load())

	rejected := input("org", "store-choice-rejected", "fixture-alias-b")
	rejectedAdmission := admission(rejected, policy)
	rejectedAdmission.BeforeSend = func(context.Context) error { return governed.ErrNotDispatched }
	_, err = rightRuntime.GenerateStoreRouteChoice(ctx, rejected, digest(rejected), rejectedAdmission)
	require.ErrorIs(t, err, governed.ErrNotDispatched)
	fact, err := right.ReadModelInvocation(ctx, "org", rejected.InvocationID)
	require.NoError(t, err)
	require.True(t, fact.NotSent())
	require.NoError(t, repo.ConfirmModelInvocationNoDispatchRelease(ctx, "org", rejected.InvocationID))
	require.EqualValues(t, 1, sends.Load())

	unacknowledged := input("org", "store-choice-refusal", "fixture-alias-a")
	left.SetUsageSettler(lostDirectSettlementReply{repo})
	leftRuntime.BaseTransport = sharedChoiceTestTransport(func(*http.Request) (*http.Response, error) {
		sends.Add(1)
		return response(`{"type":"refusal","name":"intent"}`, validUsage), nil
	})
	_, err = leftRuntime.GenerateStoreRouteChoice(ctx, unacknowledged, digest(unacknowledged), admission(unacknowledged, policy))
	require.ErrorIs(t, err, governed.ErrOutcomeUnknown)
	var firstObserved time.Time
	require.NoError(t, native.Raw("SELECT shared_usage_observed_at FROM public.ai_invocations WHERE invocation_id = ?", unacknowledged.InvocationID).Scan(&firstObserved).Error)
	require.False(t, firstObserved.IsZero())
	_, err = rightRuntime.GenerateStoreRouteChoice(ctx, other, digest(other), admission(other, policy))
	require.ErrorIs(t, err, governed.ErrNotDispatched)
	left.SetUsageSettler(repo)
	recovered, err := repo.RecoverDue(ctx)
	require.NoError(t, err)
	require.Equal(t, 1, recovered)
	var afterRecovery time.Time
	require.NoError(t, native.Raw("SELECT shared_usage_observed_at FROM public.ai_invocations WHERE invocation_id = ?", unacknowledged.InvocationID).Scan(&afterRecovery).Error)
	require.True(t, afterRecovery.Equal(firstObserved))
	charged, err := repo.ReadStoreRouteDecisionSettlement(ctx, "org", "actor", "member", unacknowledged.InvocationID, digest(unacknowledged), "")
	require.NoError(t, err)
	require.Equal(t, expected, charged)

	zero := input("org", "store-choice-held-before-other-spend", "fixture-alias-a")
	leftRuntime.BaseTransport = sharedChoiceTestTransport(func(*http.Request) (*http.Response, error) {
		sends.Add(1)
		setAvailable(0)
		return response(validAnswer, validUsage), nil
	})
	zeroAnswer, err := leftRuntime.GenerateStoreRouteChoice(ctx, zero, digest(zero), admission(zero, policy))
	require.NoError(t, err)
	_, zeroHash, err := einorouter.NormalizeStoreDecision(zeroAnswer)
	require.NoError(t, err)
	charged, err = repo.ReadStoreRouteDecisionSettlement(ctx, "org", "actor", "member", zero.InvocationID, digest(zero), zeroHash)
	require.NoError(t, err)
	require.Equal(t, expected, charged, "the frozen hold survives an unrelated spend")
	setAvailable(0)
	balanceEmpty := input("org", "store-choice-empty-balance", "fixture-alias-a")
	_, err = leftRuntime.GenerateStoreRouteChoice(ctx, balanceEmpty, digest(balanceEmpty), admission(balanceEmpty, policy))
	require.ErrorIs(t, err, governed.ErrNotDispatched)
	exists, err := left.HasInvocationID(ctx, balanceEmpty.InvocationID)
	require.NoError(t, err)
	require.False(t, exists)

	unknown := input("org", "store-choice-unknown", "fixture-alias-a")
	setAvailable(600_000)
	leftRuntime.BaseTransport = sharedChoiceTestTransport(func(*http.Request) (*http.Response, error) {
		sends.Add(1)
		return response(validAnswer, "null"), nil
	})
	_, err = leftRuntime.GenerateStoreRouteChoice(ctx, unknown, digest(unknown), admission(unknown, policy))
	require.ErrorIs(t, err, governed.ErrOutcomeUnknown)
	_, err = rightRuntime.GenerateStoreRouteChoice(ctx, unknown, digest(unknown), admission(unknown, policy))
	require.ErrorIs(t, err, governed.ErrOutcomeUnknown)
	require.NotErrorIs(t, err, governed.ErrNotDispatched)
	missing, err := right.ReadModelInvocation(ctx, "org", unknown.InvocationID)
	require.NoError(t, err)
	require.Equal(t, aicapability.InvocationDispatched, missing.Outcome)
	require.False(t, missing.UsageKnown)
	held, err = repo.InspectModelInvocationReservation(ctx, "org", unknown.InvocationID)
	require.NoError(t, err)
	require.Equal(t, "reserved", held.State)
	if systemOne {
		require.NoError(t, native.Exec("UPDATE public.ai_invocations SET started_at=clock_timestamp()-interval '2 hours' WHERE invocation_id=?", unknown.InvocationID).Error)
		restarted := rightRuntime
		restarted.Ledger = newRecorder()
		restarted.Admission = governed.NewBoundedAdmission()
		rotated := input("other-org", "store-choice-rotated-after-window", "fixture-rotated-alias")
		rotated.Profile.CredentialVersion = "fixture-new-key"
		_, err = restarted.GenerateStoreRouteChoice(ctx, rotated, digest(rotated), admission(rotated, policy))
		require.ErrorIs(t, err, governed.ErrNotDispatched)
		exists, err := right.HasInvocationID(ctx, rotated.InvocationID)
		require.NoError(t, err)
		require.False(t, exists)
	}
	_, err = repo.ReadStoreRouteDecisionSettlement(ctx, "org", "actor", "member", unknown.InvocationID, digest(unknown), outputHash)
	require.Error(t, err)
	require.EqualValues(t, 4, sends.Load())

	var reservations, holds, actual, legacy int64
	require.NoError(t, resource.Model(&organizationResourceReservationRow{}).Count(&reservations).Error)
	require.NoError(t, resource.Model(&modelTextRiskHoldRow{}).Count(&holds).Error)
	require.NoError(t, resource.Model(&organizationResourceOperationRow{}).Where("operation_type = ?", directModelSettlementOperation).Count(&actual).Error)
	require.NoError(t, resource.Model(&organizationResourceOperationRow{}).Where("operation_type IN ?", []string{"model_point_reserve", "model_point_release", "model_point_finalize"}).Count(&legacy).Error)
	require.Equal(t, expectedReceipts+2, reservations, "one released and one unresolved call")
	require.Zero(t, holds)
	require.Equal(t, reservations+1, legacy, "one reservation per call and one release")
	require.Equal(t, expectedReceipts, actual)
}

type sharedChoiceProcessProbe struct {
	InvocationDB, ResourceDB string
	BaseURL                  string
	ParentPID                int
	Identity                 aicapability.DecisionChoiceIdentity
	Policy                   aicapability.SharedPlatformSendPolicy
}

const sharedChoiceProbeEnvironment = "SHUOMI_TEST_1781_SECOND_APP"
const sharedChoiceProbeAppName = "shuomi_1781_gate_process"

func runSharedChoiceProcess(ctx context.Context, invocation, resource *gorm.DB, baseURL string, identity aicapability.DecisionChoiceIdentity,
	policy aicapability.SharedPlatformSendPolicy,
) ([]byte, error) {
	probe := sharedChoiceProcessProbe{ParentPID: os.Getpid(), BaseURL: baseURL, Identity: identity, Policy: policy}
	if err := invocation.Raw("SELECT current_database()").Scan(&probe.InvocationDB).Error; err != nil {
		return nil, err
	}
	if err := resource.Raw("SELECT current_database()").Scan(&probe.ResourceDB).Error; err != nil {
		return nil, err
	}
	payload, err := json.Marshal(probe)
	if err != nil {
		return nil, err
	}
	binary, err := os.Executable()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, binary, "-test.run", "^TestSharedPlatformStoreRouteChoiceProcess$", "-test.v")
	child.Env = append(os.Environ(), sharedChoiceProbeEnvironment+"="+string(payload))
	return child.CombinedOutput()
}

func TestSharedPlatformStoreRouteChoiceProcess(t *testing.T) {
	payload := os.Getenv(sharedChoiceProbeEnvironment)
	if payload == "" {
		t.Skip("second process of TestSharedPlatformStoreRouteChoicePostgres")
	}
	var probe sharedChoiceProcessProbe
	require.NoError(t, json.Unmarshal([]byte(payload), &probe))
	require.NotEqual(t, probe.ParentPID, os.Getpid())
	dsn := os.Getenv("ISSUE398_TEST_DSN")
	require.Contains(t, dsn, "host=127.0.0.1")
	require.Contains(t, dsn, "user=issue398_owner")
	name := regexp.MustCompile("^unbilled_[a-f0-9]{32}$")
	open := func(database string) *gorm.DB {
		require.True(t, name.MatchString(database))
		db, err := gorm.Open(postgres.Open(dsn+" dbname="+database+" application_name="+sharedChoiceProbeAppName), &gorm.Config{})
		require.NoError(t, err)
		pool, err := db.DB()
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, pool.Close()) })
		return db
	}
	native, resources := open(probe.InvocationDB), open(probe.ResourceDB)
	limits, err := NewGormMemberLimitRepository(resources, TransactionConfig{})
	require.NoError(t, err)
	recorder, err := aistore.NewStartupInvocationRecorder(t.Context(), native)
	require.NoError(t, err)
	var sends int
	executor := governed.Executor{Ledger: recorder, Admission: governed.NewBoundedAdmission(), BaseTransport: sharedChoiceTestTransport(func(*http.Request) (*http.Response, error) {
		sends++
		return nil, governed.ErrOutcomeUnknown
	})}
	route := governed.QualifiedRoute{CredentialOwner: credential.PlatformOwner,
		Endpoint: probe.BaseURL, APIKey: "synthetic-never-sent", Profile: probe.Identity.Profile}
	admission := governed.StoreRouteChoiceAdmission{
		Resolve: func(context.Context) (governed.QualifiedRoute, aicapability.SharedPlatformSendPolicy, error) {
			return route, probe.Policy, nil
		},
		Authorize: func(ctx context.Context) error {
			var bucket organizationResourceBucketRow
			if err := resources.WithContext(ctx).Where("organization_id = ?", probe.Identity.OrganizationID).Take(&bucket).Error; err != nil {
				return err
			}
			limit, err := limits.ReadMonthlyLimit(ctx, probe.Identity.OrganizationID, probe.Identity.MemberID)
			if err != nil {
				return err
			}
			if bucket.Available <= 0 || limit.MonthlyLimit-limit.Consumed-limit.Reserved <= 0 {
				return orgresource.ErrInsufficientBalance
			}
			return nil
		},
		BeforeSend: func(context.Context) error { return nil },
		OutputDigest: func(answer aicapability.DecisionChoiceAnswer) (string, error) {
			_, hash, err := einorouter.NormalizeStoreDecision(answer)
			return hash, err
		},
	}
	hash, err := governed.PrepareStoreRouteChoice(probe.Identity, probe.BaseURL)
	require.NoError(t, err)
	_, err = executor.GenerateStoreRouteChoice(t.Context(), probe.Identity, hash, admission)
	require.ErrorIs(t, err, governed.ErrNotDispatched)
	require.Zero(t, sends)
	exists, err := recorder.HasInvocationID(t.Context(), probe.Identity.InvocationID)
	require.NoError(t, err)
	require.False(t, exists)
	t.Log("cross-process shared account stopped before SDK handoff")
}
