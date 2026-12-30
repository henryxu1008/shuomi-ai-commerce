package httpapi

import (
	"context"
	"encoding/json"
	"maps"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	qualification "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const formalAcquisitionTitleFixture = "TestFormalBailianAcquisitionTitleHTTP/"
const formalAcquisitionTitleRevision = "fixture-acquisition-title-purpose"

func usesFormalAcquisitionTitleFixture(t *testing.T) bool {
	return strings.HasPrefix(t.Name(), formalAcquisitionTitleFixture) && !isAcquisitionTitleRetirementFixture(t)
}

func formalAcquisitionTitleFixtureBinding() *qualification.BailianAcquisitionTitleBinding {
	return &qualification.BailianAcquisitionTitleBinding{OrganizationID: "B", Revision: formalAcquisitionTitleRevision}
}

func testFormalAcquisitionTitleHTTP(t *testing.T, ctx context.Context, db *gorm.DB, app *aiWorkbenchApplication, server *httptest.Server,
	binding agent.Binding, calls, plannerCalls *atomic.Int32,
) {
	t.Helper()
	org := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
	base, err := app.agent.selectTitleProfile(ctx, org.OrganizationID)
	require.NoError(t, err)
	channels := app.agent.config.PlatformChannels
	fixture := channels.Reader.(*descriptionPilotFixture)
	management, err := credential.NewManagement(fixture, nil, nil)
	require.NoError(t, err)
	channels.Management = management.WithRegistrations(fixture, nil)
	scope := qualification.BailianAcquisitionTitleScope()
	routeStore, err := routestore.New(db)
	require.NoError(t, err)
	reader := acquisitionTitleFixtureReader{title: routeStore, original: fixture}
	channels.Reader = reader
	expectedRevision := qualification.NoRevision
	approval := qualification.BailianAcquisitionTitleApproval{
		Enabled: true, OrganizationID: org.OrganizationID, Operation: aicapability.OperationProductContentDecision,
		ContextKind: "acquisition", TargetLanguage: "en-US", TitleOnly: true, Profile: nativeTitleExecutionProfile(base),
		PriceID: "fixture-price", ValidUntil: time.Now().Add(time.Hour),
		Policy: aicapability.SharedPlatformSendPolicy{
			Account: nativeTitleFixturePayer, Window: time.Hour, ActualLimitMicropoints: 1_000_000, MaxInFlight: 1,
		},
	}
	approve := func(approval qualification.BailianAcquisitionTitleApproval) {
		key := uuid.NewString()
		revision, err := routeStore.Publish(ctx, qualification.Command{
			Scope: scope, ActorID: "synthetic-platform-maintainer", Key: key, Fingerprint: key,
			Input:          qualification.Input{ExpectedRevision: expectedRevision},
			AuthorizeWrite: func(context.Context) error { return nil },
		}, func(qualification.CredentialReader, string) (qualification.Payload, error) {
			return qualification.Payload{BailianAcquisitionTitleApproval: &approval}, nil
		})
		require.NoError(t, err)
		if expectedRevision == qualification.NoRevision {
			app.agent.config.BailianAcquisitionTitle.Revision = revision.ID
		}
		expectedRevision = revision.ID
	}
	call := func(method, path, key, body string, expected int) []byte {
		t.Helper()
		status, raw, err := acquisitionHTTPRequest(server, method, path, org.ActorID, org.OrganizationID, key, body)
		require.NoError(t, err)
		require.Equal(t, expected, status, string(raw))
		return raw
	}
	create := workbenchCreateFixtureBody(t, server, org.ActorID, org.OrganizationID, aiworkbench.ScopeSelection{Kind: "general"}, false)
	var opened struct{ Conversation aiworkbench.Conversation }
	require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), create, 200), &opened))
	chatPath := workbenchChatBase + "/" + opened.Conversation.ID
	body, err := json.Marshal(workbenchMessageBody{
		Content:       "Write an English title using the saved facts. Keep the original product name.",
		BudgetVersion: aicapability.AuthorizedTextBudgetVersion,
		TaskSelection: &aiworkbench.TaskSelection{
			Subject:    aiworkbench.Subject{Kind: binding.ContextKind, ID: binding.ContextID, CatalogVersion: binding.CatalogVersion, PublicationID: binding.PublicationID},
			Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true},
		},
	})
	require.NoError(t, err)
	initial := snapshotOwnedChannelPointLedger(t, db)
	key := uuid.NewString()
	if strings.HasSuffix(t.Name(), "/wrong-purpose") {
		approval.Operation = aicapability.OperationAIWorkbenchStoreRoute
		approve(approval)
		call("POST", chatPath+"/messages", key, string(body), 503)
		_, err := app.store.GetCommand(ctx, org, key)
		require.ErrorIs(t, err, aiworkbench.ErrNotFound)
		require.Zero(t, calls.Load())
		require.Zero(t, plannerCalls.Load())
		require.Equal(t, initial, snapshotOwnedChannelPointLedger(t, db))
		return
	}
	approve(approval)
	route, err := app.agent.titleRoutes.Resolve(ctx, aicapability.TextInputIdentity{OrganizationID: org.OrganizationID, Operation: aicapability.OperationProductContentDecision})
	require.NoError(t, err)
	require.Equal(t, (aicapability.TextPurposeSpendLimits{}), route.TextPurposeSpendLimits)
	connections, err := channels.Management.RegisteredConnections(ctx, credential.PlatformOwner)
	require.NoError(t, err)
	require.Len(t, connections, 1)
	require.Equal(t, approval.Policy.Account, connections[0].Account)
	_, err = channels.QualifyBailianAcquisitionTitle(ctx, *app.agent.config.BailianAcquisitionTitle, org.OrganizationID, approval.Profile)
	require.NoError(t, err)
	require.NotNil(t, app.agent.nativeWorkbenchTitle)
	require.Contains(t, string(call("GET", chatPath, "", "", 200)), `"nativeAcquisitionTitleAvailable":true`)
	var planned struct {
		ProposalID string
		Proposal   workbenchProposalCard
	}
	require.NoError(t, json.Unmarshal(call("POST", chatPath+"/messages", key, string(body), 200), &planned))
	require.True(t, planned.Proposal.ExecutionAuthorized)
	require.Empty(t, planned.Proposal.MaximumMicropoints)
	require.Zero(t, planned.Proposal.MaximumCostMicros)
	cmd, err := app.store.GetCommand(ctx, org, key)
	require.NoError(t, err)
	require.True(t, cmd.DirectContentAccepted())
	require.Zero(t, calls.Load())
	require.Equal(t, initial, snapshotOwnedChannelPointLedger(t, db))
	confirmPath := chatPath + "/proposals/" + planned.ProposalID + "/confirm"
	confirmation := uuid.NewString()
	beforePrepare := strings.HasSuffix(t.Name(), "/reactivated-before-prepare")
	readOnly := strings.HasSuffix(t.Name(), "/read-only-after-claim")
	withdrawn := strings.HasSuffix(t.Name(), "/withdrawn-after-claim")
	var claimObserved, changed atomic.Bool
	if beforePrepare || readOnly || withdrawn || strings.HasSuffix(t.Name(), "/reactivated-after-claim") {
		proposal, err := app.store.GetProposal(ctx, org, planned.ProposalID)
		require.NoError(t, err)
		identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
		require.True(t, ok)
		// The route is read after the proposal's initial configuration check,
		// and again after the payer claim, before handing off to the transport.
		reader.beforeRead = func(gate context.Context) error {
			if changed.Load() && !withdrawn {
				return nil
			}
			if !beforePrepare {
				var claims int64
				if err := db.WithContext(gate).Table("ai_invocations").Where("shared_dispatch_account=?", nativeTitleFixturePayer).Count(&claims).Error; err != nil || claims == 0 {
					return err
				}
				claimObserved.Store(true)
			}
			if readOnly {
				revision, err := strconv.ParseUint(proposal.ObservedModeRevision, 10, 64)
				if err != nil {
					return err
				}
				_, err = app.agent.configuration.ExecuteMode(gate, agentconfig.ModeCommand{
					Identity: agent.ExecutionIdentity{OrganizationID: org.OrganizationID, ActorID: org.ActorID, MemberID: identity.EffectiveMemberID},
					Subject:  app.agent.modeSubject(), Key: uuid.NewString(), ExpectedRevision: revision, Mode: agent.ModeReadOnly,
				})
				if err != nil {
					return err
				}
			} else if !withdrawn {
				if err := reactivateAgent(gate, app.agent, agent.Scope{OrganizationID: org.OrganizationID, ActorID: org.ActorID}, proposal.ObservedAgentRevision); err != nil {
					return err
				}
			}
			if err := gate.Err(); err != nil {
				return err
			}
			changed.Store(true)
			if withdrawn {
				return qualification.ErrNotFound
			}
			return nil
		}
		channels.Reader = reader
	}
	if beforePrepare {
		require.Contains(t, string(call("POST", confirmPath, confirmation, "", 409)), "PROPOSAL_STALE")
		require.True(t, changed.Load())
	} else if strings.HasSuffix(t.Name(), "/withdrawn") {
		approve(qualification.BailianAcquisitionTitleApproval{})
		var page struct{ Proposals []workbenchProposalCard }
		current := call("GET", chatPath, "", "", 200)
		require.NotContains(t, string(current), `"nativeAcquisitionTitleAvailable"`)
		require.NoError(t, json.Unmarshal(current, &page))
		require.Len(t, page.Proposals, 1)
		require.False(t, page.Proposals[0].ExecutionAuthorized)
		require.Equal(t, "TITLE_GENERATION_UNAVAILABLE", page.Proposals[0].ModeUnavailableReason)
		call("POST", confirmPath, confirmation, "", 503)
	}
	if beforePrepare || strings.HasSuffix(t.Name(), "/withdrawn") {
		_, found, err := app.store.LookupTask(ctx, org, opened.Conversation.ID, planned.ProposalID, confirmation)
		require.NoError(t, err)
		require.False(t, found)
		require.Zero(t, calls.Load())
		require.Zero(t, plannerCalls.Load())
		require.Equal(t, initial, snapshotOwnedChannelPointLedger(t, db))
		return
	}
	var confirmed struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(call("POST", confirmPath, confirmation, "", 200), &confirmed))
	if reader.beforeRead != nil {
		require.True(t, claimObserved.Load(), "payer claim not observed: task=%s/%s/%s, SDK calls=%d",
			confirmed.Task.State, confirmed.Task.AgentPhase, confirmed.Task.Reason, calls.Load())
		require.True(t, changed.Load(), "observed payer claim but failed to change the grant")
		require.NotEmpty(t, confirmed.Task.ID)
		require.False(t, confirmed.Task.CanReview)
		require.Zero(t, calls.Load())
		require.Zero(t, plannerCalls.Load())
		var afterReject map[string]string
		if withdrawn {
			afterReject = requireNativeClaimRejected(t, db, org.OrganizationID, initial)
		} else {
			// The mode or agent revision is checked again after reservation.
			afterReject = requireTitleHoldReleased(t, db, org.OrganizationID, initial)
		}
		require.Contains(t, string(call("POST", confirmPath, confirmation, "", 200)), confirmed.Task.ID)
		require.Zero(t, calls.Load())
		require.Equal(t, afterReject, snapshotOwnedChannelPointLedger(t, db))
		var claims []struct {
			Outcome     aicapability.InvocationOutcome
			ErrorCode   string
			UsageKnown  bool
			TotalTokens int
		}
		require.NoError(t, db.Table("ai_invocations").Select("outcome, error_code, usage_known, total_tokens").
			Where("shared_dispatch_account = ?", nativeTitleFixturePayer).Scan(&claims).Error)
		require.Len(t, claims, 1, "same-key replay must not claim another invocation")
		require.Equal(t, aicapability.InvocationFailed, claims[0].Outcome)
		require.Equal(t, "rejected_before_dispatch", claims[0].ErrorCode)
		require.True(t, claims[0].UsageKnown)
		require.Zero(t, claims[0].TotalTokens)
		return
	}
	require.True(t, confirmed.Task.CanReview, confirmed.Task.Reason)
	require.EqualValues(t, 1, calls.Load())
	require.Zero(t, plannerCalls.Load())
	requireNativePointLedger(t, db, org.OrganizationID, 1, "")
	var consumed int64
	require.NoError(t, db.Raw("SELECT consumed FROM saas_organization_resource_buckets WHERE organization_id = ? AND resource_type = 'ai_point'", org.OrganizationID).
		Scan(&consumed).Error)
	require.EqualValues(t, 50_000, consumed)
	after := snapshotOwnedChannelPointLedger(t, db)
	approve(qualification.BailianAcquisitionTitleApproval{})
	require.Contains(t, string(call("POST", confirmPath, confirmation, "", 200)), confirmed.Task.ID)
	taskPath := workbenchTaskBase + "/" + confirmed.Task.ID
	var reopened struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(call("GET", taskPath, "", "", 200), &reopened))
	require.True(t, reopened.Task.CanReview)
	require.Len(t, reopened.Task.UsageReceipts, 1)
	require.EqualValues(t, 30, reopened.Task.UsageReceipts[0].Tokens)
	require.True(t, reopened.Task.UsageReceipts[0].UsageKnown)
	require.True(t, reopened.Task.UsageReceipts[0].SettlementConfirmed)
	var submitted struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(call("POST", taskPath+"/review", uuid.NewString(), "", 200), &submitted))
	reviewPath := titleBasePath + "/" + submitted.Task.ReviewID
	candidate := titleCall(t, server, "GET", reviewPath, org.ActorID, org.OrganizationID, "", "", 200)
	require.Equal(t, "pending", candidate.State)
	require.Nil(t, candidate.Receipt)
	require.NotNil(t, candidate.Content)
	require.Len(t, candidate.Content.After, 1)
	require.Equal(t, "title", candidate.Content.After[0].Field)
	require.Equal(t, "Synthetic Product B", candidate.Content.After[0].Value)
	titleApply(t, server, candidate, uuid.NewString(), 409)
	accepted := titleDecision(t, server, candidate, "accept", org.ActorID, "", 200)
	applied := titleApply(t, server, accepted, uuid.NewString(), 200)
	require.NotNil(t, applied.Receipt)
	oldVersion, err := strconv.ParseUint(binding.CatalogVersion, 10, 64)
	require.NoError(t, err)
	require.Greater(t, applied.Receipt.ProductVersion, oldVersion)
	reviewed := titleCall(t, server, "GET", reviewPath, org.ActorID, org.OrganizationID, "", "", 200)
	require.Equal(t, applied.Receipt, reviewed.Receipt)
	require.EqualValues(t, 1, calls.Load())
	require.Equal(t, after, snapshotOwnedChannelPointLedger(t, db))
}

func reactivateAgent(ctx context.Context, app *productAgentApplication, scope agent.Scope, revision string) error {
	for _, op := range []string{"disable", "enable"} {
		expected, err := strconv.ParseUint(revision, 10, 64)
		if err != nil {
			return err
		}
		receipt, err := app.configuration.Execute(ctx, agentconfig.Command{
			Scope: scope, Key: uuid.NewString(), AgentID: app.definition.ID, Operation: op, Expected: expected,
		})
		if err != nil {
			return err
		}
		revision = receipt.Revision
	}
	return nil
}

type acquisitionTitleFixtureReader struct {
	beforeRead func(context.Context) error
	title      qualification.CurrentReader
	original   qualification.CurrentReader
}

func (r acquisitionTitleFixtureReader) Current(ctx context.Context, scope qualification.Scope) (qualification.Revision, error) {
	if scope == qualification.BailianAcquisitionTitleScope() {
		if r.beforeRead != nil {
			if err := r.beforeRead(ctx); err != nil {
				return qualification.Revision{}, err
			}
		}
		return r.title.Current(ctx, scope)
	}
	return r.original.Current(ctx, scope)
}

func isAcquisitionTitleRetirementFixture(t *testing.T) bool {
	return strings.HasPrefix(t.Name(), formalAcquisitionTitleFixture) && strings.HasSuffix(t.Name(), "/legacy-confirmation")
}

func checkPendingLegacyAcquisitionTitleAtNativeCutover(t *testing.T, ctx context.Context, db *gorm.DB, app *aiWorkbenchApplication, server *httptest.Server,
	acquisitionID string, calls, plannerCalls *atomic.Int32,
) {
	t.Helper()
	owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
	identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	require.True(t, ok)
	binding, err := app.agent.currentAcquisitionBinding(ctx, identity, acquisitionID, "product")
	require.NoError(t, err)
	require.Nil(t, app.agent.config.nativeTitle)
	request := func(method, path, key, body string) (int, []byte) {
		t.Helper()
		status, raw, e := acquisitionHTTPRequest(server, method, path, owner.ActorID, owner.OrganizationID, key, body)
		require.NoError(t, e)
		return status, raw
	}
	type proposalResponse struct {
		ProposalID string
		Proposal   workbenchProposalCard
	}
	message, err := json.Marshal(workbenchMessageBody{
		Content: directContentFixtureMessage, BudgetVersion: aicapability.AuthorizedTextBudgetVersion,
		TaskSelection: &aiworkbench.TaskSelection{
			Subject:    aiworkbench.Subject{Kind: binding.ContextKind, ID: binding.ContextID, CatalogVersion: binding.CatalogVersion, PublicationID: binding.PublicationID},
			Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true},
		},
	})
	require.NoError(t, err)
	newChat := func() string {
		t.Helper()
		create := workbenchCreateFixtureBody(t, server, owner.ActorID, owner.OrganizationID, aiworkbench.ScopeSelection{Kind: "general"}, false)
		status, raw := request("POST", workbenchChatBase, uuid.NewString(), create)
		require.Equal(t, 200, status, string(raw))
		var made struct{ Conversation aiworkbench.Conversation }
		require.NoError(t, json.Unmarshal(raw, &made))
		return made.Conversation.ID
	}
	newLegacyProposal := func() (string, proposalResponse) {
		t.Helper()
		id := newChat()
		path := workbenchChatBase + "/" + id
		key := uuid.NewString()
		status, raw := request("POST", path+"/messages", key, string(message))
		require.Equal(t, 200, status, string(raw))
		var plan proposalResponse
		require.NoError(t, json.Unmarshal(raw, &plan))
		require.NotEmpty(t, plan.ProposalID, "planner calls=%d body=%s", plannerCalls.Load(), raw)
		command, err := app.store.GetCommand(ctx, owner, key)
		require.NoError(t, err)
		require.NotEmpty(t, command.PlannerInvocationID)
		saved, err := app.store.GetProposal(ctx, owner, plan.ProposalID)
		require.NoError(t, err)
		require.False(t, saved.UsesNativeContentExecution())
		return id, plan
	}

	oldChat, oldProposal := newLegacyProposal()
	oldKey := uuid.NewString()
	oldPath := workbenchChatBase + "/" + oldChat + "/proposals/" + oldProposal.ProposalID + "/confirm"
	status, raw := request("POST", oldPath, oldKey, "")
	require.Equal(t, 200, status, string(raw))
	var original struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(raw, &original))
	require.NotEmpty(t, original.Task.ID)

	pendingChat, pendingProposal := newLegacyProposal()
	pendingKey := uuid.NewString()
	pendingPath := workbenchChatBase + "/" + pendingChat + "/proposals/" + pendingProposal.ProposalID + "/confirm"
	unsentChat, unsentKey := newChat(), uuid.NewString()
	var oldMessage workbenchMessageBody
	require.NoError(t, json.Unmarshal(message, &oldMessage))
	input := oldMessage.input()
	prepare, err := app.plan.Admission(ctx, owner, unsentChat, input)
	require.NoError(t, err)
	// Persist the original T0 and stop before the planner, as after process loss.
	unsent, _, err := app.store.AppendUser(ctx, owner, unsentChat, unsentKey, input, prepare)
	require.NoError(t, err)
	require.Equal(t, aiworkbench.PlanningReadyToDispatch, unsent.State)
	require.NotEmpty(t, unsent.PlannerInvocationID)
	initialCalls, initialPlannerCalls := calls.Load(), plannerCalls.Load()
	initialLedger := snapshotOwnedChannelPointLedger(t, db)
	// Only a test stand-in for a deliberate selection. This exposes no operator
	// configuration and leaves the runtime and payer unavailable.
	app.agent.config.BailianAcquisitionTitle = formalAcquisitionTitleFixtureBinding()
	defer func() { app.agent.config.BailianAcquisitionTitle = nil }()

	status, raw = request("POST", oldPath, oldKey, "")
	require.Equal(t, 200, status, string(raw))
	require.Contains(t, string(raw), original.Task.ID)
	require.Equal(t, initialCalls, calls.Load())
	require.Equal(t, initialPlannerCalls, plannerCalls.Load())
	require.Equal(t, initialLedger, snapshotOwnedChannelPointLedger(t, db))

	status, raw = request("POST", workbenchChatBase+"/"+unsentChat+"/messages", unsentKey, string(message))
	require.Equal(t, 200, status, string(raw))
	require.Contains(t, string(raw), unsent.UserMessageID)
	require.Contains(t, string(raw), string(aiworkbench.PlanningFailedBeforeDispatch))
	var invocationCount int64
	require.NoError(t, db.Table("ai_invocations").Where("invocation_id=?", unsent.PlannerInvocationID).Count(&invocationCount).Error)
	require.Zero(t, invocationCount)
	require.Equal(t, initialCalls, calls.Load())
	require.Equal(t, initialPlannerCalls, plannerCalls.Load())
	require.Equal(t, initialLedger, snapshotOwnedChannelPointLedger(t, db))

	status, raw = request("POST", pendingPath, pendingKey, "")
	_, found, err := app.store.LookupTask(ctx, owner, pendingChat, pendingProposal.ProposalID, pendingKey)
	require.NoError(t, err)
	t.Logf("old confirmation after selection: status=%d task_created=%t sdk_delta=%d ledger_unchanged=%t", status, found, calls.Load()-initialCalls,
		maps.Equal(initialLedger, snapshotOwnedChannelPointLedger(t, db)))
	require.True(t, status == 409 || status == 503, "pending legacy proposal accepted: status=%d body=%s", status, raw)
	require.False(t, found)
	require.Equal(t, initialCalls, calls.Load())
	require.Equal(t, initialPlannerCalls, plannerCalls.Load())
	require.Equal(t, initialLedger, snapshotOwnedChannelPointLedger(t, db))
}

func requireTitleHoldReleased(t *testing.T, db *gorm.DB, org string, before map[string]string) map[string]string {
	t.Helper()
	after := snapshotOrganizationResourceLedger(t, db, org)
	const prefix = "saas_organization_resource_"
	require.Equal(t, before["saas_member_ai_point_limits"], after["saas_member_ai_point_limits"])
	// No other activity is present in this isolated tenant. Only the
	// bucket timestamp may change. A refund can create zero debt and month rows.
	balances := func(s string) []map[string]any {
		var rows []map[string]any
		require.NoError(t, json.Unmarshal([]byte(s), &rows))
		for _, row := range rows {
			delete(row, "updated_at")
		}
		return rows
	}
	require.Equal(t, balances(before[prefix+"buckets"]), balances(after[prefix+"buckets"]))
	require.Empty(t, balances(before[prefix+"debts"]))
	debt := balances(after[prefix+"debts"])
	require.Len(t, debt, 1)
	require.EqualValues(t, 0, debt[0]["amount"])
	for _, row := range balances(after["saas_member_ai_point_months"]) {
		require.EqualValues(t, 0, row["consumed"])
		require.EqualValues(t, 0, row["reserved"])
	}
	for name, count := range map[string]int{"reservations": 1, "operations": 2, "events": 2, "audit_logs": 2} {
		prior := balances(before[prefix+name])
		current := balances(after[prefix+name])
		require.Len(t, current, len(prior)+count, name)
		require.Subset(t, current, prior, name)
	}
	var events []struct {
		Reason                                                 string
		Quantity, AvailableDelta, ReservedDelta, ConsumedDelta int64
	}
	require.NoError(t, db.Raw(`SELECT e.reason, r.quantity, e.available_delta, e.reserved_delta, e.consumed_delta
		FROM saas_organization_resource_reservations r
		JOIN saas_organization_resource_events e USING (organization_id,reservation_id)
		WHERE r.organization_id=? AND r.state='released' AND r.quantity>0
		AND e.operation_id IN (r.operation_id, r.settlement_operation_id)`, org).Scan(&events).Error)
	require.Len(t, events, 2)
	for _, event := range events {
		reserved := event.Quantity
		if event.Reason == "model_point_released" {
			reserved = -reserved
		} else {
			require.Equal(t, "model_point_reserve", event.Reason)
		}
		require.Equal(t, reserved, event.ReservedDelta)
		require.Equal(t, -reserved, event.AvailableDelta)
		require.Zero(t, event.ConsumedDelta)
	}
	return after
}
