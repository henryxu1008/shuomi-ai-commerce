//go:build integration

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
)

func listingCopyFixtureTransport(t *testing.T, calls *atomic.Int32) http.RoundTripper {
	products := append([]sharedSellingPointsFixtureProduct(nil), sharedSellingPointsProducts...)
	products[0].sharedDescriptionFixtureProduct = sharedDescriptionProducts[0]
	selling := sharedSellingPointsTransport(t, calls, products)
	description := sharedDescriptionFixtureTransport(t, calls)
	return acquisitionHTTPTransport(func(r *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		_ = r.Body.Close()
		r.Body = io.NopCloser(bytes.NewReader(body))
		var request struct{ Instructions string }
		if err := json.Unmarshal(body, &request); err != nil {
			return nil, err
		}
		if !strings.Contains(request.Instructions, "plain-text product description") {
			return selling.RoundTrip(r)
		}
		response, err := description.RoundTrip(r)
		if err != nil || !strings.HasSuffix(t.Name(), "/unknown") {
			return response, err
		}
		var payload map[string]json.RawMessage
		err = json.NewDecoder(response.Body).Decode(&payload)
		_ = response.Body.Close()
		if err != nil {
			return nil, err
		}
		delete(payload, "usage")
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		response.Body = io.NopCloser(bytes.NewReader(encoded))
		return response, nil
	})
}
func exerciseListingCopyFieldExecution(t *testing.T, ctx context.Context, f *acquisitionHTTPFixture,
	app *aiWorkbenchApplication, server *httptest.Server, collections *collection.Service, calls, plannerCalls *atomic.Int32,
) {
	t.Helper()
	product := sharedDescriptionProducts[0]
	owner := product.owner
	binding := saveSharedDescriptionFixtureProduct(t, ctx, app, collections, product)
	require.NoError(t, workstore.InstallListingCopyIntegrationFixture(f.owner))
	require.NoError(t, f.owner.Exec("GRANT SELECT, INSERT ON ai_workbench.isolated_listing_copy_plans, ai_workbench.isolated_listing_copy_claims TO ai_workbench_runtime").Error)
	member := "member-" + owner.OrganizationID + "-" + owner.ActorID
	identity := authidentity.AuthenticatedIdentity{TenantID: owner.OrganizationID, EffectiveOrganizationID: owner.OrganizationID,
		UserID: owner.ActorID, EffectiveMemberID: member, Roles: []string{"listingkit_admin"}, TokenExpiresAt: time.Now().Add(time.Hour)}
	actor, err := (productReviewCapabilityBinder{}).Bind(authidentity.WithAuthenticatedIdentity(ctx, identity), "Bearer "+owner.ActorID)
	require.NoError(t, err)
	call := func(method, path, key, body string, status int) []byte {
		t.Helper()
		return dualTitleHTTP(t, server, owner, method, path, key, body, status)
	}
	create := workbenchCreateFixtureBody(t, server, owner.ActorID, owner.OrganizationID, aiworkbench.ScopeSelection{Kind: "general"}, false)
	var opened struct{ Conversation aiworkbench.Conversation }
	require.NoError(t, json.Unmarshal(call("POST", workbenchChatBase, uuid.NewString(), create, 200), &opened))
	chatID := opened.Conversation.ID
	chat := workbenchChatBase + "/" + chatID
	count := len(sharedSellingPointsProducts[0].points)
	makeInput := func(selection reviewproposal.ContentSelection) aiworkbench.MessageInput {
		input := workbenchMessageBody{Content: "Generate the requested English text from the saved tumbler facts.",
			BudgetVersion: aicapability.AuthorizedTextBudgetVersion,
			TaskSelection: &aiworkbench.TaskSelection{
				Subject:    aiworkbench.Subject{Kind: binding.ContextKind, ID: binding.ContextID, CatalogVersion: binding.CatalogVersion, PublicationID: binding.PublicationID},
				Capability: aiworkbench.ContentTaskKind, Parameters: selection,
			},
		}
		if selection.SellingPoints {
			input.RequestedSellingPointsCount = &count
		}
		return input.input()
	}
	points := makeInput(reviewproposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true})
	description := makeInput(reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true})
	pointsPrepare, err := app.plan.Admission(actor, owner, chatID, points)
	require.NoError(t, err)
	descriptionPrepare, err := app.plan.Admission(actor, owner, chatID, description)
	require.NoError(t, err)
	fixtureProposal := func(prepare aiworkbench.PlanPreparer) aiworkbench.ExecutionProposal {
		plan, err := prepare(nil, "")
		require.NoError(t, err)
		require.NotNil(t, plan.DirectContent)
		require.NotNil(t, plan.DirectContent.Proposal)
		proposal := *plan.DirectContent.Proposal
		proposal.ConversationID = chatID
		return proposal
	}
	first, second := fixtureProposal(pointsPrepare), fixtureProposal(descriptionPrepare)
	require.True(t, first.ContentSelection.SellingPointsOnly())
	require.True(t, second.ContentSelection.DescriptionOnly())
	msgKey := uuid.NewString()
	command, err := app.store.StageOfflineListingCopy(actor, owner, chatID, msgKey, points, pointsPrepare, &first, "", second, count)
	require.NoError(t, err)
	require.True(t, command.DirectContentAccepted())
	require.Empty(t, command.PlannerInvocationID)
	credentials := app.agent.config.ChannelCredentials.(*dualTenantTitleSecrets)
	requireSettled := func(task workbenchTaskView) {
		t.Helper()
		require.Len(t, task.UsageReceipts, 1, "task %s/%s/%s, %d SDK calls, %d secret reads",
			task.State, task.AgentPhase, task.Reason, calls.Load(), credentials.reads.Load())
		receipt := task.UsageReceipts[0]
		require.True(t, receipt.SettlementConfirmed, "task %s/%s/%s, notSent=%t, usageKnown=%t, %d SDK calls, %d secret reads",
			task.State, task.AgentPhase, task.Reason, receipt.NotSent, receipt.UsageKnown, calls.Load(), credentials.reads.Load())
	}
	before := snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID)
	require.Contains(t, string(call("GET", chat, "", "", 200)), command.AssistantMessageID)
	require.Zero(t, calls.Load())
	require.Zero(t, credentials.reads.Load())
	require.Equal(t, before, snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID))
	authorize := func(ctx context.Context, proposal aiworkbench.ExecutionProposal) error {
		i, err := app.agent.freshChatIdentity(ctx)
		if err != nil {
			return err
		}
		b, err := app.agent.workbenchProposalBinding(ctx, i, proposal)
		if err != nil {
			return err
		}
		if b != binding {
			return aiworkbench.ErrRevisionMismatch
		}
		return nil
	}
	claim := func(commandKey string, continuation bool) (string, string) {
		t.Helper()
		proposalID, taskKey, mayCreate, err := app.store.ClaimOfflineListingCopy(actor, owner, chatID, commandKey, member, uuid.NewString(),
			continuation, authorize, app.agent.store.Lookup)
		require.NoError(t, err)
		require.True(t, mayCreate)
		return proposalID, taskKey
	}
	firstID, firstKey := claim(msgKey, false)
	require.Equal(t, command.ProposalID, firstID)
	confirmPath := func(id string) string { return chat + "/proposals/" + id + "/confirm" }
	var firstResult struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(call("POST", confirmPath(firstID), firstKey, "", 200), &firstResult))
	require.NotEmpty(t, firstResult.Task.ID)
	require.NoError(t, json.Unmarshal(call("GET", workbenchTaskBase+"/"+firstResult.Task.ID, "", "", 200), &firstResult))
	requireSettled(firstResult.Task)
	require.EqualValues(t, 1, calls.Load())
	firstReads := credentials.reads.Load()
	require.Positive(t, firstReads)
	var frozenFields string
	require.NoError(t, f.owner.Raw("SELECT fields::text FROM ai_workbench.isolated_listing_copy_plans WHERE organization_id=? AND actor_id=? AND command_key=?", owner.OrganizationID, owner.ActorID, msgKey).Scan(&frozenFields).Error)
	var fields [3]struct{ ProposalID, ExecutionKey string }
	require.NoError(t, json.Unmarshal([]byte(frozenFields), &fields))
	frozenSecond := fields[2]
	require.NotEmpty(t, frozenSecond.ProposalID)
	require.NotEmpty(t, frozenSecond.ExecutionKey)
	firstLedger := snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID)
	require.Contains(t, string(call("POST", confirmPath(firstID), firstKey, "", 200)), firstResult.Task.ID)
	call("POST", confirmPath(frozenSecond.ProposalID), frozenSecond.ExecutionKey, "", 409)
	require.EqualValues(t, 1, calls.Load())
	require.Equal(t, firstReads, credentials.reads.Load())
	require.Equal(t, firstLedger, snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID))
	if strings.HasSuffix(t.Name(), "/reuse-pending") {
		// A later request can refer to an existing pending selling-points
		// review. Only its missing description should get a new task.
		var pending struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(call("POST", workbenchTaskBase+"/"+firstResult.Task.ID+"/review", uuid.NewString(), "", 200), &pending))
		require.NotEmpty(t, pending.Task.ReviewID)
		path := titleBasePath + "/" + pending.Task.ReviewID
		review := titleCall(t, server, "GET", path, owner.ActorID, owner.OrganizationID, "", "", 200)
		require.Equal(t, "pending", review.State)
		require.NotNil(t, review.Content)
		require.Len(t, review.Content.After, 1)
		require.Equal(t, "selling_points", review.Content.After[0].Field)
		nextKey := uuid.NewString()
		next, err := app.store.StageOfflineListingCopy(actor, owner, chatID, nextKey, description, descriptionPrepare, nil, pending.Task.ReviewID, second, count)
		require.NoError(t, err)
		id, execution := claim(nextKey, false)
		require.Equal(t, next.ProposalID, id)
		require.NotEqual(t, frozenSecond.ProposalID, id)
		require.Equal(t, firstReads, credentials.reads.Load())
		require.Equal(t, firstLedger, snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID))
		var generated struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(call("POST", confirmPath(id), execution, "", 200), &generated))
		require.NotEmpty(t, generated.Task.ID)
		taskPath := workbenchTaskBase + "/" + generated.Task.ID
		require.NoError(t, json.Unmarshal(call("GET", taskPath, "", "", 200), &generated))
		requireSettled(generated.Task)
		settled := snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID)
		afterReads := credentials.reads.Load()
		p, key, create, err := app.store.ClaimOfflineListingCopy(actor, owner, chatID, nextKey, member, uuid.NewString(), true, authorize, app.agent.store.Lookup)
		require.NoError(t, err)
		require.False(t, create)
		require.Equal(t, id, p)
		require.Equal(t, execution, key)
		require.Contains(t, string(call("POST", confirmPath(id), execution, "", 200)), generated.Task.ID)
		reopened := titleCall(t, server, "GET", path, owner.ActorID, owner.OrganizationID, "", "", 200)
		require.Equal(t, review, reopened)
		reviewSharedDescriptionFixture(t, ctx, app, server, product, binding, taskPath)
		require.EqualValues(t, 2, calls.Load())
		require.Zero(t, plannerCalls.Load())
		require.Equal(t, afterReads, credentials.reads.Load())
		require.Equal(t, settled, snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID))
		t.Log("reused one pending selling-points review, generated only the missing description, and reopened the exact applied version without sending again")
		return
	}
	secondID, secondKey := claim(msgKey, true)
	require.Equal(t, frozenSecond.ProposalID, secondID)
	require.Equal(t, frozenSecond.ExecutionKey, secondKey)
	// The same page may also contain a later, independent single-task request.
	// Only that request can expose a version change, never the split command.
	changes := make(map[chatContentReviewLink]*chatVersionChange)
	links := func(query string) []chatContentReviewLink {
		t.Helper()
		var page struct {
			ContentReviewLinks                           []chatContentResult
			ContentSubmissionLinks, ContentProgressLinks []chatContentReviewLink
		}
		require.NoError(t, json.Unmarshal(call("GET", chat+query, "", "", 200), &page))
		require.Empty(t, page.ContentSubmissionLinks, "a split field never becomes an ordinary submission")
		require.Empty(t, page.ContentProgressLinks, "a split field must not be shown as an ordinary task")
		clear(changes)
		var out []chatContentReviewLink
		for _, link := range page.ContentReviewLinks {
			out = append(out, link.chatContentReviewLink)
			if link.Summary != nil && link.Summary.VersionChange != nil {
				require.NotEqual(t, command.AssistantMessageID, link.AssistantMessageID, "split plans cannot supply a Chat version edge")
				changes[link.chatContentReviewLink] = link.Summary.VersionChange
			}
		}
		return out
	}
	change := func(path string, value string) {
		t.Helper()
		tx := f.owner.Exec("UPDATE ai_workbench.isolated_listing_copy_plans SET fields=jsonb_set(fields,?::text[],to_jsonb(?::text)) WHERE organization_id=? AND actor_id=? AND command_key=?", path, value, owner.OrganizationID, owner.ActorID, msgKey)
		require.NoError(t, tx.Error)
		require.EqualValues(t, 1, tx.RowsAffected)
	}
	if strings.HasSuffix(t.Name(), "/after-points") {
		ref := catalog.SnapshotIdentity{TenantID: owner.OrganizationID, ProductKey: binding.ProductKey}
		base, err := app.agent.snapshots.GetCurrentSnapshot(ctx, ref)
		require.NoError(t, err)
		pointsProduct := sharedSellingPointsProducts[0]
		pointsProduct.sharedDescriptionFixtureProduct = product
		reviewSharedSellingPointsFixture(t, ctx, app, server, pointsProduct, binding, workbenchTaskBase+"/"+firstResult.Task.ID)
		v2, err := app.agent.snapshots.GetCurrentSnapshot(ctx, ref)
		require.NoError(t, err)
		require.Equal(t, base.Version+1, v2.Version)
		require.Equal(t, product.title, v2.Snapshot.Title)
		require.Equal(t, product.facts, v2.Snapshot.Description)

		// Open the original review through the real task and the GET conversation page.
		var firstReceipt struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(call("GET", workbenchTaskBase+"/"+firstResult.Task.ID, "", "", 200), &firstReceipt))
		require.Equal(t, "applied", firstReceipt.Task.ReviewState)
		require.NotEmpty(t, firstReceipt.Task.ReviewID)
		original := chatContentReviewLink{AssistantMessageID: command.AssistantMessageID, ProposalID: firstID, TaskID: firstResult.Task.ID, ReviewID: firstReceipt.Task.ReviewID}
		require.Equal(t, []chatContentReviewLink{original}, links(""))

		status, raw, err := acquisitionHTTPRequest(server, "POST", confirmPath(secondID), owner.ActorID, owner.OrganizationID, secondKey, "")
		require.NoError(t, err)
		_, found, err := app.store.LookupTask(actor, owner, chatID, secondID, secondKey)
		require.NoError(t, err)
		t.Logf("claimed on v%d; after points applied to v%d confirm of old description status=%d taskFound=%t sdkCalls=%d", base.Version, v2.Version, status, found, calls.Load())
		require.Equal(t, 409, status)
		require.Contains(t, string(raw), "PROPOSAL_STALE")
		require.False(t, found)
		require.Equal(t, firstReads, credentials.reads.Load())
		require.Equal(t, firstLedger, snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID))
		require.EqualValues(t, 1, calls.Load())
		var current struct{ Subject aiworkbench.Subject }
		require.NoError(t, json.Unmarshal(call("GET", workbenchSubjectBase+"/own_product/"+binding.ContextID, "", "", 200), &current))
		require.Equal(t, binding.ContextID, current.Subject.ID)
		require.Equal(t, fmt.Sprint(v2.Version), current.Subject.CatalogVersion)
		require.NotEqual(t, binding.PublicationID, current.Subject.PublicationID)
		body, err := json.Marshal(workbenchMessageBody{Content: "Write an English description from the saved tumbler facts.",
			BudgetVersion: aicapability.AuthorizedTextBudgetVersion, PrepareProductContent: true,
			TaskSelection: &aiworkbench.TaskSelection{Subject: current.Subject, Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true}}})
		require.NoError(t, err)
		var fresh struct{ ProposalID string }
		reqKey := uuid.NewString()
		require.NoError(t, json.Unmarshal(call("POST", chat+"/messages", reqKey, string(body), 200), &fresh))
		require.NotEmpty(t, fresh.ProposalID)
		require.NotEqual(t, secondID, fresh.ProposalID)
		frozen, err := app.store.GetProposal(ctx, owner, fresh.ProposalID)
		require.NoError(t, err)
		require.True(t, frozen.UsesNativeDescriptionExecution())
		require.Equal(t, current.Subject.CatalogVersion, frozen.CatalogVersion)
		require.Equal(t, current.Subject.PublicationID, frozen.PublicationID)
		require.Equal(t, firstReads, credentials.reads.Load())
		require.Equal(t, firstLedger, snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID))
		var reply struct{ Task workbenchTaskView }
		key := uuid.NewString()
		require.NoError(t, json.Unmarshal(call("POST", confirmPath(fresh.ProposalID), key, "", 200), &reply))
		require.NotEmpty(t, reply.Task.ID)
		path := workbenchTaskBase + "/" + reply.Task.ID
		require.NoError(t, json.Unmarshal(call("GET", path, "", "", 200), &reply))
		t.Logf("new explicit single-field v2 request: state=%s reason=%s usageReceipts=%d sdkCalls=%d", reply.Task.State, reply.Task.Reason, len(reply.Task.UsageReceipts), calls.Load())
		requireSettled(reply.Task)
		require.EqualValues(t, 2, calls.Load())
		settled := snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID)
		reads := credentials.reads.Load()
		source, err := app.agent.ownSource(actor, identity, binding.ContextID, nil)
		require.NoError(t, err)
		require.Equal(t, current.Subject.CatalogVersion, source.Binding.CatalogVersion)

		var pending struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(call("POST", path+"/review", uuid.NewString(), "", 200), &pending))
		require.NotEmpty(t, pending.Task.ReviewID)
		newCmd, err := app.store.GetCommand(ctx, owner, reqKey)
		require.NoError(t, err)
		next := chatContentReviewLink{AssistantMessageID: newCmd.AssistantMessageID, ProposalID: fresh.ProposalID, TaskID: reply.Task.ID, ReviewID: pending.Task.ReviewID}
		require.NotEqual(t, original.AssistantMessageID, next.AssistantMessageID)
		require.NotEqual(t, original.ReviewID, next.ReviewID)
		both := []chatContentReviewLink{original, next}
		require.Equal(t, both, links(""))
		require.Equal(t, []chatContentReviewLink{next}, links("?limit=1"))
		require.Empty(t, changes, "independent description is still pending")
		for _, item := range both {
			read := titleCall(t, server, "GET", titleBasePath+"/"+item.ReviewID, owner.ActorID, owner.OrganizationID, "", "", 200)
			require.Equal(t, binding.ProductKey, read.Input.ProductKey)
			if item == original {
				require.NotNil(t, read.Receipt)
				require.Equal(t, v2.Version, read.Receipt.ProductVersion)
				require.Equal(t, "applied", read.State)
			} else {
				require.Equal(t, "pending", read.State)
				require.Nil(t, read.Receipt)
				require.Equal(t, v2.Version, read.Input.BaseVersion)
			}
		}
		for _, other := range []aiworkbench.Scope{sharedDescriptionProducts[1].owner, {ActorID: "operator", OrganizationID: owner.OrganizationID}} {
			status, raw, err := acquisitionHTTPRequest(server, "GET", chat, other.ActorID, other.OrganizationID, "", "")
			require.NoError(t, err)
			require.Contains(t, []int{401, 403, 404}, status)
			require.NotContains(t, string(raw), next.ReviewID)
			require.NotContains(t, string(raw), original.ReviewID)
			t.Logf("other actor conversation read denied HTTP %d", status)
		}
		f.grants.revoked.Store(true)
		status, raw, err = acquisitionHTTPRequest(server, "GET", chat, owner.ActorID, owner.OrganizationID, "", "")
		f.grants.revoked.Store(false)
		require.NoError(t, err)
		require.NotContains(t, string(raw), next.ReviewID)
		require.NotContains(t, string(raw), original.ReviewID)
		require.Contains(t, []int{403, 404}, status)
		// Only the test plan changes. A mismatched second proposal cannot prove the pair.
		change("{2,ProposalID}", next.ProposalID)
		require.Equal(t, []chatContentReviewLink{next}, links(""))
		change("{2,ProposalID}", secondID)
		require.Equal(t, both, links(""))

		reviewSharedDescriptionFixture(t, ctx, app, server, product, source.Binding, path)
		require.Equal(t, both, links(""))
		v3, err := app.agent.snapshots.GetCurrentSnapshot(ctx, ref)
		require.NoError(t, err)
		want := base.Snapshot
		want.SellingPoints = pointsProduct.points
		want.Description = product.description
		require.Equal(t, want, v3.Snapshot)
		require.Equal(t, v2.Version+1, v3.Version)
		require.Len(t, changes, 1)
		require.NotNil(t, changes[next])
		require.Equal(t, current.Subject, changes[next].Before)
		for _, item := range both {
			var opened struct{ Task workbenchTaskView }
			require.NoError(t, json.Unmarshal(call("GET", workbenchTaskBase+"/"+item.TaskID, "", "", 200), &opened))
			task := opened.Task
			require.True(t, task.ProjectionAvailable && task.ProductDetailsAvailable)
			require.Equal(t, item.ProposalID, task.ProposalID)
			require.Equal(t, item.ReviewID, task.ReviewID)
			require.Equal(t, "applied", task.ReviewState)
			read := titleCall(t, server, "GET", titleBasePath+"/"+item.ReviewID, owner.ActorID, owner.OrganizationID, "", "", 200)
			require.NotNil(t, read.Receipt)
			require.NotNil(t, read.Execution)
			require.NotNil(t, task.TaskSelection)
			require.Equal(t, task.AgentRunID, read.Execution.RunID)
			require.Equal(t, task.ProductKey, read.Execution.Binding.ProductKey)
			require.Equal(t, task.TaskSelection.Subject.CatalogVersion, read.Execution.Binding.CatalogVersion)
			require.Equal(t, task.TaskSelection.Subject.PublicationID, read.Execution.Binding.PublicationID)
			require.Equal(t, task.TaskSelection.Parameters, read.Execution.ContentSelection.WithoutExecutionConstraints())
			require.Equal(t, read.Input.BaseVersion+1, read.Receipt.ProductVersion)
			if item == next {
				wantAfter := current.Subject
				wantAfter.CatalogVersion = fmt.Sprint(v3.Version)
				wantAfter.PublicationID = read.Receipt.PublicationID
				require.Equal(t, wantAfter, changes[next].After)
			}
		}
		require.Contains(t, string(call("POST", confirmPath(fresh.ProposalID), key, "", 200)), reply.Task.ID)
		require.Contains(t, string(call("POST", confirmPath(firstID), firstKey, "", 200)), firstResult.Task.ID)
		require.EqualValues(t, 2, calls.Load())
		require.Zero(t, plannerCalls.Load())
		require.Equal(t, reads, credentials.reads.Load())
		require.Equal(t, settled, snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID))
		t.Logf("exact old T1 guard, explicit missing description on fresh version only: v%d -> v%d -> v%d; title unchanged, points preserved; calls=%d planner=%d; original confirmation keys replayed", base.Version, v2.Version, v3.Version, calls.Load(), plannerCalls.Load())
		return
	}
	call("POST", confirmPath(secondID), uuid.NewString(), "", 409)
	call("POST", confirmPath(secondID), firstKey, "", 409)
	other := sharedDescriptionProducts[1].owner
	foreignBefore := snapshotOrganizationResourceLedger(t, f.owner, other.OrganizationID)
	foreignStatus, _, err := acquisitionHTTPRequest(server, "POST", confirmPath(secondID), other.ActorID, other.OrganizationID, secondKey, "")
	require.NoError(t, err)
	require.Contains(t, []int{403, 404}, foreignStatus)
	require.Equal(t, foreignBefore, snapshotOrganizationResourceLedger(t, f.owner, other.OrganizationID))
	f.grants.revoked.Store(true)
	revokedStatus, _, err := acquisitionHTTPRequest(server, "POST", confirmPath(secondID), owner.ActorID, owner.OrganizationID, secondKey, "")
	f.grants.revoked.Store(false)
	require.NoError(t, err)
	require.Contains(t, []int{403, 404}, revokedStatus)
	_, found, err := app.store.LookupTask(actor, owner, chatID, secondID, secondKey)
	require.NoError(t, err)
	require.False(t, found)
	require.Equal(t, firstLedger, snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID))
	require.Equal(t, firstReads, credentials.reads.Load())

	if strings.HasSuffix(t.Name(), "/source-expired") {
		body, err := json.Marshal(workbenchMessageBody{
			Content:                     "Prepare two distinct selling points from the same evidence",
			BudgetVersion:               aicapability.AuthorizedTextBudgetVersion,
			RequestedSellingPointsCount: &count,
			TaskSelection:               points.TaskSelection,
		})
		require.NoError(t, err)
		var reply struct{ ProposalID string }
		require.NoError(t, json.Unmarshal(call("POST", chat+"/messages", uuid.NewString(), string(body), 200), &reply))
		require.NotEmpty(t, reply.ProposalID)
		require.NotEqual(t, firstID, reply.ProposalID)
		raw := call("POST", confirmPath(secondID), secondKey, "", 409)
		require.Contains(t, string(raw), "PROPOSAL_STALE")
		_, found, err := app.store.LookupTask(actor, owner, chatID, secondID, secondKey)
		require.NoError(t, err)
		require.False(t, found)
		require.Equal(t, firstReads, credentials.reads.Load())
		require.Equal(t, firstLedger, snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID))
		require.EqualValues(t, 1, calls.Load())
		var ordinary struct{ Task workbenchTaskView }
		ordinaryKey := uuid.NewString()
		require.NoError(t, json.Unmarshal(call("POST", confirmPath(reply.ProposalID), ordinaryKey, "", 200), &ordinary))
		require.NoError(t, json.Unmarshal(call("GET", workbenchTaskBase+"/"+ordinary.Task.ID, "", "", 200), &ordinary))
		require.Len(t, ordinary.Task.UsageReceipts, 1)
		require.True(t, ordinary.Task.UsageReceipts[0].SettlementConfirmed)
		require.EqualValues(t, 2, calls.Load())
		require.Zero(t, plannerCalls.Load())
		t.Log("new ordinary Chat message invalidated the grouped field at the existing T1 source guard before Task, credential, SDK or ledger; original single-field confirm still settled")
		return
	}

	var result struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(call("POST", confirmPath(secondID), secondKey, "", 200), &result))
	require.NotEqual(t, firstResult.Task.ID, result.Task.ID)
	taskPath := workbenchTaskBase + "/" + result.Task.ID
	require.NoError(t, json.Unmarshal(call("GET", taskPath, "", "", 200), &result))
	require.Len(t, result.Task.UsageReceipts, 1)
	if strings.HasSuffix(t.Name(), "/unknown") {
		require.Equal(t, "EXECUTION_OUTCOME_UNKNOWN", result.Task.Reason)
		require.False(t, result.Task.CanResume)
		require.False(t, result.Task.CanReview)
		receipt := result.Task.UsageReceipts[0]
		require.False(t, receipt.UsageKnown)
		original, err := app.agent.config.Ledger.ReadModelInvocation(ctx, owner.OrganizationID, receipt.InvocationID)
		require.NoError(t, err)
		require.Equal(t, result.Task.ID, original.BusinessTaskID)
		require.Equal(t, result.Task.AgentRunID, original.AgentRunID)
		require.Equal(t, aicapability.InvocationDispatched, original.Outcome)
		first, err := app.agent.config.Ledger.ReadModelInvocation(ctx, owner.OrganizationID, firstResult.Task.UsageReceipts[0].InvocationID)
		require.NoError(t, err)
		require.True(t, first.UsageKnown)
		require.NotEqual(t, first.InvocationID, original.InvocationID)
		pending, found, err := app.agent.store.Lookup(actor, agent.Scope{OrganizationID: owner.OrganizationID, ActorID: owner.ActorID}, binding, secondKey)
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, result.Task.AgentRunID, pending.State.RunID)
		require.Equal(t, agent.StopModelUnknown, pending.State.StopReason)
		afterRead := credentials.reads.Load()
		for _, actionKey := range []string{uuid.NewString(), uuid.NewString()} {
			p, key, mayCreate, err := app.store.ClaimOfflineListingCopy(actor, owner, chatID, msgKey, member, actionKey, true, authorize, app.agent.store.Lookup)
			require.NoError(t, err)
			require.False(t, mayCreate)
			require.Equal(t, secondID, p)
			require.Equal(t, secondKey, key)
		}
		for _, cached := range []struct{ id, key, taskID string }{{firstID, firstKey, firstResult.Task.ID}, {secondID, secondKey, result.Task.ID}} {
			require.Contains(t, string(call("POST", confirmPath(cached.id), cached.key, "", 200)), cached.taskID)
		}
		call("GET", chat, "", "", 200)
		call("GET", taskPath, "", "", 200)
		require.Equal(t, afterRead, credentials.reads.Load())
		require.EqualValues(t, 2, calls.Load())
		require.Zero(t, plannerCalls.Load())
		require.Equal(t, firstLedger, snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID))
		t.Log("second field missing provider usage: exact description Task/Run/Invocation stays UNKNOWN, confirmation and repeated continue send neither field again, only the original selling-points ledger debit remains")
		return
	}
	require.True(t, result.Task.UsageReceipts[0].SettlementConfirmed)
	require.NotEqual(t, firstResult.Task.AgentRunID, result.Task.AgentRunID)
	require.EqualValues(t, 2, calls.Load())
	require.Zero(t, plannerCalls.Load())
	payerFor := func(invocationID string) string {
		var payer string
		require.NoError(t, f.owner.Table("ai_invocations").Where("tenant_id=? AND invocation_id=?", owner.OrganizationID, invocationID).Select("shared_dispatch_account").Scan(&payer).Error)
		return payer
	}
	payer := payerFor(firstResult.Task.UsageReceipts[0].InvocationID)
	require.NotEmpty(t, payer)
	require.Equal(t, payer, payerFor(result.Task.UsageReceipts[0].InvocationID))
	var op []string
	require.NoError(t, f.owner.Table("saas_organization_resource_operations").Where("organization_id=? AND operation_type LIKE 'model_point_%'", owner.OrganizationID).Pluck("operation_type", &op).Error)
	require.Equal(t, []string{"model_point_actual_finalize", "model_point_actual_finalize"}, op)
	require.EqualValues(t, 30, firstResult.Task.UsageReceipts[0].Tokens)
	require.EqualValues(t, 30, result.Task.UsageReceipts[0].Tokens)
	var debit, reservations, holds int64
	require.NoError(t, f.owner.Raw("SELECT COALESCE(SUM(consumed),0) FROM saas_organization_resource_buckets WHERE organization_id=? AND resource_type='ai_point'", owner.OrganizationID).Scan(&debit).Error)
	require.EqualValues(t, 100000, debit)
	require.NoError(t, f.owner.Table("saas_organization_resource_reservations").Where("organization_id=?", owner.OrganizationID).Count(&reservations).Error)
	require.NoError(t, f.owner.Table("saas_model_text_risk_holds").Where("organization_id=?", owner.OrganizationID).Count(&holds).Error)
	require.Zero(t, reservations)
	require.Zero(t, holds)
	settled := snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID)
	afterReads := credentials.reads.Load()
	var reviewResult struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(call("POST", taskPath+"/review", uuid.NewString(), "", 200), &reviewResult))
	require.NotEmpty(t, reviewResult.Task.ReviewID)
	view := titleCall(t, server, "GET", titleBasePath+"/"+reviewResult.Task.ReviewID, owner.ActorID, owner.OrganizationID, "", "", 200)
	require.NotNil(t, view.Content)
	require.Len(t, view.Content.After, 1)
	require.Equal(t, "description", view.Content.After[0].Field)
	require.Equal(t, product.description, view.Content.After[0].Value)
	descriptionReviewPath := titleBasePath + "/" + reviewResult.Task.ReviewID
	var firstReview struct{ Task workbenchTaskView }
	firstPath := workbenchTaskBase + "/" + firstResult.Task.ID
	require.NoError(t, json.Unmarshal(call("POST", firstPath+"/review", uuid.NewString(), "", 200), &firstReview))

	want := []chatContentReviewLink{
		{AssistantMessageID: command.AssistantMessageID, ProposalID: firstID, TaskID: firstResult.Task.ID, ReviewID: firstReview.Task.ReviewID},
		{AssistantMessageID: command.AssistantMessageID, ProposalID: secondID, TaskID: result.Task.ID, ReviewID: reviewResult.Task.ReviewID},
	}
	require.Equal(t, want, links(""))
	require.Equal(t, want, links("?limit=1"))
	require.Empty(t, links(fmt.Sprintf("?limit=1&before=%d", command.SourceSequence+1)))
	// Break one member of the proof before filtering. Neither sibling is trustworthy.
	for _, test := range []struct{ path, invalid, valid string }{
		{"{2,ProposalID}", firstID, secondID},
		{"{2,ExecutionKey}", firstKey, secondKey},
	} {
		change(test.path, test.invalid)
		require.Empty(t, links(""))
		change(test.path, test.valid)
	}
	require.Equal(t, want, links(""))
	setVersion := func(version string) {
		t.Helper()
		tx := f.owner.Exec("UPDATE ai_workbench.isolated_listing_copy_plans SET subject=jsonb_set(subject,'{catalogVersion}',to_jsonb(?::text)) WHERE organization_id=? AND actor_id=? AND command_key=?", version, owner.OrganizationID, owner.ActorID, msgKey)
		require.NoError(t, tx.Error)
		require.EqualValues(t, 1, tx.RowsAffected)
	}
	setVersion("999")
	require.Empty(t, links(""))
	setVersion(binding.CatalogVersion)
	require.Equal(t, want, links(""))
	t.Log("one reply, two proven reviews in field order; mismatched proposal, execution key or version suppresses both")
	if strings.HasSuffix(t.Name(), "/description-first") {
		pointsPath := titleBasePath + "/" + firstReview.Task.ReviewID
		pending := titleCall(t, server, "GET", pointsPath, owner.ActorID, owner.OrganizationID, "", "", 200)
		accepted := titleCall(t, server, "POST", pointsPath+"/decisions", owner.ActorID, owner.OrganizationID, uuid.NewString(),
			fmt.Sprintf("{\"action\":\"accept\",\"expected_revision\":%d}", pending.Revision), 200)
		reviewSharedDescriptionFixture(t, ctx, app, server, product, binding, taskPath)
		blocked := call("POST", pointsPath+"/apply", uuid.NewString(), fmt.Sprintf("{\"expected_revision\":%d}", accepted.Revision), 409)
		require.Contains(t, string(blocked), "stale_product_version")
		require.Equal(t, accepted, titleCall(t, server, "GET", pointsPath, owner.ActorID, owner.OrganizationID, "", "", 200))
		require.Equal(t, want, links(""))
		require.EqualValues(t, 2, calls.Load())
		require.Equal(t, afterReads, credentials.reads.Load())
		require.Equal(t, settled, snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID))
		return
	}

	pointsProduct := sharedSellingPointsProducts[0]
	pointsProduct.sharedDescriptionFixtureProduct = product
	reviewSharedSellingPointsFixture(t, ctx, app, server, pointsProduct, binding, firstPath)
	sellingReview := titleBasePath + "/" + firstReview.Task.ReviewID
	require.NotEqual(t, sellingReview, descriptionReviewPath)
	accepted := titleCall(t, server, "POST", descriptionReviewPath+"/decisions", owner.ActorID, owner.OrganizationID, uuid.NewString(),
		fmt.Sprintf("{\"action\":\"accept\",\"expected_revision\":%d}", view.Revision), 200)
	blocked := call("POST", descriptionReviewPath+"/apply", uuid.NewString(), fmt.Sprintf("{\"expected_revision\":%d}", accepted.Revision), 409)
	require.Contains(t, string(blocked), "stale_product_version")
	require.Equal(t, want, links(""))
	require.Contains(t, string(call("POST", confirmPath(secondID), secondKey, "", 200)), result.Task.ID)
	call("GET", chat, "", "", 200)
	require.EqualValues(t, 2, calls.Load())
	require.Equal(t, afterReads, credentials.reads.Load())
	require.Equal(t, settled, snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID))
	t.Log("early confirm, wrong stable key and revoked member blocked before T1; same confirmed field identity produced its own description on the existing ADK payer and Review; GET and same-key replay sent nothing")
}
