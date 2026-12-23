package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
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
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	ph "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter/httpapi"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/contentagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const (
	priorCopyRequest = "Use an understated tone. First draft for this selection."
	otherCopyRequest = "Keep the other selection playful."
	nextCopyRequest  = "Keep that tone and shorten each sentence."
)

// Prepare only. Distinct quantities or languages must not contribute any previous text.
func prepareRevisionFixture(t *testing.T, body []byte, send func(string)) []byte {
	t.Helper()
	var input workbenchMessageBody
	require.NoError(t, json.Unmarshal(body, &input))
	input.BudgetVersion = aicapability.AuthorizedTextBudgetVersion
	input.StoreChoice = &aiworkbench.StoreChoiceInput{Kind: "none"}
	encode := func(text string, count int) []byte {
		msg := input
		msg.Content = text
		if count > 0 {
			msg.RequestedSellingPointsCount = &count
		}
		raw, err := json.Marshal(msg)
		require.NoError(t, err)
		return raw
	}
	count := 0
	if input.RequestedSellingPointsCount != nil {
		count = *input.RequestedSellingPointsCount
		send(string(encode(otherCopyRequest, count+1)))
	} else {
		language := input.TaskSelection.Parameters.TargetLanguage
		input.TaskSelection.Parameters.TargetLanguage = "de-DE"
		send(string(encode(otherCopyRequest, 0)))
		input.TaskSelection.Parameters.TargetLanguage = language
	}
	send(string(encode(priorCopyRequest, count)))
	return encode(input.Content+" "+nextCopyRequest, count)
}

func TestUnifiedSavedProductContentHTTPBoundedVerification(t *testing.T) {
	for _, name := range []string{"one-shot", "one-shot-unknown", "one-shot-drift", "one-shot-copy-script", "one-shot-copy-evidence", "one-shot-copy-missing", "one-shot-copy-reviewed"} {
		t.Run(name, func(t *testing.T) {
			testProductAgentOwners(t, "unified adk own content chat qwen daily estimated budget")
		})
	}
}

const combinedOnlyFixture = "TestUnifiedSavedProductContentHTTP/fixed/japanese"

var directContentFixtureCases = []string{"0", "1", "2", "5", "japanese", "german", "pair", "description"}

func TestUnifiedSavedProductContentHTTPConfirmedEvidence(t *testing.T) {
	for _, name := range []string{"retired-quote-history", "normal-confirmed-evidence", "normal-confirmed-v9", "normal-confirmed-v9-duplicate", "normal-confirmed-v9-unknown", "normal-confirmed-v9-lost", "normal-confirmed-v9-lost-unknown", "normal-confirmed-v9-controlled", "normal-confirmed-v9-controlled-unknown", "normal-confirmed-v9-controlled-duplicate", "normal-confirmed-v9-controlled-revoked"} {
		t.Run(name, func(t *testing.T) {
			testProductAgentOwners(t, "unified adk own content chat qwen daily estimated budget")
		})
	}
}

func checkInlineReviewLinks(t *testing.T, raw []byte, proposal aiworkbench.ExecutionProposal, taskID, reviewID string) {
	t.Helper()
	var page struct {
		ContentSubmissionLinks []chatContentReviewLink
		ContentReviewLinks     []chatContentReviewLink
	}
	require.NoError(t, json.Unmarshal(raw, &page))
	var result struct {
		ContentSubmissionLinks, ContentReviewLinks []struct {
			Summary struct {
				Parameters                                         reviewproposal.ContentSelection
				State                                              aiworkbench.TaskState
				ReviewState, Title, Description, FirstSellingPoint string
				SellingPointsCount                                 int
			}
		}
	}
	require.NoError(t, json.Unmarshal(raw, &result))
	items := append(result.ContentSubmissionLinks, result.ContentReviewLinks...)
	require.Len(t, items, 1)
	item := items[0].Summary
	require.Equal(t, proposal.ContentSelection.WithoutExecutionConstraints(), item.Parameters)
	if reviewID == "" {
		require.Equal(t, aiworkbench.TaskWaitingConfirmation, item.State)
		require.Empty(t, item.ReviewState+item.Description+item.FirstSellingPoint+item.Title)
		require.Zero(t, item.SellingPointsCount)
		require.Empty(t, page.ContentReviewLinks)
		require.Equal(t, []chatContentReviewLink{{AssistantMessageID: proposal.AssistantMessageID, ProposalID: proposal.ID, TaskID: taskID}}, page.ContentSubmissionLinks)
		return
	}
	require.NotEmpty(t, item.ReviewState)
	require.Equal(t, proposal.ContentSelection.Title, item.Title != "")
	require.Equal(t, proposal.ContentSelection.Description, item.Description != "")
	require.Equal(t, proposal.ContentSelection.SellingPoints, item.FirstSellingPoint != "")
	require.Equal(t, proposal.ContentSelection.SellingPointsCount, item.SellingPointsCount)
	require.Empty(t, page.ContentSubmissionLinks)
	require.Equal(t, []chatContentReviewLink{{AssistantMessageID: proposal.AssistantMessageID, ProposalID: proposal.ID, TaskID: taskID, ReviewID: reviewID}}, page.ContentReviewLinks)
}

func TestUnifiedSavedProductContentHTTP(t *testing.T) {
	t.Run("fixed", func(t *testing.T) {
		for _, name := range directContentFixtureCases {
			t.Run(name, func(t *testing.T) {
				testProductAgentOwners(t, "unified adk own content chat qwen daily dynamic budget")
			})
		}
	})
}

func TestUnifiedSavedProductContentHTTPLegacyQualification(t *testing.T) {
	t.Run("legacy", func(t *testing.T) {
		testProductAgentOwners(t, "own content chat qwen shared planning")
	})
}

func checkUnifiedSavedProductContentHTTP(t *testing.T, ctx context.Context, db *gorm.DB, app *aiWorkbenchApplication, server *httptest.Server,
	projectChat string, selected aiworkbench.TaskSelection, calls, planningCalls *atomic.Int32, titleListing *titleToShopifyFixture) {
	t.Helper()
	onlyCombined := t.Name() == combinedOnlyFixture
	testCase := t.Name()[strings.LastIndex(t.Name(), "/")+1:]
	if isDescriptionToShopifyFixture(t) {
		testCase = "description"
	}
	history := testCase == "history" || testCase == "history-apply"
	if history {
		testCase = "german"
	}
	if strings.HasPrefix(testCase, "normal-confirmed-v9") {
		checkConfirmedChatV9(t, ctx, db, app, server, projectChat, selected, calls, planningCalls)
		return
	}
	if testCase == "retired-quote-history" || testCase == "normal-confirmed-evidence" {
		checkNormalConfirmedEvidenceHTTP(t, ctx, db, app, server, projectChat, selected, calls, planningCalls, testCase == "retired-quote-history")
		return
	}
	var exact reviewproposal.ContentSelection
	switch testCase {
	case "one-shot", "one-shot-unknown", "one-shot-drift", "one-shot-copy-script", "one-shot-copy-evidence", "one-shot-copy-missing", "one-shot-copy-reviewed":
		exact = reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true, SellingPoints: true, SellingPointsCount: 5}
	case "legacy":
		exact = reviewproposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true, SellingPointsCount: 2}
	case "japanese":
		exact = reviewproposal.ContentSelection{TargetLanguage: "ja-JP", Title: true, SellingPoints: true, SellingPointsCount: 2}
	case "description":
		exact = reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}
	case "pair":
		exact = reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true, Description: true}
	case "german":
		exact = reviewproposal.ContentSelection{TargetLanguage: "de-DE", Title: true, Description: true, SellingPoints: true, SellingPointsCount: 3}
	default:
		number, err := strconv.Atoi(testCase)
		require.NoError(t, err)
		exact = reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: number == 0, SellingPoints: number != 0, SellingPointsCount: number}
	}
	count := exact.SellingPointsCount
	scope := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
	create := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
	code, raw, err := acquisitionHTTPRequest(server, "POST", workbenchChatBase, "admin", "B", uuid.NewString(), create)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, code, string(raw))
	var ordinary struct{ Conversation aiworkbench.Conversation }
	require.NoError(t, json.Unmarshal(raw, &ordinary))
	require.NotEmpty(t, ordinary.Conversation.ID)
	if strings.Contains(t.Name(), "/natural-goal/") {
		titleListing.goal = titleListing.startSyntheticGoal(t, app, server, ordinary.Conversation.ID, selected)
	}
	if strings.Contains(t.Name(), "/skip-all/natural-goal/") {
		before, planned := calls.Load(), planningCalls.Load()
		if strings.Contains(t.Name(), "/image-edit/") {
			titleListing.checkGoalMainImage(t, app, server, ordinary.Conversation.ID, selected.Subject.ID)
		} else if strings.Contains(t.Name(), "/direct-original/") {
			ledger := snapshotOwnedChannelPointLedger(t, db)
			titleListing.checkGoalDirectOriginal(t, app, server, ordinary.Conversation.ID, selected.Subject.ID)
			require.Equal(t, ledger, snapshotOwnedChannelPointLedger(t, db))
		} else {
			ledger := snapshotOwnedChannelPointLedger(t, db)
			titleListing.checkOptionalGoalDraft(t, server, ordinary.Conversation.ID, selected.Subject.ID)
			require.Equal(t, ledger, snapshotOwnedChannelPointLedger(t, db))
		}
		require.Equal(t, before, calls.Load())
		require.Equal(t, planned, planningCalls.Load())
		return
	}
	var unconfirmed priorUnconfirmedGap
	if isDescriptionToShopifyFixture(t) && strings.Contains(t.Name(), "/complete-gaps/") {
		checkGapReadMemberChange(t, app, server, selected.Subject.ID, ordinary.Conversation.ID)
		checkSlowGapOwnerAllowsOrdinaryMessage(t, app, server, selected)
		selected.Subject, unconfirmed = titleListing.completeSellingPointGap(t, server, ordinary.Conversation.ID, selected, db, calls, planningCalls)
	}
	if titleListing != nil && strings.Contains(t.Name(), "/two-variant-draft/") {
		corrected := titleListing.correctMissingVariantOption(t, server, selected.Subject.ID)
		selected.Subject.CatalogVersion = strconv.FormatUint(corrected.Source.Version, 10)
		selected.Subject.PublicationID = corrected.Source.PublicationID
	}

	selected.Parameters = exact.WithoutExecutionConstraints()
	message := workbenchMessageBody{Content: directContentFixtureMessage, TaskSelection: &selected, PrepareProductContent: count == 0}
	if isDescriptionToShopifyFixture(t) && strings.Contains(t.Name(), "/complete-gaps/") {
		message.CompleteMissing = true
	}
	if titleListing != nil && titleListing.goal != nil {
		message.CompleteMissing = true
		message.ListingGoalMessageID = titleListing.goal.id
	}
	if count != 0 {
		message.RequestedSellingPointsCount = &count
	}
	body, err := json.Marshal(message)
	require.NoError(t, err)

	var ordinaryRun agent.Record
	var ordinaryReviewID, ordinaryTaskID, ordinaryProposalID string
	routes := []struct{ name, conversation string }{{"ordinary", ordinary.Conversation.ID}, {"project", projectChat}}
	if strings.HasPrefix(testCase, "one-shot") {
		routes = routes[1:]
	}
	if titleListing != nil {
		routes = routes[:1]
	}
	for _, route := range routes {
		t.Run(route.name, func(t *testing.T) {
			path := workbenchChatBase + "/" + route.conversation
			get := func(method, path, key, body string, status int) []byte {
				t.Helper()
				code, raw, err := acquisitionHTTPRequest(server, method, path, "admin", "B", key, body)
				require.NoError(t, err)
				require.Equal(t, status, code, string(raw))
				return raw
			}
			var page struct{ DirectProductContentPurposes []string }
			require.NoError(t, json.Unmarshal(get("GET", path, "", "", http.StatusOK), &page))
			before, planningBefore := calls.Load(), planningCalls.Load()
			ledgerBefore := snapshotOwnedChannelPointLedger(t, db)
			messageKey := uuid.NewString()
			if testCase == "legacy" {
				base, err := app.agent.selectTitleProfile(ctx, scope.OrganizationID)
				require.NoError(t, err)
				legacy := agentconfig.ScopedContentProfileForPrompt(base, agentconfig.BailianProjectTwoShortSellingPointsPromptVersion)
				require.NoError(t, legacy.Validate())
				require.Equal(t, aicapability.BailianProjectTwoShortSellingPointsPolicy, legacy.AdapterPolicyVersion)
				require.Empty(t, page.DirectProductContentPurposes)
				get("POST", path+"/messages", messageKey, string(body), http.StatusServiceUnavailable)
				require.Equal(t, before, calls.Load())
				require.Equal(t, planningBefore, planningCalls.Load())
				require.Equal(t, ledgerBefore, snapshotOwnedChannelPointLedger(t, db))
				return
			}
			require.Contains(t, page.DirectProductContentPurposes, agentconfig.ContentPurpose(exact))
			if onlyCombined {
				require.Equal(t, []string{aicapability.ContentCombined}, page.DirectProductContentPurposes)
			} else if testCase == "japanese" {
				require.ElementsMatch(t, []string{aicapability.ContentTitle, aicapability.ContentDescription, aicapability.ContentSellingPoints, aicapability.ContentSEO, aicapability.ContentCombined}, page.DirectProductContentPurposes)
			}
			var plan struct {
				ProposalID string
				Proposal   workbenchProposalCard
			}
			requestBody := body
			revising := route.name == "ordinary" && (testCase == "pair" || testCase == "german" || testCase == "japanese" || testCase == "2")
			if revising {
				requestBody = prepareRevisionFixture(t, body, func(raw string) { get("POST", path+"/messages", uuid.NewString(), raw, http.StatusOK) })
			}
			received := get("POST", path+"/messages", messageKey, string(requestBody), http.StatusOK)
			require.NoError(t, json.Unmarshal(received, &plan))
			if unconfirmed.proposal != "" {
				// B never started and has now been superseded by A's new turn:
				// it cannot be confirmed and must not block B's next action.
				readGapWorkState(t, server, unconfirmed.subject, ordinary.Conversation.ID, "clear")
				get("POST", path+"/proposals/"+unconfirmed.proposal+"/confirm", uuid.NewString(), "", http.StatusConflict)
			}
			require.NotEmpty(t, plan.ProposalID)
			require.True(t, plan.Proposal.ExecutionAuthorized, plan.Proposal.ModeUnavailableReason)
			require.Equal(t, count, plan.Proposal.SellingPointsCount)
			require.Equal(t, before, calls.Load())
			require.Equal(t, planningBefore, planningCalls.Load())
			require.Equal(t, ledgerBefore, snapshotOwnedChannelPointLedger(t, db))
			require.JSONEq(t, string(received), string(get("POST", path+"/messages", messageKey, string(requestBody), http.StatusOK)))
			command, err := app.store.GetCommand(ctx, scope, messageKey)
			require.NoError(t, err)
			require.True(t, command.DirectContentAccepted())
			if revising {
				require.EqualValues(t, 3, command.WorkScope.HistoryStartSequence)
				require.EqualValues(t, 5, command.SourceSequence)
			}

			confirmPath, confirmKey := path+"/proposals/"+plan.ProposalID+"/confirm", uuid.NewString()
			type outcome struct {
				code int
				body []byte
				err  error
			}
			confirmations := make(chan outcome, 2)
			for range 2 {
				go func() {
					code, raw, err := acquisitionHTTPRequest(server, "POST", confirmPath, "admin", "B", confirmKey, "")
					confirmations <- outcome{code: code, body: raw, err: err}
				}()
			}
			var taskID string
			for range 2 {
				confirmed := <-confirmations
				require.NoError(t, confirmed.err)
				require.Equal(t, http.StatusOK, confirmed.code, string(confirmed.body))
				var reply struct{ Task workbenchTaskView }
				require.NoError(t, json.Unmarshal(confirmed.body, &reply))
				require.NotEmpty(t, reply.Task.ID)
				if taskID == "" {
					taskID = reply.Task.ID
				}
				require.Equal(t, taskID, reply.Task.ID)
			}
			stored, err := app.store.GetTask(ctx, scope, taskID)
			require.NoError(t, err)
			var request agent.Request
			require.NoError(t, json.Unmarshal(stored.ExecutionRequest, &request))
			require.True(t, request.ManualReviewOnly)
			run, found, err := app.agent.store.Lookup(ctx, agent.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, request.Binding, confirmKey)
			require.NoError(t, err)
			require.True(t, found)
			if route.name == "ordinary" {
				ordinaryRun = run
			}
			require.NotEmpty(t, request.RuntimeVersion)
			require.Equal(t, exact, request.ContentSelection)
			if strings.HasPrefix(testCase, "one-shot") {
				require.Equal(t, agent.StopInvalidOutput, run.State.StopReason)
				require.EqualValues(t, 1, command.SourceSequence)
				require.Equal(t, before+1, calls.Load())
				require.Equal(t, planningBefore, planningCalls.Load())
				failed := get("GET", workbenchTaskBase+"/"+taskID, "", "", http.StatusOK)
				require.Contains(t, string(failed), `"chargedMicropoints":"315000"`)
				for _, observation := range run.State.History {
					if observation.InvocationID != "" && observation.Tool.ID == "" {
						require.NoError(t, app.agent.points.ConfirmModelInvocationSettlement(ctx, scope.OrganizationID, observation.InvocationID, run.State.RunID))
					}
				}
				settledLedger := snapshotOwnedChannelPointLedger(t, db)
				step, ok, err := app.store.ProjectStepForConversation(ctx, scope, route.conversation)
				require.NoError(t, err)
				require.True(t, ok)
				var project pc.View
				require.NoError(t, json.Unmarshal(get("GET", ph.Base+"/"+step.ProjectID, "", "", http.StatusOK), &project))
				require.True(t, project.Execution.Steps[0].CanRetry)
				proposal, err := app.store.GetProposal(ctx, scope, stored.ProposalID)
				require.NoError(t, err)
				original, err := aicapability.DecodeTextProfileSnapshot(proposal.ExecutionModelProfile)
				require.NoError(t, err)
				grant := &qualified.BailianContentVerification{
					Source: qualified.BailianContentVerificationSource{
						OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: step.MemberID,
						ProjectID: step.ProjectID, ProjectRevision: project.Revision, RoundID: step.RoundID, StepID: step.StepID,
						StepVersion: step.Version, ConversationID: route.conversation, MessageID: stored.SourceMessageID,
						CommandKey: command.IdempotencyKey, TaskID: stored.ID, ProductKey: request.Binding.ProductKey,
						ProductVersion: request.Binding.CatalogVersion, FrozenDigest: original.EstimateApproval,
					},
					ConnectionID: original.Profile.ConnectionID, CredentialReference: original.Profile.CredentialVersion,
					EndpointDigest: original.Profile.EndpointIdentityDigest, PriceID: "fixture-price",
					PriceVersion: original.Profile.OfficialTariff.PriceVersion, VerificationRevision: "daily-short-verification",
					StartsAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Minute),
				}
				require.NoError(t, grant.Validate())
				platform := app.agent.config.PlatformChannels
				_, err = platform.PreviewBailianContentVerification(ctx, grant.Source, original)
				require.Error(t, err)
				platform.ContentVerification = grant
				_, err = platform.PreviewBailianContentVerification(ctx, grant.Source, original)
				require.NoError(t, err)
				var page struct{ ContentVerificationQuote *contentVerificationQuote }
				require.NoError(t, json.Unmarshal(get("GET", path, "", "", http.StatusOK), &page))
				require.Equal(t, before+1, calls.Load())
				require.Equal(t, settledLedger, snapshotOwnedChannelPointLedger(t, db))
				require.NotNil(t, page.ContentVerificationQuote, "authorized read-only preview for the settled original project step")
				require.Positive(t, page.ContentVerificationQuote.MaximumMicropoints)
				require.Greater(t, page.ContentVerificationQuote.MaximumOutputTokens, original.FrozenExecutionBudget.Capacity.OutputTokens)
				require.NotContains(t, string(get("GET", workbenchChatBase+"/"+ordinary.Conversation.ID, "", "", http.StatusOK)), "contentVerificationQuote")
				grant.PriceVersion = "stale-price"
				require.NotContains(t, string(get("GET", path, "", "", http.StatusOK)), "contentVerificationQuote")
				grant.PriceVersion = original.Profile.OfficialTariff.PriceVersion
				require.NoError(t, db.Exec("UPDATE saas_model_text_risk_controls SET tripped=true").Error)
				require.NotContains(t, string(get("GET", path, "", "", http.StatusOK)), "contentVerificationQuote")
				require.NoError(t, db.Exec("UPDATE saas_model_text_risk_controls SET tripped=false").Error)
				require.Contains(t, string(get("GET", path, "", "", http.StatusOK)), "contentVerificationQuote")

				require.EqualValues(t, 2, step.Version)
				history, _, err := app.store.HistoryForCommand(ctx, scope, command.IdempotencyKey)
				require.NoError(t, err)
				work, err := command.ProductTaskContext(history)
				require.NoError(t, err)
				work.DirectContentSelection = &exact
				testIdentity := agent.ExecutionIdentity{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: step.MemberID}
				model, err := platform.PreviewBailianContentVerification(ctx, grant.Source, original)
				require.NoError(t, err)
				require.Equal(t, governed.BailianBuyerCopyVerificationPolicy, model.Profile.AdapterPolicyVersion)
				quoted, _, _, err := app.agent.estimateContentDecision(ctx, testIdentity, request.Binding, exact, proposal.GoalSummary, work, model, request.Limits)
				require.NoError(t, err)
				require.Equal(t, page.ContentVerificationQuote.MaximumMicropoints, quoted.Estimate.CustomerMicropoints)
				originalReplay, _, _, err := app.agent.estimateContentDecision(ctx, testIdentity, request.Binding, exact, proposal.GoalSummary, work, original, request.Limits)
				require.NoError(t, err)
				require.Equal(t, original.EstimateApproval, originalReplay.ApprovalDigest)
				legacy := model
				legacy.Profile.AdapterPolicyVersion = governed.BailianContentVerificationPolicy
				legacyQuote, _, _, err := app.agent.estimateContentDecision(ctx, testIdentity, request.Binding, exact, proposal.GoalSummary, work, legacy, request.Limits)
				require.NoError(t, err)
				require.NotEqual(t, legacyQuote.ApprovalDigest, quoted.ApprovalDigest)
				grant.Confirmation = &qualified.BailianContentVerificationConfirmation{
					RetryKey: uuid.NewString(), MessageKey: uuid.NewString(), ConfirmationKey: uuid.NewString(),
					ApprovalDigest: quoted.ApprovalDigest, MaximumMicropoints: quoted.Estimate.CustomerMicropoints,
				}
				control := func(action, key string, revision uint64) pc.ExecutionReceipt {
					t.Helper()
					body, err := json.Marshal(pc.ExecutionControl{Action: action, RoundID: step.RoundID, StepID: step.StepID})
					require.NoError(t, err)
					req, err := http.NewRequest(http.MethodPost, server.URL+ph.Base+"/"+step.ProjectID+"/execution", strings.NewReader(string(body)))
					require.NoError(t, err)
					req.Header.Set("Authorization", "Bearer admin")
					req.Header.Set("X-Requested-Organization-ID", "B")
					req.Header.Set("Content-Type", "application/json")
					req.Header.Set("Idempotency-Key", key)
					req.Header.Set("If-Match", strconv.FormatUint(revision, 10))
					result, err := server.Client().Do(req)
					require.NoError(t, err)
					defer result.Body.Close()
					require.Equal(t, http.StatusOK, result.StatusCode)
					var receipt pc.ExecutionReceipt
					require.NoError(t, json.NewDecoder(result.Body).Decode(&receipt))
					return receipt
				}
				retry := control("retry", grant.Confirmation.RetryKey, project.Revision)
				reopened := control("open", uuid.NewString(), retry.Revision)
				successor := strings.TrimPrefix(reopened.Href, "/workbench/ai/chat/")
				require.NotEqual(t, route.conversation, successor)
				successorStep, ok, err := app.store.ProjectStepForConversation(ctx, scope, successor)
				require.NoError(t, err)
				require.True(t, ok)
				require.Equal(t, step.StepID, successorStep.StepID)
				require.EqualValues(t, 3, successorStep.Version)
				require.NotContains(t, string(get("GET", path, "", "", http.StatusOK)), "contentVerificationQuote")
				require.Equal(t, before+1, calls.Load())
				require.Equal(t, settledLedger, snapshotOwnedChannelPointLedger(t, db))

				nextPath := workbenchChatBase + "/" + successor
				get("POST", nextPath+"/turns", uuid.NewString(), `{"content":"Try a separate chat turn"}`, http.StatusConflict)
				get("POST", nextPath+"/store-overview", uuid.NewString(), `{"status":"ACTIVE"}`, http.StatusConflict)
				get("POST", nextPath+"/turns/"+uuid.NewString()+"/recover", "", "", http.StatusConflict)
				empty, err := app.store.Get(ctx, scope, successor)
				require.NoError(t, err)
				require.EqualValues(t, 1, empty.NextSequence)
				get("POST", nextPath+"/messages", uuid.NewString(), string(body), http.StatusConflict)
				titleOnly := selected
				titleOnly.Parameters = reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true}
				bypass, err := json.Marshal(workbenchMessageBody{Content: "Plan an English title for the selected product in this step.", TaskSelection: &titleOnly})
				require.NoError(t, err)
				get("POST", nextPath+"/messages", grant.Confirmation.MessageKey, string(bypass), http.StatusConflict)
				other := message
				other.Content += " new request"
				changed, err := json.Marshal(other)
				require.NoError(t, err)
				get("POST", nextPath+"/messages", grant.Confirmation.MessageKey, string(changed), http.StatusConflict)
				grant.Confirmation.ApprovalDigest = legacyQuote.ApprovalDigest
				get("POST", nextPath+"/messages", grant.Confirmation.MessageKey, string(body), http.StatusConflict)
				grant.Confirmation.ApprovalDigest = quoted.ApprovalDigest
				grant.Confirmation.MaximumMicropoints--
				get("POST", nextPath+"/messages", grant.Confirmation.MessageKey, string(body), http.StatusConflict)
				grant.Confirmation.MaximumMicropoints++
				var successorProposal struct{ ProposalID string }
				require.NoError(t, json.Unmarshal(get("POST", nextPath+"/messages", grant.Confirmation.MessageKey, string(body), http.StatusOK), &successorProposal))
				require.NotEmpty(t, successorProposal.ProposalID)
				readSuccessorCard := func(state string) workbenchProposalCard {
					t.Helper()
					raw := get("GET", nextPath, "", "", http.StatusOK)
					require.Contains(t, string(raw), `"contentVerificationState":"`+state+`"`)
					for _, key := range []string{grant.Confirmation.RetryKey, grant.Confirmation.MessageKey,
						grant.Confirmation.ConfirmationKey, grant.Confirmation.ApprovalDigest} {
						require.NotContains(t, string(raw), key)
					}
					var conversation struct{ Proposals []workbenchProposalCard }
					require.NoError(t, json.Unmarshal(raw, &conversation))
					require.Len(t, conversation.Proposals, 1)
					return conversation.Proposals[0]
				}
				card := readSuccessorCard("ready")
				require.True(t, card.ExecutionAuthorized, card.ModeUnavailableReason)
				require.True(t, card.ExecutionProfileReady, "the original Chat card should allow the scoped proposal")
				require.Equal(t, strconv.FormatInt(grant.Confirmation.MaximumMicropoints, 10), card.MaximumMicropoints)
				require.Equal(t, before+1, calls.Load())
				require.Equal(t, settledLedger, snapshotOwnedChannelPointLedger(t, db))
				if testCase == "one-shot" {
					reader := &revocableOwnProductReader{delegate: app.agent.ownProducts}
					reader.denied.Store(true)
					savedReader := app.agent.ownProducts
					app.agent.ownProducts, platform.ContentVerification = reader, nil
					raw := get("GET", nextPath, "", "", http.StatusOK)
					app.agent.ownProducts, platform.ContentVerification = savedReader, grant
					require.Contains(t, string(raw), `"contentVerificationConfirmationOnly":true`)
					require.Contains(t, string(raw), `"proposals":[]`)
					require.NotContains(t, string(raw), successorProposal.ProposalID)
				}
				nextConfirm := nextPath + "/proposals/" + successorProposal.ProposalID + "/confirm"
				grant.Confirmation.ApprovalDigest = legacyQuote.ApprovalDigest
				require.False(t, readSuccessorCard("unavailable").ExecutionProfileReady)
				get("POST", nextConfirm, grant.Confirmation.ConfirmationKey, "", http.StatusConflict)
				grant.Confirmation.ApprovalDigest = quoted.ApprovalDigest
				get("POST", nextConfirm, uuid.NewString(), "", http.StatusConflict)
				grant.Confirmation.MaximumMicropoints--
				get("POST", nextConfirm, grant.Confirmation.ConfirmationKey, "", http.StatusConflict)
				grant.Confirmation.MaximumMicropoints++
				ordinaryProfile := app.agent.selectTitleProfile
				app.agent.selectTitleProfile = func(context.Context, string) (aicapability.ModelProfile, error) {
					return aicapability.ModelProfile{}, agent.ErrUnavailable
				}
				require.False(t, readSuccessorCard("unavailable").ExecutionProfileReady, "route withdrawal must still disable confirmation")
				get("POST", nextConfirm, grant.Confirmation.ConfirmationKey, "", http.StatusConflict)
				app.agent.selectTitleProfile = ordinaryProfile
				require.Equal(t, before+1, calls.Load())
				require.Equal(t, settledLedger, snapshotOwnedChannelPointLedger(t, db))

				var driftAtSend atomic.Bool
				if testCase == "one-shot-drift" {
					app.agent.selectTitleProfile = func(ctx context.Context, organization string) (aicapability.ModelProfile, error) {
						if _, trial := ctx.Value(contentVerificationRouteKey{}).(contentVerificationRoute); !trial {
							var holds int64
							require.NoError(t, db.Table("saas_model_text_risk_holds").Where("closed_at IS NULL").Count(&holds).Error)
							if holds > 0 {
								driftAtSend.Store(true)
								return aicapability.ModelProfile{}, agent.ErrUnavailable
							}
						}
						return ordinaryProfile(ctx, organization)
					}
					defer func() { app.agent.selectTitleProfile = ordinaryProfile }()
				}
				var attempted struct{ Task workbenchTaskView }
				require.NoError(t, json.Unmarshal(get("POST", nextConfirm, grant.Confirmation.ConfirmationKey, "", http.StatusOK), &attempted))
				require.NotEmpty(t, attempted.Task.ID)
				if testCase == "one-shot-drift" {
					require.True(t, driftAtSend.Load(), "the route changed after the real reservation and before the SDK handoff")
					require.Equal(t, before+1, calls.Load())
					after := snapshotOwnedChannelPointLedger(t, db)
					require.JSONEq(t, settledLedger["saas_member_ai_point_months"], after["saas_member_ai_point_months"])
					var holds int64
					require.NoError(t, db.Table("saas_model_text_risk_holds").Where("closed_at IS NULL").Count(&holds).Error)
					require.Zero(t, holds)
					return
				}
				require.Equal(t, before+2, calls.Load())
				firstLedger := snapshotOwnedChannelPointLedger(t, db)
				executed, err := app.store.GetTask(ctx, scope, attempted.Task.ID)
				require.NoError(t, err)
				projection, err := app.taskProjectionReader().Read(ctx, scope, executed)
				require.NoError(t, err)
				require.NotNil(t, projection.Run)
				state := projection.Run.State
				invocation := state.PendingInvocationID
				if invocation == "" {
					for _, observation := range state.History {
						if observation.InvocationID != "" && observation.Tool.ID == "" {
							require.Empty(t, invocation)
							invocation = observation.InvocationID
						}
					}
				}
				require.NotEmpty(t, invocation)
				fact, err := app.agent.config.Ledger.ReadModelInvocation(ctx, scope.OrganizationID, invocation)
				require.NoError(t, err)
				require.Equal(t, quoted.Estimate.CustomerMicropoints, fact.TextEstimate.CustomerMicropoints)
				require.Equal(t, quoted.Estimate.OutputLimit, fact.TextEstimate.OutputLimit)
				require.Equal(t, quoted.EffectiveBudget.OutputTokens, fact.MaximumCompletionTokens)
				var replayed struct{ Task workbenchTaskView }
				require.NoError(t, json.Unmarshal(get("POST", nextConfirm, grant.Confirmation.ConfirmationKey, "", http.StatusOK), &replayed))
				require.Equal(t, attempted.Task.ID, replayed.Task.ID)
				require.Equal(t, before+2, calls.Load())
				require.Equal(t, firstLedger, snapshotOwnedChannelPointLedger(t, db))
				if testCase == "one-shot-unknown" {
					require.Equal(t, "EXECUTION_OUTCOME_UNKNOWN", attempted.Task.Reason)
					require.Equal(t, aicapability.InvocationDispatched, fact.Outcome)
					require.False(t, fact.UsageKnown)
					require.Error(t, app.agent.points.ConfirmModelInvocationSettlement(ctx, scope.OrganizationID, invocation, state.RunID))
				} else if strings.HasPrefix(testCase, "one-shot-copy-") {
					checkBuyerCopyTask(t, get, executed, state, attempted.Task, fact)
				} else {
					require.Equal(t, aiworkbench.TaskWaitingConfirmation, attempted.Task.State, attempted.Task.Reason)
					require.Equal(t, aicapability.InvocationSucceeded, fact.Outcome)
					require.NoError(t, app.agent.points.ConfirmModelInvocationSettlement(ctx, scope.OrganizationID, invocation, state.RunID))
					require.Len(t, state.Candidate.Changes, 2)
				}
				return
			}
			var fields []string
			for _, change := range run.State.Candidate.Changes {
				fields = append(fields, change.Field)
				require.NotEmpty(t, change.EvidenceIDs)
				if change.Field == "selling_points" {
					var points []string
					require.NoError(t, json.Unmarshal([]byte(change.Value), &points))
					require.Len(t, points, count)
				}
				if change.Field == "title" && exact.TargetLanguage == "ja-JP" {
					require.Equal(t, "ステンレス製ボトル 600 mL", change.Value)
				}
				if change.Field == "description" && exact.TargetLanguage == "de-DE" {
					require.Equal(t, "Flasche aus Edelstahl mit 600 ml Fassungsvermögen.", change.Value)
				}
			}
			require.ElementsMatch(t, exact.Fields(), fields)
			taskPath := workbenchTaskBase + "/" + taskID
			checkInline := route.name == "ordinary" && titleListing == nil && (testCase == "german" || testCase == "japanese" || testCase == "pair" || testCase == "2" || testCase == "description")
			proposal, err := app.store.GetProposal(ctx, scope, plan.ProposalID)
			require.NoError(t, err)
			if checkInline {
				checkInlineReviewLinks(t, get("GET", path, "", "", http.StatusOK), proposal, taskID, "")
			}
			var reviewed struct{ Task workbenchTaskView }
			require.NoError(t, json.Unmarshal(get("POST", taskPath+"/review", uuid.NewString(), "", http.StatusOK), &reviewed))
			require.NotEmpty(t, reviewed.Task.ReviewID)
			require.Equal(t, "pending", reviewed.Task.ReviewState)
			if checkInline {
				checkInlineReviewLinks(t, get("GET", path, "", "", http.StatusOK), proposal, taskID, reviewed.Task.ReviewID)
			}
			if route.name == "ordinary" {
				ordinaryReviewID = reviewed.Task.ReviewID
				ordinaryTaskID = taskID
				ordinaryProposalID = plan.ProposalID
			}
			identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
			require.True(t, ok)
			binding, err := app.agent.workbenchSelectionBinding(ctx, identity, message.input().WorkScope())
			require.NoError(t, err)
			require.Equal(t, request.Binding, binding, "manual review does not adopt a new version")
			require.Equal(t, before+1, calls.Load())
			require.Equal(t, planningBefore, planningCalls.Load())
			readReservations := func(snapshot map[string]string) int {
				t.Helper()
				var rows []json.RawMessage
				require.NoError(t, json.Unmarshal([]byte(snapshot["saas_organization_resource_reservations"]), &rows))
				return len(rows)
			}
			require.Equal(t, readReservations(ledgerBefore)+1, readReservations(snapshotOwnedChannelPointLedger(t, db)))
		})
	}
	if titleListing == nil && ordinaryReviewID != "" && (testCase == "german" || testCase == "japanese" || testCase == "pair" || testCase == "2" || testCase == "description") {
		chat := workbenchChatBase + "/" + ordinary.Conversation.ID
		var parallel struct{ Task workbenchTaskView }
		if testCase == "pair" {
			var second struct{ ProposalID string }
			require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, scope, "POST", chat+"/messages", uuid.NewString(), string(body), 200), &second))
			require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, scope, "POST", chat+"/proposals/"+second.ProposalID+"/confirm", uuid.NewString(), "", 200), &parallel))
			require.True(t, parallel.Task.CanReview)
			require.Contains(t, string(dualTitleHTTP(t, server, scope, "GET", chat, "", "", 200)), "contentSubmissionLinks")
		}
		pending := titleCall(t, server, "GET", titleBasePath+"/"+ordinaryReviewID, "admin", "B", "", "", 200)
		applied := titleApply(t, server, titleDecision(t, server, pending, "accept", "admin", "", 200), uuid.NewString(), 200)
		require.NotNil(t, applied.Receipt)
		if testCase == "pair" {
			proposal, err := app.store.GetProposal(ctx, scope, ordinaryProposalID)
			require.NoError(t, err)
			checkInlineReviewLinks(t, dualTitleHTTP(t, server, scope, "GET", chat, "", "", 200), proposal, ordinaryTaskID, ordinaryReviewID)
			var stale struct{ Task workbenchTaskView }
			require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, scope, "GET", workbenchTaskBase+"/"+parallel.Task.ID, "", "", 200), &stale))
			require.False(t, stale.Task.CanReview)
		}
		if exact.SellingPointsOnly() || exact.DescriptionOnly() {
			// A native route may now own this field even if its transport
			// isn't ready. A general direct route cannot replace it.
			cfg := &app.agent.config.nativeDescription
			if exact.SellingPointsOnly() {
				cfg = &app.agent.config.nativeSellingPoints
			}
			require.Nil(t, *cfg)
			*cfg = &isolatedNativeContentConfig{}
			var changed struct{ Task workbenchTaskView }
			raw := dualTitleHTTP(t, server, scope, "GET", workbenchTaskBase+"/"+ordinaryTaskID, "", "", 200)
			*cfg = nil
			require.NoError(t, json.Unmarshal(raw, &changed))
			require.NotNil(t, changed.Task.ChatOrigin)
			require.Nil(t, changed.Task.ChatOrigin.AppliedContent)
		}
		before, plans := calls.Load(), planningCalls.Load()
		actor, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
		require.True(t, ok)
		original, err := app.agent.ownSource(ctx, actor, selected.Subject.ID, nil)
		require.NoError(t, err)
		exerciseAppliedCopy(t, server, scope, workbenchChatBase+"/"+ordinary.Conversation.ID, workbenchTaskBase+"/"+ordinaryTaskID, selected, "direct", count)
		wantCalls := before + 1
		if history {
			wantCalls++
		} else if testCase == "german" {
			wantCalls += 2
			changed, err := app.agent.ownSource(ctx, actor, selected.Subject.ID, nil)
			require.NoError(t, err)
			require.NotEqual(t, original.Effective.Snapshot.Title, changed.Effective.Snapshot.Title)
			require.Equal(t, original.Effective.Snapshot.Description, changed.Effective.Snapshot.Description)
			require.Equal(t, original.Effective.Snapshot.DescriptionFormat, changed.Effective.Snapshot.DescriptionFormat)
			require.Equal(t, original.Effective.Snapshot.SellingPoints, changed.Effective.Snapshot.SellingPoints)
		}
		require.Equal(t, wantCalls, calls.Load())
		require.Equal(t, plans, planningCalls.Load())
	}
	if (strings.HasSuffix(t.Name(), "/fixed/0") || titleListing != nil) && ordinaryRun.State.RunID != "" {
		t.Run("current version at dispatch", func(t *testing.T) {
			request := ordinaryRun.State.Request
			identity := agent.ExecutionIdentity{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: "member-B-admin"}
			_, err := app.agent.readContentWorkbenchContext(ctx, identity, request.WorkbenchContextRef, request.Key, request.Binding, true)
			require.NoError(t, err)
			view := titleCall(t, server, "GET", titleBasePath+"/"+ordinaryReviewID, "admin", "B", "", "", http.StatusOK)
			if isDescriptionToShopifyFixture(t) {
				require.NotContains(t, string(titleListingHTTP(t, server, "GET", workbenchChatBase+"/"+ordinary.Conversation.ID, "", nil, 200)), "listingAdopted")
				edited, err := json.Marshal(review.DecisionInput{Action: "edit", ExpectedRevision: view.Revision, Content: []review.ContentValue{{Field: "description", Value: "600 mL stainless steel bottle & manual flip lid."}}})
				require.NoError(t, err)
				view = titleCall(t, server, "POST", titleBasePath+"/"+ordinaryReviewID+"/decisions", "admin", "B", uuid.NewString(), string(edited), http.StatusOK)
			}
			accepted := titleDecision(t, server, view, "accept", "admin", "", http.StatusOK)

			if titleListing != nil && !isDescriptionToShopifyFixture(t) {
				titleListing.rejectBeforeAdoption(t, server, ordinary.Conversation.ID, ordinaryProposalID, ordinaryTaskID, selected.Subject.ID)
			}
			if isDescriptionToShopifyFixture(t) {
				beforeListingCalls, beforeListingPlans := calls.Load(), planningCalls.Load()
				titleListing.checkDescriptionListing(t, server, ordinary.Conversation.ID, ordinaryProposalID, ordinaryTaskID, selected.Subject, ordinaryReviewID, accepted)
				if strings.Contains(t.Name(), "/complete-gaps/") && titleListing.goal == nil {
					ledger := snapshotOwnedChannelPointLedger(t, db)
					titleListing.checkExplicitGapListing(t, app, server, ordinary.Conversation.ID, selected.Subject.ID)
					require.Equal(t, ledger, snapshotOwnedChannelPointLedger(t, db))
				}
				require.Equal(t, beforeListingCalls, calls.Load())
				require.Equal(t, beforeListingPlans, planningCalls.Load())
				return
			}
			applied := titleApply(t, server, accepted, uuid.NewString(), http.StatusOK)
			require.NotNil(t, applied.Receipt)
			require.NotEqual(t, request.Binding.PublicationID, applied.Receipt.PublicationID)
			before := calls.Load()
			_, err = app.agent.readContentWorkbenchContext(ctx, identity, request.WorkbenchContextRef, request.Key, request.Binding, true)
			require.ErrorIs(t, err, aiworkbench.ErrRevisionMismatch)
			require.NoError(t, app.agent.authorizeWorkbenchReview(ctx, *agentExecutionProvenance(ordinaryRun.State)))
			actor, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
			require.True(t, ok)
			source, err := app.agent.ownSource(ctx, actor, request.Binding.ContextID, nil)
			require.NoError(t, err)
			reviews, ok := app.agent.reviewLookup.(review.Store)
			require.True(t, ok)
			listing := listingapp.EffectiveProductReader{Reviews: reviews, Snapshots: app.agent.snapshots}
			adopted, err := listing.AdoptedContent(ctx, collection.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: identity.MemberID}, source.Original)
			require.NoError(t, err)
			require.NotNil(t, adopted)
			require.Equal(t, applied.Receipt.ProductVersion, adopted.Version)
			require.Equal(t, ordinaryRun.State.Candidate.Changes[0].Value, adopted.Title)

			if titleListing != nil {
				require.NotEqual(t, source.Original.Snapshot.Title, adopted.Title)
				titleListing.checkRevokedRead(t, server, ordinary.Conversation.ID)
				titleListing.saveAndReopen(t, server, ordinary.Conversation.ID, selected.Subject.ID, *adopted)
			}
			require.Equal(t, before, calls.Load())
		})
	}
}

const buyerCopyMissing = "再补充两项已确认、可分别向买家介绍的商品特征。"

func buyerCopyFixtureAction(t *testing.T, scenario, prompt, instructions, valid string) string {
	t.Helper()
	if strings.HasSuffix(scenario, "one-shot-copy-missing") {
		encoded, err := json.Marshal(agent.Action{Kind: "interrupt", Unresolved: []string{buyerCopyMissing}})
		require.NoError(t, err)
		return string(encoded)
	}
	var out agent.Action
	require.NoError(t, json.Unmarshal([]byte(valid), &out))
	points := []string{"600 mL capacity", "Stainless steel construction", "Insulated tumbler design", "Blue finish", "19 cm cup height"}
	title := "600 mL Stainless Steel Insulated Tumbler"
	switch {
	case strings.HasSuffix(scenario, "one-shot-copy-script"):
		title += " — Brand: 合成试用"
		points[2] = "Insulated tumbler (保温杯)"
		points[3] = "Sample batch SUPPLY-1292"
		points[4] = "Synthetic sample for listing preparation"
	case strings.HasSuffix(scenario, "one-shot-copy-evidence"):
		out.Candidate.Changes[0].EvidenceIDs = []string{"SUPPLY-1292"}
	case strings.HasSuffix(scenario, "one-shot-copy-reviewed"):
		require.Contains(t, instructions, "buyer-facing")
		require.Contains(t, instructions, "interrupt")
		require.Contains(t, prompt, "600 mL")
		require.Contains(t, prompt, "19 cm")
		require.NotContains(t, prompt, "SYNTHETIC-1292-tumbler")
		require.NotContains(t, prompt, `"price"`)
	}
	array, err := json.Marshal(points)
	require.NoError(t, err)
	for i := range out.Candidate.Changes {
		change := &out.Candidate.Changes[i]
		switch change.Field {
		case "title":
			change.Value = title
		case "selling_points":
			change.Value = string(array)
		}
	}
	encoded, err := json.Marshal(out)
	require.NoError(t, err)
	return string(encoded)
}

func checkBuyerCopyTask(t *testing.T, get func(string, string, string, string, int) []byte, task aiworkbench.BusinessTask, state agent.State, view workbenchTaskView, fact aicapability.InvocationRecord) {
	t.Helper()
	require.Equal(t, "7", state.Request.Binding.CatalogVersion)
	require.EqualValues(t, 1, state.Usage.ModelCalls)
	require.True(t, fact.UsageKnown)
	path := workbenchTaskBase + "/" + task.ID
	switch {
	case strings.Contains(t.Name(), "one-shot-copy-reviewed"):
		require.Equal(t, aiworkbench.TaskWaitingConfirmation, view.State)
		require.Equal(t, aicapability.InvocationSucceeded, fact.Outcome)
		require.Len(t, state.Candidate.Changes, 2)
		var points []string
		for _, change := range state.Candidate.Changes {
			require.NotEmpty(t, change.EvidenceIDs)
			if change.Field == "title" {
				require.Equal(t, "600 mL Stainless Steel Insulated Tumbler", change.Value)
			} else if change.Field == "selling_points" {
				require.NoError(t, json.Unmarshal([]byte(change.Value), &points))
			}
		}
		require.Len(t, points, 5)
		var submitted struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(get("POST", path+"/review", uuid.NewString(), "", http.StatusOK), &submitted))
		require.NotEmpty(t, submitted.Task.ReviewID)
		require.Equal(t, "pending", submitted.Task.ReviewState)
	case strings.Contains(t.Name(), "one-shot-copy-missing"):
		require.Equal(t, agent.Interrupted, state.Phase)
		require.Equal(t, aicapability.InvocationSucceeded, fact.Outcome)
		raw := get("GET", path, "", "", http.StatusOK)
		require.Contains(t, string(raw), `"missingContentEvidence":`)
		require.Contains(t, string(raw), buyerCopyMissing)
		require.Contains(t, string(raw), `"canResume":false`)
		require.Contains(t, string(raw), `"canReview":false`)
		require.Contains(t, string(raw), `"chargedMicropoints":`)
	default:
		require.Equal(t, agent.StopInvalidOutput, state.StopReason)
		require.Equal(t, aicapability.InvocationUsageObservedFailed, fact.Outcome)
		require.False(t, view.CanReview)
	}
}

func checkNormalConfirmedEvidenceHTTP(t *testing.T, ctx context.Context, db *gorm.DB, app *aiWorkbenchApplication,
	server *httptest.Server, projectChat string, selected aiworkbench.TaskSelection, calls, planningCalls *atomic.Int32, retiredQuote bool) {
	t.Helper()
	scope := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
	member, ok, err := app.store.ProjectStepForConversation(ctx, scope, projectChat)
	require.NoError(t, err)
	require.True(t, ok)
	base, capacity, err := app.agent.directContentRoute(ctx, scope.OrganizationID, "")
	require.NoError(t, err)
	require.True(t, capacity.UsesEstimate())
	exact := reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true, SellingPoints: true, SellingPointsCount: 5}
	content := directContentFixtureMessage
	createKey := uuid.NewString()
	quote := &qualified.BailianIndependentContentQuote{
		OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: member.MemberID, CreateKey: createKey,
		MessageKey: uuid.NewString(), Message: content, MessageDigest: fmt.Sprintf("%x", sha256.Sum256([]byte(content))),
		ItemID: selected.Subject.ID, ProductVersion: selected.Subject.CatalogVersion, PublicationID: selected.Subject.PublicationID,
		Selection: exact, ConnectionID: base.ConnectionID, CredentialReference: base.CredentialVersion,
		EndpointDigest: base.EndpointIdentityDigest, PriceID: "fixture-price", PriceVersion: base.OfficialTariff.PriceVersion,
		VerificationRevision: "daily-short-verification", StartsAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Minute),
	}
	sourcePath := strings.Replace(ownContentAgentSource, ":item_id", selected.Subject.ID, 1)
	code, sourceBody, err := acquisitionHTTPRequest(server, "GET", sourcePath, "admin", "B", "", "")
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, code, string(sourceBody))
	var source struct{ ProductKey string }
	require.NoError(t, json.Unmarshal(sourceBody, &source))
	quote.ProductKey = source.ProductKey
	if retiredQuote {
		checkRetiredContentQuote(t, ctx, db, app, server, scope, selected, quote, calls, planningCalls)
		return
	}
	require.Equal(t, "8", quote.ProductVersion)
	app.agent.config.PlatformChannels.IndependentContentQuote = quote
	require.NoError(t, quote.Validate())

	evidence := contentagent.ConfirmedSellingPointEvidence{
		Facts: []contentagent.SellingPointFact{
			{Field: "/title", Quote: "600 mL"},
			{Field: "/attributes/0/value", Quote: "不锈钢"},
			{Field: "/attributes/1/value", Quote: "手动翻盖"},
			{Field: "/attributes/2/value", Quote: "杯身高 20 cm × 直径 8 cm（不含杯盖）"},
		},
		Question: "请补充不含包装的空杯重量，并注明单位。",
	}
	app.agent.config.ConfirmedSellingPointScope = &contentagent.ConfirmedSellingPointScope{
		Identity: agent.ExecutionIdentity{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: member.MemberID},
		Binding: agent.Binding{ContextKind: "own_product", ContextID: quote.ItemID, ProductKey: source.ProductKey,
			CatalogVersion: quote.ProductVersion, PublicationID: quote.PublicationID, TargetPlatform: "product"},
		Evidence: evidence,
		Attributes: []contentagent.ConfirmedTrialAttribute{
			{Name: "杯盖开合方式", SavedValue: "手动翻盖（合成测试规格）", Annotation: "（合成测试规格）"},
			{Name: "杯身尺寸", SavedValue: "杯身高 20 cm × 直径 8 cm（不含杯盖，合成测试规格）", Annotation: "，合成测试规格"},
		},
		ExpiresAt: quote.ExpiresAt,
	}
	request := func(method, path, key, body string, want int) []byte {
		t.Helper()
		code, raw, err := acquisitionHTTPRequest(server, method, path, "admin", "B", key, body)
		require.NoError(t, err)
		require.Equal(t, want, code, string(raw))
		return raw
	}
	ledgerBefore := snapshotOwnedChannelPointLedger(t, db)
	callsBefore, plannerBefore := calls.Load(), planningCalls.Load()
	create := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
	var chat struct{ Conversation aiworkbench.Conversation }
	require.NoError(t, json.Unmarshal(request("POST", workbenchChatBase, uuid.NewString(), create, http.StatusOK), &chat))
	require.False(t, chat.Conversation.BusinessScope.TrialQuoteOnly)
	request("POST", workbenchChatBase, uuid.NewString(), `{"prepareIndependentQuote":true}`, http.StatusBadRequest)
	request("POST", workbenchChatBase, quote.CreateKey, create, http.StatusConflict)
	selected.Parameters = exact.WithoutExecutionConstraints()
	count := exact.SellingPointsCount
	body, err := json.Marshal(workbenchMessageBody{Content: content, TaskSelection: &selected,
		RequestedSellingPointsCount: &count, BudgetVersion: aicapability.AuthorizedTextBudgetVersion})
	require.NoError(t, err)
	path := workbenchChatBase + "/" + chat.Conversation.ID
	countRows := func(table string) int64 {
		t.Helper()
		var rows int64
		require.NoError(t, db.Table("ai_workbench."+table).Where("conversation_id = ?", chat.Conversation.ID).Count(&rows).Error)
		return rows
	}
	tables := []string{"messages", "commands", "execution_proposals", "business_tasks"}
	baseline := make(map[string]int64, len(tables))
	for _, table := range tables {
		baseline[table] = countRows(table)
	}
	messageKey := uuid.NewString()
	for range 2 {
		raw := request("POST", path+"/messages", messageKey, string(body), http.StatusUnprocessableEntity)
		require.JSONEq(t, `{"code":"CONFIRMED_SELLING_POINT_EVIDENCE_MISSING","messageAccepted":false,"sellingPointEvidenceGap":{"available":4,"missing":1,"question":"请补充不含包装的空杯重量，并注明单位。"}}`, string(raw))
	}
	for _, table := range tables {
		require.Equal(t, baseline[table], countRows(table), table)
	}
	require.Equal(t, callsBefore, calls.Load())
	require.Equal(t, plannerBefore, planningCalls.Load())
	require.Equal(t, ledgerBefore, snapshotOwnedChannelPointLedger(t, db))
	count = 4
	exact.Title = false
	selected.Parameters = exact.WithoutExecutionConstraints()
	missingQualification, err := json.Marshal(workbenchMessageBody{Content: content, TaskSelection: &selected,
		RequestedSellingPointsCount: &count, BudgetVersion: aicapability.AuthorizedTextBudgetVersion})
	require.NoError(t, err)
	request("POST", path+"/messages", uuid.NewString(), string(missingQualification), http.StatusConflict)
	require.Equal(t, baseline["commands"], countRows("commands"))
	exact.Title = true
	selected.Parameters = exact.WithoutExecutionConstraints()
	body, err = json.Marshal(workbenchMessageBody{Content: content, TaskSelection: &selected,
		RequestedSellingPointsCount: &count, BudgetVersion: aicapability.AuthorizedTextBudgetVersion})
	require.NoError(t, err)
	var originalLimit, consumed int64
	require.NoError(t, db.Raw("SELECT monthly_limit FROM saas_member_ai_point_limits WHERE organization_id=? AND member_id=?", scope.OrganizationID, member.MemberID).Scan(&originalLimit).Error)
	require.NoError(t, db.Raw("SELECT consumed FROM saas_organization_resource_buckets WHERE organization_id=? AND resource_type='ai_point'", scope.OrganizationID).Scan(&consumed).Error)
	require.Greater(t, originalLimit, consumed)
	require.EqualValues(t, 1, db.Exec("UPDATE saas_member_ai_point_limits SET monthly_limit=? WHERE organization_id=? AND member_id=?", consumed, scope.OrganizationID, member.MemberID).RowsAffected)
	denied := request("POST", path+"/messages", uuid.NewString(), string(body), http.StatusConflict)
	require.Contains(t, string(denied), "CONTENT_POINTS_INSUFFICIENT")
	require.Equal(t, baseline["commands"], countRows("commands"))
	require.EqualValues(t, 1, db.Exec("UPDATE saas_member_ai_point_limits SET monthly_limit=? WHERE organization_id=? AND member_id=?", originalLimit, scope.OrganizationID, member.MemberID).RowsAffected)

	var result struct{ ProposalID string }
	raw := request("POST", path+"/messages", uuid.NewString(), string(body), http.StatusOK)
	require.NoError(t, json.Unmarshal(raw, &result))
	proposal, err := app.store.GetProposal(ctx, scope, result.ProposalID)
	require.NoError(t, err)
	model, err := aicapability.DecodeTextProfileSnapshot(proposal.ExecutionModelProfile)
	require.NoError(t, err)
	evidenceScope := app.agent.config.ConfirmedSellingPointScope
	require.Equal(t, evidenceScope.Digest(), aicapability.WorkbenchDirectEvidenceDigest(model.Version))
	app.agent.config.ConfirmedSellingPointScope = nil
	request("POST", path+"/proposals/"+result.ProposalID+"/confirm", uuid.NewString(), "", http.StatusConflict)
	require.Zero(t, countRows("business_tasks"))

	// Use the existing staged-confirmation fixture to stop between the
	// durable confirmation and execution without invoking the provider.
	app.agent.config.ConfirmedSellingPointScope = evidenceScope
	confirmationKey := uuid.NewString()
	prepared, err := app.service.Execute.Prepare(ctx, proposal, confirmationKey)
	require.NoError(t, err)
	task, replay, err := app.store.Confirm(ctx, scope, chat.Conversation.ID, result.ProposalID, confirmationKey, prepared)
	require.NoError(t, err)
	require.False(t, replay)
	require.EqualValues(t, 1, countRows("business_tasks"))
	var frozen agent.Request
	require.NoError(t, json.Unmarshal(task.ExecutionRequest, &frozen))
	require.Equal(t, model.Version, frozen.BudgetVersion)
	require.Equal(t, task.ExecutionRequestKey, frozen.Key)
	require.True(t, frozen.ManualReviewOnly)
	snapshot, err := app.agent.configuration.LoadSnapshot(ctx, agent.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, frozen.ConfigurationSnapshotRef)
	require.NoError(t, err)
	require.Equal(t, frozen.BudgetVersion, snapshot.Request.BudgetVersion)
	var payload []byte
	require.NoError(t, db.Raw("SELECT payload FROM agent_configuration.start_snapshots WHERE id = ?", frozen.ConfigurationSnapshotRef.ID).Row().Scan(&payload))
	var nested struct{ ExecutionModelProfile json.RawMessage }
	require.NoError(t, json.Unmarshal(payload, &nested))
	sealed, err := aicapability.DecodeTextProfileSnapshot(nested.ExecutionModelProfile)
	require.NoError(t, err)
	require.Equal(t, model.Version, sealed.Version)

	_, err = app.agent.workbenchContentContext(ctx, evidenceScope.Identity, frozen.WorkbenchContextRef, frozen.Key, frozen.Binding, workbenchSendContext)
	require.NoError(t, err)
	app.agent.config.ConfirmedSellingPointScope = nil
	_, err = app.agent.workbenchContentContext(ctx, evidenceScope.Identity, frozen.WorkbenchContextRef, frozen.Key, frozen.Binding, workbenchSendContext)
	require.ErrorIs(t, err, aiworkbench.ErrProposalStale)
	taskPath := workbenchTaskBase + "/" + task.ID
	request("GET", taskPath, "", "", http.StatusOK)
	taskActionKey := uuid.NewString()
	for range 2 {
		request("POST", taskPath+"/start", taskActionKey, "", http.StatusServiceUnavailable)
	}
	t.Run("task confirmed before evidence configuration remains unsent", func(t *testing.T) {
		var oldChat struct{ Conversation aiworkbench.Conversation }
		require.NoError(t, json.Unmarshal(request("POST", workbenchChatBase, uuid.NewString(), create, http.StatusOK), &oldChat))
		count := exact.SellingPointsCount
		message, err := json.Marshal(workbenchMessageBody{Content: content, TaskSelection: &selected,
			RequestedSellingPointsCount: &count, BudgetVersion: aicapability.AuthorizedTextBudgetVersion})
		require.NoError(t, err)
		raw := request("POST", workbenchChatBase+"/"+oldChat.Conversation.ID+"/messages", uuid.NewString(), string(message), http.StatusOK)
		var response struct{ ProposalID string }
		require.NoError(t, json.Unmarshal(raw, &response))
		proposal, err := app.store.GetProposal(ctx, scope, response.ProposalID)
		require.NoError(t, err)
		key := uuid.NewString()
		prepared, err := app.service.Execute.Prepare(ctx, proposal, key)
		require.NoError(t, err)
		task, replay, err := app.store.Confirm(ctx, scope, oldChat.Conversation.ID, proposal.ID, key, prepared)
		require.NoError(t, err)
		require.False(t, replay)
		var requestBeforeEvidence agent.Request
		require.NoError(t, json.Unmarshal(task.ExecutionRequest, &requestBeforeEvidence))
		require.Equal(t, aicapability.WorkbenchDirectContentBudgetVersion, requestBeforeEvidence.BudgetVersion)
		require.NoError(t, app.checkTaskBudgetStart(ctx, scope, requestBeforeEvidence, true))

		app.agent.config.ConfirmedSellingPointScope = evidenceScope
		require.ErrorIs(t, app.checkTaskBudgetStart(ctx, scope, requestBeforeEvidence, true), aiworkbench.ErrProposalStale)
		_, err = app.agent.workbenchContentContext(ctx, evidenceScope.Identity, requestBeforeEvidence.WorkbenchContextRef,
			requestBeforeEvidence.Key, requestBeforeEvidence.Binding, workbenchSendContext)
		require.ErrorIs(t, err, aiworkbench.ErrProposalStale)
		taskURL := workbenchTaskBase + "/" + task.ID
		var reopened struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(request("GET", taskURL, "", "", http.StatusOK), &reopened))
		require.Equal(t, task.ID, reopened.Task.ID)
		require.False(t, reopened.Task.CanStart)
		require.Equal(t, "PLANNING_FORMAT_RETIRED", reopened.Task.Reason)
		request("POST", taskURL+"/start", uuid.NewString(), "", http.StatusServiceUnavailable)
	})
	require.Equal(t, plannerBefore, planningCalls.Load())
	require.Equal(t, callsBefore, calls.Load())
	require.Equal(t, ledgerBefore, snapshotOwnedChannelPointLedger(t, db))
}

func checkRetiredContentQuote(t *testing.T, ctx context.Context, db *gorm.DB, app *aiWorkbenchApplication, server *httptest.Server,
	scope aiworkbench.Scope, selected aiworkbench.TaskSelection, quote *qualified.BailianIndependentContentQuote, calls, planningCalls *atomic.Int32) {
	t.Helper()
	request := func(method, path, key, body string, want int) []byte {
		t.Helper()
		code, raw, err := acquisitionHTTPRequest(server, method, path, "admin", "B", key, body)
		require.NoError(t, err)
		require.Equal(t, want, code, string(raw))
		return raw
	}
	ledgerBefore := snapshotOwnedChannelPointLedger(t, db)
	callsBefore, plannerBefore := calls.Load(), planningCalls.Load()
	create := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
	var chat struct{ Conversation aiworkbench.Conversation }
	require.NoError(t, json.Unmarshal(request("POST", workbenchChatBase, quote.CreateKey, create, http.StatusOK), &chat))
	path := workbenchChatBase + "/" + chat.Conversation.ID
	selected.Parameters = quote.Selection.WithoutExecutionConstraints()
	count := quote.Selection.SellingPointsCount
	input := workbenchMessageBody{Content: quote.Message, TaskSelection: &selected, RequestedSellingPointsCount: &count}.input()
	require.NoError(t, quote.Validate())
	platform := app.agent.config.PlatformChannels
	platform.IndependentContentQuote = quote
	base, capacity, err := app.agent.directContentRoute(ctx, scope.OrganizationID, "")
	require.NoError(t, err)
	legacy, err := platform.PreviewIndependentBailianContent(ctx, base, capacity)
	require.NoError(t, err)

	// Seed the original scoped proposal, including the archived provider
	// profile and computed allowance, through the existing persistence owner.
	marked := *chat.Conversation.BusinessScope
	marked.TrialQuoteOnly = true
	require.EqualValues(t, 1, db.Exec(`UPDATE ai_workbench.conversations
		SET business_scope = business_scope || '{"trialQuoteOnly":true}'::jsonb WHERE id = ?`, chat.Conversation.ID).RowsAffected)
	prepare, err := app.plan.admission(ctx, scope, input, chat.Conversation.ID, &marked)
	require.NoError(t, err)
	identity := agent.ExecutionIdentity{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, MemberID: quote.MemberID}
	binding := agent.Binding{ContextKind: "own_product", ContextID: quote.ItemID, ProductKey: quote.ProductKey,
		CatalogVersion: quote.ProductVersion, PublicationID: quote.PublicationID, TargetPlatform: "product"}
	seed := func(history []aiworkbench.Message, invocationID string) (aiworkbench.PreparedPlan, error) {
		prepared, err := prepare(history, invocationID)
		require.NoError(t, err)
		work := prepared.FrozenScope.ProductTaskInput(history)
		work.DirectContentSelection = &quote.Selection
		proposal := prepared.DirectContent.Proposal
		estimate, budget, _, err := app.agent.estimateContentDecision(ctx, identity, binding, quote.Selection, proposal.GoalSummary, work, legacy, proposal.ExecutionLimits)
		require.NoError(t, err)
		legacy.Version = aicapability.AuthorizedTextBudgetVersion
		legacy.AllocationVersion = aicapability.QualifiedTextAllocationV1
		legacy.FrozenExecutionBudget, legacy.EstimateApproval = budget, estimate.ApprovalDigest
		legacy.EstimatedMicropoints, legacy.MaximumMicropoints = estimate.Estimate.EstimatedMicropoints, estimate.Estimate.CustomerMicropoints
		proposal.ExecutionModelProfile, err = legacy.Encode()
		return prepared, err
	}
	command, _, err := app.store.AppendUser(ctx, scope, chat.Conversation.ID, quote.MessageKey, input, seed)
	require.NoError(t, err)
	proposal, err := app.store.GetProposal(ctx, scope, command.ProposalID)
	require.NoError(t, err)
	model, err := aicapability.DecodeTextProfileSnapshot(proposal.ExecutionModelProfile)
	require.NoError(t, err)
	require.Equal(t, governed.BailianBuyerCopyVerificationPolicy, model.Profile.AdapterPolicyVersion)
	grant := &qualified.BailianIndependentContentConfirmation{
		ConversationID: chat.Conversation.ID, ProposalID: proposal.ID, ProposalDigest: proposal.Digest,
		ApprovalDigest: model.EstimateApproval, MaximumMicropoints: model.MaximumMicropoints, ConfirmationKey: uuid.NewString(),
	}
	require.NoError(t, grant.Validate(quote))
	platform.IndependentContentConfirmation = grant

	page := request("GET", path, "", "", http.StatusOK)
	require.Contains(t, string(page), proposal.ID)
	require.Contains(t, string(page), `"contentVerificationConfirmationOnly":true`)
	require.Contains(t, string(page), `"contentVerificationState":"quote_only"`)
	require.NotContains(t, string(page), grant.ConfirmationKey)
	for _, route := range []string{"/turns", "/store-overview", "/intent", "/messages"} {
		request("POST", path+route, uuid.NewString(), `{"content":"hello"}`, http.StatusConflict)
	}
	confirm := path + "/proposals/" + proposal.ID + "/confirm"
	request("POST", confirm, grant.ConfirmationKey, `{"confirmIndependentQuote":true}`, http.StatusConflict)
	request("POST", confirm, grant.ConfirmationKey, "", http.StatusConflict)
	var tasks int64
	require.NoError(t, db.Table("ai_workbench.business_tasks").Where("conversation_id = ?", chat.Conversation.ID).Count(&tasks).Error)
	require.Zero(t, tasks)

	// Simulate an existing acknowledged Task and verify the original read
	// path remains usable without passing through the retired confirmation.
	config, err := app.agent.configuration.Prepare(ctx, agentconfig.StartCommand{
		Scope: agent.Scope{OrganizationID: scope.OrganizationID, ActorID: scope.ActorID}, MemberID: quote.MemberID,
		ExpectedModeRevision: proposal.ObservedModeRevision, AgentID: proposal.AgentID, AgentVersion: proposal.AgentVersion,
		ExecutionModelProfile: model.Profile, DynamicTextCapacity: model.Capacity,
		TextAllocationVersion: model.AllocationVersion, FrozenTextBudget: model.FrozenExecutionBudget,
		Request: agent.Request{Key: grant.ConfirmationKey, Binding: binding, GoalSummary: proposal.GoalSummary,
			PolicyVersion: reviewproposal.ContentPolicyVersion, PromptVersion: model.Profile.PromptVersion,
			ContentSelection: proposal.ContentSelection, Limits: proposal.ExecutionLimits, ManualReviewOnly: true,
			WorkbenchContextRef: proposal.WorkbenchContextRef, BudgetVersion: aicapability.WorkbenchDirectContentBudgetVersion,
			EstimatedTextApproval: model.EstimateApproval},
	})
	require.NoError(t, err)
	historicalRequest := config.Request
	historicalRequest.ConfigurationSnapshotRef = agent.ConfigurationSnapshotRef{Kind: agentconfig.SnapshotKind, ID: config.ID, Digest: config.Digest}
	frozen, err := json.Marshal(historicalRequest)
	require.NoError(t, err)
	prepared := aiworkbench.PreparedTask{ProposalDigest: proposal.Digest, ConfigurationSnapshotRef: historicalRequest.ConfigurationSnapshotRef,
		ExecutionRequest: frozen}
	historical, _, err := app.store.Confirm(ctx, scope, chat.Conversation.ID, proposal.ID, grant.ConfirmationKey, prepared)
	require.NoError(t, err)
	var reopened struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(request("GET", workbenchTaskBase+"/"+historical.ID, "", "", http.StatusOK), &reopened))
	require.Equal(t, historical.ID, reopened.Task.ID)
	require.Equal(t, proposal.ID, reopened.Task.ProposalID)
	require.Contains(t, string(request("GET", path, "", "", http.StatusOK)), historical.ID)
	request("POST", workbenchTaskBase+"/"+historical.ID+"/start", uuid.NewString(), "", http.StatusConflict)
	request("POST", confirm, grant.ConfirmationKey, "", http.StatusConflict)
	require.Equal(t, callsBefore, calls.Load())
	require.Equal(t, plannerBefore, planningCalls.Load())
	require.Equal(t, ledgerBefore, snapshotOwnedChannelPointLedger(t, db))
}
