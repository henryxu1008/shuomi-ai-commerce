package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestNativeSellingPointsUsesWorkbenchAndDirectLedger(t *testing.T) {
	for _, count := range []string{"2", "5", "missing", "unknown", "duplicate", "empty", "wrong-count", "wrong-format", "revoked"} {
		t.Run(count, func(t *testing.T) {
			testProductAgentOwners(t, "own content chat qwen daily")
		})
	}
}

var nativeSellingPointsFixtureOutput = []string{
	"600 mL capacity.",
	"Stainless-steel construction.",
	"Manually operated flip lid.",
	"Cup body is 20 cm high.",
	"Weighs 320 g empty.",
}

func nativeTextTestSettings() *isolatedNativeContentConfig {
	return &isolatedNativeContentConfig{
		sendPolicy: func(context.Context, aicapability.TextInputIdentity) (aicapability.SharedPlatformSendPolicy, error) {
			return aicapability.SharedPlatformSendPolicy{
				Account: "native-content-text-fixture-payer", Window: time.Hour, ActualLimitMicropoints: 1_000_000, MaxInFlight: 1,
			}, nil
		},
	}
}

func nativeSellingPointsFixtureTransport(t *testing.T, calls *atomic.Int32) http.RoundTripper {
	t.Helper()
	return acquisitionHTTPTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "https", r.URL.Scheme)
		require.Contains(t, r.URL.Host, ".cn-beijing.maas.aliyuncs.com")
		require.Equal(t, "/compatible-mode/v1/responses", r.URL.Path)
		var wire map[string]json.RawMessage
		require.NoError(t, json.NewDecoder(r.Body).Decode(&wire))
		require.JSONEq(t, `"qwen4-max"`, string(wire["model"]))
		require.JSONEq(t, `{"effort":"none"}`, string(wire["reasoning"]))
		require.JSONEq(t, `false`, string(wire["store"]))
		require.JSONEq(t, `false`, string(wire["background"]))
		require.NotContains(t, wire, "text")
		require.NotContains(t, wire, "tools")
		var rawInput string
		require.NoError(t, json.Unmarshal(wire["input"], &rawInput))
		var input struct {
			WorkContext struct {
				Requirements aiworkbench.ProductTaskContext `json:"requirements"`
				Language     string                         `json:"language"`
				Count        int                            `json:"count"`
			}
			Canonical canonicalinspect.Output
		}
		require.NoError(t, json.Unmarshal([]byte(rawInput), &input))
		require.Equal(t, "en-US", input.WorkContext.Language)
		resumed := strings.Contains(rawInput, afterApplyText)
		if resumed {
			require.Equal(t, []string{afterApplyText}, input.WorkContext.Requirements.UserRequirements)
			require.Equal(t, "Holds 600 mL.", input.Canonical.Snapshot.SellingPoints[0])
		} else if t.Name() == "TestNativeSellingPointsUsesWorkbenchAndDirectLedger/2" {
			require.Equal(t, []string{priorCopyRequest, "Write English selling points based on the saved tumbler facts. " + nextCopyRequest}, input.WorkContext.Requirements.UserRequirements)
		}
		require.Len(t, input.Canonical.Snapshot.Sources, 1)
		count := input.WorkContext.Count
		require.Equal(t, nativeSellingPointsFixtureCount(t.Name()), count)
		if resumed {
			require.EqualValues(t, 2, calls.Add(1))
		} else {
			require.EqualValues(t, 1, calls.Add(1))
		}
		answer, err := json.Marshal(nativeSellingPointsFixtureOutput[:count])
		if resumed && count == 2 {
			require.Contains(t, rawInput, `"sellingPointPosition":2`)
			answer = []byte(`["Ignored first","Made with stainless steel."]`)
		}
		require.NoError(t, err)
		usage := `,"usage":{"input_tokens":20,"output_tokens":10,"total_tokens":30}`
		switch t.Name()[strings.LastIndex(t.Name(), "/")+1:] {
		case "missing":
			answer = []byte(`{"missing":"What is the lid material?"}`)
		case "unknown":
			usage = ""
		case "duplicate":
			answer = []byte(`["600 mL capacity.","600 mL capacity."]`)
		case "empty":
			answer = []byte(`["600 mL capacity.",""]`)
		case "wrong-count":
			answer = []byte(`["600 mL capacity."]`)
		case "wrong-format":
			answer = []byte(`[600,20]`)
		}
		payload := fmt.Sprintf(`{"id":"native-selling-points-fixture","model":"qwen4-max","service_tier":"default","status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}]%s}`, string(answer), usage)
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}},
			Body: io.NopCloser(strings.NewReader(payload)), Request: r}, nil
	})
}

func nativeSellingPointsFixtureCount(name string) int {
	if strings.HasSuffix(name, "/5") {
		return 5
	}
	return 2
}

func checkNativeSellingPointsChat(t *testing.T, ctx context.Context, db *gorm.DB, grants *titleGrants, app *aiWorkbenchApplication,
	server *httptest.Server, binding agent.Binding, calls, planningCalls *atomic.Int32,
) {
	t.Helper()
	owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
	scenario := t.Name()[strings.LastIndex(t.Name(), "/")+1:]
	count := nativeSellingPointsFixtureCount(t.Name())
	route, err := app.agent.titleRoutes.Resolve(ctx, aicapability.TextInputIdentity{
		OrganizationID: owner.OrganizationID, Operation: aicapability.OperationProductContentDecision,
	})
	require.NoError(t, err)
	require.Equal(t, aicapability.TextPurposeSpendLimits{}, route.TextPurposeSpendLimits, "the isolated payer must have no additional purpose cap")
	require.Equal(t, "own_product", binding.ContextKind)
	call := func(method, path, key, body string) []byte {
		t.Helper()
		code, raw, err := acquisitionHTTPRequest(server, method, path, owner.ActorID, owner.OrganizationID, key, body)
		require.NoError(t, err)
		require.Equal(t, http.StatusOK, code, string(raw))
		return raw
	}
	baselineCalls, baselinePlans := calls.Load(), planningCalls.Load()
	baselineLedger := snapshotOwnedChannelPointLedger(t, db)
	create := workbenchCreateFixtureBody(t, server, owner.ActorID, owner.OrganizationID, aiworkbench.ScopeSelection{Kind: "general"}, false)
	var created struct{ Conversation aiworkbench.Conversation }
	require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), create), &created))
	chatPath := workbenchChatBase + "/" + created.Conversation.ID
	var page struct{ NativeSellingPointsAvailable bool }
	require.NoError(t, json.Unmarshal(call("GET", chatPath, "", ""), &page))
	require.True(t, page.NativeSellingPointsAvailable)
	message, err := json.Marshal(workbenchMessageBody{
		Content: "Write English selling points based on the saved tumbler facts.",
		TaskSelection: &aiworkbench.TaskSelection{
			Subject:    aiworkbench.Subject{Kind: binding.ContextKind, ID: binding.ContextID, CatalogVersion: binding.CatalogVersion, PublicationID: binding.PublicationID},
			Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true},
		},
		RequestedSellingPointsCount: &count,
		BudgetVersion:               aicapability.AuthorizedTextBudgetVersion,
	})
	require.NoError(t, err)
	if scenario == "5" {
		// Keep the originating task and its product history in a long conversation.
		for range 10 {
			call("POST", chatPath+"/messages", uuid.NewString(), string(message))
		}
	}
	if scenario == "2" {
		message = prepareRevisionFixture(t, message, func(body string) { call("POST", chatPath+"/messages", uuid.NewString(), body) })
	}
	messageKey := uuid.NewString()
	var plan struct {
		ProposalID string
		Proposal   workbenchProposalCard
	}
	require.NoError(t, json.Unmarshal(call("POST", chatPath+"/messages", messageKey, string(message)), &plan))
	require.NotEmpty(t, plan.ProposalID)
	require.Equal(t, baselineCalls, calls.Load())
	require.Equal(t, baselinePlans, planningCalls.Load())
	require.Equal(t, baselineLedger, snapshotOwnedChannelPointLedger(t, db))
	require.Empty(t, plan.Proposal.EstimatedMicropoints)
	require.Empty(t, plan.Proposal.MaximumMicropoints)
	require.Zero(t, plan.Proposal.MaximumCostMicros)
	require.True(t, plan.Proposal.ExecutionAuthorized, plan.Proposal.ModeUnavailableReason)
	require.Equal(t, count, plan.Proposal.SellingPointsCount)
	command, err := app.store.GetCommand(ctx, owner, messageKey)
	require.NoError(t, err)
	require.True(t, command.DirectContentAccepted())
	if scenario == "2" {
		require.EqualValues(t, 3, command.WorkScope.HistoryStartSequence)
		require.EqualValues(t, 5, command.SourceSequence)
	}
	proposal, err := app.store.GetProposal(ctx, owner, plan.ProposalID)
	require.NoError(t, err)
	require.True(t, proposal.UsesNativeSellingPointsExecution())
	require.Contains(t, string(call("GET", chatPath, "", "")), plan.ProposalID)

	if scenario == "2" {
		func() {
			// Losing payer readiness after startup must not take the same selected
			// field back through the previous pricing or planning path.
			selling := app.agent.config.nativeSellingPoints
			policy := selling.sendPolicy
			selling.sendPolicy = nil
			defer func() { selling.sendPolicy = policy }()
			var unavailable struct{ Conversation aiworkbench.Conversation }
			require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), create), &unavailable))
			key := uuid.NewString()
			code, raw, err := acquisitionHTTPRequest(server, "POST", workbenchChatBase+"/"+unavailable.Conversation.ID+"/messages",
				owner.ActorID, owner.OrganizationID, key, string(message))
			require.NoError(t, err)
			require.Equal(t, http.StatusServiceUnavailable, code, string(raw))
			require.Contains(t, string(raw), "DEPENDENCY_UNAVAILABLE")
			_, err = app.store.GetCommand(ctx, owner, key)
			require.ErrorIs(t, err, aiworkbench.ErrNotFound)
			require.Equal(t, baselineCalls, calls.Load())
			require.Equal(t, baselinePlans, planningCalls.Load())
			require.Equal(t, baselineLedger, snapshotOwnedChannelPointLedger(t, db))
		}()
	}

	confirmPath := chatPath + "/proposals/" + plan.ProposalID + "/confirm"
	confirmKey := uuid.NewString()
	if scenario == "revoked" {
		grants.revoked.Store(true)
		code, raw, err := acquisitionHTTPRequest(server, "POST", confirmPath, owner.ActorID, owner.OrganizationID, confirmKey, "")
		grants.revoked.Store(false)
		require.NoError(t, err)
		require.Equal(t, http.StatusForbidden, code, string(raw))
		_, found, err := app.store.LookupTask(ctx, owner, created.Conversation.ID, plan.ProposalID, confirmKey)
		require.NoError(t, err)
		require.False(t, found)
		require.Equal(t, baselineCalls, calls.Load())
		require.Equal(t, baselinePlans, planningCalls.Load())
		require.Equal(t, baselineLedger, snapshotOwnedChannelPointLedger(t, db))
		return
	}
	var confirmed struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(call("POST", confirmPath, confirmKey, ""), &confirmed))
	require.NotEmpty(t, confirmed.Task.ID)
	taskPath := workbenchTaskBase + "/" + confirmed.Task.ID
	var current struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(call("GET", taskPath, "", ""), &current))
	require.Equal(t, baselineCalls+1, calls.Load(), "task state=%s phase=%s reason=%s", current.Task.State, current.Task.AgentPhase, current.Task.Reason)
	require.Equal(t, baselinePlans, planningCalls.Load())
	require.Len(t, current.Task.UsageReceipts, 1)
	stored, err := app.store.GetTask(ctx, owner, current.Task.ID)
	require.NoError(t, err)
	var request agent.Request
	require.NoError(t, json.Unmarshal(stored.ExecutionRequest, &request))
	require.Equal(t, agent.RuntimeADKNativeContentV1, request.RuntimeVersion)
	require.Empty(t, request.BudgetVersion)
	require.Empty(t, request.EstimatedTextApproval)
	require.Equal(t, count, request.ContentSelection.SellingPointsCount)
	fact, err := app.agent.config.Ledger.ReadModelInvocation(ctx, owner.OrganizationID, current.Task.UsageReceipts[0].InvocationID)
	require.NoError(t, err)
	require.Equal(t, stored.ID, fact.BusinessTaskID)
	require.Equal(t, current.Task.AgentRunID, fact.AgentRunID)
	require.Equal(t, aicapability.InvocationDirectSettlementV1, fact.SettlementVersion)
	require.Equal(t, aicapability.TextEstimate{}, fact.TextEstimate)
	require.True(t, fact.ReserveBeforeSend)
	var holds int64
	require.NoError(t, db.Table("saas_model_text_risk_holds").Where("organization_id=?", owner.OrganizationID).Count(&holds).Error)
	require.Zero(t, holds)
	if scenario == "unknown" {
		require.Equal(t, "EXECUTION_OUTCOME_UNKNOWN", current.Task.Reason)
		require.False(t, current.Task.CanReview)
		require.False(t, current.Task.CanResume)
		require.Equal(t, aicapability.InvocationDispatched, fact.Outcome)
		requireNativePendingLedger(t, db, owner.OrganizationID, 0, fact.InvocationID, baselineLedger)
	} else {
		requireNativePointLedger(t, db, owner.OrganizationID, 1, "")
		require.EqualValues(t, 30, fact.TotalTokens)
		require.True(t, current.Task.UsageReceipts[0].SettlementConfirmed)
		require.NotEqual(t, baselineLedger, snapshotOwnedChannelPointLedger(t, db))
	}
	if scenario == "2" || scenario == "5" {
		require.True(t, current.Task.CanReview, "task state=%s phase=%s reason=%s", current.Task.State, current.Task.AgentPhase, current.Task.Reason)
		checkInlineReviewLinks(t, call("GET", chatPath, "", ""), proposal, current.Task.ID, "")
		if scenario == "5" {
			beforeAccessChecks := snapshotOwnedChannelPointLedger(t, db)
			// Caller and Workbench admission precede the conversation's product
			// recheck. A failed read must not produce an inaccessible Task.
			for _, tc := range []struct {
				at     *atomic.Int32
				status int
				code   string
			}{
				{&grants.failOnceAt, http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE"},
				{&grants.timeoutOnceAt, http.StatusGatewayTimeout, "DEADLINE_EXCEEDED"},
			} {
				tc.at.Store(grants.live.Load() + 3)
				status, raw, err := acquisitionHTTPRequest(server, "GET", taskPath, owner.ActorID, owner.OrganizationID, "", "")
				require.NoError(t, err)
				require.Zero(t, tc.at.Load())
				require.Equal(t, tc.status, status, string(raw))
				require.JSONEq(t, `{"code":"`+tc.code+`"}`, string(raw))
			}
			// After claiming the review key, both the current member and the
			// binding must be verified again before reaching the Review owner.
			for _, at := range []int32{5, 6} {
				key := uuid.NewString()
				grants.timeoutOnceAt.Store(grants.live.Load() + at)
				status, raw, err := acquisitionHTTPRequest(server, "POST", taskPath+"/review", owner.ActorID, owner.OrganizationID, key, "")
				require.NoError(t, err)
				require.Zero(t, grants.timeoutOnceAt.Load())
				require.Equal(t, http.StatusGatewayTimeout, status, string(raw))
				require.JSONEq(t, `{"code":"DEADLINE_EXCEEDED"}`, string(raw))
				receipt, found, err := app.store.ReadReviewReceipt(ctx, owner, aiworkbench.TaskActionInput{TaskID: stored.ID, Key: key, Action: aiworkbench.TaskActionReview})
				require.NoError(t, err)
				require.True(t, found)
				require.Equal(t, aiworkbench.TaskActionFailed, receipt.State)
				require.Equal(t, "DEPENDENCY_UNAVAILABLE", receipt.ErrorCode)
			}
			require.Equal(t, beforeAccessChecks, snapshotOwnedChannelPointLedger(t, db))
			require.Equal(t, baselineCalls+1, calls.Load())
			require.Equal(t, baselinePlans, planningCalls.Load())
		}
		var submitted struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(call("POST", taskPath+"/review", uuid.NewString(), ""), &submitted))
		checkInlineReviewLinks(t, call("GET", chatPath, "", ""), proposal, current.Task.ID, submitted.Task.ReviewID)
		reviewPath := titleBasePath + "/" + submitted.Task.ReviewID
		pending := titleCall(t, server, "GET", reviewPath, owner.ActorID, owner.OrganizationID, "", "", 200)
		require.Equal(t, "pending", pending.State)
		require.Nil(t, pending.Receipt)
		require.NotNil(t, pending.Content)
		require.Len(t, pending.Content.After, 1)
		require.Equal(t, "selling_points", pending.Content.After[0].Field)
		var points []string
		require.NoError(t, json.Unmarshal([]byte(pending.Content.After[0].Value), &points))
		require.Equal(t, nativeSellingPointsFixtureOutput[:count], points)
		require.Len(t, pending.Evidence, 1)
		titleApply(t, server, pending, uuid.NewString(), 409)
		points[0] = "Holds 600 mL."
		updated, err := json.Marshal(points)
		require.NoError(t, err)
		edit, err := json.Marshal(review.DecisionInput{Action: "edit", ExpectedRevision: pending.Revision,
			Content: []review.ContentValue{{Field: "selling_points", Value: string(updated)}}})
		require.NoError(t, err)
		editKey := uuid.NewString()
		beforeReview := snapshotOwnedChannelPointLedger(t, db)
		// After caller and source checks, re-read product history and the executor's membership.
		const historyRead, executorRead = 3, 4
		if scenario == "5" {
			for _, at := range []int32{historyRead, executorRead} {
				grants.failAt.Store(grants.live.Load() + at)
				status, raw, err := titleRequest(server, "POST", reviewPath+"/decisions", owner.ActorID, owner.OrganizationID, editKey, string(edit))
				grants.failAt.Store(0)
				require.NoError(t, err)
				require.Equal(t, http.StatusServiceUnavailable, status, string(raw))
				require.NotContains(t, string(raw), points[0])
				var operations int64
				require.NoError(t, db.Table("product_title_operations").Where("operation_key=?", editKey).Count(&operations).Error)
				require.Zero(t, operations)
				require.Equal(t, pending, titleCall(t, server, "GET", reviewPath, owner.ActorID, owner.OrganizationID, "", "", 200))
			}
			grants.failOnceAt.Store(grants.live.Load() + historyRead)
		}
		edited := titleCall(t, server, "POST", reviewPath+"/decisions", owner.ActorID, owner.OrganizationID, editKey, string(edit), 200)
		if scenario == "5" {
			require.Zero(t, grants.failOnceAt.Load())
			require.Equal(t, edited, titleCall(t, server, "POST", reviewPath+"/decisions", owner.ActorID, owner.OrganizationID, editKey, string(edit), 200))
			grants.failOnceAt.Store(grants.live.Load() + executorRead)
		}
		accepted := titleDecision(t, server, edited, "accept", owner.ActorID, "", 200)
		if scenario == "5" {
			require.Zero(t, grants.failOnceAt.Load())
			grants.failOnceAt.Store(grants.live.Load() + executorRead)
		}
		apply := titleApply(t, server, accepted, uuid.NewString(), 200)
		require.Zero(t, grants.failOnceAt.Load())
		require.Equal(t, beforeReview, snapshotOwnedChannelPointLedger(t, db))
		require.Equal(t, baselineCalls+1, calls.Load())
		require.NotNil(t, apply.Receipt)
		oldVersion, err := strconv.ParseUint(binding.CatalogVersion, 10, 64)
		require.NoError(t, err)
		require.Greater(t, apply.Receipt.ProductVersion, oldVersion)
		reopened := titleCall(t, server, "GET", reviewPath, owner.ActorID, owner.OrganizationID, "", "", 200)
		require.Equal(t, apply.Receipt, reopened.Receipt)
		require.Equal(t, string(updated), reopened.Content.After[0].Value)
	} else {
		require.False(t, current.Task.CanReview)
		require.Empty(t, current.Task.ReviewID)
		if scenario != "unknown" && scenario != "missing" {
			require.Equal(t, aicapability.InvocationUsageObservedFailed, fact.Outcome)
		}
	}
	settled := snapshotOwnedChannelPointLedger(t, db)
	if scenario == "missing" {
		require.False(t, current.Task.CanResume)
		require.Equal(t, "CONTENT_EVIDENCE_MISSING", current.Task.Reason)
		require.NotEmpty(t, current.Task.MissingContentEvidence)
		payload, err := json.Marshal(map[string]string{"revision": current.Task.AgentRevision, "feedback": "Generate anyway."})
		require.NoError(t, err)
		code, raw, err := acquisitionHTTPRequest(server, "POST", taskPath+"/resume",
			owner.ActorID, owner.OrganizationID, uuid.NewString(), string(payload))
		require.NoError(t, err)
		require.Equal(t, http.StatusServiceUnavailable, code, string(raw))
	}
	require.Contains(t, string(call("POST", confirmPath, confirmKey, "")), stored.ID)
	require.Equal(t, baselineCalls+1, calls.Load())
	require.Equal(t, settled, snapshotOwnedChannelPointLedger(t, db))
	if scenario == "2" || scenario == "5" {
		var original workbenchMessageBody
		require.NoError(t, json.Unmarshal(message, &original))
		exerciseAppliedCopy(t, server, owner, chatPath, taskPath, *original.TaskSelection, "native", count, grants)
		require.Equal(t, baselineCalls+2, calls.Load())
		require.Equal(t, baselinePlans, planningCalls.Load())
	}
}
