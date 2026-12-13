package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	configstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agentconfig"
	routestore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const (
	dualTenantTitleOffer          = "981645030355"
	dualTenantTitleMessage        = "Write an English title using the saved facts. Keep the original product name."
	dualTenantTitleUnknownMessage = "Write an English title solely from the original saved product facts."
)

func isDualTenantAcquisitionTitleFixture(t *testing.T) bool {
	return t.Name() == formalAcquisitionTitleFixture+"one-platform-release"
}

func usesDualTenantPlatformTextFixture(t *testing.T) bool {
	return isDualTenantAcquisitionTitleFixture(t) || isSharedDescriptionAcceptance(t) || isSharedSellingPointsAcceptance(t)
}

type dualTenantTitleRoutes struct {
	qualification.CurrentReader
	store *routestore.Store
}

func (r dualTenantTitleRoutes) Current(ctx context.Context, scope qualification.Scope) (qualification.Revision, error) {
	if scope == qualification.PlatformTextDefaultScope() || scope == qualification.PlatformTextTitleScope(scope.OrganizationID) ||
		scope == qualification.PlatformTextDescriptionScope(scope.OrganizationID) || scope == qualification.PlatformTextSellingPointsScope(scope.OrganizationID) {
		return r.store.Current(ctx, scope)
	}
	return r.CurrentReader.Current(ctx, scope)
}

type dualTenantTitleSecrets struct {
	credential.SecretReader
	reads  atomic.Int32
	probed atomic.Bool
	probe  func(context.Context, aicapability.TextInputIdentity)
}

func (s *dualTenantTitleSecrets) Resolve(ctx context.Context, org, id, version string) (credential.Secret, error) {
	s.reads.Add(1)
	if round, ok := ctx.Value(platformTextTitleRoundKey{}).(platformTextTitleRound); ok && s.probe != nil && s.probed.CompareAndSwap(false, true) {
		s.probe(ctx, round.input)
	}
	return s.SecretReader.Resolve(ctx, org, id, version)
}

func publishDualTenantTitleFixture(t *testing.T, store *routestore.Store, scope qualification.Scope, previous string, payload qualification.Payload) qualification.Revision {
	t.Helper()
	key := uuid.NewString()
	revision, err := store.Publish(t.Context(), qualification.Command{
		Scope: scope, ActorID: "synthetic-platform-maintainer", Key: key, Fingerprint: key,
		Input: qualification.Input{ExpectedRevision: previous}, AuthorizeWrite: func(context.Context) error { return nil },
	}, func(qualification.CredentialReader, string) (qualification.Payload, error) { return payload, nil })
	require.NoError(t, err)
	return revision
}

func configureDualTenantTitleDefault(t *testing.T, settings *ProductAgentDependencies, db *gorm.DB) {
	t.Helper()
	ctx := t.Context()
	channels := settings.PlatformChannels
	fixture := channels.Reader.(*descriptionPilotFixture)
	_, _, err := channels.ReadPlatformTextTitle(ctx, "B")
	require.ErrorIs(t, err, qualification.ErrUnavailable, "the default composition has no sender")
	policy, err := settings.CurrentTextPolicies.ReadPolicy(ctx, governed.RouteKey{OrganizationID: "B", Operation: aicapability.OperationProductContentDecision})
	require.NoError(t, err)
	profile := policy.Profile
	profile.PromptVersion, profile.OutputSchemaVersion = "", ""
	validUntil := time.Now().Add(time.Hour)
	store, err := routestore.New(db)
	require.NoError(t, err)
	pub := publishDualTenantTitleFixture(t, store, qualification.PlatformTextDefaultScope(), qualification.NoRevision,
		qualification.Payload{PlatformTextDefault: &qualification.PlatformTextDefault{
			Enabled: true, Profile: profile, PriceID: "fixture-price", ValidUntil: validUntil,
			Policy: aicapability.SharedPlatformSendPolicy{Account: nativeTitleFixturePayer, Window: time.Hour, ActualLimitMicropoints: 1_000_000, MaxInFlight: 1},
		}})
	for _, org := range []string{"A", "B"} {
		publishDualTenantTitleFixture(t, store, qualification.PlatformTextTitleScope(org), qualification.NoRevision,
			qualification.Payload{PlatformTextTitleGrant: &qualification.PlatformTextTitleGrant{
				Enabled: true, PublicationRevision: pub.ID, Model: qualification.PlatformTextDefaultReference(pub.ID), ValidUntil: validUntil,
			}})
	}
	channels.Reader = dualTenantTitleRoutes{CurrentReader: fixture, store: store}
	channels.IsolatedPlatformTextTitle = &qualified.IsolatedPlatformTextTitle{ConnectionID: fixture.meta.ConnectionID}
	settings.ChannelCredentials = &dualTenantTitleSecrets{SecretReader: settings.ChannelCredentials}
}

func acquireDualTenantTitleProduct(t *testing.T, ctx context.Context, f *acquisitionHTTPFixture, a *productAgentApplication, configuration *configstore.Store) agent.Binding {
	t.Helper()
	const org, actor = "A", "admin2"
	f.provider = acquisitionHTTPProviderFunc(func(_ context.Context, source sourcing.AcquisitionSource) (sourcing.AcquisitionEvidence, error) {
		require.Equal(t, dualTenantTitleOffer, source.OfferID)
		title := "Synthetic Product A"
		digest := sha256.Sum256([]byte(title))
		return sourcing.AcquisitionEvidence{
			SchemaVersion: 1, SourceURL: source.URL, OfferID: source.OfferID, Title: &title,
			CapturedAt: time.Now().UTC(), ContentSHA256: hex.EncodeToString(digest[:]), ParserVersion: "synthetic-evidence-v1",
		}, nil
	})
	saved := acquisitionHTTPCall(t, f.server(t), "POST", productAcquisitionBase, actor, org, uuid.NewString(), `{"source":"`+dualTenantTitleOffer+`"}`, 200)
	require.Equal(t, "crawler:1688:"+dualTenantTitleOffer, saved.ProductKey)
	_, err := configuration.Execute(ctx, agentconfig.Command{
		Scope: agent.Scope{OrganizationID: org, ActorID: actor}, Key: uuid.NewString(), AgentID: agentconfig.ContentAgentID, Operation: "enable", Absent: true,
	})
	require.NoError(t, err)
	identity := authidentity.AuthenticatedIdentity{TenantID: org, EffectiveOrganizationID: org, UserID: actor, EffectiveMemberID: "member-A-admin2",
		Roles: []string{"listingkit_admin"}, TokenExpiresAt: time.Now().Add(time.Hour)}
	authorized, err := (productReviewCapabilityBinder{}).Bind(authidentity.WithAuthenticatedIdentity(ctx, identity), "Bearer "+actor)
	require.NoError(t, err)
	binding, err := a.currentAcquisitionBinding(authorized, identity, saved.OperationID, "product")
	require.NoError(t, err)
	return binding
}

func dualTitleRequest(t *testing.T, binding agent.Binding, message string) string {
	t.Helper()
	body, err := json.Marshal(workbenchMessageBody{
		Content: message, BudgetVersion: aicapability.AuthorizedTextBudgetVersion,
		TaskSelection: &aiworkbench.TaskSelection{
			Subject:    aiworkbench.Subject{Kind: binding.ContextKind, ID: binding.ContextID, CatalogVersion: binding.CatalogVersion, PublicationID: binding.PublicationID},
			Capability: aiworkbench.ContentTaskKind, Parameters: reviewproposal.ContentSelection{TargetLanguage: "en-US", Title: true},
		},
	})
	require.NoError(t, err)
	return string(body)
}

func dualTitleHTTP(t *testing.T, server *httptest.Server, owner aiworkbench.Scope, method, path, key, body string, expected int) []byte {
	t.Helper()
	status, raw, err := acquisitionHTTPRequest(server, method, path, owner.ActorID, owner.OrganizationID, key, body)
	require.NoError(t, err)
	require.Equal(t, expected, status, string(raw))
	return raw
}

func dualTitlePrepare(t *testing.T, ctx context.Context, app *aiWorkbenchApplication, server *httptest.Server,
	owner aiworkbench.Scope, chatPath, message string,
) string {
	t.Helper()
	key := uuid.NewString()
	var planned struct {
		ProposalID string
		Proposal   workbenchProposalCard
	}
	require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "POST", chatPath+"/messages", key, message, 200), &planned))
	require.NotEmpty(t, planned.ProposalID)
	require.True(t, planned.Proposal.ExecutionAuthorized)
	require.Empty(t, planned.Proposal.MaximumMicropoints)
	require.Zero(t, planned.Proposal.MaximumCostMicros)
	command, err := app.store.GetCommand(ctx, owner, key)
	require.NoError(t, err)
	require.True(t, command.DirectContentAccepted())
	require.Empty(t, command.PlannerInvocationID)
	return chatPath + "/proposals/" + planned.ProposalID + "/confirm"
}

func testDualTenantTitleDefault(t *testing.T, ctx context.Context, f *acquisitionHTTPFixture, app *aiWorkbenchApplication, server *httptest.Server,
	bindingB, bindingA agent.Binding, calls, plannerCalls *atomic.Int32,
) {
	t.Helper()
	channels := app.agent.config.PlatformChannels
	secrets := app.agent.config.ChannelCredentials.(*dualTenantTitleSecrets)
	secrets.probe = func(active context.Context, input aicapability.TextInputIdentity) {
		original := secrets.reads.Load()
		forged := input
		forged.AgentRunID = uuid.NewString()
		_, err := channels.ResolvePlatformTextTitle(active, forged, secrets)
		if !errors.Is(err, governed.ErrNotDispatched) {
			t.Errorf("forged Run in existing round: %v", err)
		}
		round := active.Value(platformTextTitleRoundKey{}).(platformTextTitleRound)
		round.input = forged
		_, err = channels.ResolvePlatformTextTitle(context.WithValue(active, platformTextTitleRoundKey{}, round), forged, secrets)
		if !errors.Is(err, governed.ErrNotDispatched) || secrets.reads.Load() != original {
			t.Errorf("forged round did not stop before reading the protected credential: %v", err)
		}
	}
	require.NotEqual(t, bindingB.ContextID, bindingA.ContextID)
	require.NotEqual(t, bindingB.PublicationID, bindingA.PublicationID)
	ownerB := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
	ownerA := aiworkbench.Scope{OrganizationID: "A", ActorID: "admin2"}
	profileA, payerA, err := channels.ReadPlatformTextTitle(ctx, "A")
	require.NoError(t, err)
	profileB, payerB, err := channels.ReadPlatformTextTitle(ctx, "B")
	require.NoError(t, err)
	require.Equal(t, payerA, payerB)
	require.Equal(t, profileA.CredentialVersion, profileB.CredentialVersion)
	require.Equal(t, profileA.OfficialTariff, profileB.OfficialTariff)
	require.NotEqual(t, profileA.RoutingPolicyVersion, profileB.RoutingPolicyVersion)
	require.Zero(t, secrets.reads.Load(), "the legacy readiness path must not read the protected credential")

	open := func(owner aiworkbench.Scope) string {
		t.Helper()
		create := workbenchCreateFixtureBody(t, server, owner.ActorID, owner.OrganizationID, aiworkbench.ScopeSelection{Kind: "general"}, false)
		var opened struct{ Conversation aiworkbench.Conversation }
		require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "POST", workbenchChatBase, uuid.NewString(), create, 200), &opened))
		path := workbenchChatBase + "/" + opened.Conversation.ID
		page := dualTitleHTTP(t, server, owner, "GET", path, "", "", 200)
		require.Contains(t, string(page), "\"nativeAcquisitionTitleAvailable\":true")
		require.NotContains(t, string(page), "\"directProductContentAvailable\":true")
		return path
	}
	chatB, chatA := open(ownerB), open(ownerA)
	msgB, msgA := dualTitleRequest(t, bindingB, dualTenantTitleMessage), dualTitleRequest(t, bindingA, dualTenantTitleMessage)
	confirmB := dualTitlePrepare(t, ctx, app, server, ownerB, chatB, msgB)
	confirmA := dualTitlePrepare(t, ctx, app, server, ownerA, chatA, msgA)
	require.Zero(t, secrets.reads.Load(), "opening Chat and preparing plans are metadata-only")
	require.Zero(t, calls.Load())
	require.Zero(t, plannerCalls.Load())

	checkExecution := func(owner aiworkbench.Scope, path, key string, tokens int, expectedDebit int64) string {
		t.Helper()
		var response struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "POST", path, key, "", 200), &response))
		require.True(t, response.Task.CanReview, response.Task.Reason)
		taskID := response.Task.ID
		taskPath := workbenchTaskBase + "/" + taskID
		require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "GET", taskPath, "", "", 200), &response))
		require.Len(t, response.Task.UsageReceipts, 1)
		receipt := response.Task.UsageReceipts[0]
		require.True(t, receipt.UsageKnown && receipt.SettlementConfirmed)
		require.Equal(t, tokens, receipt.Tokens)
		fact, err := app.agent.config.Ledger.ReadModelInvocation(ctx, owner.OrganizationID, receipt.InvocationID)
		require.NoError(t, err)
		require.Equal(t, taskID, fact.BusinessTaskID)
		require.Equal(t, response.Task.AgentRunID, fact.AgentRunID)
		require.Equal(t, aicapability.InvocationDirectSettlementV1, fact.SettlementVersion)
		require.Equal(t, aicapability.TextEstimate{}, fact.TextEstimate)
		require.Equal(t, profileA.CredentialVersion, fact.CredentialReference)
		var payer string
		require.NoError(t, f.owner.Table("ai_invocations").Where("tenant_id=? AND invocation_id=?", owner.OrganizationID, receipt.InvocationID).
			Select("shared_dispatch_account").Scan(&payer).Error)
		require.Equal(t, payerA.Account, payer)
		var operations []string
		require.NoError(t, f.owner.Table("saas_organization_resource_operations").
			Where("organization_id=? AND operation_type LIKE 'model_point_%'", owner.OrganizationID).
			Pluck("operation_type", &operations).Error)
		require.Equal(t, []string{"model_point_actual_finalize"}, operations)
		var debit, reservations int64
		require.NoError(t, f.owner.Raw("SELECT consumed FROM saas_organization_resource_buckets WHERE organization_id=? AND resource_type='ai_point'", owner.OrganizationID).Scan(&debit).Error)
		require.NoError(t, f.owner.Table("saas_organization_resource_reservations").Where("organization_id=?", owner.OrganizationID).Count(&reservations).Error)
		require.Equal(t, expectedDebit, debit)
		require.Zero(t, reservations)
		t.Logf("%s own Task/Run settled %d synthetic micropoints from %d tokens", owner.OrganizationID, debit, tokens)
		return taskPath
	}
	keyB, keyA := uuid.NewString(), uuid.NewString()
	beforeA := snapshotOrganizationResourceLedger(t, f.owner, "A")
	taskB := checkExecution(ownerB, confirmB, keyB, 30, 50_000)
	require.Equal(t, beforeA, snapshotOrganizationResourceLedger(t, f.owner, "A"))
	afterB := snapshotOrganizationResourceLedger(t, f.owner, "B")
	taskA := checkExecution(ownerA, confirmA, keyA, 39, 55_000)
	require.Equal(t, afterB, snapshotOrganizationResourceLedger(t, f.owner, "B"))
	afterA := snapshotOrganizationResourceLedger(t, f.owner, "A")
	require.EqualValues(t, 2, calls.Load())
	require.True(t, secrets.probed.Load())
	dualTitleHTTP(t, server, ownerA, "GET", taskB, "", "", 404)
	dualTitleHTTP(t, server, aiworkbench.Scope{OrganizationID: "B", ActorID: ownerA.ActorID}, "GET", taskB, "", "", 403)

	pendingA := dualTitlePrepare(t, ctx, app, server, ownerA, chatA, msgA)
	beforeNegative := secrets.reads.Load()
	f.grants.revoked.Store(true)
	dualTitleHTTP(t, server, ownerA, "POST", pendingA, uuid.NewString(), "", 403)
	f.grants.revoked.Store(false)
	require.Equal(t, beforeNegative, secrets.reads.Load(), "member revocation must not read the protected credential")
	routes := channels.Reader.(dualTenantTitleRoutes)
	grantScope := qualification.PlatformTextTitleScope("A")
	grant, err := routes.Current(ctx, grantScope)
	require.NoError(t, err)
	disabled := *grant.Payload.PlatformTextTitleGrant
	disabled.Enabled = false
	publishDualTenantTitleFixture(t, routes.store, grantScope, grant.ID, qualification.Payload{PlatformTextTitleGrant: &disabled})
	pageA := dualTitleHTTP(t, server, ownerA, "GET", chatA, "", "", 200)
	require.NotContains(t, string(pageA), "\"nativeAcquisitionTitleAvailable\":true")
	blockedConfirmation := uuid.NewString()
	dualTitleHTTP(t, server, ownerA, "POST", pendingA, blockedConfirmation, "", 503)
	dualTitleHTTP(t, server, ownerA, "POST", chatA+"/messages", uuid.NewString(), msgA, 503)
	require.Equal(t, beforeNegative, secrets.reads.Load(), "withdrawal must not read the protected credential or fall back")
	require.Contains(t, string(dualTitleHTTP(t, server, ownerA, "POST", confirmA, keyA, "", 200)), strings.TrimPrefix(taskA, workbenchTaskBase+"/"))
	require.Contains(t, string(dualTitleHTTP(t, server, ownerB, "POST", confirmB, keyB, "", 200)), strings.TrimPrefix(taskB, workbenchTaskBase+"/"))
	require.Equal(t, beforeNegative, secrets.reads.Load(), "same keys only reopen the original work")

	checkReview := func(owner aiworkbench.Scope, task string, binding agent.Binding, title string) {
		t.Helper()
		var submitted struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "POST", task+"/review", uuid.NewString(), "", 200), &submitted))
		reviewPath := titleBasePath + "/" + submitted.Task.ReviewID
		candidate := titleCall(t, server, "GET", reviewPath, owner.ActorID, owner.OrganizationID, "", "", 200)
		require.Equal(t, "pending", candidate.State)
		require.NotNil(t, candidate.Content)
		require.Len(t, candidate.Content.After, 1)
		require.Equal(t, title, candidate.Content.After[0].Value)
		require.Nil(t, candidate.Receipt)
		decision, err := json.Marshal(review.DecisionInput{Action: "accept", ExpectedRevision: candidate.Revision})
		require.NoError(t, err)
		accepted := titleCall(t, server, "POST", reviewPath+"/decisions", owner.ActorID, owner.OrganizationID, uuid.NewString(), string(decision), 200)
		adopted := titleCall(t, server, "POST", reviewPath+"/apply", owner.ActorID, owner.OrganizationID, uuid.NewString(),
			fmt.Sprintf("{\"expected_revision\":%d}", accepted.Revision), 200)
		require.NotNil(t, adopted.Receipt)
		oldVersion, err := strconv.ParseUint(binding.CatalogVersion, 10, 64)
		require.NoError(t, err)
		require.Greater(t, adopted.Receipt.ProductVersion, oldVersion)
		reopened := titleCall(t, server, "GET", reviewPath, owner.ActorID, owner.OrganizationID, "", "", 200)
		require.Equal(t, adopted.Receipt, reopened.Receipt)
	}
	// The UNKNOWN case needs the original Catalog version for a new title.
	probeDualTenantTitleUnknown(t, ctx, f.owner, app, server, bindingB, chatB, dualTitleRequest(t, bindingB, dualTenantTitleUnknownMessage), calls, 3)
	beforeReview := secrets.reads.Load()
	checkReview(ownerA, taskA, bindingA, "Synthetic Product A")
	checkReview(ownerB, taskB, bindingB, "Synthetic Product B")
	require.Equal(t, beforeReview, secrets.reads.Load())
	require.Equal(t, afterA, snapshotOrganizationResourceLedger(t, f.owner, "A"))
	require.Equal(t, afterB, snapshotOrganizationResourceLedger(t, f.owner, "B"))
	require.EqualValues(t, 3, calls.Load())
	require.Zero(t, plannerCalls.Load())
}

func probeDualTenantTitleUnknown(t *testing.T, ctx context.Context, db *gorm.DB, app *aiWorkbenchApplication, server *httptest.Server,
	binding agent.Binding, chatPath, message string, calls *atomic.Int32, expectedSends int32,
) {
	t.Helper()
	owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
	call := func(method, path, key, body string) []byte {
		t.Helper()
		status, raw, err := acquisitionHTTPRequest(server, method, path, owner.ActorID, owner.OrganizationID, key, body)
		require.NoError(t, err)
		require.Equal(t, 200, status, string(raw))
		return raw
	}
	before := snapshotOrganizationResourceLedger(t, db, owner.OrganizationID)
	var proposal struct{ ProposalID string }
	require.NoError(t, json.Unmarshal(call("POST", chatPath+"/messages", uuid.NewString(), message), &proposal))
	require.NotEmpty(t, proposal.ProposalID)
	path := chatPath + "/proposals/" + proposal.ProposalID + "/confirm"
	key := uuid.NewString()
	var confirmed struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(call("POST", path, key, ""), &confirmed))
	require.False(t, confirmed.Task.CanReview)
	require.Equal(t, expectedSends, calls.Load())
	task, err := app.store.GetTask(ctx, owner, confirmed.Task.ID)
	require.NoError(t, err)
	run, found, err := app.agent.store.Lookup(ctx, agent.Scope{OrganizationID: owner.OrganizationID, ActorID: owner.ActorID}, binding, task.ExecutionRequestKey)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, agent.StopModelUnknown, run.State.StopReason)
	require.NotEmpty(t, run.State.PendingInvocationID)
	fact, err := app.agent.config.Ledger.ReadModelInvocation(ctx, owner.OrganizationID, run.State.PendingInvocationID)
	require.NoError(t, err)
	require.Equal(t, aicapability.InvocationDispatched, fact.Outcome)
	require.False(t, fact.UsageKnown)
	require.Contains(t, string(call("POST", path, key, "")), task.ID)
	require.Contains(t, string(call("GET", workbenchTaskBase+"/"+task.ID, "", "")), task.ID)
	recorder, err := aistore.NewStartupInvocationRecorder(ctx, db)
	require.NoError(t, err)
	originals, err := recorder.ReadProductContentRunInvocations(ctx, owner.OrganizationID, owner.ActorID, fact.MemberID, task.ID, run.State.RunID)
	require.NoError(t, err)
	require.Equal(t, []aicapability.InvocationRecord{fact}, originals)
	require.Equal(t, expectedSends, calls.Load())
	require.Equal(t, before, snapshotOrganizationResourceLedger(t, db, owner.OrganizationID))
	t.Log("first tenant: missing usage stayed UNKNOWN; same key and reopened receipt did not resend or debit")
}
