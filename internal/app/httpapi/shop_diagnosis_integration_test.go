package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"

	"sync/atomic"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	confighttp "github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/operationscockpitauth"
	cockpitstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/operationscockpit"
	kernelmodule "github.com/henryxu1008/shuomi-ai-commerce/internal/kernel/module"
	cockpit "github.com/henryxu1008/shuomi-ai-commerce/internal/operationscockpit"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	observations "github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter/observations"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	einoruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/eino"
	configstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agentconfig"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/shopdiagnosis"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/shopdiagnosis/tools/diagnosisinspect"
)

type diagnosisHistoryModules struct{ factsOnly *atomic.Bool }

type diagnosisStoreGrantFixture struct{}

func (diagnosisStoreGrantFixture) AuthorizeStoreMember(context.Context, string) (storecenter.StoreMemberAccess, error) {
	return storecenter.StoreMemberAccess{OrganizationID: "B", ActorID: "admin", MemberID: "member-B-admin", Administrator: true, CanWrite: true}, nil
}

func (m diagnosisHistoryModules) RoleModules(context.Context, string, []string) (map[string][]string, error) {
	if m.factsOnly != nil && m.factsOnly.Load() {
		return map[string][]string{authz.EnterpriseRoleKey("B", 1): {"overview-stores", "advice", "stores"}}, nil
	}
	return map[string][]string{authz.EnterpriseRoleKey("B", 1): {"agent-custom", "overview-stores", "advice", "stores"}}, nil
}

func TestDiagnosisHTTPUsesRealConfigurationToolModelLedgerAndReceipt(t *testing.T) {
	testProductAgentOwners(t, "diagnosis")
}
func mustDiagnosisJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return raw
}
func testDiagnosisHTTPThroughNativeOwners(t *testing.T, f *acquisitionHTTPFixture, parent *productAgentApplication, deps routeAuthDependencies, permissions *authz.ListingKitAuthorizer, calls *atomic.Int32) {
	t.Helper()
	ctx := context.Background()
	limited := &atomic.Bool{}
	factsOnly := &atomic.Bool{}
	memberReplaced := &atomic.Bool{}
	deps.organizationResolver = workbenchcontext.NewResolver(selectionHistoryGrants{agentFixtureGrants: agentFixtureGrants{base: f.grants, replacement: memberReplaced}, limited: limited}, "project", "v1", nil)
	permissions.SetRolePolicyReader(diagnosisHistoryModules{factsOnly: factsOnly})
	require.NoError(t, storecenter.AutoMigrateStoreRepository(f.owner))
	records, err := storecenter.NewGormStoreRepository(f.owner)
	require.NoError(t, err)
	shopID := uuid.NewString()
	shop, err := storecenter.NewStore(storecenter.CreateStoreInput{ID: shopID, OrganizationID: "B", ActorSubject: "admin", Name: "经营测试店铺", Platform: "temu", Region: "US", CreateIdempotencyKey: uuid.NewString(), OccurredAt: time.Now().UTC()})
	require.NoError(t, err)
	_, _, err = records.CreateOrReplay(ctx, "B", shop)
	require.NoError(t, err)
	memberStores, err := storecenter.NewMemberScopedStoreRepository(f.owner, diagnosisStoreGrantFixture{})
	require.NoError(t, err)
	require.NoError(t, memberStores.SetMemberGrant(ctx, storecenter.MemberStoreGrantCommand{OrganizationID: "B", StoreID: shopID, MemberID: "member-B-admin", OperationID: uuid.NewString(), Active: true}))
	require.NoError(t, cockpitstore.Install(ctx, f.owner))
	require.NoError(t, cockpitstore.GrantRuntime(ctx, f.owner, "source_acquisition_runtime"))
	require.NoError(t, f.owner.Exec("GRANT SELECT,UPDATE ON workbench_stores,workbench_store_member_grants TO source_acquisition_runtime").Error)
	boundary, err := operationscockpitauth.New(deps.organizationResolver, permissions, f.owner)
	require.NoError(t, err)
	repository, err := cockpitstore.New(ctx, f.db, boundary, time.Now)
	require.NoError(t, err)
	actor, cancel := context.WithTimeout(authidentity.WithAuthenticatedIdentity(ctx, authidentity.AuthenticatedIdentity{TenantID: "B", EffectiveOrganizationID: "B", UserID: "admin", EffectiveMemberID: "member-B-admin", Roles: []string{"listingkit_admin"}, TokenExpiresAt: time.Now().Add(time.Minute)}), time.Minute)
	defer cancel()
	actor, err = (productReviewCapabilityBinder{}).Bind(actor, "Bearer admin")
	require.NoError(t, err)
	actor, err = boundary.Bind(actor, "Bearer admin")
	require.NoError(t, err)
	factID := uuid.NewString()
	fact := cockpit.FactInput{Period: cockpit.Period{Start: "2026-10-01", End: "2026-10-07"}, Amounts: cockpit.Amounts{Revenue: 100000, Procurement: 50000}, Note: "private note must stay undisclosed"}
	_, err = repository.Execute(actor, cockpit.Command{Scope: cockpit.Scope{OrganizationID: "B", ActorID: "admin"}, Operation: "fact_create", Key: uuid.NewString(), ID: factID, StoreID: shopID, Fact: &fact})
	require.NoError(t, err)
	spy := &diagnosisObservationSpy{}
	gate := &diagnosisModuleGate{Authorizer: boundary, stores: true, advice: true}
	reads := &shopdiagnosis.NativeReader{Repository: repository, Boundary: gate, Observations: spy}
	a, err := buildShopDiagnosisApplication(ctx, parent, reads, boundary.Bind, f.owner, deps.organizationResolver, permissions)
	require.NoError(t, err)
	changingModel := &mutationAfterProposalModel{GovernedModel: a.model, mutate: func(ctx context.Context) error {
		updated := fact
		updated.Amounts.Revenue = 110000
		_, e := repository.Execute(ctx, cockpit.Command{Scope: cockpit.Scope{OrganizationID: "B", ActorID: "admin"}, Operation: "fact_update", Key: uuid.NewString(), ID: factID, StoreID: shopID, Expected: 1, Fact: &updated})
		return e
	}}
	guard, err := configstore.NewGuard(parent.config.RunDB, a.configuration, a.store, func(id, version string) (agent.Limits, error) {
		if id != agentconfig.DiagnosisAgentID || version != agentconfig.DiagnosisAgentVersion {
			return agent.Limits{}, agentconfig.ErrDefinition
		}
		return parent.config.Limits, nil
	}, a.currentExecutionIdentity)
	require.NoError(t, err)
	a.runtime, err = einoruntime.New(einoruntime.Config{Definition: diagnosisinspect.AgentDefinition(), Tools: []commercetool.Definition{diagnosisinspect.Definition()}, Model: changingModel, Gateway: a, DomainProposalKind: agentconfig.DiagnosisProposalKind, DomainValidator: shopdiagnosis.Validator{Reader: a.inspector, Configuration: a.configuration}, Authorizer: a, Store: guard})
	require.NoError(t, err)
	in := diagnosisInput{ContextID: uuid.NewString(), StoreID: shopID, StartDate: fact.Period.Start, EndDate: fact.Period.End}
	routes := shopDiagnosisRoutes(a, a.bindRequest)
	configurationModule, err := buildAgentConfigurationModule(ctx, f.owner, deps.organizationResolver, permissions, nil, parent, nil, nil, a, nil)
	require.NoError(t, err)
	registry := kernelmodule.NewRegistry()
	require.NoError(t, configurationModule.Register(registry))
	routes = append(routes, registry.Routes()...)
	app := buildCurrentApplicationHTTPServer(routes, deps)
	server := httptest.NewServer(app.Handler)
	defer server.Close()
	call := func(method, path, key string, body any, status int) []byte {
		t.Helper()
		raw := ""
		if body != nil {
			raw = string(mustDiagnosisJSON(t, body))
		}
		code, data, err := acquisitionHTTPRequest(server, method, path, "admin", "B", key, raw)
		require.NoError(t, err)
		require.Equal(t, status, code, string(data))
		return data
	}
	limited.Store(true)
	factsOnly.Store(true)
	call("POST", shopDiagnosisBase+"/inspect", uuid.NewString(), in, http.StatusForbidden)
	for _, cap := range shopDiagnosisCapabilities(actor, a) {
		if cap.ID == "shop.operations-diagnosis.inspect" {
			require.Equal(t, "REQUIRES_AUTHORIZATION", cap.Readiness)
		}
	}
	limited.Store(false)
	factsOnly.Store(false)
	raw := call("POST", shopDiagnosisBase+"/inspect", uuid.NewString(), in, http.StatusOK)
	var facts shopdiagnosis.Inspection
	require.NoError(t, json.Unmarshal(raw, &facts))
	require.NotEmpty(t, facts.Facts)
	require.NotContains(t, string(raw), "private note")
	require.Zero(t, spy.calls.Load())
	require.Zero(t, calls.Load(), "reading facts does not invoke a paid model")
	scope := agent.Scope{OrganizationID: "B", ActorID: "admin"}
	for _, capability := range productAgentCapabilities(actor, deps.organizationResolver, func(context.Context, ...string) (agent.Scope, error) { return scope, nil }, nil, parent) {
		if capability.ID == "text.generate" {
			require.Equal(t, "NEEDS_CONFIGURATION", capability.Readiness, "diagnosis-only must not ready an unconfigured title consumer")
		}
	}
	_, err = parent.configuration.Execute(ctx, agentconfig.Command{Scope: scope, Key: uuid.NewString(), AgentID: agentconfig.DiagnosisAgentID, Operation: "enable", Absent: true})
	require.NoError(t, err)
	identity := agent.ExecutionIdentity{OrganizationID: "B", ActorID: "admin", MemberID: "member-B-admin"}
	subject := agentconfig.ResolvedModeSubject{Subject: agentconfig.ModeSubject{Kind: agentconfig.RegisteredAgentSubject, ID: agentconfig.DiagnosisAgentID}, Definition: commercetool.AgentRef{ID: agentconfig.DiagnosisAgentID, Version: agentconfig.DiagnosisAgentVersion}}
	mode, err := parent.configuration.ExecuteMode(ctx, agentconfig.ModeCommand{Identity: identity, Subject: subject, Key: uuid.NewString(), Mode: agent.ModeReadOnly})
	require.NoError(t, err)
	key := uuid.NewString()
	preparation := diagnosisPrepareInput{diagnosisInput: in, RequestKey: key, ExpectedModeRevision: mode.Revision, GoalSummary: "根据真实资料比较并指出缺项"}
	for _, goal := range []string{"", " "} {
		invalid := preparation
		invalid.GoalSummary = goal
		call("POST", shopDiagnosisBase+"/prepare", key, invalid, http.StatusBadRequest)
	}
	raw = call("POST", shopDiagnosisBase+"/prepare", key, preparation, http.StatusOK)
	require.Equal(t, raw, call("POST", shopDiagnosisBase+"/prepare", key, preparation, http.StatusOK), "uncertain preparation recovers its exact original committed receipt")
	require.Zero(t, calls.Load(), "preparation recovery never starts a paid run")
	var prepared struct {
		ConfigurationSnapshotRef agent.ConfigurationSnapshotRef `json:"configurationSnapshotRef"`
		InspectionRef            agent.StoreDiagnosisRef        `json:"inspectionRef"`
	}
	require.NoError(t, json.Unmarshal(raw, &prepared))
	require.Equal(t, facts.Ref, prepared.InspectionRef, "confirmation must identify the exact facts frozen by preparation")
	path := shopDiagnosisBase + "/contexts/" + in.ContextID + "/runs/" + key
	body := struct {
		ConfigurationSnapshotRef agent.ConfigurationSnapshotRef `json:"configurationSnapshotRef"`
	}{prepared.ConfigurationSnapshotRef}
	for _, revoked := range []string{"stores", "advice"} {
		gate.stores = revoked != "stores"
		gate.advice = revoked != "advice"
		call("POST", shopDiagnosisBase+"/inspect", uuid.NewString(), in, http.StatusForbidden)
		call("POST", shopDiagnosisBase+"/contexts/"+in.ContextID+"/runs", key, body, http.StatusForbidden)
		require.Zero(t, calls.Load(), "each missing module permission must prevent actual governed model dispatch")
	}
	gate.stores, gate.advice = true, true
	raw = call("POST", shopDiagnosisBase+"/contexts/"+in.ContextID+"/runs", key, body, http.StatusOK)
	var result diagnosisRunDTO
	require.NoError(t, json.Unmarshal(raw, &result))
	require.True(t, result.Validated, string(raw))
	require.True(t, changingModel.mutated, "the native financial revision changed after the last model dispatch")
	require.Equal(t, agent.ModeReadOnly, result.ExecutionMode)
	require.EqualValues(t, 2, calls.Load(), "one inspect decision and one proposal decision")
	require.NotNil(t, result.Proposal)
	require.NotEmpty(t, result.Inspection.Facts)
	stored, frozen, err := a.readRun(actor, in.ContextID, key)
	require.NoError(t, err)
	t.Run("resume_requires_remaining_frozen_budget_and_an_active_checkpoint", func(t *testing.T) {
		paused := stored
		paused.State.Phase = agent.Interrupted
		paused.State.Deadline = time.Now().Add(time.Minute)
		paused.State.Usage = agent.Usage{}
		paused.Checkpoint = []byte("saved")
		projected, err := a.projectRun(actor, paused, frozen)
		require.NoError(t, err)
		require.True(t, projected.CanResume)
		for name, change := range map[string]func(*agent.Record){
			"expired":       func(r *agent.Record) { r.State.Deadline = time.Now().Add(-time.Minute) },
			"no_checkpoint": func(r *agent.Record) { r.Checkpoint = nil },
			"pending":       func(r *agent.Record) { r.State.PendingInvocationID = "pending" },
			"spent":         func(r *agent.Record) { r.State.Usage.ModelCalls = r.State.Request.Limits.ModelCalls },
		} {
			t.Run(name, func(t *testing.T) {
				record := paused
				change(&record)
				view, err := a.projectRun(actor, record, frozen)
				require.NoError(t, err)
				require.False(t, view.CanResume)
				require.Equal(t, agent.Interrupted, view.Phase)
				require.NotNil(t, view.Inspection)
			})
		}
	})
	for _, invalid := range []string{"audit_failed", "missing_call", "model_invocation", "wrong_tool"} {
		t.Run("history_evidence_"+invalid, func(t *testing.T) {
			copy := stored
			copy.State.Phase, copy.State.StopReason = agent.Stopped, agent.StopAudit
			copy.State.History = append([]agent.Observation(nil), stored.State.History...)
			for i := range copy.State.History {
				o := &copy.State.History[i]
				if o.Tool != agentconfig.DiagnosisInspectToolRef() {
					continue
				}
				switch invalid {
				case "audit_failed":
					o.AuditStatus = commercetool.AuditStatusRecordFailed
				case "missing_call":
					o.CallID = ""
				case "model_invocation":
					o.InvocationID = uuid.NewString()
				case "wrong_tool":
					o.Tool = agentconfig.SelectionInspectToolRef()
				}
			}
			projected, e := a.projectRun(actor, copy, frozen)
			require.NoError(t, e)
			require.Nil(t, projected.Inspection, "unaudited output is not saved run evidence")
		})
	}
	stopped := stored
	stopped.State.Phase, stopped.State.StopReason = agent.Stopped, agent.StopAudit
	projected, err := a.projectRun(actor, stopped, frozen)
	require.NoError(t, err)
	require.NotNil(t, projected.Inspection, "recorded inspection remains visible even when later work stopped")
	replay := call("POST", shopDiagnosisBase+"/contexts/"+in.ContextID+"/runs", key, body, http.StatusOK)
	require.JSONEq(t, string(raw), string(replay))
	require.EqualValues(t, 2, calls.Load())
	recentPath := confighttp.Base + "/" + agentconfig.DiagnosisAgentID + "/recent-runs?pageSize=20"
	currentRecent := call("GET", recentPath, "", nil, http.StatusOK)
	require.Contains(t, string(currentRecent), result.RunID)
	gate.failure = cockpit.ErrUnavailable
	call("GET", recentPath, "", nil, http.StatusServiceUnavailable)
	gate.failure = nil
	gate.advice = false
	deniedRecent := call("GET", recentPath, "", nil, http.StatusOK)
	require.NotContains(t, string(deniedRecent), result.RunID)
	gate.advice = true
	require.JSONEq(t, string(currentRecent), string(call("GET", recentPath, "", nil, http.StatusOK)))
	require.NoError(t, memberStores.SetMemberGrant(ctx, storecenter.MemberStoreGrantCommand{OrganizationID: "B", StoreID: shopID, MemberID: "member-B-admin-replacement", OperationID: uuid.NewString(), Active: true}))
	memberReplaced.Store(true)
	call("POST", shopDiagnosisBase+"/inspect", uuid.NewString(), in, http.StatusOK)
	rejoinedRecent := call("GET", recentPath, "", nil, http.StatusOK)
	require.NotContains(t, string(rejoinedRecent), result.RunID, "current resource access must not disclose the old membership's runs")
	require.NotContains(t, string(rejoinedRecent), key)
	call("GET", path, "", nil, http.StatusConflict)
	memberReplaced.Store(false)
	require.JSONEq(t, string(currentRecent), string(call("GET", recentPath, "", nil, http.StatusOK)))
	limited.Store(true)
	limitedCatalog := call("GET", confighttp.Base+"/"+agentconfig.DiagnosisAgentID, "", nil, http.StatusOK)
	require.Contains(t, string(limitedCatalog), `"canReadRuns":false`)
	call("GET", recentPath, "", nil, http.StatusForbidden)
	call("GET", path, "", nil, http.StatusForbidden)
	limited.Store(false)
	call("GET", recentPath, "", nil, http.StatusOK)
	_, err = parent.configuration.Execute(ctx, agentconfig.Command{Scope: scope, Key: uuid.NewString(), AgentID: agentconfig.DiagnosisAgentID, Operation: "disable", Expected: 1})
	require.NoError(t, err)
	history := call("GET", path, "", nil, http.StatusOK)
	require.JSONEq(t, string(raw), string(history), "disable must preserve exact committed history")
	replay = call("POST", shopDiagnosisBase+"/contexts/"+in.ContextID+"/runs", key, body, http.StatusOK)
	require.JSONEq(t, string(raw), string(replay), "exact replay after disable returns the old receipt")
	require.EqualValues(t, 2, calls.Load())
	// Editing native facts changes future dispatch identity, not retained advice.
	fact.Amounts.Revenue = 120000
	_, err = repository.Execute(actor, cockpit.Command{Scope: cockpit.Scope{OrganizationID: "B", ActorID: "admin"}, Operation: "fact_update", Key: uuid.NewString(), ID: factID, StoreID: shopID, Expected: 2, Fact: &fact})
	require.NoError(t, err)
	call("GET", path, "", nil, http.StatusOK)
	require.NoError(t, f.owner.Exec("UPDATE workbench_stores SET record_status='deleted',deleted_at=now() WHERE id=?", shopID).Error)
	call("GET", path, "", nil, http.StatusForbidden)
	require.EqualValues(t, 2, calls.Load())
	require.Zero(t, spy.calls.Load(), "facts, prepare, start and history never enter TEMU Access.Open")

}

type diagnosisObservationSpy struct{ calls atomic.Int32 }

func (s *diagnosisObservationSpy) List(context.Context, observations.Scope, observations.Query) (observations.Result, error) {
	s.calls.Add(1)
	return observations.Result{}, observations.ErrUnavailable
}

type diagnosisModuleGate struct {
	*operationscockpitauth.Authorizer
	stores, advice bool
	failure        error
}

func (g *diagnosisModuleGate) Current(ctx context.Context, scope cockpit.Scope) (cockpit.Access, error) {
	if g.failure != nil {
		return cockpit.Access{}, g.failure
	}
	a, e := g.Authorizer.Current(ctx, scope)
	a.StoresRead = a.StoresRead && g.stores
	a.AdviceRead = a.AdviceRead && g.advice
	return a, e
}
