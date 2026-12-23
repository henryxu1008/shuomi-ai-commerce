package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	confighttp "github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	einoruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/eino"
	configstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agentconfig"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	kernelmodule "github.com/henryxu1008/shuomi-ai-commerce/internal/kernel/module"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/selection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/selection/tools/selectioninspect"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type mutationAfterProposalModel struct {
	agent.GovernedModel
	mutate  func(context.Context) error
	mutated bool
}

func (m *mutationAfterProposalModel) Decide(ctx context.Context, in agent.ModelInput) (agent.ModelResult, error) {
	out, err := m.GovernedModel.Decide(ctx, in)
	if err == nil && out.Action.DomainProposal != nil && !m.mutated {
		m.mutated = true
		err = m.mutate(ctx)
	}
	return out, err
}

type selectionHistoryGrants struct {
	agentFixtureGrants
	limited *atomic.Bool
}

func (g selectionHistoryGrants) Load(ctx context.Context, source workbenchcontext.GrantSource, request workbenchcontext.GrantRequest) (workbenchcontext.GrantResult, error) {
	result, err := g.agentFixtureGrants.Load(ctx, source, request)
	if g.limited.Load() {
		for i := range result.Grants {
			if result.Grants[i].OrganizationID == "B" {
				result.Grants[i].Roles = []string{authz.EnterpriseRoleKey("B", 1)}
			}
		}
	}
	return result, err
}

type selectionHistoryModules struct{ factsOnly *atomic.Bool }

func (m selectionHistoryModules) RoleModules(context.Context, string, []string) (map[string][]string, error) {
	if m.factsOnly != nil && m.factsOnly.Load() {
		return map[string][]string{authz.EnterpriseRoleKey("B", 1): {"data-mine"}}, nil
	}
	return map[string][]string{authz.EnterpriseRoleKey("B", 1): {"agent-custom", "data-mine"}}, nil
}

func TestSelectionHTTPUsesRealConfigurationToolModelLedgerAndReceipt(t *testing.T) {
	testProductAgentOwners(t, "selection")
}
func mustSelectionJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return raw
}
func testSelectionHTTPThroughNativeOwners(t *testing.T, f *acquisitionHTTPFixture, parent *productAgentApplication, deps routeAuthDependencies, permissions *authz.ListingKitAuthorizer, calls *atomic.Int32, failure, acquisitionID string) {
	t.Helper()
	ctx := context.Background()
	limited := &atomic.Bool{}
	factsOnly := &atomic.Bool{}
	memberReplaced := &atomic.Bool{}
	deps.organizationResolver = workbenchcontext.NewResolver(selectionHistoryGrants{agentFixtureGrants: agentFixtureGrants{base: f.grants, replacement: memberReplaced}, limited: limited}, "project", "v1", nil)
	permissions.SetRolePolicyReader(selectionHistoryModules{factsOnly: factsOnly})
	live := &productReviewLiveOrganizationAccess{resolver: deps.organizationResolver, now: time.Now}
	authority, err := collection.NewContextAuthorizer(live, permissions)
	require.NoError(t, err)
	require.NoError(t, collectionstore.InstallSchema(f.owner))
	repository, err := collectionstore.NewRepository(ctx, f.owner, func(tx *gorm.DB) (collectionstore.OwnPublisher, error) {
		writer, e := productsourcing.NewOwnProductWriter(tx, authority)
		if e == nil && selectionTraceCitation(t) != "" {
			return selectionTraceFixturePublisher{OwnPublisher: writer, tx: tx, cited: selectionTraceCitation(t)}, nil
		}
		return writer, e
	})
	require.NoError(t, err)
	sources, err := productsourcing.NewPublishedAcquisitionReader(ctx, f.owner, live, permissions)
	require.NoError(t, err)
	collections, err := collection.NewService(repository, authority, sources)
	require.NoError(t, err)
	snapshots, err := catalogstore.NewBoundedSnapshotReader(f.owner, sourcing.MaxEncodedSnapshotBytes)
	require.NoError(t, err)
	collections.WithSnapshots(snapshots)
	actor := authidentity.WithAuthenticatedIdentity(ctx, authidentity.AuthenticatedIdentity{TenantID: "B", EffectiveOrganizationID: "B", UserID: "admin", EffectiveMemberID: "member-B-admin", Roles: []string{"listingkit_admin"}, TokenExpiresAt: time.Now().Add(time.Minute)})
	actor, err = (productReviewCapabilityBinder{}).Bind(actor, "Bearer admin")
	require.NoError(t, err)
	adviceFixture := strings.HasPrefix(t.Name(), "TestSavedSelectionListingAdvice/")
	in := selectionInput{ContextID: uuid.NewString()}
	for _, title := range []string{"已保存商品A", "已保存商品B"} {
		m := collection.Mutation{Action: "create_product", Product: &collection.OwnProduct{Title: title}}
		if selectionTraceCitation(t) != "" {
			m.Product.Attributes = map[string]string{"material": "cotton blend"}
			m.Product.Variants = []collection.OwnVariant{{SourceID: "s-1", Title: "Small", SKU: "A-1", Attributes: map[string]string{"size": "small"}, Currency: "USD", Price: 12.5}}
		}
		if adviceFixture && strings.Contains(t.Name(), "/non-own") && len(in.Candidates) == 0 {
			m = collection.Mutation{Action: "add_acquisition", SourceOperationID: acquisitionID}
		}
		receipt, err := collections.Mutate(actor, uuid.NewString(), m)
		require.NoError(t, err)
		item, err := collections.ReadItem(actor, receipt.ItemID)
		require.NoError(t, err)
		in.Candidates = append(in.Candidates, selectionChoice{ItemID: item.Item.ID, ExpectedRevision: strconv.FormatInt(item.Item.Revision, 10), OriginalPublicationID: item.Item.Source.PublicationID, OriginalVersion: strconv.FormatUint(item.Item.Source.Version, 10)})
	}
	a, err := buildProductSelectionApplication(ctx, parent, collections, f.owner, deps.organizationResolver, permissions)
	require.NoError(t, err)
	if adviceFixture {
		a.catalog = snapshots
	}
	changingModel := &mutationAfterProposalModel{GovernedModel: a.model, mutate: func(ctx context.Context) error {
		if adviceFixture {
			return nil
		}
		_, e := collections.Mutate(ctx, uuid.NewString(), collection.Mutation{Action: "revise_product", ItemID: in.Candidates[0].ItemID, ExpectedRevision: 1, ExpectedSourceVersion: 1, ExpectedPublicationID: in.Candidates[0].OriginalPublicationID, Product: &collection.OwnProduct{Title: "调用返回时已修订的商品"}})
		return e
	}}
	guard, err := configstore.NewGuard(parent.config.RunDB, a.configuration, a.store, func(id, version string) (agent.Limits, error) {
		if id != agentconfig.SelectionAgentID || version != agentconfig.SelectionAgentVersion {
			return agent.Limits{}, agentconfig.ErrDefinition
		}
		return parent.config.Limits, nil
	}, a.currentExecutionIdentity)
	require.NoError(t, err)
	a.runtime, err = einoruntime.New(einoruntime.Config{Definition: selectioninspect.AgentDefinition(), Tools: []commercetool.Definition{selectioninspect.Definition()}, Model: changingModel, Gateway: a, DomainProposalKind: agentconfig.SelectionProposalKind, DomainValidator: selection.Validator{Reader: a.inspector, Configuration: a.configuration}, Authorizer: a, Store: guard})
	require.NoError(t, err)
	routes := productSelectionRoutes(a, a.bindRequest)
	configurationModule, err := buildAgentConfigurationModule(ctx, f.owner, deps.organizationResolver, permissions, nil, parent, nil, a, nil, nil)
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
			raw = string(mustSelectionJSON(t, body))
		}
		code, data, err := acquisitionHTTPRequest(server, method, path, "admin", "B", key, raw)
		require.NoError(t, err)
		require.Equal(t, status, code, string(data))
		return data
	}
	limited.Store(true)
	factsOnly.Store(true)
	call("POST", productSelectionBase+"/inspect", uuid.NewString(), in, http.StatusForbidden)
	call("GET", confighttp.Base+"/"+agentconfig.SelectionAgentID, "", nil, http.StatusForbidden)
	for _, cap := range productSelectionCapabilities(actor, a) {
		if cap.ID == "product.selection.inspect" {
			require.Equal(t, "REQUIRES_AUTHORIZATION", cap.Readiness)
		}
	}
	limited.Store(false)
	factsOnly.Store(false)
	raw := call("POST", productSelectionBase+"/inspect", uuid.NewString(), in, http.StatusOK)
	var facts selection.Inspection
	require.NoError(t, json.Unmarshal(raw, &facts))
	require.Len(t, facts.Products, 2)
	require.Zero(t, calls.Load(), "reading facts does not invoke a paid model")
	scope := agent.Scope{OrganizationID: "B", ActorID: "admin"}
	for _, capability := range productAgentCapabilities(actor, deps.organizationResolver, func(context.Context, ...string) (agent.Scope, error) { return scope, nil }, nil, parent) {
		if capability.ID == "text.generate" {
			if parent.config.OwnedResearchSelection {
				require.Equal(t, "UNAVAILABLE", capability.Readiness)
			} else {
				require.Equal(t, "NEEDS_CONFIGURATION", capability.Readiness, "selection-only must not ready an unconfigured title consumer")
			}
		}
	}
	_, err = parent.configuration.Execute(ctx, agentconfig.Command{Scope: scope, Key: uuid.NewString(), AgentID: agentconfig.SelectionAgentID, Operation: "enable", Absent: true})
	require.NoError(t, err)
	identity := agent.ExecutionIdentity{OrganizationID: "B", ActorID: "admin", MemberID: "member-B-admin"}
	subject := agentconfig.ResolvedModeSubject{Subject: agentconfig.ModeSubject{Kind: agentconfig.RegisteredAgentSubject, ID: agentconfig.SelectionAgentID}, Definition: commercetool.AgentRef{ID: agentconfig.SelectionAgentID, Version: agentconfig.SelectionAgentVersion}}
	mode, err := parent.configuration.ExecuteMode(ctx, agentconfig.ModeCommand{Identity: identity, Subject: subject, Key: uuid.NewString(), Mode: agent.ModeReadOnly})
	require.NoError(t, err)
	key := uuid.NewString()
	preparation := selectionPrepareInput{selectionInput: in, RequestKey: key, ExpectedModeRevision: mode.Revision, GoalSummary: "根据真实资料比较并指出缺项"}
	for _, goal := range []string{"", " "} {
		invalid := preparation
		invalid.GoalSummary = goal
		call("POST", productSelectionBase+"/prepare", key, invalid, http.StatusBadRequest)
	}
	parent.config.Limits.ModelCalls = 6 // other consumers may have a wider runtime ceiling
	receiptPath := productSelectionBase + "/contexts/" + in.ContextID + "/preparations/" + key
	call("GET", receiptPath, "", nil, http.StatusNotFound)
	if parent.config.OwnedResearchSelection && failure == "" {
		type response struct {
			status int
			data   []byte
			err    error
		}
		replies := make(chan response, 2)
		payload := string(mustSelectionJSON(t, preparation))
		for range 2 {
			go func() {
				code, data, err := acquisitionHTTPRequest(server, "POST", productSelectionBase+"/prepare", "admin", "B", key, payload)
				replies <- response{code, data, err}
			}()
		}
		var first []byte
		for range 2 {
			reply := <-replies
			require.NoError(t, reply.err)
			require.Equal(t, http.StatusOK, reply.status, string(reply.data))
			if first != nil {
				require.JSONEq(t, string(first), string(reply.data))
			}
			first = reply.data
		}
	}
	raw = call("POST", productSelectionBase+"/prepare", key, preparation, http.StatusOK)
	originalReceipt := call("GET", receiptPath, "", nil, http.StatusOK)
	require.JSONEq(t, string(raw), string(originalReceipt))
	altered := preparation
	altered.GoalSummary = "另一项目标"
	call("POST", productSelectionBase+"/prepare", key, altered, http.StatusConflict)
	require.Equal(t, raw, call("POST", productSelectionBase+"/prepare", key, preparation, http.StatusOK), "uncertain preparation recovers its exact original committed receipt")
	require.Zero(t, calls.Load(), "preparation recovery never starts a paid run")
	var prepared struct {
		ConfigurationSnapshotRef agent.ConfigurationSnapshotRef `json:"configurationSnapshotRef"`
		ReferencePriceVersion    string                         `json:"referencePriceVersion"`
	}
	require.NoError(t, json.Unmarshal(raw, &prepared))
	if parent.config.OwnedResearchSelection {
		require.Contains(t, string(raw), `"billingMode":"usage_only"`)
		require.NotContains(t, string(raw), "maximumCostMicros")
		var fields map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(raw, &fields))
		require.NotContains(t, fields, "currency")
	} else {
		require.NotEmpty(t, prepared.ReferencePriceVersion)
	}
	frozenSelection, err := a.configuration.LoadSnapshot(ctx, scope, prepared.ConfigurationSnapshotRef)
	require.NoError(t, err)
	require.Equal(t, 2, frozenSelection.Request.Limits.ModelCalls, "a wider shared runtime ceiling must not increase the approved two-call operation")
	path := productSelectionBase + "/contexts/" + in.ContextID + "/runs/" + key
	body := struct {
		ConfigurationSnapshotRef agent.ConfigurationSnapshotRef `json:"configurationSnapshotRef"`
	}{prepared.ConfigurationSnapshotRef}
	if parent.config.OwnedResearchSelection {
		off := *parent
		off.config.OwnedResearchSelection = false
		off.config.SelectionTextPolicies, off.config.ResearchTextPolicies = nil, nil
		disabled, e := buildProductSelectionApplication(ctx, &off, collections, f.owner, deps.organizationResolver, permissions)
		require.NoError(t, e)
		_, e = disabled.readPreparation(actor, in.ContextID, key)
		require.NoError(t, e)
		_, _, e = disabled.start(actor, in.ContextID, key, body.ConfigurationSnapshotRef)
		require.Error(t, e)
		fresh := preparation
		fresh.RequestKey = uuid.NewString()
		_, e = disabled.prepare(actor, fresh)
		require.Error(t, e)
		original := a.profile
		require.Equal(t, aicapability.OwnedDecisionPolicy, frozenSelection.ExecutionModelProfile.AdapterPolicyVersion)
		if failure == "" {
			// Persist an unsent preparation under the previous adapter. The current
			// route must recover its receipt, but cannot issue its first invocation.
			old := preparation
			old.RequestKey = uuid.NewString()
			a.profile = func(context.Context, string) (aicapability.ModelProfile, error) {
				legacy := frozenSelection.ExecutionModelProfile
				legacy.AdapterPolicyVersion = aicapability.OpenAIMiniTextPolicy
				return legacy, nil
			}
			prior, err := a.prepare(actor, old)
			require.NoError(t, err)
			a.profile = original
			recovered, err := a.prepare(actor, old)
			require.NoError(t, err)
			require.Equal(t, prior.Digest, recovered.Digest)
			require.Equal(t, aicapability.OpenAIMiniTextPolicy, recovered.ExecutionModelProfile.AdapterPolicyVersion)
			ref := agent.ConfigurationSnapshotRef{Kind: agentconfig.SnapshotKind, ID: prior.ID, Digest: prior.Digest}
			_, _, err = a.start(actor, in.ContextID, old.RequestKey, ref)
			require.ErrorIs(t, err, agentconfig.ErrChanged)
			require.Zero(t, calls.Load())
		}
		a.profile = func(context.Context, string) (aicapability.ModelProfile, error) {
			changed := frozenSelection.ExecutionModelProfile
			changed.RoutingPolicyVersion = "different"
			return changed, nil
		}
		require.JSONEq(t, string(originalReceipt), string(call("POST", productSelectionBase+"/prepare", key, preparation, http.StatusOK)))
		call("POST", productSelectionBase+"/contexts/"+in.ContextID+"/runs", key, body, http.StatusConflict)
		call("GET", path, "", nil, http.StatusNotFound)
		require.Zero(t, calls.Load())
		a.profile = original
	}
	raw = call("POST", productSelectionBase+"/contexts/"+in.ContextID+"/runs", key, body, http.StatusOK)
	var result selectionRunDTO
	require.NoError(t, json.Unmarshal(raw, &result))
	if failure == "interrupt" || failure == "early-interrupt" {
		expectedCalls := 2
		if failure == "early-interrupt" {
			expectedCalls = 1
		}
		require.Equal(t, agent.Interrupted, result.Phase)
		require.False(t, result.CanResume)
		require.Equal(t, []string{"missing demand"}, result.Unresolved)
		require.EqualValues(t, 30*expectedCalls, *result.Tokens)
		resume := materialsResumeBody{ConfigurationSnapshotRef: result.ConfigurationSnapshotRef, Revision: result.Revision, Feedback: result.GoalSummary}
		call("POST", path+"/resume", key, resume, http.StatusConflict)
		require.JSONEq(t, string(raw), string(call("GET", path, "", nil, http.StatusOK)))
		require.EqualValues(t, expectedCalls, calls.Load())
		return
	}
	require.Equal(t, prepared.ReferencePriceVersion, result.ReferencePriceVersion)
	if failure != "" {
		// A route change must not cause a lookup/repeat of a terminal or
		// unknown run to attempt another dispatch.
		a.profile = func(context.Context, string) (aicapability.ModelProfile, error) {
			return aicapability.ModelProfile{}, agent.ErrUnavailable
		}
		require.False(t, result.Validated)
		require.Nil(t, result.Proposal)
		require.NotNil(t, result.Tokens)
		if failure == "unknown" || failure == "claim" {
			require.Equal(t, "pending", result.UsageStatus)
			require.EqualValues(t, 30, *result.Tokens)
		} else if failure == "terminal" {
			require.EqualValues(t, 60, *result.Tokens)
		} else {
			require.Equal(t, "observed", result.UsageStatus)
			require.EqualValues(t, 60, *result.Tokens)
		}
		require.JSONEq(t, string(raw), string(call("GET", path, "", nil, http.StatusOK)))
		require.JSONEq(t, string(raw), string(call("POST", productSelectionBase+"/contexts/"+in.ContextID+"/runs", key, body, http.StatusOK)))
		if failure == "claim" {
			require.EqualValues(t, 1, calls.Load())
		} else {
			require.EqualValues(t, 2, calls.Load())
		}
		return
	}
	require.True(t, result.Validated, string(raw))
	if adviceFixture {
		exerciseListingAdvice(t, f, parent, a, guard, collections, actor, deps, permissions, server, in, path, result, limited, memberReplaced, calls)
		return
	}
	if parent.config.OwnedResearchSelection {
		require.Contains(t, string(raw), `"tokens":60`)
		require.NotContains(t, string(raw), "costMicros")
		var fields map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(raw, &fields))
		require.NotContains(t, fields, "currency")
	}
	require.True(t, changingModel.mutated, "the product revision changes after the last governed dispatch and before graph validation")
	require.Equal(t, agent.ModeReadOnly, result.ExecutionMode)
	require.EqualValues(t, 2, calls.Load(), "one inspect decision and one proposal decision")
	require.NotNil(t, result.Proposal)
	require.Len(t, result.Inspection.Products, 2)
	stored, frozen, err := a.readRun(actor, in.ContextID, key)
	require.NoError(t, err)
	for _, invalid := range []string{"audit_failed", "missing_call", "model_invocation", "wrong_tool"} {
		t.Run("history_evidence_"+invalid, func(t *testing.T) {
			copy := stored
			copy.State.Phase, copy.State.StopReason = agent.Stopped, agent.StopAudit
			copy.State.History = append([]agent.Observation(nil), stored.State.History...)
			for i := range copy.State.History {
				o := &copy.State.History[i]
				if o.Tool != agentconfig.SelectionInspectToolRef() {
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
					o.Tool = agentconfig.MaterialsInspectToolRef()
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
	replay := call("POST", productSelectionBase+"/contexts/"+in.ContextID+"/runs", key, body, http.StatusOK)
	require.JSONEq(t, string(raw), string(replay))
	require.EqualValues(t, 2, calls.Load())
	recentPath := confighttp.Base + "/" + agentconfig.SelectionAgentID + "/recent-runs?pageSize=20"
	currentRecent := call("GET", recentPath, "", nil, http.StatusOK)
	require.Contains(t, string(currentRecent), result.RunID)
	if parent.config.OwnedResearchSelection {
		off := *parent
		off.config.OwnedResearchSelection = false
		off.config.SelectionTextPolicies, off.config.ResearchTextPolicies = nil, nil
		disabled, e := buildProductSelectionApplication(ctx, &off, collections, f.owner, deps.organizationResolver, permissions)
		require.NoError(t, e)
		module, e := buildAgentConfigurationModule(ctx, f.owner, deps.organizationResolver, permissions, nil, &off, nil, disabled, nil, nil)
		require.NoError(t, e)
		reg := kernelmodule.NewRegistry()
		require.NoError(t, module.Register(reg))
		closed := httptest.NewServer(buildCurrentApplicationHTTPServer(append(productSelectionRoutes(disabled, disabled.bindRequest), reg.Routes()...), deps).Handler)
		defer closed.Close()
		for route, want := range map[string][]byte{recentPath: currentRecent, receiptPath: originalReceipt, path: raw} {
			code, data, e := acquisitionHTTPRequest(closed, "GET", route, "admin", "B", "", "")
			require.NoError(t, e)
			require.Equal(t, 200, code, route)
			require.JSONEq(t, string(want), string(data))
		}
		code, _, e := acquisitionHTTPRequest(closed, "GET", confighttp.Base+"/"+agentconfig.SelectionAgentID, "admin", "B", "", "")
		require.NoError(t, e)
		require.Equal(t, 404, code)
		require.EqualValues(t, 2, calls.Load())
	}
	memberReplaced.Store(true)
	call("GET", receiptPath, "", nil, http.StatusForbidden)
	rejoinedRecent := call("GET", recentPath, "", nil, http.StatusOK)
	require.NotContains(t, string(rejoinedRecent), result.RunID, "replacement membership must not see the original member's run IDs")
	require.NotContains(t, string(rejoinedRecent), key)
	call("GET", path, "", nil, http.StatusConflict)
	memberReplaced.Store(false)
	require.JSONEq(t, string(currentRecent), string(call("GET", recentPath, "", nil, http.StatusOK)))
	limited.Store(true)
	limitedCatalog := call("GET", confighttp.Base+"/"+agentconfig.SelectionAgentID, "", nil, http.StatusOK)
	require.Contains(t, string(limitedCatalog), `"canReadRuns":false`)
	call("GET", recentPath, "", nil, http.StatusForbidden)
	call("GET", path, "", nil, http.StatusForbidden)
	limited.Store(false)
	call("GET", recentPath, "", nil, http.StatusOK)
	_, err = parent.configuration.Execute(ctx, agentconfig.Command{Scope: scope, Key: uuid.NewString(), AgentID: agentconfig.SelectionAgentID, Operation: "disable", Expected: 1})
	require.NoError(t, err)
	require.JSONEq(t, string(originalReceipt), string(call("GET", receiptPath, "", nil, http.StatusOK)))
	require.JSONEq(t, string(originalReceipt), string(call("POST", productSelectionBase+"/prepare", key, preparation, http.StatusOK)))
	history := call("GET", path, "", nil, http.StatusOK)
	require.JSONEq(t, string(raw), string(history), "disable must preserve exact committed history")
	replay = call("POST", productSelectionBase+"/contexts/"+in.ContextID+"/runs", key, body, http.StatusOK)
	require.JSONEq(t, string(raw), string(replay), "exact replay after disable returns the old receipt")
	require.EqualValues(t, 2, calls.Load())
	if !parent.config.OwnedResearchSelection {
		t.Run("original key authorized expired", func(t *testing.T) {
			testDecisionReadback(t, f.owner, server, path, result.RunID, "runMayExist", 0, calls)
		})
	}
	_, err = collections.Mutate(actor, uuid.NewString(), collection.Mutation{Action: "archive_item", ItemID: in.Candidates[1].ItemID, ExpectedRevision: 1})
	require.NoError(t, err)
	if !parent.config.OwnedResearchSelection {
		t.Run("original key revoked expired", func(t *testing.T) {
			testDecisionReadback(t, f.owner, server, path, result.RunID, "runMayExist", 404, calls)
		})
	}
	call("GET", path, "", nil, http.StatusNotFound)
	call("GET", receiptPath, "", nil, http.StatusForbidden)
	require.EqualValues(t, 2, calls.Load(), "revoked candidate history causes no redispatch")
}
