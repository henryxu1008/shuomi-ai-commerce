package httpapi

import (
	"context"
	"encoding/json"
	"errors"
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
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/stretchr/testify/require"
)

type sharedDescriptionFixtureProduct struct {
	owner                     aiworkbench.Scope
	title, facts, description string
	inputTokens, outputTokens int
	debit                     int64
}

var sharedDescriptionProducts = []sharedDescriptionFixtureProduct{
	{owner: aiworkbench.Scope{OrganizationID: "A", ActorID: "admin2"}, title: "Alpine 600 mL fixture tumbler",
		facts: "600 mL stainless-steel tumbler with a manual flip lid.", description: "This 600 mL stainless-steel tumbler has a manual flip lid.",
		inputTokens: 20, outputTokens: 10, debit: 50_000},
	{owner: aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}, title: "Harbor 750 mL fixture tumbler",
		facts: "750 mL stainless-steel tumbler with a screw-top lid.", description: "This 750 mL stainless-steel tumbler has a screw-top lid.",
		inputTokens: 31, outputTokens: 8, debit: 55_000},
	{owner: aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}, title: "Trail 600 mL fixture tumbler",
		facts: "600 mL stainless-steel tumbler with a manual flip lid.", description: "This 600 mL stainless-steel tumbler has a manual flip lid."},
}

func isSharedDescriptionAcceptance(t *testing.T) bool {
	return t.Name() == formalAcquisitionTitleFixture+"shared-description-release"
}

func configureSharedDescriptionFixture(t *testing.T, settings *ProductAgentDependencies) {
	t.Helper()
	settings.platformTextDescription = true
	settings.Ledger = &sharedDescriptionClaimFixture{GormInvocationRecorder: settings.Ledger.(*aistore.GormInvocationRecorder), t: t}
	routes := settings.PlatformChannels.Reader.(dualTenantTitleRoutes)
	pub, err := routes.Current(t.Context(), qualification.PlatformTextDefaultScope())
	require.NoError(t, err)
	for _, org := range []string{"A", "B"} {
		publishDualTenantTitleFixture(t, routes.store, qualification.PlatformTextDescriptionScope(org), qualification.NoRevision,
			qualification.Payload{PlatformTextDescriptionGrant: &qualification.PlatformTextPurposeGrant{
				Enabled: true, PublicationRevision: pub.ID, Model: qualification.PlatformTextDefaultReference(pub.ID),
				ValidUntil: pub.Payload.PlatformTextDefault.ValidUntil,
			}})
	}
}

type sharedDescriptionClaimFixture struct {
	*aistore.GormInvocationRecorder
	t          *testing.T
	afterClaim atomic.Pointer[func(aicapability.InvocationRecord)]
}

func (f *sharedDescriptionClaimFixture) ClaimSharedPlatformDispatch(ctx context.Context, subject aicapability.InvocationRecord,
	policy aicapability.SharedPlatformSendPolicy, recheck func(context.Context) (aicapability.SharedPlatformSendPolicy, error),
) (bool, error) {
	claimed, err := f.GormInvocationRecorder.ClaimSharedPlatformDispatch(ctx, subject, policy, recheck)
	if err == nil && claimed {
		if hook := f.afterClaim.Swap(nil); hook != nil {
			(*hook)(subject)
			// A timed-out dispatch can also produce a NOT_SENT receipt.
			if err := ctx.Err(); err != nil {
				f.t.Errorf("dispatch context expired during the after-claim hook: %v", err)
			}
		}
	}
	return claimed, err
}

// The real ADK and SDK still serialize the request. Only the provider response
// is synthetic. An unrecognized or legacy wire request fails this fixture.
type sharedDescriptionTransport struct {
	acquisitionHTTPTransport
	beforeResponse atomic.Pointer[func()]
}

func sharedDescriptionFixtureTransport(t *testing.T, calls *atomic.Int32) http.RoundTripper {
	t.Helper()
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
		require.Contains(t, string(wire["instructions"]), "plain-text product description")
		var raw string
		require.NoError(t, json.Unmarshal(wire["input"], &raw))
		var input struct {
			WorkContext struct{ Language string }
			Canonical   canonicalinspect.Output
		}
		require.NoError(t, json.Unmarshal([]byte(raw), &input))
		require.Equal(t, "en-US", input.WorkContext.Language)
		require.Len(t, input.Canonical.Snapshot.Sources, 1)
		for _, product := range sharedDescriptionProducts {
			if product.title != input.Canonical.Snapshot.Title {
				continue
			}
			require.Contains(t, raw, product.facts)
			n := calls.Add(1)
			require.LessOrEqual(t, n, int32(len(sharedDescriptionProducts)), "no duplicate send")
			answer := fmt.Sprintf(`{"description":%q}`, product.description)
			usage := ""
			if product.debit != 0 {
				usage = fmt.Sprintf(`,"usage":{"input_tokens":%d,"output_tokens":%d,"total_tokens":%d}`,
					product.inputTokens, product.outputTokens, product.inputTokens+product.outputTokens)
			}
			if hook := transport.beforeResponse.Swap(nil); hook != nil {
				(*hook)()
			}
			return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"application/json"}},
				Body: io.NopCloser(strings.NewReader(fmt.Sprintf(
					`{"id":"shared-description-%d","model":"qwen4-max","service_tier":"default","status":"completed","output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}]%s}`,
					n, answer, usage))), Request: r}, nil
		}
		return nil, fmt.Errorf("unexpected synthetic Catalog title: %q", input.Canonical.Snapshot.Title)
	}
	return transport
}

func saveSharedDescriptionFixtureProduct(t *testing.T, ctx context.Context, app *aiWorkbenchApplication, collections *collection.Service, product sharedDescriptionFixtureProduct) agent.Binding {
	t.Helper()
	owner := product.owner
	identity := authidentity.AuthenticatedIdentity{TenantID: owner.OrganizationID, EffectiveOrganizationID: owner.OrganizationID,
		UserID: owner.ActorID, EffectiveMemberID: "member-" + owner.OrganizationID + "-" + owner.ActorID,
		Roles: []string{"listingkit_admin"}, TokenExpiresAt: time.Now().Add(time.Hour)}
	actor, err := (productReviewCapabilityBinder{}).Bind(authidentity.WithAuthenticatedIdentity(ctx, identity), "Bearer "+owner.ActorID)
	require.NoError(t, err)
	saved, err := collections.Mutate(actor, uuid.NewString(), collection.Mutation{Action: "create_product",
		Product: &collection.OwnProduct{Title: product.title, Description: product.facts, Images: []string{"https://images.example.org/description-fixture.png"}}})
	require.NoError(t, err)
	source, err := app.agent.ownSource(actor, identity, saved.ItemID, nil)
	require.NoError(t, err)
	current, err := app.agent.snapshots.GetCurrentSnapshot(actor, catalog.SnapshotIdentity{TenantID: owner.OrganizationID, ProductKey: source.Binding.ProductKey})
	require.NoError(t, err)
	require.Equal(t, product.title, current.Snapshot.Title)
	require.Equal(t, product.facts, current.Snapshot.Description)
	return source.Binding
}

func exerciseSharedDescriptionFixture(t *testing.T, ctx context.Context, f *acquisitionHTTPFixture, app *aiWorkbenchApplication, server *httptest.Server,
	collections *collection.Service, acquiredA, acquiredB agent.Binding, calls, plannerCalls *atomic.Int32,
) {
	t.Helper()
	channels := app.agent.config.PlatformChannels
	publication, err := channels.Reader.Current(ctx, qualification.PlatformTextDefaultScope())
	require.NoError(t, err)
	require.NotNil(t, publication.Payload.PlatformTextDefault)
	published := publication.Payload.PlatformTextDefault
	require.True(t, published.Enabled)
	credentials := app.agent.config.ChannelCredentials.(*dualTenantTitleSecrets)
	credentials.probe = func(active context.Context, input aicapability.TextInputIdentity) {
		reads := credentials.reads.Load()
		_, titleErr := channels.ResolvePlatformTextTitle(active, input, credentials)
		forged := input
		forged.AgentRunID = uuid.NewString()
		_, runErr := channels.ResolvePlatformTextDescription(active, forged, credentials)
		if !errors.Is(titleErr, governed.ErrNotDispatched) || !errors.Is(runErr, governed.ErrNotDispatched) || credentials.reads.Load() != reads {
			t.Errorf("wrong purpose or forged Run reached the protected reader: title=%v run=%v", titleErr, runErr)
		}
	}
	a, b := sharedDescriptionProducts[0], sharedDescriptionProducts[1]
	bindingA := saveSharedDescriptionFixtureProduct(t, ctx, app, collections, a)
	bindingB := saveSharedDescriptionFixtureProduct(t, ctx, app, collections, b)
	require.NotEqual(t, bindingA.ContextID, bindingB.ContextID)
	require.NotEqual(t, bindingA.PublicationID, bindingB.PublicationID)
	for _, pair := range []struct {
		owner      aiworkbench.Scope
		own, other agent.Binding
	}{{a.owner, bindingA, bindingB}, {b.owner, bindingB, bindingA}} {
		var subject struct{ Subject aiworkbench.Subject }
		owner := pair.owner
		path := workbenchSubjectBase + "/own_product/"
		require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "GET", path+pair.own.ContextID, "", "", 200), &subject))
		require.Equal(t, pair.own.ContextID, subject.Subject.ID)
		require.Equal(t, pair.own.CatalogVersion, subject.Subject.CatalogVersion)
		require.Equal(t, pair.own.PublicationID, subject.Subject.PublicationID)
		status, raw, err := acquisitionHTTPRequest(server, "GET", path+pair.other.ContextID, owner.ActorID, owner.OrganizationID, "", "")
		require.NoError(t, err)
		require.Contains(t, []int{http.StatusForbidden, http.StatusNotFound, http.StatusServiceUnavailable}, status)
		require.NotContains(t, string(raw), pair.other.PublicationID)
		t.Logf("tenant %s normal Chat subject read=%d; foreign subject read=%d", owner.OrganizationID, http.StatusOK, status)
		profile, payer, err := app.agent.currentFormalTitle(ctx, owner.OrganizationID)
		require.NoError(t, err)
		require.Equal(t, published.Profile.CredentialVersion, profile.CredentialVersion)
		require.Equal(t, published.Profile.OfficialTariff, profile.OfficialTariff)
		require.Equal(t, published.Policy, payer)
	}
	require.Zero(t, credentials.reads.Load())
	require.Zero(t, calls.Load())
	require.Zero(t, plannerCalls.Load())
	t.Logf("two separate Catalog publications are readable through their own normal Chat subject endpoint, one platform publication %s", publication.ID)
	open := func(owner aiworkbench.Scope) string {
		t.Helper()
		create := workbenchCreateFixtureBody(t, server, owner.ActorID, owner.OrganizationID, aiworkbench.ScopeSelection{Kind: "general"}, false)
		var opened struct{ Conversation aiworkbench.Conversation }
		require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "POST", workbenchChatBase, uuid.NewString(), create, 200), &opened))
		return workbenchChatBase + "/" + opened.Conversation.ID
	}
	descriptionBody := func(owner aiworkbench.Scope, binding agent.Binding) string {
		t.Helper()
		body, err := json.Marshal(workbenchMessageBody{Content: "Write an English description from the saved tumbler facts.",
			BudgetVersion: aicapability.AuthorizedTextBudgetVersion, PrepareProductContent: owner.OrganizationID == "A",
			TaskSelection: &aiworkbench.TaskSelection{
				Subject:    aiworkbench.Subject{Kind: binding.ContextKind, ID: binding.ContextID, CatalogVersion: binding.CatalogVersion, PublicationID: binding.PublicationID},
				Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Description: true},
			}})
		require.NoError(t, err)
		return string(body)
	}
	prepare := func(product sharedDescriptionFixtureProduct, binding agent.Binding) string {
		t.Helper()
		owner := product.owner
		before := snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID)
		secretReads := credentials.reads.Load()
		path := open(owner)
		page := dualTitleHTTP(t, server, owner, "GET", path, "", "", 200)
		require.Contains(t, string(page), `"nativeDescriptionAvailable":true`)
		require.Contains(t, string(page), `"nativeAcquisitionTitleAvailable":true`)
		key := uuid.NewString()
		var result struct {
			ProposalID string
			Proposal   workbenchProposalCard
		}
		require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "POST", path+"/messages", key, descriptionBody(owner, binding), 200), &result))
		require.NotEmpty(t, result.ProposalID)
		require.True(t, result.Proposal.ExecutionAuthorized)
		require.Empty(t, result.Proposal.MaximumMicropoints)
		require.Empty(t, result.Proposal.EstimatedMicropoints)
		proposal, err := app.store.GetProposal(ctx, owner, result.ProposalID)
		require.NoError(t, err)
		require.True(t, proposal.UsesNativeDescriptionExecution())
		command, err := app.store.GetCommand(ctx, owner, key)
		require.NoError(t, err)
		require.True(t, command.DirectContentAccepted())
		require.Empty(t, command.PlannerInvocationID)
		require.Equal(t, secretReads, credentials.reads.Load())
		require.Equal(t, before, snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID))
		return path + "/proposals/" + result.ProposalID + "/confirm"
	}

	// Check that the other enterprise's own product cannot be submitted even
	// when the caller has its own valid description grant.
	wrongSourcePath := open(a.owner)
	status, raw, err := acquisitionHTTPRequest(server, "POST", wrongSourcePath+"/messages", a.owner.ActorID, a.owner.OrganizationID,
		uuid.NewString(), descriptionBody(a.owner, bindingB))
	require.NoError(t, err)
	require.GreaterOrEqual(t, status, 400, string(raw))
	stale := bindingA
	version, err := strconv.ParseUint(stale.CatalogVersion, 10, 64)
	require.NoError(t, err)
	stale.CatalogVersion = strconv.FormatUint(version+1, 10)
	status, raw, err = acquisitionHTTPRequest(server, "POST", wrongSourcePath+"/messages", a.owner.ActorID, a.owner.OrganizationID,
		uuid.NewString(), descriptionBody(a.owner, stale))
	require.NoError(t, err)
	require.GreaterOrEqual(t, status, 400, string(raw))
	require.Zero(t, credentials.reads.Load())
	require.Zero(t, calls.Load())

	competingTitle := dualTitlePrepare(t, ctx, app, server, b.owner, open(b.owner),
		dualTitleRequest(t, acquiredB, "Write an English title using the saved facts. Keep the original product name."))
	confirmFirstDescription := func(path, key string) []byte {
		t.Helper()
		claimed := make(chan aicapability.InvocationRecord, 1)
		sdkInFlight := make(chan struct{})
		resume := make(chan struct{})
		release := sync.OnceFunc(func() { close(resume) })
		defer release()
		readClaim := func(fact aicapability.InvocationRecord) {
			claimed <- fact
		}
		pauseResponse := func() {
			close(sdkInFlight)
			<-resume
		}
		app.agent.config.Ledger.(*sharedDescriptionClaimFixture).afterClaim.Store(&readClaim)
		app.agent.config.TextTransport.(*sharedDescriptionTransport).beforeResponse.Store(&pauseResponse)
		type confirmationResult struct {
			status int
			body   []byte
			err    error
		}
		result := make(chan confirmationResult, 1)
		go func() {
			status, raw, err := acquisitionHTTPRequest(server, "POST", path, a.owner.ActorID, a.owner.OrganizationID, key, "")
			result <- confirmationResult{status: status, body: raw, err: err}
		}()
		select {
		case <-sdkInFlight:
		case finished := <-result:
			t.Fatalf("description returned before the SDK response could be held: HTTP %d, %s, %v", finished.status, finished.body, finished.err)
		case <-time.After(10 * time.Second):
			t.Fatal("description did not reach the SDK transport")
		}
		select {
		case fact := <-claimed:
			require.Equal(t, a.owner.OrganizationID, fact.TenantID)
			require.Equal(t, aicapability.InvocationDispatched, fact.Outcome)
		default:
			t.Fatal("SDK transport reached without the original payer claim")
		}

		require.EqualValues(t, 1, calls.Load(), "description SDK response must be in flight")
		reads := credentials.reads.Load()
		before := snapshotOrganizationResourceLedger(t, f.owner, b.owner.OrganizationID)
		beforeDescription := snapshotOrganizationResourceLedger(t, f.owner, a.owner.OrganizationID)
		dualTitleHTTP(t, server, b.owner, "POST", competingTitle, uuid.NewString(), "", 503)
		require.Equal(t, reads, credentials.reads.Load(), "the competing title must stop before reading the credential")
		require.EqualValues(t, 1, calls.Load())
		var titleInvocations int64
		require.NoError(t, f.owner.Table("ai_invocations").Where("tenant_id=?", b.owner.OrganizationID).Count(&titleInvocations).Error)
		require.Zero(t, titleInvocations)
		require.Equal(t, before, snapshotOrganizationResourceLedger(t, f.owner, b.owner.OrganizationID))
		require.Equal(t, beforeDescription, snapshotOrganizationResourceLedger(t, f.owner, a.owner.OrganizationID))
		t.Log("B title was rejected while A held the original payer claim and its description SDK response was in flight; no additional credential read, send or debit")

		release()
		select {
		case finished := <-result:
			require.NoError(t, finished.err)
			require.Equal(t, 200, finished.status, string(finished.body))
			return finished.body
		case <-time.After(10 * time.Second):
			t.Fatal("description did not finish after releasing the fixture pause")
			return nil
		}
	}

	var queuedTitle string
	for index, product := range sharedDescriptionProducts {
		owner := product.owner
		var binding agent.Binding
		switch index {
		case 0:
			binding = bindingA
		case 1:
			binding = bindingB
		default:
			binding = saveSharedDescriptionFixtureProduct(t, ctx, app, collections, product)
		}
		path := prepare(product, binding)
		key := uuid.NewString()
		before := snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID)
		if index == 0 {
			reads := credentials.reads.Load()
			f.grants.revoked.Store(true)
			dualTitleHTTP(t, server, owner, "POST", path, uuid.NewString(), "", 403)
			f.grants.revoked.Store(false)
			require.Equal(t, reads, credentials.reads.Load())
			require.Zero(t, calls.Load())
			require.Equal(t, before, snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID))
		}
		other := "A"
		if owner.OrganizationID == "A" {
			other = "B"
		}
		otherBefore := snapshotOrganizationResourceLedger(t, f.owner, other)
		var reply struct{ Task workbenchTaskView }
		var response []byte
		if index == 0 {
			response = confirmFirstDescription(path, key)
		} else {
			response = dualTitleHTTP(t, server, owner, "POST", path, key, "", 200)
		}
		require.NoError(t, json.Unmarshal(response, &reply))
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
		var payer string
		require.NoError(t, f.owner.Table("ai_invocations").Where("tenant_id=? AND invocation_id=?", owner.OrganizationID, receipt.InvocationID).
			Select("shared_dispatch_account").Scan(&payer).Error)
		require.Equal(t, published.Policy.Account, payer)
		stored, err := app.store.GetTask(ctx, owner, reply.Task.ID)
		require.NoError(t, err)
		var request agent.Request
		require.NoError(t, json.Unmarshal(stored.ExecutionRequest, &request))
		require.Equal(t, agent.RuntimeADKNativeContentV1, request.RuntimeVersion)
		require.Equal(t, agentconfig.NativeDescriptionPromptVersion, request.PromptVersion)
		require.Equal(t, binding, request.Binding)
		require.Empty(t, request.BudgetVersion)
		require.Empty(t, request.EstimatedTextApproval)
		require.Equal(t, otherBefore, snapshotOrganizationResourceLedger(t, f.owner, other))
		after := snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID)
		reads := credentials.reads.Load()
		require.Contains(t, string(dualTitleHTTP(t, server, owner, "POST", path, key, "", 200)), reply.Task.ID)
		require.Equal(t, after, snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID))
		require.Equal(t, reads, credentials.reads.Load())
		require.EqualValues(t, index+1, calls.Load())
		if product.debit == 0 {
			require.False(t, reply.Task.CanReview)
			require.False(t, fact.UsageKnown)
			require.Equal(t, aicapability.InvocationDispatched, fact.Outcome)
			run, found, err := app.agent.store.Lookup(ctx, agent.Scope{OrganizationID: owner.OrganizationID, ActorID: owner.ActorID}, binding, stored.ExecutionRequestKey)
			require.NoError(t, err)
			require.True(t, found)
			require.Equal(t, agent.StopModelUnknown, run.State.StopReason)
			recorder, err := aistore.NewStartupInvocationRecorder(ctx, f.owner)
			require.NoError(t, err)
			facts, err := recorder.ReadProductContentRunInvocations(ctx, owner.OrganizationID, owner.ActorID, fact.MemberID, stored.ID, run.State.RunID)
			require.NoError(t, err)
			require.Equal(t, []aicapability.InvocationRecord{fact}, facts)
			require.Equal(t, before, after)
			t.Logf("%s missing usage retained original UNKNOWN and did not resend or debit", owner.OrganizationID)
			continue
		}
		require.True(t, receipt.UsageKnown && receipt.SettlementConfirmed)
		require.EqualValues(t, product.inputTokens+product.outputTokens, receipt.Tokens)
		var debit, reservations int64
		require.NoError(t, f.owner.Raw("SELECT consumed FROM saas_organization_resource_buckets WHERE organization_id=? AND resource_type='ai_point'", owner.OrganizationID).Scan(&debit).Error)
		require.Equal(t, product.debit, debit)
		require.NoError(t, f.owner.Table("saas_organization_resource_reservations").Where("organization_id=?", owner.OrganizationID).Count(&reservations).Error)
		require.Zero(t, reservations)
		var operations []string
		require.NoError(t, f.owner.Table("saas_organization_resource_operations").Where("organization_id=? AND operation_type LIKE 'model_point_%'", owner.OrganizationID).Pluck("operation_type", &operations).Error)
		require.Equal(t, []string{"model_point_actual_finalize"}, operations)
		if index == 0 {
			// Revoke only A's description grant after the real payer claim and
			// before the final send. B confirms its own grant later.
			queued := prepare(product, binding)
			afterClaim := prepare(product, binding)
			routes := channels.Reader.(dualTenantTitleRoutes)
			scope := qualification.PlatformTextDescriptionScope(owner.OrganizationID)
			grant, err := routes.Current(ctx, scope)
			require.NoError(t, err)
			disabled := *grant.Payload.PlatformTextDescriptionGrant
			disabled.Enabled = false
			var readsAtWithdrawal atomic.Int32
			var claimedID atomic.Pointer[string]
			revoke := func(invocation aicapability.InvocationRecord) {
				require.Equal(t, owner.OrganizationID, invocation.TenantID)
				claimedID.Store(&invocation.InvocationID)
				readsAtWithdrawal.Store(credentials.reads.Load())
				publishDualTenantTitleFixture(t, routes.store, scope, grant.ID, qualification.Payload{PlatformTextDescriptionGrant: &disabled})
			}
			app.agent.config.Ledger.(*sharedDescriptionClaimFixture).afterClaim.Store(&revoke)
			var blocked struct{ Task workbenchTaskView }
			require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "POST", afterClaim, uuid.NewString(), "", 200), &blocked))
			require.NotEmpty(t, blocked.Task.ID)
			require.False(t, blocked.Task.CanReview)
			require.NotNil(t, claimedID.Load())
			blockedFact, err := app.agent.config.Ledger.ReadModelInvocation(ctx, owner.OrganizationID, *claimedID.Load())
			require.NoError(t, err)
			require.Equal(t, blocked.Task.ID, blockedFact.BusinessTaskID)
			require.True(t, blockedFact.NotSent())
			require.Greater(t, readsAtWithdrawal.Load(), reads)
			require.Equal(t, readsAtWithdrawal.Load(), credentials.reads.Load())
			require.EqualValues(t, index+1, calls.Load())
			reads = credentials.reads.Load()
			pagePath := open(owner)
			page := dualTitleHTTP(t, server, owner, "GET", pagePath, "", "", 200)
			require.NotContains(t, string(page), `"nativeDescriptionAvailable":true`)
			require.Contains(t, string(page), `"nativeAcquisitionTitleAvailable":true`)
			dualTitleHTTP(t, server, owner, "POST", queued, uuid.NewString(), "", 503)
			dualTitleHTTP(t, server, owner, "POST", pagePath+"/messages", uuid.NewString(), descriptionBody(owner, binding), 503)
			require.Contains(t, string(dualTitleHTTP(t, server, owner, "POST", path, key, "", 200)), reply.Task.ID)
			require.Equal(t, reads, credentials.reads.Load())
			require.EqualValues(t, index+1, calls.Load())
			require.Equal(t, after, snapshotOrganizationResourceLedger(t, f.owner, owner.OrganizationID))
			queuedTitle = dualTitlePrepare(t, ctx, app, server, a.owner, pagePath,
				dualTitleRequest(t, acquiredA, "Write an English title using the saved facts. Keep the original product name."))
			t.Log("A description grant withdrawn after the original claim, recorded NOT_SENT with no debit; A title still prepares")
		}
		reviewSharedDescriptionFixture(t, ctx, app, server, product, binding, taskPath)
		t.Logf("%s description settled %d synthetic micropoints for %d tokens and was adopted through the original Review", owner.OrganizationID, debit, receipt.Tokens)
	}
	require.NotEmpty(t, queuedTitle)
	reads := credentials.reads.Load()
	dualTitleHTTP(t, server, a.owner, "POST", queuedTitle, uuid.NewString(), "", 503)
	require.Equal(t, reads, credentials.reads.Load(), "UNKNOWN description must stop the other purpose before credential read")
	require.True(t, credentials.probed.Load())
	require.EqualValues(t, len(sharedDescriptionProducts), calls.Load())
	require.Zero(t, plannerCalls.Load())
}

func reviewSharedDescriptionFixture(t *testing.T, ctx context.Context, app *aiWorkbenchApplication, server *httptest.Server,
	product sharedDescriptionFixtureProduct, binding agent.Binding, taskPath string,
) {
	t.Helper()
	owner := product.owner
	var reply struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "POST", taskPath+"/review", uuid.NewString(), "", 200), &reply))
	path := titleBasePath + "/" + reply.Task.ReviewID
	candidate := titleCall(t, server, "GET", path, owner.ActorID, owner.OrganizationID, "", "", 200)
	require.Equal(t, "pending", candidate.State)
	require.NotNil(t, candidate.Content)
	require.Equal(t, []review.ContentValue{{Field: "description", Value: product.description}}, candidate.Content.After)
	require.Len(t, candidate.Evidence, 1)
	require.Nil(t, candidate.Receipt)
	titleCall(t, server, "POST", path+"/apply", owner.ActorID, owner.OrganizationID, uuid.NewString(),
		fmt.Sprintf(`{"expected_revision":%d}`, candidate.Revision), 409)
	body, err := json.Marshal(review.DecisionInput{Action: "accept", ExpectedRevision: candidate.Revision})
	require.NoError(t, err)
	accepted := titleCall(t, server, "POST", path+"/decisions", owner.ActorID, owner.OrganizationID, uuid.NewString(), string(body), 200)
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
	var subject struct{ Subject aiworkbench.Subject }
	require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "GET", workbenchSubjectBase+"/own_product/"+binding.ContextID, "", "", 200), &subject))
	require.Equal(t, strconv.FormatUint(applied.Receipt.ProductVersion, 10), subject.Subject.CatalogVersion)
	current, err := app.agent.snapshots.GetCurrentSnapshot(ctx, catalog.SnapshotIdentity{TenantID: owner.OrganizationID, ProductKey: binding.ProductKey})
	require.NoError(t, err)
	require.Equal(t, applied.Receipt.ProductVersion, current.Version)
	require.Equal(t, product.description, current.Snapshot.Description)
}
