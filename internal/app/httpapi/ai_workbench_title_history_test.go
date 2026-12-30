package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/stretchr/testify/require"
)

type titleHistoryFixture struct {
	requests chan []byte
	otherID  string
}

func TestNativeTitleUserRevisions(t *testing.T) {
	testProductAgentOwnersWithFixtures(t, "full runtime content flow chat platform-mini", nil, nil,
		&productContentHTTPFixture{titleHistory: &titleHistoryFixture{requests: make(chan []byte, 8)}})
}

func (h *titleHistoryFixture) seed(t *testing.T, f *acquisitionHTTPFixture) {
	original := f.provider
	f.provider = acquisitionHTTPProviderFunc(func(ctx context.Context, source sourcing.AcquisitionSource) (sourcing.AcquisitionEvidence, error) {
		if source.OfferID == dualTenantTitleOffer {
			name := "Other product"
			return sourcing.AcquisitionEvidence{SchemaVersion: 1, SourceURL: source.URL, OfferID: source.OfferID, Title: &name,
				CapturedAt: time.Now().UTC(), ContentSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(name))), ParserVersion: "synthetic-evidence-v1"}, nil
		}
		ev, err := original.Acquire(ctx, source)
		if err != nil {
			return ev, err
		}
		for i := range 30 {
			sku := fmt.Sprintf("bottle-%02d", i)
			ev.Variants = append(ev.Variants, sourcing.AcquisitionVariant{SourceID: &sku, SKU: &sku, Attributes: []sourcing.AcquisitionAttribute{
				{Name: "容量", Value: fmt.Sprintf("%d mL", 450+25*i)}, {Name: "颜色", Value: fmt.Sprintf("色号%02d", i)},
			}})
		}
		raw, _ := json.Marshal(ev.Variants)
		ev.ContentSHA256 = fmt.Sprintf("%x", sha256.Sum256(append([]byte(*ev.Title), raw...)))
		return ev, nil
	})
	h.otherID = acquisitionHTTPCall(t, f.server(t), "POST", productAcquisitionBase, "admin", "B", uuid.NewString(), `{"source":"`+dualTenantTitleOffer+`"}`, 200).OperationID
}

func (h *titleHistoryFixture) exercise(t *testing.T, ctx context.Context, f *acquisitionHTTPFixture, app *aiWorkbenchApplication, server *httptest.Server, b agent.Binding, calls, plans *atomic.Int32) {
	owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
	identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	require.True(t, ok)
	other, err := app.agent.currentAcquisitionBinding(ctx, identity, h.otherID, "product")
	require.NoError(t, err)
	require.NotEqual(t, b.ProductKey, other.ProductKey)
	chat := func() string {
		t.Helper()
		create := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
		var opened struct{ Conversation aiworkbench.Conversation }
		require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "POST", workbenchChatBase, uuid.NewString(), create, 200), &opened))
		return workbenchChatBase + "/" + opened.Conversation.ID
	}
	submit := func(path string, product agent.Binding, turn string) string {
		t.Helper()
		return dualTitlePrepare(t, ctx, app, server, owner, path, dualTitleRequest(t, product, turn))
	}
	proposal := func(path, target string) aiworkbench.ExecutionProposal {
		t.Helper()
		p, err := app.store.GetProposal(ctx, owner, strings.TrimSuffix(strings.TrimPrefix(target, path+"/proposals/"), "/confirm"))
		require.NoError(t, err)
		return p
	}
	confirm := func(path string) workbenchTaskView {
		t.Helper()
		key := uuid.NewString()
		var result struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "POST", path, key, "", 200), &result))
		require.NotEmpty(t, result.Task.ID)
		require.Contains(t, string(dualTitleHTTP(t, server, owner, "POST", path, key, "", 200)), result.Task.ID)
		require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "GET", workbenchTaskBase+"/"+result.Task.ID, "", "", 200), &result))
		return result.Task
	}
	const last = "Keep the original product name. 沿用之前的更正，只写美式英文标题。"
	const early = "禁止宣称防漏。最初想突出户外主题。"
	var first []byte
	var adopt string
	for i, change := range []string{"取消户外主题，改用中性描述。", "保留户外主题，撤销中性描述。"} {
		path := chat()
		turns := []string{early}
		for n := range 8 {
			turns = append(turns, fmt.Sprintf("修订 %d，仅使用真实规格。", n)+strings.Repeat("不要虚构材质。", 10))
		}
		turns = append(turns, change, last)
		var target string
		for _, turn := range turns {
			target = submit(path, b, turn)
		}
		require.EqualValues(t, i, calls.Load())
		if i == 0 {
			p := proposal(path, target)
			for _, actor := range []aiworkbench.Scope{{OrganizationID: "A", ActorID: "admin"}, {OrganizationID: "B", ActorID: "admin2"}} {
				_, err := app.store.GetProposal(ctx, actor, p.ID)
				require.ErrorIs(t, err, aiworkbench.ErrNotFound)
				_, _, err = app.store.HistoryForCommand(ctx, actor, p.WorkbenchContextRef.CommandKey)
				require.ErrorIs(t, err, aiworkbench.ErrNotFound)
			}
			f.grants.revoked.Store(true)
			status, _, err := acquisitionHTTPRequest(server, "POST", target, "admin", "B", uuid.NewString(), "")
			f.grants.revoked.Store(false)
			require.NoError(t, err)
			require.Contains(t, []int{401, 403, 404}, status)
			require.Zero(t, calls.Load())
		}
		task := confirm(target)
		require.True(t, task.CanReview, task.Reason)
		require.EqualValues(t, i+1, calls.Load())
		require.Len(t, h.requests, 1)
		raw := <-h.requests
		var wire struct {
			Messages []struct{ Role, Content string }
		}
		require.NoError(t, json.Unmarshal(raw, &wire))
		require.Len(t, wire.Messages, 2)
		require.Equal(t, "user", wire.Messages[1].Role)
		var user struct {
			WorkContext aiworkbench.ProductTaskContext
			Canonical   canonicalinspect.Output
		}
		require.NoError(t, json.Unmarshal([]byte(wire.Messages[1].Content), &user))
		require.Equal(t, turns, user.WorkContext.UserRequirements)
		require.Contains(t, wire.Messages[1].Content, "en-US")
		require.Equal(t, 1, strings.Count(string(raw), last))
		require.Equal(t, b.ProductKey, user.Canonical.ProductKey)
		require.Equal(t, b.CatalogVersion, user.Canonical.CatalogVersion)
		require.Equal(t, b.PublicationID, user.Canonical.CatalogPublicationID)
		specs := map[string]map[string]string{}
		for _, v := range user.Canonical.Snapshot.Variants {
			specs[v.SKU] = map[string]string{}
			for _, attr := range v.Attributes {
				specs[v.SKU][attr.Name] = attr.Value
			}
		}
		require.Len(t, specs, 30)
		for n := range 30 {
			require.Equal(t, map[string]string{"容量": fmt.Sprintf("%d mL", 450+25*n), "颜色": fmt.Sprintf("色号%02d", n)}, specs[fmt.Sprintf("bottle-%02d", n)])
		}
		require.Len(t, task.UsageReceipts, 1)
		require.True(t, task.UsageReceipts[0].SettlementConfirmed)
		fact, err := app.agent.config.Ledger.ReadModelInvocation(ctx, "B", task.UsageReceipts[0].InvocationID)
		require.NoError(t, err)
		require.Equal(t, fmt.Sprintf("%x", sha256.Sum256(raw)), fact.InputHash)
		if i == 0 {
			first = raw
			adopt = task.ID
			p, err := app.store.GetProposal(ctx, owner, task.ProposalID)
			require.NoError(t, err)
			submit(path, b, "Subsequent revision")
			history, cmd, err := app.store.HistoryForCommand(ctx, owner, p.WorkbenchContextRef.CommandKey)
			require.NoError(t, err)
			frozen, err := cmd.ProductTaskContext(history)
			require.NoError(t, err)
			require.Equal(t, turns, frozen.UserRequirements)
			replay := dualTitleHTTP(t, server, owner, "POST", path+"/messages", cmd.IdempotencyKey, dualTitleRequest(t, b, last), 200)
			require.Contains(t, string(replay), p.ID)
			dualTitleHTTP(t, server, owner, "POST", path+"/messages", cmd.IdempotencyKey, dualTitleRequest(t, b, last+"!"), 409)
		} else {
			require.NotEqual(t, sha256.Sum256(first), sha256.Sum256(raw))
		}
		t.Logf("turns=%d variants=%d bytes=%d hash=%s", len(turns), len(specs), len(raw), fact.InputHash)
	}

	before := snapshotOwnedChannelPointLedger(t, f.owner)
	// Missing turns, changed text and broken reply references cannot create a
	// new starting point or change a previously prepared model input.
	path := chat()
	submit(path, b, "first")
	target := submit(path, b, last)
	p := proposal(path, target)
	history, _, err := app.store.HistoryForCommand(ctx, owner, p.WorkbenchContextRef.CommandKey)
	require.NoError(t, err)
	require.Len(t, history, 3)
	for _, tc := range []struct {
		id, field     string
		bad, original any
	}{
		{history[0].ID, "content", "changed", history[0].Content},
		{history[1].ID, "author_kind", aiworkbench.AuthorUser, aiworkbench.AuthorAssistant},
		{history[1].ID, "sequence", 100, history[1].Sequence},
		{p.AssistantMessageID, "sequence", 100, p.SourceSequence + 1},
	} {
		set := func(value any) {
			t.Helper()
			require.NoError(t, f.owner.Table("ai_workbench.messages").Where("id=?", tc.id).Update(tc.field, value).Error)
		}
		set(tc.bad)
		_, _, err = app.store.HistoryForCommand(ctx, owner, p.WorkbenchContextRef.CommandKey)
		require.ErrorIs(t, err, aiworkbench.ErrUnavailable)
		status, _, err := acquisitionHTTPRequest(server, "POST", target, "admin", "B", uuid.NewString(), "")
		require.NoError(t, err)
		require.GreaterOrEqual(t, status, 400)
		set(tc.original)
	}
	for _, tc := range []struct{ count, size int }{{25, 20}, {8, 8100}} {
		path := chat()
		for range tc.count {
			submit(path, b, strings.Repeat("a", tc.size))
		}
		key := uuid.NewString()
		body := dualTitleRequest(t, b, strings.Repeat("b", tc.size))
		raw := dualTitleHTTP(t, server, owner, "POST", path+"/messages", key, body, 413)
		require.Contains(t, string(raw), "CONTENT_INPUT_TOO_LARGE")
		_, err := app.store.GetCommand(ctx, owner, key)
		require.ErrorIs(t, err, aiworkbench.ErrNotFound)
	}
	path = chat()
	for range 4 {
		submit(path, b, strings.Repeat("仅保留已确认规格。", 200))
	}
	stopped := confirm(submit(path, b, last))
	require.Equal(t, string(agent.StopContentInputLimit), stopped.Reason)
	require.Empty(t, stopped.UsageReceipts)
	require.EqualValues(t, 2, calls.Load())
	require.Equal(t, before, snapshotOwnedChannelPointLedger(t, f.owner))

	// Adopt the earlier draft, then continue in a chat with a pending v1 proposal.
	path = chat()
	stale := submit(path, b, "EXCLUDED-OLD-VERSION")
	var reviewed struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(dualTitleHTTP(t, server, owner, "POST", workbenchTaskBase+"/"+adopt+"/review", uuid.NewString(), "", 200), &reviewed))
	reviewPath := titleBasePath + "/" + reviewed.Task.ReviewID
	draft := titleCall(t, server, "GET", reviewPath, "admin", "B", "", "", 200)
	decision, err := json.Marshal(review.DecisionInput{Action: "accept", ExpectedRevision: uint64(draft.Revision)})
	require.NoError(t, err)
	accepted := titleCall(t, server, "POST", reviewPath+"/decisions", "admin", "B", uuid.NewString(), string(decision), 200)
	adopted := titleCall(t, server, "POST", reviewPath+"/apply", "admin", "B", uuid.NewString(), fmt.Sprintf(`{"expected_revision":%d}`, accepted.Revision), 200)
	require.NotNil(t, adopted.Receipt)
	old := b
	b, err = app.agent.currentAcquisitionBinding(ctx, identity, old.ContextID, old.TargetPlatform)
	require.NoError(t, err)
	require.Equal(t, old.ProductKey, b.ProductKey)
	require.NotEqual(t, old.PublicationID, b.PublicationID)
	require.Equal(t, "2", b.CatalogVersion)
	dualTitleHTTP(t, server, owner, "POST", stale, uuid.NewString(), "", 409)
	newVersion := proposal(path, submit(path, b, "EXCLUDED-PREVIOUS"))
	latest, _, err := app.store.HistoryForCommand(ctx, owner, newVersion.WorkbenchContextRef.CommandKey)
	require.NoError(t, err)
	require.Len(t, latest, 1)
	submit(path, other, "EXCLUDED-OTHER")
	submit(path, b, "CURRENT-USER")
	unknown := confirm(submit(path, b, "preserve this task if the provider reports no usage"))
	require.False(t, unknown.CanReview)
	task, err := app.store.GetTask(ctx, owner, unknown.ID)
	require.NoError(t, err)
	run, found, err := app.agent.store.Lookup(ctx, agent.Scope{OrganizationID: "B", ActorID: "admin"}, b, task.ExecutionRequestKey)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, agent.StopModelUnknown, run.State.StopReason)
	require.NotEmpty(t, run.State.PendingInvocationID)
	require.Len(t, h.requests, 1)
	raw := string(<-h.requests)
	require.Contains(t, raw, "CURRENT-USER")
	require.NotContains(t, raw, "EXCLUDED-")
	require.EqualValues(t, 3, calls.Load())
	var claims, settlements int64
	require.NoError(t, f.owner.Table("ai_invocations").Count(&claims).Error)
	require.NoError(t, f.owner.Table("saas_organization_resource_operations").Where("operation_type='model_point_actual_finalize'").Count(&settlements).Error)
	require.EqualValues(t, 3, claims)
	require.EqualValues(t, 2, settlements)
	require.Zero(t, plans.Load())
	requireNativePendingLedger(t, f.owner, owner.OrganizationID, 2, run.State.PendingInvocationID, before)
}
