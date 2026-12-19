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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	qualification "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
)

type sharedSellingPointsFixtureProduct struct {
	sharedDescriptionFixtureProduct
	points []string
}

var sharedSellingPointsProducts = []sharedSellingPointsFixtureProduct{
	{
		sharedDescriptionFixtureProduct: sharedDescriptionFixtureProduct{
			owner: aiworkbench.Scope{OrganizationID: "A", ActorID: "admin2"},
			title: "Alpine 600 mL fixture tumbler", facts: "600 mL stainless-steel tumbler.",
			inputTokens: 20, outputTokens: 10, debit: 50_000,
		},
		points: []string{"Holds 600 mL.", "Stainless-steel construction."},
	},
	{
		sharedDescriptionFixtureProduct: sharedDescriptionFixtureProduct{
			owner:       aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"},
			title:       "Harbor 750 mL fixture tumbler",
			facts:       "750 mL ceramic tumbler with a screw-top lid. The cup is 21 cm high and weighs 350 g empty.",
			inputTokens: 31, outputTokens: 8, debit: 55_000,
		},
		points: []string{"Holds 750 mL.", "Ceramic construction.", "Screw-top lid.", "Cup body is 21 cm high.", "Weighs 350 g empty."},
	},
	{
		sharedDescriptionFixtureProduct: sharedDescriptionFixtureProduct{
			owner: aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"},
			title: "Trail 450 mL fixture tumbler", facts: "450 mL glass tumbler.",
		},
		points: []string{"Holds 450 mL.", "Glass construction."},
	},
}

func isSharedSellingPointsAcceptance(t *testing.T) bool {
	return t.Name() == formalAcquisitionTitleFixture+"shared-selling-points-release" || strings.HasPrefix(t.Name(), formalAcquisitionTitleFixture+"listing-copy/")
}

func configureSharedSellingPointsFixture(t *testing.T, settings *ProductAgentDependencies) {
	t.Helper()
	configureSharedDescriptionFixture(t, settings)
	settings.platformTextSellingPoints = true
	routes := settings.PlatformChannels.Reader.(dualTenantTitleRoutes)
	publication, err := routes.Current(t.Context(), qualification.PlatformTextDefaultScope())
	require.NoError(t, err)
	for _, org := range []string{"A", "B"} {
		grant := qualification.PlatformTextPurposeGrant{Enabled: true, PublicationRevision: publication.ID,
			Model: qualification.PlatformTextDefaultReference(publication.ID), ValidUntil: publication.Payload.PlatformTextDefault.ValidUntil}
		publishDualTenantTitleFixture(t, routes.store, qualification.PlatformTextSellingPointsScope(org), qualification.NoRevision,
			qualification.Payload{PlatformTextSellingPointsGrant: &grant})
	}
}

func sharedSellingPointsFixtureTransport(t *testing.T, calls *atomic.Int32) http.RoundTripper {
	return sharedSellingPointsTransport(t, calls, sharedSellingPointsProducts)
}

func sharedSellingPointsTransport(t *testing.T, calls *atomic.Int32, products []sharedSellingPointsFixtureProduct) http.RoundTripper {
	transport := &sharedDescriptionTransport{}
	transport.acquisitionHTTPTransport = func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "https", r.URL.Scheme)
		require.Contains(t, r.URL.Host, ".cn-beijing.maas.aliyuncs.com")
		require.Equal(t, "/compatible-mode/v1/responses", r.URL.Path)
		var wire map[string]json.RawMessage
		require.NoError(t, json.NewDecoder(r.Body).Decode(&wire))
		require.JSONEq(t, `"qwen4-max"`, string(wire["model"]))
		require.JSONEq(t, `{"effort":"none"}`, string(wire["reasoning"]))
		require.JSONEq(t, `false`, string(wire["store"]))
		require.JSONEq(t, `false`, string(wire["background"]))
		require.NotContains(t, wire, "tools")
		require.NotContains(t, wire, "text")
		var raw string
		require.NoError(t, json.Unmarshal(wire["input"], &raw))
		var input struct {
			WorkContext struct {
				Language string
				Count    int
			}
			Canonical canonicalinspect.Output
		}
		require.NoError(t, json.Unmarshal([]byte(raw), &input))
		require.Equal(t, "en-US", input.WorkContext.Language)
		require.Len(t, input.Canonical.Snapshot.Sources, 1)
		for _, product := range products {
			if input.Canonical.Snapshot.Title != product.title {
				continue
			}
			require.Contains(t, raw, product.facts)
			require.Equal(t, len(product.points), input.WorkContext.Count)
			n := calls.Add(1)
			require.LessOrEqual(t, n, int32(len(products)), "no duplicate send")
			answer, err := json.Marshal(product.points)
			require.NoError(t, err)
			usage := ""
			if product.debit > 0 {
				usage = fmt.Sprintf(`,"usage":{"input_tokens":%d,"output_tokens":%d,"total_tokens":%d}`,
					product.inputTokens, product.outputTokens, product.inputTokens+product.outputTokens)
			}
			payload := fmt.Sprintf(`{"id":"shared-selling-points-%d","model":"qwen4-max","service_tier":"default","status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}]%s}`, n, string(answer), usage)
			if hook := transport.beforeResponse.Swap(nil); hook != nil {
				(*hook)()
			}
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}},
				Body: io.NopCloser(strings.NewReader(payload)), Request: r}, nil
		}
		return nil, fmt.Errorf("unexpected synthetic Catalog title: %q", input.Canonical.Snapshot.Title)
	}
	return transport
}

func exerciseSharedSellingPointsFixture(t *testing.T, ctx context.Context, f *acquisitionHTTPFixture,
	app *aiWorkbenchApplication, server *httptest.Server, collections *collection.Service, acquiredB agent.Binding, calls, plannerCalls *atomic.Int32,
) {
	t.Helper()
	publication, err := app.agent.config.PlatformChannels.Reader.Current(ctx, qualification.PlatformTextDefaultScope())
	require.NoError(t, err)
	published := publication.Payload.PlatformTextDefault
	require.NotNil(t, published)
	credentials := app.agent.config.ChannelCredentials.(*dualTenantTitleSecrets)
	open := func(owner aiworkbench.Scope) string {
		t.Helper()
		body := workbenchCreateFixtureBody(t, server, owner.ActorID, owner.OrganizationID, aiworkbench.ScopeSelection{Kind: "general"}, false)
		var opened struct{ Conversation aiworkbench.Conversation }
		require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "POST", workbenchChatBase, uuid.NewString(), body, 200), &opened))
		return workbenchChatBase + "/" + opened.Conversation.ID
	}

	for index, product := range sharedSellingPointsProducts {
		owner := product.owner
		binding := saveSharedDescriptionFixtureProduct(t, ctx, app, collections, product.sharedDescriptionFixtureProduct)
		other := sharedSellingPointsProducts[1].owner
		if owner.OrganizationID == other.OrganizationID {
			other = sharedSellingPointsProducts[0].owner
		}
		before := snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID)
		otherBefore := snapshotOrganizationResourceLedger(t, f.owner, other.OrganizationID)
		readsBefore := credentials.reads.Load()
		count := len(product.points)
		body, err := json.Marshal(workbenchMessageBody{
			Content:                     "Write English selling points from the facts of the saved product.",
			BudgetVersion:               aicapability.AuthorizedTextBudgetVersion,
			RequestedSellingPointsCount: &count,
			TaskSelection: &aiworkbench.TaskSelection{
				Subject:    aiworkbench.Subject{Kind: binding.ContextKind, ID: binding.ContextID, CatalogVersion: binding.CatalogVersion, PublicationID: binding.PublicationID},
				Capability: aiworkbench.ContentTaskKind,
				Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", SellingPoints: true},
			},
		})
		require.NoError(t, err)
		prepare := func(chat string) string {
			t.Helper()
			key := uuid.NewString()
			var reply struct {
				ProposalID string
				Proposal   workbenchProposalCard
			}
			require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "POST", chat+"/messages", key, string(body), 200), &reply))
			require.NotEmpty(t, reply.ProposalID)
			require.True(t, reply.Proposal.ExecutionAuthorized)
			require.Equal(t, count, reply.Proposal.SellingPointsCount)
			require.Empty(t, reply.Proposal.EstimatedMicropoints)
			require.Empty(t, reply.Proposal.MaximumMicropoints)
			proposal, err := app.store.GetProposal(ctx, owner, reply.ProposalID)
			require.NoError(t, err)
			require.True(t, proposal.UsesNativeSellingPointsExecution())
			command, err := app.store.GetCommand(ctx, owner, key)
			require.NoError(t, err)
			require.True(t, command.DirectContentAccepted())
			require.Empty(t, command.PlannerInvocationID)
			return chat + "/proposals/" + reply.ProposalID + "/confirm"
		}
		chat := open(owner)
		require.Contains(t, string(dualTitleHTTP(t, server, owner, "GET", chat, "", "", 200)), `"nativeSellingPointsAvailable":true`)
		if index == 0 {
			foreignChat := open(other)
			status, raw, err := acquisitionHTTPRequest(server, "POST", foreignChat+"/messages", other.ActorID, other.OrganizationID, uuid.NewString(), string(body))
			require.NoError(t, err)
			require.GreaterOrEqual(t, status, 400, string(raw))
			var noCount workbenchMessageBody
			require.NoError(t, json.Unmarshal(body, &noCount))
			noCount.RequestedSellingPointsCount = nil
			unready, err := json.Marshal(noCount)
			require.NoError(t, err)
			dualTitleHTTP(t, server, owner, "POST", chat+"/messages", uuid.NewString(), string(unready), 400)
		}
		path := prepare(chat)
		if index == 0 {
			verificationChat := open(owner)
			checkSharedSellingPointsVerificationIsolation(t, server, app, owner, verificationChat, path, string(body))
		}
		require.Equal(t, readsBefore, credentials.reads.Load())
		require.EqualValues(t, index, calls.Load())
		require.Equal(t, before, snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID))

		confirmKey := uuid.NewString()
		var reply struct{ Task workbenchTaskView }
		var confirmed []byte
		if index == 0 {
			title := dualTitlePrepare(t, ctx, app, server, other, open(other),
				dualTitleRequest(t, acquiredB, "Write an English title using the saved facts. Keep the original product name."))
			confirmed = confirmSellingPointsWithCompetingTitle(t, f, app, server, owner, path, confirmKey, other, title, calls)
		} else {
			confirmed = dualTitleHTTP(t, server, owner, "POST", path, confirmKey, "", 200)
		}
		require.NoError(t, json.Unmarshal(confirmed, &reply))
		require.NotEmpty(t, reply.Task.ID)
		taskPath := workbenchTaskBase + "/" + reply.Task.ID
		require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "GET", taskPath, "", "", 200), &reply))
		require.EqualValues(t, index+1, calls.Load())
		require.Len(t, reply.Task.UsageReceipts, 1)
		receipt := reply.Task.UsageReceipts[0]
		fact, err := app.agent.config.Ledger.ReadModelInvocation(ctx, owner.OrganizationID, receipt.InvocationID)
		require.NoError(t, err)
		require.Equal(t, reply.Task.ID, fact.BusinessTaskID)
		require.Equal(t, reply.Task.AgentRunID, fact.AgentRunID)
		require.Equal(t, published.Profile.CredentialVersion, fact.CredentialReference)
		require.Equal(t, published.Profile.OfficialTariff, fact.OfficialTariff)
		require.Equal(t, aicapability.InvocationDirectSettlementV1, fact.SettlementVersion)
		require.Equal(t, aicapability.TextEstimate{}, fact.TextEstimate)
		var payer string
		require.NoError(t, f.owner.Table("ai_invocations").Where("tenant_id=? AND invocation_id=?", owner.OrganizationID, receipt.InvocationID).
			Select("shared_dispatch_account").Scan(&payer).Error)
		require.Equal(t, published.Policy.Account, payer)
		task, err := app.store.GetTask(ctx, owner, reply.Task.ID)
		require.NoError(t, err)
		var request agent.Request
		require.NoError(t, json.Unmarshal(task.ExecutionRequest, &request))
		require.Equal(t, agent.RuntimeADKNativeContentV1, request.RuntimeVersion)
		require.Equal(t, agentconfig.NativeSellingPointsPromptVersion, request.PromptVersion)
		require.Equal(t, binding, request.Binding)
		require.Empty(t, request.BudgetVersion)
		require.Empty(t, request.EstimatedTextApproval)

		after := snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID)
		require.Equal(t, otherBefore, snapshotOrganizationResourceLedger(t, f.owner, other.OrganizationID))
		readsAfter := credentials.reads.Load()
		if product.debit == 0 {
			require.False(t, reply.Task.CanReview)
			require.False(t, fact.UsageKnown)
			require.Equal(t, aicapability.InvocationDispatched, fact.Outcome)
			run, found, err := app.agent.store.Lookup(ctx, agent.Scope{OrganizationID: owner.OrganizationID, ActorID: owner.ActorID}, binding, task.ExecutionRequestKey)
			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, agent.StopModelUnknown, run.State.StopReason)
			require.Equal(t, before, after)
		} else {
			require.True(t, receipt.UsageKnown && receipt.SettlementConfirmed)
			require.EqualValues(t, product.inputTokens+product.outputTokens, receipt.Tokens)
			var debit, reservations, holds int64
			require.NoError(t, f.owner.Raw("SELECT consumed FROM saas_organization_resource_buckets WHERE organization_id=? AND resource_type='ai_point'", owner.OrganizationID).Scan(&debit).Error)
			require.Equal(t, product.debit, debit)
			require.NoError(t, f.owner.Table("saas_organization_resource_reservations").Where("organization_id=?", owner.OrganizationID).Count(&reservations).Error)
			require.NoError(t, f.owner.Table("saas_model_text_risk_holds").Where("organization_id=?", owner.OrganizationID).Count(&holds).Error)
			require.Zero(t, reservations)
			require.Zero(t, holds)
			var operations []string
			require.NoError(t, f.owner.Table("saas_organization_resource_operations").Where("organization_id=? AND operation_type LIKE 'model_point_%'", owner.OrganizationID).Pluck("operation_type", &operations).Error)
			require.Equal(t, []string{"model_point_actual_finalize"}, operations)
		}
		if index == 0 {
			queued := prepare(chat)
			pendingClaim := prepare(chat)
			routes := app.agent.config.PlatformChannels.Reader.(dualTenantTitleRoutes)
			scope := qualification.PlatformTextSellingPointsScope(owner.OrganizationID)
			grant, err := routes.Current(ctx, scope)
			require.NoError(t, err)
			disabled := *grant.Payload.PlatformTextSellingPointsGrant
			disabled.Enabled = false
			var claimedID atomic.Pointer[string]
			var readsAtWithdrawal atomic.Int32
			revoke := func(invocation aicapability.InvocationRecord) {
				require.Equal(t, owner.OrganizationID, invocation.TenantID)
				claimedID.Store(&invocation.InvocationID)
				readsAtWithdrawal.Store(credentials.reads.Load())
				publishDualTenantTitleFixture(t, routes.store, scope, grant.ID, qualification.Payload{PlatformTextSellingPointsGrant: &disabled})
			}
			app.agent.config.Ledger.(*sharedDescriptionClaimFixture).afterClaim.Store(&revoke)
			var blocked struct{ Task workbenchTaskView }
			require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "POST", pendingClaim, uuid.NewString(), "", 200), &blocked))
			require.NotEmpty(t, blocked.Task.ID)
			require.False(t, blocked.Task.CanReview)
			require.NotNil(t, claimedID.Load(), "payer claim callback not reached: task=%s/%s/%s, receipts=%d, secret reads=%d",
				blocked.Task.State, blocked.Task.AgentPhase, blocked.Task.Reason, len(blocked.Task.UsageReceipts), credentials.reads.Load())
			blockedFact, err := app.agent.config.Ledger.ReadModelInvocation(ctx, owner.OrganizationID, *claimedID.Load())
			require.NoError(t, err)
			require.Equal(t, blocked.Task.ID, blockedFact.BusinessTaskID)
			require.True(t, blockedFact.NotSent())
			readsAfter = readsAtWithdrawal.Load()
			require.Equal(t, readsAfter, credentials.reads.Load())
			page := string(dualTitleHTTP(t, server, owner, "GET", chat, "", "", 200))
			require.NotContains(t, page, `"nativeSellingPointsAvailable":true`)
			require.Contains(t, page, `"nativeAcquisitionTitleAvailable":true`)
			require.Contains(t, page, `"nativeDescriptionAvailable":true`)
			dualTitleHTTP(t, server, owner, "POST", queued, uuid.NewString(), "", 503)
			dualTitleHTTP(t, server, owner, "POST", chat+"/messages", uuid.NewString(), string(body), 503)
			t.Log("A selling-points grant withdrawn after the original payer claim; invocation is NOT_SENT and the original confirmed key still reads back")
		}
		require.Contains(t, string(dualTitleHTTP(t, server, owner, "POST", path, confirmKey, "", 200)), reply.Task.ID)
		require.Equal(t, readsAfter, credentials.reads.Load())
		require.EqualValues(t, index+1, calls.Load())
		require.Equal(t, after, snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID))
		if product.debit > 0 {
			reviewSharedSellingPointsFixture(t, ctx, app, server, product, binding, taskPath)
			t.Logf("%s adopted %d selling points through the original Review and settled %d synthetic micropoints for %d tokens", owner.OrganizationID, count, product.debit, receipt.Tokens)
		} else {
			t.Logf("%s UNKNOWN reads back the original task without another send or debit", owner.OrganizationID)
		}
	}
	require.Zero(t, plannerCalls.Load())
}

func checkSharedSellingPointsVerificationIsolation(t *testing.T, server *httptest.Server, app *aiWorkbenchApplication,
	owner aiworkbench.Scope, verificationChat, ordinaryConfirmation, message string,
) {
	t.Helper()
	digest := strings.Repeat("a", 64)
	grant := &qualified.BailianConfirmedChatVerification{
		Identity: agent.ExecutionIdentity{OrganizationID: owner.OrganizationID, ActorID: owner.ActorID,
			MemberID: "member-" + owner.OrganizationID + "-" + owner.ActorID},
		ConversationID: strings.TrimPrefix(verificationChat, workbenchChatBase+"/"), MessageKey: uuid.NewString(), ConfirmationKey: uuid.NewString(),
		EvidenceDigest: digest, BaseProfileDigest: digest, WireDigest: digest, VerificationRevision: "selling-points-verification-fixture",
		MaximumMicropoints: 1, ExpiresAt: time.Now().Add(time.Hour),
	}
	require.NoError(t, grant.Validate())
	app.agent.config.PlatformChannels.ConfirmedChatVerification = grant
	defer func() { app.agent.config.PlatformChannels.ConfirmedChatVerification = nil }()
	status, raw, err := acquisitionHTTPRequest(server, "POST", verificationChat+"/messages", owner.ActorID, owner.OrganizationID, grant.MessageKey, message)
	require.NoError(t, err)
	require.Contains(t, []int{http.StatusConflict, http.StatusServiceUnavailable}, status, string(raw))
	_, err = app.store.GetCommand(t.Context(), owner, grant.MessageKey)
	require.ErrorIs(t, err, aiworkbench.ErrNotFound)
	dualTitleHTTP(t, server, owner, "POST", ordinaryConfirmation, grant.ConfirmationKey, "", http.StatusConflict)
}

func confirmSellingPointsWithCompetingTitle(t *testing.T, f *acquisitionHTTPFixture, app *aiWorkbenchApplication,
	server *httptest.Server, owner aiworkbench.Scope, path, key string, other aiworkbench.Scope, titlePath string, calls *atomic.Int32,
) []byte {
	t.Helper()
	inFlight, resume := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(resume) })
	defer release()
	pause := func() {
		close(inFlight)
		<-resume
	}
	app.agent.config.TextTransport.(*sharedDescriptionTransport).beforeResponse.Store(&pause)
	type result struct {
		status int
		raw    []byte
		err    error
	}
	done := make(chan result, 1)
	go func() {
		status, raw, err := acquisitionHTTPRequest(server, "POST", path, owner.ActorID, owner.OrganizationID, key, "")
		done <- result{status, raw, err}
	}()
	select {
	case <-inFlight:
	case r := <-done:
		t.Fatalf("selling points returned before reaching the SDK: HTTP %d %s %v", r.status, r.raw, r.err)
	case <-time.After(10 * time.Second):
		t.Fatal("selling points did not reach the SDK")
	}
	credentials := app.agent.config.ChannelCredentials.(*dualTenantTitleSecrets)
	reads := credentials.reads.Load()
	balance := snapshotOrganizationResourceLedger(t, f.owner, other.OrganizationID)
	dualTitleHTTP(t, server, other, "POST", titlePath, uuid.NewString(), "", 503)
	require.Equal(t, reads, credentials.reads.Load())
	require.EqualValues(t, 1, calls.Load())
	require.Equal(t, balance, snapshotOrganizationResourceLedger(t, f.owner, other.OrganizationID))
	t.Log("B title stopped before credential read while A selling points occupied the same payer")
	release()
	select {
	case r := <-done:
		require.NoError(t, r.err)
		require.Equal(t, 200, r.status, string(r.raw))
		return r.raw
	case <-time.After(10 * time.Second):
		t.Fatal("selling points did not finish after releasing the SDK response")
		return nil
	}
}

func reviewSharedSellingPointsFixture(t *testing.T, ctx context.Context, app *aiWorkbenchApplication, server *httptest.Server,
	product sharedSellingPointsFixtureProduct, binding agent.Binding, taskPath string,
) {
	t.Helper()
	owner := product.owner
	var reply struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "POST", taskPath+"/review", uuid.NewString(), "", 200), &reply))
	path := titleBasePath + "/" + reply.Task.ReviewID
	candidate := titleCall(t, server, "GET", path, owner.ActorID, owner.OrganizationID, "", "", 200)
	require.Equal(t, "pending", candidate.State)
	require.NotNil(t, candidate.Content)
	require.Len(t, candidate.Content.After, 1)
	require.Equal(t, "selling_points", candidate.Content.After[0].Field)
	var points []string
	require.NoError(t, json.Unmarshal([]byte(candidate.Content.After[0].Value), &points))
	require.Equal(t, product.points, points)
	require.Len(t, candidate.Evidence, 1)
	require.Nil(t, candidate.Receipt)
	titleCall(t, server, "POST", path+"/apply", owner.ActorID, owner.OrganizationID, uuid.NewString(),
		fmt.Sprintf(`{"expected_revision":%d}`, candidate.Revision), 409)
	accepted := titleCall(t, server, "POST", path+"/decisions", owner.ActorID, owner.OrganizationID, uuid.NewString(),
		fmt.Sprintf(`{"action":"accept","expected_revision":%d}`, candidate.Revision), 200)
	applyKey, applyBody := uuid.NewString(), fmt.Sprintf(`{"expected_revision":%d}`, accepted.Revision)
	applied := titleCall(t, server, "POST", path+"/apply", owner.ActorID, owner.OrganizationID, applyKey, applyBody, 200)
	require.NotNil(t, applied.Receipt)
	prior, err := strconv.ParseUint(binding.CatalogVersion, 10, 64)
	require.NoError(t, err)
	require.Greater(t, applied.Receipt.ProductVersion, prior)
	reopened := titleCall(t, server, "GET", path, owner.ActorID, owner.OrganizationID, "", "", 200)
	require.Equal(t, applied.Receipt, reopened.Receipt)
	replayed := titleCall(t, server, "POST", path+"/apply", owner.ActorID, owner.OrganizationID, applyKey, applyBody, 200)
	require.Equal(t, applied.Receipt, replayed.Receipt)
	current, err := app.agent.snapshots.GetCurrentSnapshot(ctx, catalog.SnapshotIdentity{TenantID: owner.OrganizationID, ProductKey: binding.ProductKey})
	require.NoError(t, err)
	require.Equal(t, applied.Receipt.ProductVersion, current.Version)
	require.Equal(t, points, current.Snapshot.SellingPoints)
}
