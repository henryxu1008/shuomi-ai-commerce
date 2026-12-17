package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
)

// Compare exact contents, not only row counts. Never print row contents.
func shopTitleReadEvidence(t *testing.T, db *gorm.DB) map[string]string {
	t.Helper()
	digest := map[string]string{}
	for _, name := range []string{"ai_workbench.conversations", "ai_workbench.messages", "ai_workbench.commands",
		"ai_workbench.execution_proposals", "ai_workbench.business_tasks", "ai_workbench.task_action_receipts",
		"product_agent_runs", "product_agent_tool_calls", "agent_configuration.execution_mode_snapshots",
		"agent_configuration.start_snapshots"} {
		var hash string
		require.NoError(t, db.Raw("SELECT encode(sha256(convert_to(COALESCE(jsonb_agg(to_jsonb(r) ORDER BY to_jsonb(r)::text),'[]'::jsonb)::text,'UTF8')),'hex') FROM "+name+" r").Scan(&hash).Error)
		require.Len(t, hash, 64)
		digest[name] = hash
	}
	return digest
}

func TestShopTitleOffByDefault(t *testing.T) {
	for _, a := range []*aiWorkbenchApplication{nil, {}, {shopTitleReceipts: true}} {
		found := 0
		for _, r := range aiWorkbenchRoutes(a) {
			if !strings.Contains(r.Path, "title-receipts") {
				continue
			}
			found++
			require.Equal(t, http.MethodGet, r.Method)
			require.Equal(t, authz.PermissionWorkbenchTaskRead, r.Permission)
			require.Equal(t, httproute.AuthPolicyVerifiedIdentity, r.AuthPolicy)
			require.Positive(t, r.RequestTimeout)
			require.LessOrEqual(t, r.RequestTimeout, 8*time.Second)
		}
		if a != nil && a.shopTitleReceipts {
			require.Equal(t, 2, found)
		} else {
			require.Zero(t, found)
		}
	}
	valid := "storeId=" + uuid.NewString() + "&scopeConfirmation=" + strings.Repeat("a", 64) + "&connectionVersion=1"
	_, err := shopTitleChoice(valid)
	require.NoError(t, err)
	for _, q := range []string{"", valid + "0.0", valid + "&member=someone", valid + "&storeId=" + uuid.NewString(), valid + "&cursor=forged",
		valid + "9007199254740992", valid + "&connectionVersion=2", strings.Replace(valid, "storeId=", "storeId=bad", 1), strings.Replace(valid, "Version=1", "Version=0", 1)} {
		_, e := shopTitleChoice(q)
		require.ErrorIs(t, e, aiworkbench.ErrInvalid)
	}
}

type shopTitleEvidenceReader struct {
	ownProductReader
	revokedItem                 string
	reads, denyAt, revokedReads atomic.Int32
	outage                      atomic.Bool
}

func (x *shopTitleEvidenceReader) ReadItem(ctx context.Context, id string) (collection.ItemDetail, error) {
	if x.outage.Load() {
		return collection.ItemDetail{}, collection.ErrUnavailable
	}
	if id == x.revokedItem {
		x.revokedReads.Add(1)
		return collection.ItemDetail{}, collection.ErrForbidden
	}
	if x.reads.Add(1) == x.denyAt.Load() {
		return collection.ItemDetail{}, collection.ErrForbidden
	}
	return x.ownProductReader.ReadItem(ctx, id)
}

func TestShopTitleReceipts(t *testing.T) {
	testProductAgentOwnersWithFixtures(t, "unified adk own content chat qwen daily dynamic budget", nil, nil, &productContentHTTPFixture{shopTitleReceipts: &shopTitleFixture{}})
}

// Simulate an interruption between committing the task and claiming a run.
// Preserve the real Prepare, AdmitConfirmation and AuthorizeReceipt methods.
type shopTitleNoClaim struct{ workbenchExecution }

func (shopTitleNoClaim) Start(context.Context, aiworkbench.BusinessTask) error {
	return aiworkbench.ErrUnavailable
}

type shopTitleFixture struct {
	disconnect, interrupt, rejoined, readOnly atomic.Bool
	resolver                                  organizationIdentityResolver
}

// Wrap the existing local-only recorder. A lost response and an interrupted
// result must not be converted into permission to reconcile, resume or start.
func (x *shopTitleFixture) transport(base http.RoundTripper) http.RoundTripper {
	return acquisitionHTTPTransport(func(r *http.Request) (*http.Response, error) {
		res, err := base.RoundTrip(r)
		if err != nil || (!x.disconnect.Load() && !x.interrupt.Load()) {
			return res, err
		}
		defer res.Body.Close()
		if x.disconnect.Load() {
			return nil, io.ErrUnexpectedEOF
		}
		var reply map[string]any
		if err := json.NewDecoder(res.Body).Decode(&reply); err != nil {
			return nil, err
		}
		output := reply["output"].([]any)[0].(map[string]any)["content"].([]any)[0].(map[string]any)
		output["text"] = `{"Kind":"interrupt","Unresolved":["请确认只使用已保存商品资料。"]}`
		raw, err := json.Marshal(reply)
		if err != nil {
			return nil, err
		}
		res.Body = io.NopCloser(bytes.NewReader(raw))
		return res, nil
	})
}

func (x *shopTitleFixture) Resolve(ctx context.Context, policy httproute.OrganizationAccessPolicy, input workbenchcontext.ResolveInput) (authidentity.AuthenticatedIdentity, error) {
	i, err := x.resolver.Resolve(ctx, policy, input)
	if x.rejoined.Load() {
		i.EffectiveMemberID = "rejoined"
	}
	if x.readOnly.Load() {
		i.Roles = []string{"listingkit_viewer"}
	}
	return i, err
}

func TestShopTitleStatus(t *testing.T) {
	for reason, want := range map[string]string{
		"START_NOT_CLAIMED": "not_started", "AGENT_RESULT_NOT_REVIEWABLE": "not_reviewable", "AGENT_INTERRUPTED": "paused",
		"AGENT_INTERRUPTED_DEADLINE_EXPIRED": "expired", "EXECUTION_OUTCOME_UNKNOWN": "unknown", "HUMAN_REVIEW_REQUIRED": "pending_review",
		"pending": "pending_review", "accepted": "accepted", "applied": "applied", "rejected": "rejected", "OTHER_INTERNAL_ERROR": "stopped",
	} {
		require.Equal(t, want, shopTitleStatus(aiworkbench.TaskProjection{Reason: reason}), reason)
	}
	require.Equal(t, "running", shopTitleStatus(aiworkbench.TaskProjection{State: aiworkbench.TaskRunning}))
}

func (x *shopTitleFixture) exercise(t *testing.T, ctx context.Context, f *acquisitionHTTPFixture, app *aiWorkbenchApplication, server *httptest.Server, selected aiworkbench.TaskSelection, calls, plans *atomic.Int32) {
	const member = "member-B-admin"
	x.resolver = app.agent.resolver
	app.agent.resolver = x
	app.allowedOrganizationIDs = []string{"A", "B"}
	app.agent.config.AllowedOrganizationIDs = []string{"A", "B"}
	north, south := uuid.NewString(), uuid.NewString()
	scope := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
	var version atomic.Uint64
	version.Store(1)
	var lostStore, lostSouth, disconnected, newObservation, outage atomic.Bool
	var connReads, revokeAt atomic.Int32
	app.scopes.reader.Store = func(ctx context.Context, owner aiworkbench.Scope, id string) (aiworkbench.StoreScopeFacts, error) {
		if _, e := app.scopeIdentity(ctx, owner, authz.PermissionWorkbenchStoreRead); e != nil || lostStore.Load() || id == south && lostSouth.Load() || id != north && id != south {
			return aiworkbench.StoreScopeFacts{}, aiworkbench.ErrNotFound
		}
		return aiworkbench.StoreScopeFacts{ID: id, Name: map[string]string{north: "北岸店", south: "南岸店"}[id], Platform: "shopify", Region: "US", Version: version.Load()}, nil
	}
	app.scopes.reader.Connection = func(ctx context.Context, owner aiworkbench.Scope, id string) (aiworkbench.StoreConnectionFacts, error) {
		if outage.Load() {
			return aiworkbench.StoreConnectionFacts{}, aiworkbench.ErrUnavailable
		}
		if connReads.Add(1) == revokeAt.Load() {
			lostStore.Store(true)
		}
		observed := "2026-11-14T00:00:00Z"
		if newObservation.Load() {
			observed = "2026-11-14T01:00:00Z"
		}
		if _, e := app.scopes.reader.Store(ctx, owner, id); e != nil {
			return aiworkbench.StoreConnectionFacts{}, e
		}
		return aiworkbench.StoreConnectionFacts{Version: version.Load(), ObservedAt: observed, Connected: !disconnected.Load()}, nil
	}
	post := func(path, body string) []byte {
		t.Helper()
		code, raw, err := acquisitionHTTPRequest(server, "POST", path, "admin", "B", uuid.NewString(), body)
		require.NoError(t, err)
		require.Equal(t, 200, code, string(raw))
		return raw
	}
	create := func() string {
		body := workbenchCreateFixtureBody(t, server, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
		var response struct{ Conversation aiworkbench.Conversation }
		require.NoError(t, json.Unmarshal(post(workbenchChatBase, body), &response))
		require.NotEmpty(t, response.Conversation.ID)
		return response.Conversation.ID
	}
	choose := func(shop string) *aiworkbench.StoreChoiceInput {
		_, confirmation, err := app.scopes.reader.Preview(ctx, scope, aiworkbench.ScopeSelection{Kind: "store", StoreID: shop})
		require.NoError(t, err)
		return &aiworkbench.StoreChoiceInput{Kind: "store", StoreID: shop, ScopeConfirmation: confirmation, ConnectionVersion: version.Load()}
	}
	title := reviewproposal.ContentSelection{Title: true, TargetLanguage: "en-US"}
	description := reviewproposal.ContentSelection{Description: true, TargetLanguage: "en-US"}
	prepareIn := func(path, shop, content string, field reviewproposal.ContentSelection) string {
		selected.Parameters = field
		body, e := json.Marshal(workbenchMessageBody{Content: content, TaskSelection: &selected, PrepareProductContent: true, StoreChoice: choose(shop)})
		require.NoError(t, e)
		var plan struct {
			ProposalID string
			Proposal   workbenchProposalCard
		}
		require.NoError(t, json.Unmarshal(post(path+"/messages", string(body)), &plan))
		require.True(t, plan.Proposal.ExecutionAuthorized, plan.Proposal.ModeUnavailableReason)
		var result struct{ Task workbenchTaskView }
		require.NoError(t, json.Unmarshal(post(path+"/proposals/"+plan.ProposalID+"/confirm", ""), &result))
		require.NotEmpty(t, result.Task.ID)
		return result.Task.ID
	}
	prepare := func(shop string, field reviewproposal.ContentSelection) (string, string) {
		path := workbenchChatBase + "/" + create()
		return path, prepareIn(path, shop, directContentFixtureMessage, field)
	}
	actor, org := "admin", "B"
	get := func(path, id string, choice *aiworkbench.StoreChoiceInput, expected string, want int, change ...func(*http.Request)) []byte {
		t.Helper()
		q := url.Values{"storeId": {choice.StoreID}, "scopeConfirmation": {choice.ScopeConfirmation}, "connectionVersion": {strconv.FormatUint(choice.ConnectionVersion, 10)}}
		path += "/title-receipts"
		if id != "" {
			path += "/" + id
		}
		req, err := http.NewRequest("GET", server.URL+path+"?"+q.Encode(), nil)
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+actor)
		req.Header.Set("X-Requested-Organization-ID", org)
		req.Header.Set("X-Expected-Member-ID", expected)
		for _, modify := range change {
			modify(req)
		}
		res, err := server.Client().Do(req)
		require.NoError(t, err)
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		require.NoError(t, err)
		require.Equal(t, want, res.StatusCode, string(data))
		if want == 200 {
			require.Equal(t, "private, no-store", res.Header.Get("Cache-Control"))
		}
		return data
	}
	sourcePath, id := prepare(north, title)
	anchor := workbenchChatBase + "/" + create()
	before, planningBefore := calls.Load(), plans.Load()
	record := shopTitleReadEvidence(t, f.owner)
	charge := snapshotOwnedChannelPointLedger(t, f.owner)
	target := choose(north)
	data := get(anchor, "", target, member, 200)
	require.Contains(t, string(data), id)
	require.Contains(t, string(get(anchor, id, target, member, 200)), id)
	require.JSONEq(t, `{"receipts":[]}`, string(get(anchor, "", choose(south), member, 200)))
	get(anchor, id, choose(south), member, 404)
	get(anchor, id, target, "member-B-other", 404)
	get(anchor, uuid.NewString(), target, member, 404)
	x.readOnly.Store(true) // a static viewer string is not a grant in the enterprise policy.
	get(anchor, "", target, member, 404)
	x.readOnly.Store(false)
	x.rejoined.Store(true)
	get(anchor, id, target, "rejoined", 404)
	get(anchor, "", target, member, 404)
	x.rejoined.Store(false)
	lostStore.Store(true)
	get(anchor, id, target, member, 404)
	lostStore.Store(false)
	disconnected.Store(true)
	get(anchor, id, target, member, 404)
	disconnected.Store(false)
	outage.Store(true)
	get(anchor, "", target, member, 503)
	outage.Store(false)
	newObservation.Store(true)
	require.JSONEq(t, string(data), string(get(anchor, "", target, member, 200)))
	// Same shop, new owner connection; neither a stale selection nor a fresh
	// selection for the replacement may grant the old receipt.
	version.Store(2)
	get(anchor, id, target, member, 404)
	get(anchor, id, choose(north), member, 404)
	require.JSONEq(t, `{"receipts":[]}`, string(get(anchor, "", choose(north), member, 200)))
	version.Store(1)

	// Revoke just before response in the final store owner lookup.
	connReads.Store(0)
	get(anchor, id, target, member, 200)
	require.GreaterOrEqual(t, connReads.Load(), int32(4))
	revokeAt.Store(connReads.Load())
	connReads.Store(0)
	denied := get(anchor, id, target, member, 404)
	require.NotContains(t, string(denied), id)
	lostStore.Store(false)
	revokeAt.Store(0)
	products := &shopTitleEvidenceReader{ownProductReader: app.agent.ownProducts}
	app.agent.ownProducts = products
	get(anchor, id, target, member, 200)
	require.GreaterOrEqual(t, products.reads.Load(), int32(2))
	products.denyAt.Store(products.reads.Load())
	products.reads.Store(0)
	get(anchor, id, target, member, 404)
	products.outage.Store(true)
	get(anchor, "", target, member, 503)
	app.agent.ownProducts = products.ownProductReader
	require.Equal(t, record, shopTitleReadEvidence(t, f.owner))
	require.Equal(t, before, calls.Load())
	require.Equal(t, planningBefore, plans.Load())
	require.Equal(t, charge, snapshotOwnedChannelPointLedger(t, f.owner))

	original, err := app.store.ReadTask(ctx, scope, id)
	require.NoError(t, err)
	proposal, err := app.store.GetProposal(ctx, scope, original.ProposalID)
	require.NoError(t, err)
	cmd, err := app.store.GetCommand(ctx, scope, original.WorkbenchContextRef.CommandKey)
	require.NoError(t, err)
	var req agent.Request
	require.NoError(t, json.Unmarshal(original.ExecutionRequest, &req))
	require.True(t, directShopTitleOrigin(original, proposal, cmd, req, cmd.MemberID))
	require.False(t, directShopTitleOrigin(original, proposal, cmd, req, "other-member"))
	for _, alter := range []func(*aiworkbench.BusinessTask){
		func(v *aiworkbench.BusinessTask) { v.ScheduledOccurrenceID = uuid.NewString() },
		func(v *aiworkbench.BusinessTask) { v.ConversationID = uuid.NewString() },
		func(v *aiworkbench.BusinessTask) { v.SourceMessageID = uuid.NewString() },
		func(v *aiworkbench.BusinessTask) { v.ProposalID = uuid.NewString() },
		func(v *aiworkbench.BusinessTask) { v.ProposalDigest = "broken" },
		func(v *aiworkbench.BusinessTask) { v.ExecutionRequestKey = uuid.NewString() },
		func(v *aiworkbench.BusinessTask) { v.ConfigurationSnapshotRef.Digest = "broken" },
	} {
		copy := original
		alter(&copy)
		require.False(t, directShopTitleOrigin(copy, proposal, cmd, req, cmd.MemberID))
	}
	mismatch := req
	mismatch.Binding.CatalogVersion = "999999"
	require.False(t, directShopTitleOrigin(original, proposal, cmd, mismatch, cmd.MemberID))
	mismatch = req
	mismatch.Binding.PublicationID = uuid.NewString()
	require.False(t, directShopTitleOrigin(original, proposal, cmd, mismatch, cmd.MemberID))
	wrong := cmd
	wrong.WorkScope.DirectContentVersion = ""
	require.False(t, directShopTitleOrigin(original, proposal, wrong, req, cmd.MemberID))
	wrong = cmd
	wrong.WorkScope.RevisionTaskID = uuid.NewString()
	require.False(t, directShopTitleOrigin(original, proposal, wrong, req, cmd.MemberID))

	for _, tc := range []struct {
		run  *agent.Record
		want string
	}{
		{nil, "not_started"},
		{&agent.Record{State: agent.State{Request: req, RunID: uuid.NewString(), Phase: agent.Interrupted,
			Deadline: time.Now().Add(time.Minute), Scope: agent.Scope{OrganizationID: "B", ActorID: "admin"}}}, "paused"},
	} {
		projected, e := aiworkbench.ProjectTask(original, tc.run, "", time.Now())
		require.NoError(t, e)
		require.Equal(t, tc.want, shopTitleStatus(projected))
	}

	otherActor := func(actor, org string) (string, *aiworkbench.StoreChoiceInput) {
		t.Helper()
		createBody := workbenchCreateFixtureBody(t, server, actor, org, aiworkbench.ScopeSelection{Kind: "general"}, false)
		code, data, e := acquisitionHTTPRequest(server, "POST", workbenchChatBase, actor, org, uuid.NewString(), createBody)
		require.NoError(t, e)
		require.Equal(t, 200, code, string(data))
		var info struct{ Conversation aiworkbench.Conversation }
		require.NoError(t, json.Unmarshal(data, &info))
		selection := workbenchCreateFixtureBody(t, server, actor, org, aiworkbench.ScopeSelection{Kind: "store", StoreID: north}, false)
		var proof struct{ ScopeConfirmation string }
		require.NoError(t, json.Unmarshal([]byte(selection), &proof))
		ch := *target
		ch.ScopeConfirmation = proof.ScopeConfirmation
		return info.Conversation.ID, &ch
	}

	for _, other := range []struct{ actor, org string }{{"admin2", "B"}, {"admin", "A"}} {
		actor, org = other.actor, other.org
		ownChat, chosen := otherActor(actor, org)
		ownAnchor := workbenchChatBase + "/" + ownChat
		otherMember := "member-" + org + "-" + actor
		get(anchor, id, chosen, otherMember, 404)
		get(ownAnchor, id, chosen, otherMember, 404)
		require.JSONEq(t, `{"receipts":[]}`, string(get(ownAnchor, "", chosen, otherMember, 200)))
	}
	actor, org = "admin", "B"
	// Fill more than the bounded window with valid newer work in another shop.
	for n := 0; n < 13; n++ {
		prepare(south, title)
	}
	for n := 0; n < 13; n++ {
		_, otherPurpose := prepare(north, description)
		if n == 0 {
			get(anchor, otherPurpose, target, member, 404)
		}
	}
	require.JSONEq(t, string(data), string(get(anchor, "", target, member, 200)))
	var page struct{ Receipts []shopTitleReceipt }
	require.NoError(t, json.Unmarshal(get(anchor, "", choose(south), member, 200), &page))
	require.Len(t, page.Receipts, 6)

	// A full candidate batch in THIS shop can still fail current product
	// authorization. Tied timestamps must not skip the older eligible task.
	store := app.agent.ownProducts.(*collection.Service)
	otherProduct, err := store.Mutate(ctx, uuid.NewString(), collection.Mutation{Action: "create_product", Product: &collection.OwnProduct{
		Title: "Second own product", Description: "600 mL stainless steel cup", Images: []string{"https://images.example.org/cup.png"},
		Variants: []collection.OwnVariant{{SourceID: "silver", SKU: "SECOND-SILVER", Currency: "CNY"}},
	}})
	require.NoError(t, err)
	otherItem, err := store.ReadItem(ctx, otherProduct.ItemID)
	require.NoError(t, err)
	firstSubject := selected.Subject
	selected.Subject = aiworkbench.Subject{Kind: "own_product", ID: otherProduct.ItemID,
		CatalogVersion: strconv.FormatUint(otherItem.Item.Source.Version, 10), PublicationID: otherItem.Item.Source.PublicationID}
	var newer []string
	for n := 0; n < 13; n++ {
		_, otherID := prepare(north, title)
		newer = append(newer, otherID)
	}
	selected.Subject = firstSubject
	// A shared time is valid for multiple tasks. The internal seek key must
	// include the task ID rather than using a timestamp alone.
	result := f.owner.Exec("UPDATE ai_workbench.business_tasks SET created_at=statement_timestamp() WHERE id IN ?", newer)
	require.NoError(t, result.Error)
	require.EqualValues(t, 13, result.RowsAffected)
	require.NotContains(t, string(get(anchor, "", target, member, 200)), id)
	revoked := &shopTitleEvidenceReader{ownProductReader: store, revokedItem: otherProduct.ItemID}
	app.agent.ownProducts = revoked
	get(anchor, newer[0], target, member, 404)
	revoked.revokedReads.Store(0)
	require.JSONEq(t, string(data), string(get(anchor, "", target, member, 200)), "revoked same-shop tasks must not hide an earlier receipt")
	require.EqualValues(t, len(newer), revoked.revokedReads.Load(), "do not skip or repeat records with tied timestamps")

	// Model a gap before Agent claim, and separately a result without the
	// review owner's validation. Neither is an unknown execution outcome.
	exec := app.service.Execute.(workbenchExecution)
	app.service.Execute = shopTitleNoClaim{exec}
	noStartCount := calls.Load()
	_, unclaimedID := prepare(south, title)
	app.service.Execute = exec
	require.Equal(t, noStartCount, calls.Load())
	_, invalidID := prepare(south, title)
	invalid := f.owner.Exec(`UPDATE product_agent_runs r
        SET payload=convert_to(jsonb_set(convert_from(payload,'UTF8')::jsonb,'{State,Validation}','null'::jsonb)::text,'UTF8')
        FROM ai_workbench.business_tasks t WHERE t.id=? AND r.phase='human_review_required'
        AND (r.org,r.actor,r.request_key)=(t.organization_id::text,t.owner_user_id::text,t.execution_request_key::text)`, invalidID)
	require.NoError(t, invalid.Error)
	require.EqualValues(t, 1, invalid.RowsAffected)
	x.interrupt.Store(true)
	_, pausedID := prepare(south, title)
	x.interrupt.Store(false)
	x.disconnect.Store(true)
	_, lostID := prepare(south, title)
	x.disconnect.Store(false)
	snapshot := shopTitleReadEvidence(t, f.owner)
	count, planCount := calls.Load(), plans.Load()
	money := snapshotOwnedChannelPointLedger(t, f.owner)
	for n := 0; n < 2; n++ {
		require.Contains(t, string(get(anchor, unclaimedID, choose(south), member, 200)), `"status":"not_started"`)
		require.Contains(t, string(get(anchor, invalidID, choose(south), member, 200)), `"status":"not_reviewable"`)
		require.Contains(t, string(get(anchor, pausedID, choose(south), member, 200)), `"status":"paused"`)
		require.Contains(t, string(get(anchor, lostID, choose(south), member, 200)), `"status":"unknown"`)
	}
	require.Equal(t, count, calls.Load())
	require.Equal(t, planCount, plans.Load())
	require.Equal(t, snapshot, shopTitleReadEvidence(t, f.owner))
	require.Equal(t, money, snapshotOwnedChannelPointLedger(t, f.owner))

	get(anchor, id, target, member, 400, func(r *http.Request) { r.Header.Set("Idempotency-Key", uuid.NewString()) })
	get(anchor, id, target, member, 400, func(r *http.Request) { r.Body = io.NopCloser(strings.NewReader("{}")); r.ContentLength = 2 })
	get(anchor, id, target, member, 400, func(r *http.Request) { r.Header.Set("Content-Encoding", "gzip") })

	// Unlike a DB outage, an ineligible or badly shaped row must not mask
	// the other valid rows. Mutate synthetic evidence only, never live rows.
	change := func(sql string, key string) {
		t.Helper()
		result := f.owner.Exec(sql, key)
		require.NoError(t, result.Error)
		require.EqualValues(t, 1, result.RowsAffected)
		require.NotContains(t, string(get(anchor, "", choose(south), member, 200)), key)
		get(anchor, key, choose(south), member, 404)
	}
	change(`UPDATE ai_workbench.commands SET frozen_scope=jsonb_set(frozen_scope,'{StoreChoice,Store,StoreVersion}','null'::jsonb)
        WHERE proposal_id=(SELECT proposal_id FROM ai_workbench.business_tasks WHERE id=?)`, page.Receipts[0].TaskID)
	change(`UPDATE ai_workbench.commands SET work_scope=jsonb_set(work_scope,'{store_choice,connectionVersion}','"wrong"'::jsonb)
        WHERE proposal_id=(SELECT proposal_id FROM ai_workbench.business_tasks WHERE id=?)`, page.Receipts[1].TaskID)
	change(`UPDATE ai_workbench.commands SET frozen_scope=jsonb_set(frozen_scope,'{StoreChoice,Store,Name}','[]'::jsonb)
        WHERE proposal_id=(SELECT proposal_id FROM ai_workbench.business_tasks WHERE id=?)`, page.Receipts[2].TaskID)
	change(`UPDATE ai_workbench.business_tasks SET execution_request=jsonb_set(execution_request,'{Binding}','null'::jsonb) WHERE id=?`, page.Receipts[3].TaskID)
	require.Contains(t, string(get(anchor, "", choose(south), member, 200)), lostID)

	// Using a result intentionally creates a new product revision. A read
	// must still authorize the pinned historical revision from the old task.
	var reviewed struct{ Task workbenchTaskView }
	require.NoError(t, json.Unmarshal(post(workbenchTaskBase+"/"+id+"/review", ""), &reviewed))
	require.NotEmpty(t, reviewed.Task.ReviewID)
	view := titleCall(t, server, "GET", titleBasePath+"/"+reviewed.Task.ReviewID, "admin", "B", "", "", 200)
	accepted := titleDecision(t, server, view, "accept", "admin", "", 200)
	applied := titleApply(t, server, accepted, uuid.NewString(), 200)
	require.NotNil(t, applied.Receipt)
	require.NotEqual(t, selected.Subject.CatalogVersion, strconv.FormatUint(applied.Receipt.ProductVersion, 10))
	record = shopTitleReadEvidence(t, f.owner)
	before, planningBefore = calls.Load(), plans.Load()
	charge = snapshotOwnedChannelPointLedger(t, f.owner)
	for n := 0; n < 2; n++ {
		require.Contains(t, string(get(anchor, id, target, member, 200)), `"status":"applied"`)
		require.Contains(t, string(get(anchor, "", target, member, 200)), id)
	}
	require.Equal(t, record, shopTitleReadEvidence(t, f.owner))

	archive := func(path string) {
		t.Helper()
		item, err := app.store.Get(ctx, scope, strings.TrimPrefix(path, workbenchChatBase+"/"))
		require.NoError(t, err)
		yes := true
		_, err = app.store.SetMetadata(ctx, scope, item.ID, item.MetadataRevision, aiworkbench.MetadataChange{Archived: &yes})
		require.NoError(t, err)
	}
	archive(sourcePath)
	require.JSONEq(t, `{"receipts":[]}`, string(get(anchor, "", target, member, 200)))
	get(anchor, id, target, member, 404)
	archive(anchor)
	get(anchor, "", target, member, 404)
	require.Equal(t, before, calls.Load())
	require.Equal(t, planningBefore, plans.Load())
	require.Equal(t, charge, snapshotOwnedChannelPointLedger(t, f.owner))

	// Two different products/shops authorized at send time in the SAME Chat.
	// The second direct title consumes its own turn, not the previous task.
	{
		app.agent.ownProducts = store
		unread := workbenchChatBase + "/" + create()
		sameChat := workbenchChatBase + "/" + create()
		prior := directContentFixtureMessage + " 优先表达保温杯容量"
		later := directContentFixtureMessage + " 优先表达马克杯把手"
		selected.Subject = aiworkbench.Subject{Kind: "own_product", ID: otherProduct.ItemID, CatalogVersion: strconv.FormatUint(otherItem.Item.Source.Version, 10), PublicationID: otherItem.Item.Source.PublicationID}
		southID := prepareIn(sameChat, south, prior, title)
		southChoice := choose(south)
		identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
		require.True(t, ok)
		effective, err := app.agent.ownSource(ctx, identity, firstSubject.ID, nil)
		require.NoError(t, err)
		selected.Subject = aiworkbench.Subject{Kind: "own_product", ID: firstSubject.ID, CatalogVersion: effective.Binding.CatalogVersion, PublicationID: effective.Binding.PublicationID}
		northID := prepareIn(sameChat, north, later, title)
		second, err := app.store.ReadTask(ctx, scope, northID)
		require.NoError(t, err)
		hist, cmd, err := app.store.HistoryForCommand(ctx, scope, second.WorkbenchContextRef.CommandKey)
		require.NoError(t, err)
		require.True(t, cmd.DirectContentAccepted())
		require.Greater(t, cmd.SourceSequence, uint64(1))
		require.Equal(t, cmd.SourceSequence, cmd.WorkScope.HistoryStartSequence)
		input, err := cmd.ProductTaskContext(hist)
		require.NoError(t, err)
		require.Equal(t, []string{later}, input.UserRequirements)
		require.Equal(t, "北岸店", input.StoreName)
		before := shopTitleReadEvidence(t, f.owner)
		count, planCount := calls.Load(), plans.Load()
		money := snapshotOwnedChannelPointLedger(t, f.owner)
		northReceipt := get(unread, northID, target, member, 200)
		require.Contains(t, string(northReceipt), `"status":"pending_review"`)
		northList := get(unread, "", target, member, 200)
		require.Contains(t, string(northList), northID)
		get(unread, southID, southChoice, member, 200)

		// Revoke only the unused South shop; the North receipt survives.
		lostSouth.Store(true)
		get(unread, southID, southChoice, member, 404)
		require.JSONEq(t, string(northList), string(get(unread, "", target, member, 200)))
		require.JSONEq(t, string(northReceipt), string(get(unread, northID, target, member, 200)))
		lostSouth.Store(false)

		// Revoke only the earlier product independently; do not consult it.
		past := &shopTitleEvidenceReader{ownProductReader: store, revokedItem: otherProduct.ItemID}
		app.agent.ownProducts = past
		get(unread, southID, southChoice, member, 404)
		past.revokedReads.Store(0)
		require.JSONEq(t, string(northReceipt), string(get(unread, northID, target, member, 200)))
		require.Zero(t, past.revokedReads.Load(), "the exact North lookup never consults the preceding South product")
		require.EqualValues(t, 2, past.reads.Load(), "check the original product on admission and just before replying")
		require.Contains(t, string(get(unread, "", target, member, 200)), northID)

		// Revoke the product the North task actually consumed; hide it.
		app.agent.ownProducts = &shopTitleEvidenceReader{ownProductReader: store, revokedItem: firstSubject.ID}
		get(unread, northID, target, member, 404)
		require.NotContains(t, string(get(unread, "", target, member, 200)), northID)
		get(unread, southID, southChoice, member, 200)
		app.agent.ownProducts = store
		require.Equal(t, before, shopTitleReadEvidence(t, f.owner))
		require.Equal(t, count, calls.Load())
		require.Equal(t, planCount, plans.Load())
		require.Equal(t, money, snapshotOwnedChannelPointLedger(t, f.owner))

		// A legacy or non-exact window must never inherit single-turn authority.
		// Only synthetic rows are changed; the other shop remains readable.
		for _, invalidWindow := range []string{"null", "1", "\"3\""} {
			out := f.owner.Exec(`UPDATE ai_workbench.commands SET work_scope=jsonb_set(work_scope,'{history_start_sequence}',?::jsonb)
                WHERE organization_id=? AND actor_id=? AND idempotency_key=?`, invalidWindow, scope.OrganizationID, scope.ActorID, cmd.IdempotencyKey)
			require.NoError(t, out.Error)
			require.EqualValues(t, 1, out.RowsAffected)
			get(unread, northID, target, member, 404)
			require.NotContains(t, string(get(unread, "", target, member, 200)), northID)
			get(unread, southID, southChoice, member, 200)
		}
		require.Equal(t, count, calls.Load())
		require.Equal(t, planCount, plans.Load())
		require.Equal(t, money, snapshotOwnedChannelPointLedger(t, f.owner))
	}
}
