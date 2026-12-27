//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	reportapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/reportcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/scheduledreport"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authruntime/zitadel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	coreconfig "github.com/henryxu1008/shuomi-ai-commerce/internal/config"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	cockpitstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/operationscockpit"
	reportstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/reportcenter"
	rc "github.com/henryxu1008/shuomi-ai-commerce/internal/reportcenter"
	reporthttp "github.com/henryxu1008/shuomi-ai-commerce/internal/reportcenter/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type dailyIAM struct {
	mu                sync.Mutex
	member            string
	active, suspended bool
	modules           []string
	statusErr         error
}

func (d *dailyIAM) ReadExactServiceProjectAuthorization(_ context.Context, token, actor, project, org string) (zitadel.ExactServiceProjectAuthorization, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if token != "synthetic" || actor != "daily-user" || org != "daily-org" || project != "project" {
		return zitadel.ExactServiceProjectAuthorization{}, rc.ErrForbidden
	}
	return zitadel.ExactServiceProjectAuthorization{Found: true, State: "STATE_ACTIVE", AuthorizationID: d.member, Roles: []string{authz.EnterpriseRoleKey(org, 1)}}, nil
}
func (d *dailyIAM) IsUserActive(context.Context, string, string) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.active, nil
}
func (d *dailyIAM) IsOrganizationSuspended(context.Context, string) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.suspended, d.statusErr
}
func (d *dailyIAM) RoleModules(_ context.Context, org string, keys []string) (map[string][]string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := map[string][]string{}
	if org == "daily-org" {
		for _, key := range keys {
			out[key] = append([]string(nil), d.modules...)
		}
	}
	return out, nil
}

type dailyMember struct{ access storecenter.StoreMemberAccess }

func (m dailyMember) AuthorizeStoreMember(context.Context, string) (storecenter.StoreMemberAccess, error) {
	return m.access, nil
}

// This reuses the existing PostgreSQL and HTTP acceptance fixtures. Only IAM,
// Auth.js session issuance and the nominal Temporal callback are controlled;
// quote/create, live grants, Cockpit reads, both databases and recovery are real.
func TestScheduledDailyReportHTTPAndRecovery(t *testing.T) {
	owner, connection := commercialPostgres(t, "postgres:16-alpine")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	open := func(database, role string) *gorm.DB {
		dsn := fmt.Sprintf("host=127.0.0.1 port=%d dbname=%s user=%s password=daily-fixture sslmode=disable", connection.Port, database, role)
		if role == "issue347" {
			dsn = strings.ReplaceAll(dsn, "password=daily-fixture", "password=issue347-fixture")
		}
		db, e := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
		require.NoError(t, e)
		pool, e := db.DB()
		require.NoError(t, e)
		pool.SetMaxOpenConns(8)
		t.Cleanup(func() { _ = pool.Close() })
		return db
	}
	require.NoError(t, owner.Exec("CREATE DATABASE daily_workbench").Error)
	require.NoError(t, owner.Exec("CREATE DATABASE reports").Error)
	require.NoError(t, owner.Exec(`CREATE ROLE ai_workbench_runtime LOGIN PASSWORD 'daily-fixture' NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;CREATE ROLE report_center_runtime LOGIN PASSWORD 'daily-fixture' NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;CREATE ROLE daily_store_runtime LOGIN PASSWORD 'daily-fixture' NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS`).Error)
	wbOwner, reportOwner := open("daily_workbench", "issue347"), open("reports", "issue347")
	require.NoError(t, workstore.InstallSchema(wbOwner))
	require.NoError(t, workstore.InstallDailyReportSchema(wbOwner))
	require.NoError(t, workstore.GrantRuntime(wbOwner, "ai_workbench_runtime"))
	require.NoError(t, workstore.GrantDailyReportRuntime(wbOwner, "ai_workbench_runtime"))
	require.NoError(t, reportOwner.Exec(`REVOKE CREATE ON DATABASE reports FROM PUBLIC;REVOKE CREATE ON SCHEMA public FROM PUBLIC`).Error)
	require.NoError(t, reportstore.InstallSchema(reportOwner))
	require.NoError(t, reportstore.InstallDailyReportSchema(reportOwner))
	require.NoError(t, reportstore.GrantRuntime(reportOwner, "report_center_runtime"))
	sqlDB, e := owner.DB()
	require.NoError(t, e)
	tx, e := sqlDB.BeginTx(ctx, nil)
	require.NoError(t, e)
	require.NoError(t, storecenter.InstallCurrentSchemaTx(ctx, tx))
	require.NoError(t, tx.Commit())
	require.NoError(t, cockpitstore.Install(ctx, owner))
	require.NoError(t, owner.Exec(`REVOKE CREATE ON SCHEMA public FROM PUBLIC;GRANT USAGE ON SCHEMA public TO daily_store_runtime;GRANT SELECT ON ALL TABLES IN SCHEMA public TO daily_store_runtime;GRANT UPDATE(active) ON workbench_store_member_grants TO daily_store_runtime`).Error)
	require.NoError(t, cockpitstore.GrantRuntime(ctx, owner, "daily_store_runtime"))
	now := time.Now().UTC().Truncate(time.Second)
	identity := authidentity.AuthenticatedIdentity{UserID: "daily-user", TenantID: "daily-org", EffectiveOrganizationID: "daily-org", EffectiveMemberID: "daily-member", HomeOrganizationID: "daily-org", TokenExpiresAt: now.Add(time.Hour), Roles: []string{authz.EnterpriseRoleKey("daily-org", 1)}}
	iam := &dailyIAM{member: identity.EffectiveMemberID, active: true, modules: []string{"tasks", "reports", "overview-stores", "agent-custom"}}
	policy, e := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, e)
	policy.SetRolePolicyReader(iam)
	require.False(t, authz.AllowedOrganization(ctx, policy, identity.UserID, identity.TenantID, identity.Roles, authz.PermissionLocalAgentWrite), "the report fixture has no product write authority")
	base, e := storecenter.NewMemberScopedStoreRepository(owner, dailyMember{storecenter.StoreMemberAccess{OrganizationID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.EffectiveMemberID, CanWrite: true}})
	require.NoError(t, e)
	store, e := storecenter.NewStore(storecenter.CreateStoreInput{ID: uuid.NewString(), OrganizationID: identity.TenantID, ActorSubject: identity.UserID, Name: "日报合成测试店", Platform: "shein", Region: "US", CreateIdempotencyKey: uuid.NewString(), OccurredAt: now})
	require.NoError(t, e)
	_, _, e = base.CreateOrReplay(ctx, identity.TenantID, store)
	require.NoError(t, e)
	day := aiworkbench.DailyReportSpec{StoreID: store.ID(), Version: 1, PeriodPolicy: "previous_natural_day", BusinessZone: "Asia/Shanghai"}
	period := day.Period(now)
	require.NoError(t, owner.Exec(`INSERT INTO operations_cockpit.facts(organization_id,record_id,store_id,revision,start_date,end_date,amounts,note,updated_by,updated_at) VALUES(?,?,?,1,?,?,?::jsonb,'synthetic explicit zero',?,?)`, identity.TenantID, uuid.NewString(), store.ID(), period, period, `{"revenue":0,"refunds":0,"procurement":0,"logistics":0,"platform":0,"advertising":0,"other":0}`, identity.UserID, now).Error)
	workDB, reportDB, storeDB := open("daily_workbench", "ai_workbench_runtime"), open("reports", "report_center_runtime"), open("issue347", "daily_store_runtime")
	daily, e := scheduledreport.New(ctx, scheduledreport.Dependencies{StoreDB: storeDB, ReportDB: reportDB, IAM: iam, Users: iam, ServiceToken: func(context.Context) (string, error) { return "synthetic", nil }, ProjectID: "project", Policy: policy, OrganizationStatus: iam})
	require.NoError(t, e)
	resolver := &productReviewResolverStub{value: identity}
	deps := routeAuthDependencies{workbenchVerifier: mountedVerifierStub{identity: identity}, organizationResolver: resolver, authorizer: policy}
	app, e := buildAIWorkbenchApplication(ctx, AIWorkbenchDependencies{DB: workDB, ConversationOnly: true, StoreDailyReports: true, Schedules: &scheduledBackendFixture{}, AllowedOrganizationIDs: []string{identity.TenantID}, resolver: resolver, authorizer: policy}, nil)
	require.NoError(t, e)
	app.dailyReports = daily
	require.NoError(t, daily.Authorize(ctx, rc.ScheduledOrigin{OrganizationID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.EffectiveMemberID, StoreID: store.ID()}, true))
	require.True(t, app.dailyReportReady())
	reports, e := reportapp.New(ctx, reportapp.Dependencies{DB: reportDB, Resolver: resolver, Policy: policy})
	require.NoError(t, e)
	t.Run("normal factory accepts no optional organization overlay", func(t *testing.T) {
		cfg := &coreconfig.Config{}
		cfg.ListingKit.Zitadel.AuthorizationAPIURL = "http://127.0.0.1:12345"
		cfg.ListingKit.Zitadel.ProjectID = "project"
		cfg.ListingKit.Zitadel.TenantDirectoryToken = "synthetic"
		current := workbenchcontext.NewResolver(nil, "project", "v1", nil)
		composed := buildCurrentDailyReports(ctx, cfg, current, policy, storeDB, reportDB, true, reports.Service, nil, nil)
		require.NotNil(t, composed, "normal resolver has no additional local suspension policy")
		require.NotNil(t, reports.Service.DailyVisibility)
		app.attachDailyReports(ctx, composed)
		require.True(t, app.dailyReportReady(), "the normal factory and addon readiness must expose the report kind")
		app.attachDailyReports(ctx, daily)
	})
	t.Run("nil overlay keeps exact IAM and configured overlay failures", func(t *testing.T) {
		without, err := scheduledreport.New(ctx, scheduledreport.Dependencies{StoreDB: storeDB, ReportDB: reportDB, IAM: iam, Users: iam, ServiceToken: func(context.Context) (string, error) { return "synthetic", nil }, ProjectID: "project", Policy: policy})
		require.NoError(t, err)
		o := rc.ScheduledOrigin{OrganizationID: identity.TenantID, ActorID: identity.UserID, MemberID: identity.EffectiveMemberID, StoreID: store.ID()}
		require.NoError(t, without.Authorize(ctx, o, true))
		iam.mu.Lock()
		iam.member = "replaced"
		iam.mu.Unlock()
		require.ErrorIs(t, without.Authorize(ctx, o, true), rc.ErrForbidden)
		iam.mu.Lock()
		iam.member = identity.EffectiveMemberID
		iam.statusErr = errors.New("status service unavailable")
		iam.mu.Unlock()
		require.ErrorIs(t, daily.Authorize(ctx, o, true), rc.ErrUnavailable)
		iam.mu.Lock()
		iam.statusErr = nil
		iam.suspended = true
		iam.mu.Unlock()
		require.ErrorIs(t, daily.Authorize(ctx, o, true), rc.ErrForbidden)
		iam.mu.Lock()
		iam.suspended = false
		iam.mu.Unlock()
	})
	reports.Service.DailyVisibility = daily.Visibility
	routes := append(aiWorkbenchScheduleRoutes(app), reporthttp.Routes(reports)...)
	running := httptest.NewServer(buildCurrentApplicationHTTPServer(routes, deps).Handler)
	defer running.Close()
	request := func(method, path, key string, body any, status int) []byte {
		var reader io.Reader
		if body != nil {
			raw, e := json.Marshal(body)
			require.NoError(t, e)
			reader = strings.NewReader(string(raw))
		}
		r, e := http.NewRequest(method, running.URL+path, reader)
		require.NoError(t, e)
		r.Header.Set("Authorization", "Bearer synthetic")
		r.Header.Set("X-Requested-Organization-ID", identity.TenantID)
		r.Header.Set("Content-Type", "application/json")
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		response, e := http.DefaultClient.Do(r)
		require.NoError(t, e)
		defer response.Body.Close()
		raw, e := io.ReadAll(response.Body)
		require.NoError(t, e)
		require.Equal(t, status, response.StatusCode, string(raw))
		return raw
	}
	request("GET", workbenchScheduleBase+"/availability", "", nil, 200)
	input := scheduledInput{Kind: aiworkbench.DailyReportKind, Report: &day, Rule: aiworkbench.ScheduleRule{Frequency: aiworkbench.ScheduleOnce, TimeZone: "Asia/Shanghai", AtUTC: now.Add(time.Minute)}, MaxOccurrences: "1"}
	var quote scheduledQuote
	require.NoError(t, json.Unmarshal(request("POST", workbenchScheduleBase+"/quote", "", input, 200), &quote))
	require.Equal(t, "none", quote.Unit)
	require.Empty(t, quote.ModelID)
	require.Empty(t, quote.BillingMode)
	require.Nil(t, quote.Selection)
	input.Confirmation = quote.Confirmation
	key := uuid.NewString()
	readReceipt := func(key string, body any, status int) []byte {
		return request("POST", workbenchScheduleBase+"/receipt", key, body, status)
	}
	create := map[string]any{"action": "create", "create": input}
	require.JSONEq(t, fmt.Sprintf(`{"key":%q,"action":"create","found":false}`, key), string(readReceipt(key, create, 200)))
	var count int64
	require.NoError(t, wbOwner.Table("ai_workbench.scheduled_plan_commands").Where("idempotency_key=?", key).Count(&count).Error)
	require.Zero(t, count)
	raw := request("POST", workbenchScheduleBase, key, input, 200)
	var result struct{ Plan scheduledPlanView }
	require.NoError(t, json.Unmarshal(raw, &result))
	id := result.Plan.ID
	require.JSONEq(t, fmt.Sprintf(`{"key":%q,"action":"create","found":true,"planId":%q}`, key, id), string(readReceipt(key, create, 200)))
	changed := input
	changed.MaxOccurrences = "2"
	readReceipt(key, map[string]any{"action": "create", "create": changed}, 409)
	require.Equal(t, raw, request("POST", workbenchScheduleBase, key, input, 200), "same create command replays without another plan")
	plan, e := app.store.ReadScheduledPlan(ctx, aiworkbench.Scope{OrganizationID: identity.TenantID, ActorID: identity.UserID}, id)
	require.NoError(t, e)
	// Callback's nominal slot is current; use a bounded synthetic future now only
	// for the persistence claim. The business day still comes from the exact slot.
	_, execution, e := app.store.ClaimScheduledReport(ctx, plan.Scope, id, plan.Revision, input.Rule.AtUTC, input.Rule.AtUTC)
	require.NoError(t, e)
	require.NoError(t, app.store.BeginReportCapture(ctx, execution.Origin))
	// Delete after capture began, before the response/result was recovered.
	current, e := app.store.ReadScheduledPlan(ctx, plan.Scope, id)
	require.NoError(t, e)
	deleteKey := uuid.NewString()
	verifyDelete := map[string]any{"action": "delete", "planId": id, "control": map[string]string{"expectedRevision": fmt.Sprint(current.Revision)}}
	require.JSONEq(t, fmt.Sprintf(`{"key":%q,"action":"delete","found":false}`, deleteKey), string(readReceipt(deleteKey, verifyDelete, 200)))
	unmodified, e := app.store.ReadScheduledPlan(ctx, plan.Scope, id)
	require.NoError(t, e)
	require.False(t, unmodified.Deleted)
	require.Equal(t, current.Revision, unmodified.Revision)
	deleted := request("POST", workbenchScheduleBase+"/"+id+"/delete", deleteKey, map[string]string{"expectedRevision": fmt.Sprint(current.Revision)}, 200)
	require.Contains(t, string(deleted), `"deleted":true`)
	require.JSONEq(t, fmt.Sprintf(`{"key":%q,"action":"delete","found":true,"planId":%q}`, deleteKey, id), string(readReceipt(deleteKey, verifyDelete, 200)))
	verifyDelete["action"] = "close"
	readReceipt(deleteKey, verifyDelete, 409)
	verifyDelete["action"] = "delete"
	staleKey := uuid.NewString()
	request("POST", workbenchScheduleBase+"/"+id+"/delete", staleKey, verifyDelete["control"], 409)
	require.Contains(t, string(readReceipt(staleKey, verifyDelete, 409)), `"commandAccepted":false`)
	require.Contains(t, string(readReceipt(key, create, 200)), id)
	request("POST", workbenchScheduleBase+"/"+id+"/delete", deleteKey, map[string]string{"expectedRevision": fmt.Sprint(current.Revision)}, 200)
	// Crash before Report call, beyond Temporal retry lifetime: the ordinary scan
	// resumes this same frozen occurrence rather than creating a new one.
	require.NoError(t, app.recoverScheduledPlans(ctx))
	history := request("GET", workbenchScheduleBase+"/"+id+"/occurrences", "", nil, 200)
	var page struct {
		Occurrences []struct {
			ReportID string `json:"reportId"`
			State    string
		}
	}
	require.NoError(t, json.Unmarshal(history, &page))
	require.Len(t, page.Occurrences, 1)
	require.Equal(t, "RECONCILED", page.Occurrences[0].State)
	reportID := page.Occurrences[0].ReportID
	require.NotEmpty(t, reportID)
	saved := request("GET", reporthttp.Base+"/"+reportID, "", nil, 200)
	require.Contains(t, string(saved), "0.00 元")
	require.Contains(t, string(saved), period)
	require.NotContains(t, string(request("GET", workbenchScheduleBase+"?limit=20", "", nil, 200)), id)
	require.Contains(t, string(request("GET", workbenchScheduleBase+"/"+id, "", nil, 200)), `"deleted":true`)
	require.Contains(t, string(request("GET", workbenchScheduleBase+"/"+id+"/occurrences", "", nil, 200)), reportID)
	request("GET", reporthttp.Base+"?view=all&limit=20&kind=STORE_DAILY_REPORT", "", nil, 200)
	// Revocation affects list/search/count/detail/favorite, even an already saved
	// personal report. Exact metadata reconciliation remains available internally.
	iam.mu.Lock()
	iam.member = "replacement-member"
	iam.mu.Unlock()
	request("GET", reporthttp.Base+"/"+reportID, "", nil, 404)
	require.NotContains(t, string(request("GET", reporthttp.Base+"?view=all&limit=20&search=日报", "", nil, 200)), reportID)
	require.Contains(t, string(request("GET", reporthttp.Base+"/summary", "", nil, 200)), `"saved":0`)
	request("POST", reporthttp.Base+"/"+reportID+"/favorite", uuid.NewString(), map[string]bool{"favorite": true}, 404)
	receipt, found, e := daily.Capture.ReadScheduledCaptureReceipt(ctx, execution.Origin)
	require.NoError(t, e)
	require.True(t, found)
	require.Equal(t, reportID, receipt.ReportID)
	iam.mu.Lock()
	iam.member = identity.EffectiveMemberID
	iam.mu.Unlock()
	require.Equal(t, saved, request("GET", reporthttp.Base+"/"+reportID, "", nil, 200), "refresh reads the same immutable report")
	t.Run("live user and organization authorization", func(t *testing.T) {
		future := plan.ScheduledPlanDraft
		future.ID = uuid.NewString()
		require.NoError(t, app.store.CreateScheduledPlan(ctx, future))
		require.NoError(t, app.store.MarkScheduleRegistered(ctx, future.Scope, future.ID, 1))
		iam.mu.Lock()
		iam.active = false
		iam.mu.Unlock()
		require.ErrorIs(t, daily.Authorize(ctx, execution.Origin, true), rc.ErrForbidden)
		iam.mu.Lock()
		iam.active = true
		iam.suspended = true
		iam.mu.Unlock()
		require.ErrorIs(t, daily.Authorize(ctx, execution.Origin, true), rc.ErrForbidden)
		iam.mu.Lock()
		iam.suspended = false
		iam.modules = []string{"tasks", "agent-custom", "overview-stores"}
		iam.mu.Unlock()
		request("POST", workbenchScheduleBase+"/quote", "", input, 403)
		// Losing report generation authority does not trap a member in an
		// enabled schedule: pausing their own future triggers remains possible.
		request("POST", workbenchScheduleBase+"/"+future.ID+"/pause", uuid.NewString(), map[string]string{"expectedRevision": "2"}, 200)
		iam.mu.Lock()
		iam.modules = []string{"tasks", "reports", "overview-stores", "agent-custom"}
		iam.mu.Unlock()
		require.NoError(t, owner.Exec("UPDATE workbench_store_member_grants SET active=FALSE WHERE store_id=?", store.ID()).Error)
		require.ErrorIs(t, daily.Authorize(ctx, execution.Origin, true), rc.ErrForbidden)
		request("GET", reporthttp.Base+"/"+reportID, "", nil, 404)
		require.NoError(t, owner.Exec("UPDATE workbench_store_member_grants SET active=TRUE WHERE store_id=?", store.ID()).Error)
	})
	t.Run("original recovery scan resumes after the Temporal window", func(t *testing.T) {
		slot := now.Add(-30 * time.Minute)
		p := aiworkbench.ScheduledPlanDraft{ID: uuid.NewString(), Scope: plan.Scope, MemberID: identity.EffectiveMemberID, Report: &day, GoalSummary: "店铺经营日报", CreatedAt: slot.Add(-time.Minute), Rule: aiworkbench.ScheduleRule{Frequency: aiworkbench.ScheduleOnce, TimeZone: "Asia/Shanghai", AtUTC: slot}, Budget: aiworkbench.ScheduleBudget{Unit: "none", MaxOccurrences: 1}}
		require.NoError(t, app.store.CreateScheduledPlan(ctx, p))
		require.NoError(t, app.store.MarkScheduleRegistered(ctx, p.Scope, p.ID, 1))
		o, x, e := app.store.ClaimScheduledReport(ctx, p.Scope, p.ID, 2, slot, slot)
		require.NoError(t, e)
		require.NoError(t, app.store.BeginReportCapture(ctx, x.Origin))
		app.dailyReportsEnabled = false
		require.Error(t, app.recoverScheduledPlans(ctx))
		pending, e := app.store.ReadScheduledPlan(ctx, p.Scope, p.ID)
		require.NoError(t, e)
		require.Equal(t, o.ID, pending.ActiveOccurrenceID)
		require.EqualValues(t, 1, pending.ConsumedOccurrences)
		app.dailyReportsEnabled = true
		require.NoError(t, app.recoverScheduledPlans(ctx))
		finished, e := app.store.ReadReportExecution(ctx, p.Scope, o.ID)
		require.NoError(t, e)
		require.NotEmpty(t, finished.ReportID)
		require.NoError(t, app.recoverScheduledPlans(ctx))
		replayed, e := app.store.ReadReportExecution(ctx, p.Scope, o.ID)
		require.NoError(t, e)
		require.Equal(t, finished, replayed)
	})
	t.Run("feature off startup retains receipt recovery without capturing", func(t *testing.T) {
		readOnly, err := buildAIWorkbenchApplication(ctx, AIWorkbenchDependencies{DB: workDB, ConversationOnly: true, StoreDailyReports: false, Schedules: &scheduledBackendFixture{}, AllowedOrganizationIDs: []string{identity.TenantID}, resolver: resolver, authorizer: policy}, nil)
		require.NoError(t, err)
		readOnly.attachDailyReports(ctx, daily)
		require.NotNil(t, readOnly.schedules, "feature-off startup must retain the existing recovery worker backend")
		require.False(t, readOnly.dailyReportReady())
		require.False(t, readOnly.contentSchedulesEnabled())
		require.Nil(t, readOnly.agent)
		for _, captured := range []bool{true, false} {
			slot := now.Add(-45 * time.Minute)
			p := aiworkbench.ScheduledPlanDraft{ID: uuid.NewString(), Scope: plan.Scope, MemberID: identity.EffectiveMemberID, Report: &day, GoalSummary: "店铺经营日报", CreatedAt: slot.Add(-time.Minute), Rule: aiworkbench.ScheduleRule{Frequency: aiworkbench.ScheduleOnce, TimeZone: "Asia/Shanghai", AtUTC: slot}, Budget: aiworkbench.ScheduleBudget{Unit: "none", MaxOccurrences: 1}}
			require.NoError(t, app.store.CreateScheduledPlan(ctx, p))
			require.NoError(t, app.store.MarkScheduleRegistered(ctx, p.Scope, p.ID, 1))
			o, x, err := app.store.ClaimScheduledReport(ctx, p.Scope, p.ID, 2, slot, slot)
			require.NoError(t, err)
			require.NoError(t, app.store.BeginReportCapture(ctx, x.Origin))
			if captured {
				_, err = daily.Capture.CaptureScheduledDaily(ctx, x.Origin)
				require.NoError(t, err)
			}
			var before, after int64
			require.NoError(t, reportOwner.Table("report_center.saved_reports").Count(&before).Error)
			err = readOnly.recoverScheduledPlans(ctx)
			require.NoError(t, reportOwner.Table("report_center.saved_reports").Count(&after).Error)
			require.Equal(t, before, after, "disabled reports must never create another snapshot")
			stored, readErr := app.store.ReadScheduledPlan(ctx, p.Scope, p.ID)
			require.NoError(t, readErr)
			if captured {
				require.NoError(t, err)
				require.Empty(t, stored.ActiveOccurrenceID)
				execution, readErr := app.store.ReadReportExecution(ctx, p.Scope, o.ID)
				require.NoError(t, readErr)
				require.NotEmpty(t, execution.ReportID)
			} else {
				require.Error(t, err)
				require.Equal(t, o.ID, stored.ActiveOccurrenceID, "unconfirmed occupancy must remain")
			}
		}
		request("GET", reporthttp.Base+"/"+reportID, "", nil, 200)
	})
	t.Run("edit future store keeps original report execution and copies once", func(t *testing.T) {
		other, e := storecenter.NewStore(storecenter.CreateStoreInput{ID: uuid.NewString(), OrganizationID: identity.TenantID, ActorSubject: identity.UserID, Name: "编辑后的合成店铺", Platform: "shein", Region: "US", CreateIdempotencyKey: uuid.NewString(), OccurredAt: now})
		require.NoError(t, e)
		_, _, e = base.CreateOrReplay(ctx, identity.TenantID, other)
		require.NoError(t, e)
		editInput := scheduledInput{Kind: aiworkbench.DailyReportKind, Report: &day, Rule: aiworkbench.ScheduleRule{Frequency: aiworkbench.ScheduleDaily, TimeZone: "Asia/Shanghai", Hour: 9}, MaxOccurrences: "2"}
		var q scheduledQuote
		require.NoError(t, json.Unmarshal(request("POST", workbenchScheduleBase+"/quote", "", editInput, 200), &q))
		editInput.Confirmation = q.Confirmation
		var saved struct{ Plan scheduledPlanView }
		require.NoError(t, json.Unmarshal(request("POST", workbenchScheduleBase, uuid.NewString(), editInput, 200), &saved))
		current, e := app.store.ReadScheduledPlan(ctx, plan.Scope, saved.Plan.ID)
		require.NoError(t, e)
		o, x, e := app.store.ClaimScheduledReport(ctx, current.Scope, current.ID, current.Revision, q.NextAt, q.NextAt)
		require.NoError(t, e)
		nextDay := day
		nextDay.StoreID = other.ID()
		editInput.Report = &nextDay
		editInput.ScheduleID = current.ID
		editInput.ExpectedRevision = strconv.FormatInt(current.Revision, 10)
		editInput.MaxOccurrences = "3"
		editInput.Confirmation = ""
		require.NoError(t, json.Unmarshal(request("POST", workbenchScheduleBase+"/quote", "", editInput, 200), &q))
		require.Equal(t, "1", q.ConsumedOccurrences)
		patch := map[string]any{"expectedRevision": editInput.ExpectedRevision, "rule": editInput.Rule, "confirmation": q.Confirmation, "changes": map[string]any{"report": nextDay, "maxOccurrences": "3"}}
		key := uuid.NewString()
		require.NoError(t, json.Unmarshal(request("PATCH", workbenchScheduleBase+"/"+current.ID, key, patch, 200), &saved))
		request("PATCH", workbenchScheduleBase+"/"+current.ID, key, patch, 200)
		verifyEdit := map[string]any{"action": "edit", "planId": current.ID, "control": patch}
		require.Contains(t, string(readReceipt(key, verifyEdit, 200)), current.ID)
		patch["changes"] = map[string]any{"report": nextDay, "maxOccurrences": "4"}
		readReceipt(key, verifyEdit, 409)
		require.Equal(t, other.ID(), saved.Plan.Report.StoreID)
		require.Equal(t, "3", saved.Plan.MaxOccurrences)
		require.Equal(t, "1", saved.Plan.ConsumedOccurrences)
		require.Equal(t, o.ID, saved.Plan.ActiveOccurrenceID)
		original, e := app.store.ReadReportExecution(ctx, current.Scope, o.ID)
		require.NoError(t, e)
		require.Equal(t, x, original)
		request("POST", workbenchScheduleBase+"/"+current.ID+"/close", uuid.NewString(), map[string]string{"expectedRevision": saved.Plan.Revision}, 200)
		copyInput := scheduledInput{SourceScheduleID: current.ID, Kind: aiworkbench.DailyReportKind, Report: &nextDay, Rule: aiworkbench.ScheduleRule{Frequency: aiworkbench.ScheduleOnce, TimeZone: "Asia/Shanghai", AtUTC: now.Add(time.Hour)}, MaxOccurrences: "1"}
		require.NoError(t, json.Unmarshal(request("POST", workbenchScheduleBase+"/quote", "", copyInput, 200), &q))
		copyInput.Confirmation = q.Confirmation
		key = uuid.NewString()
		saved.Plan = scheduledPlanView{}
		require.NoError(t, json.Unmarshal(request("POST", workbenchScheduleBase, key, copyInput, 200), &saved))
		request("POST", workbenchScheduleBase, key, copyInput, 200)
		require.NotEqual(t, current.ID, saved.Plan.ID)
		require.Equal(t, "0", saved.Plan.ConsumedOccurrences)
		require.Empty(t, saved.Plan.ActiveOccurrenceID)
	})
	if dir := os.Getenv("SCHEDULED_REPORT_BROWSER_FIXTURE_DIR"); dir != "" {
		require.True(t, filepath.IsAbs(dir))
		control := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "POST" {
				w.WriteHeader(405)
				return
			}
			if r.URL.Path == "/dispatch" {
				var command struct {
					PlanID string `json:"planId"`
				}
				if json.NewDecoder(r.Body).Decode(&command) != nil {
					w.WriteHeader(400)
					return
				}
				c, stop := context.WithTimeout(context.Background(), 20*time.Second)
				defer stop()
				p, e := app.store.ReadScheduledExecutionPlan(c, command.PlanID)
				if e == nil {
					slot := p.Rule.AtUTC
					if p.Rule.Frequency != aiworkbench.ScheduleOnce {
						slot, e = p.Rule.NextAfter(p.CreatedAt)
					}
					if e == nil {
						_, _, e = app.store.ClaimScheduledReport(c, p.Scope, p.ID, p.Revision, slot, slot)
					}
				}
				if e == nil {
					slot := p.Rule.AtUTC
					if p.Rule.Frequency != aiworkbench.ScheduleOnce {
						slot, e = p.Rule.NextAfter(p.CreatedAt)
					}
					if e == nil {
						e = app.DispatchScheduled(c, p.ID, slot)
					}
				}
				if e != nil {
					w.WriteHeader(500)
					return
				}
				w.WriteHeader(204)
				return
			}
			w.WriteHeader(404)
		}))
		defer control.Close()
		data, _ := json.Marshal(map[string]any{"goOrigin": running.URL, "controlOrigin": control.URL, "storeId": store.ID(), "storeName": store.Name(), "period": period})
		require.NoError(t, os.WriteFile(filepath.Join(dir, "go.json"), data, 0600))
		// Bounded optional handoff follows the existing account browser fixture; it
		// is not a runner or a permanent acceptance service.
		deadline := time.NewTimer(20 * time.Minute)
		defer deadline.Stop()
		tick := time.NewTicker(200 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-deadline.C:
				t.Fatal("browser handoff timed out")
			case <-tick.C:
				if _, e := os.Stat(filepath.Join(dir, "stop")); e == nil {
					return
				}
			}
		}
	}
}
