package httpapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	confighttp "github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	einoruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/agent/eino"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	prepstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/preparation"
	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/shopifyguard"
	effectsstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/submission"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	reviewstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/review"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/selection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/selection/tools/selectioninspect"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestSavedSelectionListingAdvice(t *testing.T) {
	for _, name := range []string{"selectable", "no-winner", "non-own", "inferred-price", "review-attribute"} {
		t.Run(name, func(t *testing.T) { testProductAgentOwners(t, "selection") })
	}
}

// Continue the actual two-decision Eino run, not a separately generated recommendation.
// The only permitted changes after that run are the user's explicit original-Chat choice
// and the deliberately named fixture mutations used to exercise historical/denied reads.
func exerciseListingAdvice(t *testing.T, f *acquisitionHTTPFixture, parent *productAgentApplication, application *productSelectionApplication, guardedStore agent.Store, items *collection.Service, actor context.Context, deps routeAuthDependencies, permissions *authz.ListingKitAuthorizer, server *httptest.Server, input selectionInput, path string, result selectionRunDTO, limited, replaced *atomic.Bool, calls *atomic.Int32) {
	t.Helper()
	req := func(token, org, url string, want int) []byte {
		t.Helper()
		code, data, err := acquisitionHTTPRequest(server, "GET", url, token, org, "", "")
		require.NoError(t, err)
		require.Equal(t, want, code, string(data))
		return data
	}
	advicePath := path + "/listing-advice"
	get := func() (listingAdviceDTO, []byte) {
		t.Helper()
		data := req("admin", "B", advicePath, 200)
		var out listingAdviceDTO
		require.NoError(t, json.Unmarshal(data, &out))
		require.Equal(t, result.RunID, out.RunID)
		require.Equal(t, input.ContextID, out.ContextID)
		require.Equal(t, result.RequestKey, out.RequestKey)
		return out, data
	}
	recentPath := confighttp.Base + "/" + agentconfig.SelectionAgentID + "/recent-runs?pageSize=1"
	counts := func() map[string]int64 {
		t.Helper()
		out := map[string]int64{}
		for _, table := range []string{"product_agent_runs", "product_agent_tool_calls", "ai_invocations", "saas_organization_resource_reservations", "ai_workbench.commands", "ai_workbench.messages", "product_title_proposals", "ai_workbench.business_tasks", "saas_organization_resource_events", "ai_workbench.message_listing_bindings", "listing_target_records", "ai_workbench.message_listing_goal_selections", "ai_workbench.message_listing_stages", "listing_shopify_dispatches"} {
			var exists bool
			require.NoError(t, f.owner.Raw("SELECT to_regclass(?) IS NOT NULL", table).Scan(&exists).Error)
			if !exists {
				continue
			}
			var n int64
			require.NoError(t, f.owner.Table(table).Count(&n).Error)
			out[table] = n
		}
		var bucket struct{ Available, Reserved, Consumed int64 }
		require.NoError(t, f.owner.Table("saas_organization_resource_buckets").Where("organization_id=? AND resource_type=?", "B", "ai_point").Take(&bucket).Error)
		out["balance.available"] = bucket.Available
		out["balance.reserved"] = bucket.Reserved
		out["balance.consumed"] = bucket.Consumed
		return out
	}
	before := counts()
	out, first := get()
	require.Equal(t, result.Revision, out.Revision)
	require.Equal(t, result.Proposal.Overview, out.Overview)
	_, again := get()
	require.JSONEq(t, string(first), string(again))
	require.Equal(t, before, counts())
	require.EqualValues(t, 2, calls.Load())
	if strings.Contains(t.Name(), "/no-winner") {
		require.Equal(t, "historical", out.Status)
		require.Nil(t, out.Recommendation)
		return
	}
	if strings.Contains(t.Name(), "/non-own") {
		require.Equal(t, "historical", out.Status)
		require.NotNil(t, out.Recommendation)
		require.Equal(t, result.Proposal.RecommendedItemID, out.Recommendation.ItemID)
		return
	}
	require.Equal(t, "selectable", out.Status, string(first))
	require.NotNil(t, out.Recommendation)
	require.Equal(t, result.Proposal.RecommendedItemID, out.Recommendation.ItemID)
	require.Equal(t, result.Proposal.Assessments[0].Advice, out.Recommendation.Advice)
	require.Len(t, out.Recommendation.Evidence, 1)
	matched := false
	for _, p := range result.Inspection.Products {
		if p.Ref.ItemID != out.Recommendation.ItemID {
			continue
		}
		for _, fact := range p.Facts {
			if fact.ID != result.Proposal.Assessments[0].EvidenceIDs[0] {
				continue
			}
			var s string
			if json.Unmarshal(fact.Value, &s) != nil {
				s = string(fact.Value)
			}
			require.Equal(t, s, out.Recommendation.Evidence[0].Value)
			require.Equal(t, fact.Path, out.Recommendation.Evidence[0].Path)
			matched = true
		}
	}
	require.True(t, matched)
	recent := req("admin", "B", recentPath, 200)
	require.Contains(t, string(recent), result.RunID)

	if wanted := selectionTraceCitation(t); wanted != "" {
		require.Equal(t, "source_uncertain", out.Recommendation.Evidence[0].Qualifier)
		assertSelectionSourceQualifier(t, f.owner, actor, result, wanted)
		selectionAdviceChat(t, f, parent, items, deps, permissions, out.Recommendation.ItemID, func() { _, data := get(); require.JSONEq(t, string(first), string(data)) }, counts)
		return
	}
	olderCursor := selectionAdviceSecondPage(t, server, application, guardedStore, actor, input, result, recentPath)
	selectionAdviceChat(t, f, parent, items, deps, permissions, out.Recommendation.ItemID, func() { _, data := get(); require.JSONEq(t, string(first), string(data)) }, counts)
	// Substituting a different actor, org, membership or run key never returns the private advice.
	denied := func(token, org, url string, want int) {
		t.Helper()
		body := req(token, org, url, want)
		require.NotContains(t, string(body), result.Proposal.Overview)
		require.NotContains(t, string(body), out.Recommendation.ItemID)
		var fields map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(body, &fields))
		// Route-level denials contain code only; the shared auth middleware may add generic error-envelope fields.
		require.Contains(t, fields, "code")
		for _, name := range []string{"runId", "contextId", "requestKey", "overview", "recommendation", "itemId", "revision"} {
			require.NotContains(t, fields, name)
		}
	}
	denied("admin", "B", strings.Replace(advicePath, result.RequestKey, uuid.NewString(), 1), 404)
	replaced.Store(true)
	denied("admin", "B", advicePath, 404)
	replaced.Store(false)
	limited.Store(true)
	req("admin", "B", olderCursor, 403)
	denied("admin", "B", advicePath, 403)
	limited.Store(false)
	denied("admin2", "A", advicePath, 404)
	// The old readRun may finalize an expired Running row; the recommendation GET cannot.
	row := func() *gorm.DB { return f.owner.Table("product_agent_runs").Where("run_id=?", result.RunID) }
	saved := func() []byte { var p []byte; require.NoError(t, row().Select("payload").Row().Scan(&p)); return p }
	original := saved()
	var run agent.Record
	write := func() {
		t.Helper()
		r := row().Updates(map[string]any{"phase": run.State.Phase, "revision": run.State.Revision, "payload": []byte(mustSelectionJSON(t, run))})
		require.NoError(t, r.Error)
		require.EqualValues(t, 1, r.RowsAffected)
	}
	reset := func() { require.NoError(t, json.Unmarshal(original, &run)); write() }
	require.NoError(t, json.Unmarshal(original, &run))
	run.State.Phase = agent.Running
	run.State.StartedAt = time.Now().UTC().Add(-2 * time.Hour)
	run.State.Deadline = run.State.StartedAt.Add(time.Hour)
	write()
	expired := saved()
	expectUnavailable := func() {
		t.Helper()
		v, body := get()
		require.Equal(t, "no_advice", v.Status)
		require.Nil(t, v.Recommendation)
		require.Empty(t, v.Overview)
		require.NotContains(t, string(body), out.Recommendation.ItemID)
	}
	expectUnavailable()
	require.Equal(t, expired, saved())
	var finalized selectionRunDTO
	require.NoError(t, json.Unmarshal(req("admin", "B", path, 200), &finalized))
	require.Equal(t, agent.Stopped, finalized.Phase)
	require.Equal(t, agent.StopExecutionOutcomeUnknown, finalized.StopReason)
	require.Equal(t, strconv.FormatUint(run.State.Revision+1, 10), finalized.Revision)
	reset()
	for j := range run.State.History {
		o := &run.State.History[j]
		if o.Tool == agentconfig.SelectionInspectToolRef() {
			o.AuditStatus = commercetool.AuditStatusRecordFailed
		}
	}
	write()
	pre := saved()
	expectUnavailable()
	require.Equal(t, pre, saved())
	reset()
	var otherID string
	for _, x := range input.Candidates {
		if x.ItemID != out.Recommendation.ItemID {
			otherID = x.ItemID
		}
	}
	require.NotEmpty(t, otherID)
	detail, err := items.ReadItem(actor, otherID)
	require.NoError(t, err)
	repo, err := catalogstore.NewRepository(f.owner)
	require.NoError(t, err)
	id := catalog.SnapshotIdentity{TenantID: "B", ProductKey: detail.Item.Source.ProductKey}
	head, err := repo.GetCurrentSnapshot(actor, id)
	require.NoError(t, err)
	require.EqualValues(t, 1, head.Version)
	snap := head.Snapshot
	snap.Title += " revised outside Collection"
	next, err := repo.PublishSnapshot(actor, catalog.PublishRequest{Identity: id, ExpectedBaseVersion: &head.Version, PublicationID: uuid.NewString(), Snapshot: snap})
	require.NoError(t, err)
	require.EqualValues(t, 2, next.Version)
	still, err := items.ReadItem(actor, otherID)
	require.NoError(t, err)
	require.Equal(t, detail.Item.Source, still.Item.Source)
	require.Equal(t, detail.Item.Revision, still.Item.Revision)
	outdated, _ := get()
	require.Equal(t, "historical", outdated.Status)
	require.Equal(t, out.Recommendation.ItemID, outdated.Recommendation.ItemID)
	_, err = items.Mutate(actor, uuid.NewString(), collection.Mutation{Action: "archive_item", ItemID: otherID, ExpectedRevision: detail.Item.Revision})
	require.NoError(t, err)
	denied("admin", "B", advicePath, 404)
	require.EqualValues(t, 2, calls.Load())
}

func selectionAdviceChat(t *testing.T, f *acquisitionHTTPFixture, parent *productAgentApplication, items *collection.Service, deps routeAuthDependencies, permissions *authz.ListingKitAuthorizer, itemID string, readAdvice func(), counts func() map[string]int64) {
	t.Helper()
	ctx := context.Background()
	for _, install := range []func(*gorm.DB) error{prepstore.InstallSchema, recordstore.InstallSchema, prepstore.InstallOperationSchema, prepstore.InstallUploadPlanSchema, effectsstore.InstallSchema} {
		require.NoError(t, install(f.owner))
	}
	_, setupErr := shopifyguard.InstallIsolated(ctx, f.owner)
	require.NoError(t, setupErr)
	require.NoError(t, workstore.InstallSchema(f.owner))
	require.NoError(t, f.owner.Exec("DO $$ BEGIN IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname='ai_workbench_runtime') THEN CREATE ROLE ai_workbench_runtime LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS; END IF; END $$").Error)
	require.NoError(t, f.owner.Exec("ALTER ROLE ai_workbench_runtime PASSWORD 'chat808-fixture'").Error)
	require.NoError(t, workstore.GrantRuntime(f.owner, "ai_workbench_runtime"))
	var database string
	require.NoError(t, f.owner.Raw("SELECT current_database()").Scan(&database).Error)
	require.True(t, strings.HasPrefix(database, "issue398_http_"))
	require.NoError(t, f.owner.Exec("GRANT CONNECT ON DATABASE \""+database+"\" TO ai_workbench_runtime").Error)
	db, err := gorm.Open(postgres.Open(os.Getenv("ISSUE398_TEST_DSN")+" dbname="+database+" user=ai_workbench_runtime password=chat808-fixture"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	installSyntheticGoal(t, ctx, f.owner, db)
	store, err := workstore.New(db)
	require.NoError(t, err)
	owner := aiworkbench.Scope{OrganizationID: "B", ActorID: "admin"}
	const member = "member-B-admin"
	scope := aiworkbench.BusinessScope{Version: aiworkbench.BusinessScopeVersion, Kind: "general"}
	c, _, err := store.CreateScoped(ctx, owner, uuid.NewString(), aiworkbench.CreateInput{Selection: &aiworkbench.ScopeSelection{Kind: "general"}, MemberID: member}, &scope, nil)
	require.NoError(t, err)
	k := uuid.NewString()
	cmd, _, err := store.AppendUser(ctx, owner, c.ID, k, aiworkbench.MessageInput{PlainReply: aiworkbench.PlainReplyVersion, Content: syntheticGoalText}, func(h []aiworkbench.Message, inv string) (aiworkbench.PreparedPlan, error) {
		return aiworkbench.PreparedPlan{MemberID: member, InputHash: collection.Digest("selection-advice-user"), ModelProfile: []byte(`{"profile_id":"isolated-selection-advice-chat"}`), Deadline: time.Now().Add(time.Minute), HistoryStartSequence: h[0].Sequence, FrozenScope: &aiworkbench.FrozenScope{Owner: owner, ConversationID: c.ID, MemberID: member, Scope: scope}}, nil
	})
	require.NoError(t, err)
	_, _, err = store.CompletePlan(ctx, owner, k, aiworkbench.PlanTerminal{AssistantText: "Choose an existing product and Shopify store.", Mode: aiworkbench.PlanClarify, ListingSuggested: true})
	require.NoError(t, err)
	snapshots, err := catalogstore.NewBoundedSnapshotReader(f.owner, sourcing.MaxEncodedSnapshotBytes)
	require.NoError(t, err)
	reviews, err := reviewstore.NewRepository(f.owner, func(*gorm.DB) (review.SourcePublicationReader, error) { return nil, review.ErrUnavailable })
	require.NoError(t, err)
	a := &aiWorkbenchApplication{store: store, agent: parent, resolver: deps.organizationResolver, authorizer: permissions, messageListings: &messageListingDependencies{goals: true, items: items, supply: &listingapp.Application{Products: listingapp.EffectiveProductReader{Snapshots: snapshots, Reviews: reviews}}}}
	shop := uuid.NewString()
	a.scopes.reader.Store = func(_ context.Context, who aiworkbench.Scope, id string) (aiworkbench.StoreScopeFacts, error) {
		if who != owner || id != shop {
			return aiworkbench.StoreScopeFacts{}, aiworkbench.ErrNotFound
		}
		return aiworkbench.StoreScopeFacts{ID: id, Name: "Isolated Shopify", Platform: "shopify", Version: 1}, nil
	}
	srv := httptest.NewServer(buildCurrentApplicationHTTPServer(aiWorkbenchRoutes(a), deps).Handler)
	t.Cleanup(srv.Close)
	path := workbenchChatBase + "/" + c.ID + "/listing/goals/" + cmd.UserMessageID + "/selection"
	before := counts()
	for _, table := range []string{"ai_workbench.business_tasks", "product_title_proposals", "ai_workbench.message_listing_bindings", "listing_target_records", "listing_shopify_dispatches", "ai_workbench.message_listing_stages", "ai_workbench.message_listing_goal_selections"} {
		require.Contains(t, before, table)
		require.Zero(t, before[table], table)
	}
	require.False(t, readSyntheticGoal(t, srv, path).Selected)
	readAdvice()
	require.False(t, readSyntheticGoal(t, srv, path).Selected)
	require.Equal(t, before, counts())
	input := map[string]string{"itemId": itemID, "storeId": shop}
	key := uuid.NewString()
	raw := titleListingHTTP(t, srv, "POST", path, key, input, 200)
	v := readSyntheticGoal(t, srv, path)
	require.True(t, v.Selected)
	require.Equal(t, itemID, v.ItemID)
	require.Equal(t, shop, v.StoreID)
	require.Empty(t, v.ChildMessageIDs)
	require.JSONEq(t, string(raw), string(titleListingHTTP(t, srv, "POST", path, key, input, 200)))
	before["ai_workbench.message_listing_goal_selections"]++
	require.Equal(t, before, counts())
}

// A process loses its acknowledgement immediately after the guarded transaction
// commits. The genuine second request is discoverable, but must not be retried
// or interpreted as a suggestion. No model or service is invoked for this run.
type lostSelectionRunClaim struct{ agent.Store }

func (s lostSelectionRunClaim) Claim(ctx context.Context, r agent.Record, n uint64) (agent.Record, bool, error) {
	got, acquired, err := s.Store.Claim(ctx, r, n)
	if err == nil && acquired {
		return agent.Record{}, false, agent.ErrUnavailable
	}
	return got, acquired, err
}
func selectionAdviceSecondPage(t *testing.T, s *httptest.Server, a *productSelectionApplication, store agent.Store, actor context.Context, in selectionInput, first selectionRunDTO, recentPath string) string {
	t.Helper()
	previous := a.runtime
	var err error
	a.runtime, err = einoruntime.New(einoruntime.Config{Definition: selectioninspect.AgentDefinition(), Tools: []commercetool.Definition{selectioninspect.Definition()}, Model: a.model, Gateway: a, DomainProposalKind: agentconfig.SelectionProposalKind, DomainValidator: selection.Validator{Reader: a.inspector, Configuration: a.configuration}, Authorizer: a, Store: lostSelectionRunClaim{store}})
	require.NoError(t, err)
	defer func() { a.runtime = previous }()
	in.ContextID = uuid.NewString()
	key := uuid.NewString()
	snap, err := a.prepare(actor, selectionPrepareInput{selectionInput: in, RequestKey: key, ExpectedModeRevision: first.ModeRevision, GoalSummary: "Second saved comparison"})
	require.NoError(t, err)
	_, _, err = a.start(actor, in.ContextID, key, agent.ConfigurationSnapshotRef{Kind: agentconfig.SnapshotKind, ID: snap.ID, Digest: snap.Digest})
	require.Error(t, err)
	type page struct {
		Items      []struct{ RunID, RequestKey, OperationID string }
		NextCursor string
	}
	read := func(path string) (p page) {
		t.Helper()
		data := titleListingHTTP(t, s, "GET", path, "", nil, 200)
		require.NoError(t, json.Unmarshal(data, &p))
		require.Len(t, p.Items, 1)
		return
	}
	top := read(recentPath)
	require.NotEmpty(t, top.NextCursor)
	require.Equal(t, key, top.Items[0].RequestKey)
	next := recentPath + "&cursor=" + url.QueryEscape(top.NextCursor)
	second := read(next)
	require.Equal(t, first.RunID, second.Items[0].RunID)
	require.Equal(t, first.ContextID, second.Items[0].OperationID)
	require.Equal(t, first.RequestKey, second.Items[0].RequestKey)
	require.Empty(t, second.NextCursor)
	p := productSelectionBase + "/contexts/" + in.ContextID + "/runs/" + key + "/listing-advice"
	var v listingAdviceDTO
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "GET", p, "", nil, 200), &v))
	require.Equal(t, "no_advice", v.Status)
	require.Equal(t, top.Items[0].RunID, v.RunID)
	require.Nil(t, v.Recommendation)
	require.Empty(t, v.Overview)
	return next
}

func selectionTraceCitation(t *testing.T) string {
	switch t.Name() {
	case "TestSavedSelectionListingAdvice/inferred-price":
		return "variants.0.price"
	case "TestSavedSelectionListingAdvice/review-attribute":
		return "attributes.0"
	}
	return ""
}

// The manual-entry DTO intentionally has no trace flags. Supply synthetic domain
// input at canonical publication, in Collection's own transaction; never rewrite
// a saved snapshot, model response, inspection, audit or recommendation.
type selectionTraceFixturePublisher struct {
	collectionstore.OwnPublisher
	tx    *gorm.DB
	cited string
}

func (p selectionTraceFixturePublisher) PublishOwn(ctx context.Context, scope collection.Scope, id string, in sourcing.SourceEnvelope) (collection.Source, error) {
	snap, err := sourcing.ToSnapshot(in)
	if err != nil {
		return collection.Source{}, err
	}
	snap.Variants[0].Trace.IsInferred = p.cited == "variants.0.price"
	snap.Attributes[0].Trace.NeedsReview = p.cited == "attributes.0"
	w, err := catalogstore.NewTransactionWriter(p.tx)
	if err != nil {
		return collection.Source{}, err
	}
	publisher, err := catalog.NewPublisher(w)
	if err != nil {
		return collection.Source{}, err
	}
	zero := uint64(0)
	key := "own-" + id
	result, err := publisher.Publish(ctx, catalog.PublishRequest{Identity: catalog.SnapshotIdentity{TenantID: scope.OrganizationID, ProductKey: key}, PublicationID: id, ExpectedBaseVersion: &zero, Snapshot: snap})
	if err != nil {
		return collection.Source{}, err
	}
	return collection.Source{Kind: "own", ProductKey: key, PublicationID: result.PublicationID, Version: result.Version}, nil
}
func assertSelectionSourceQualifier(t *testing.T, db *gorm.DB, ctx context.Context, result selectionRunDTO, wanted string) {
	t.Helper()
	cited := result.Proposal.Assessments[0].EvidenceIDs
	require.Len(t, cited, 1)
	reader, err := catalogstore.NewBoundedSnapshotReader(db, sourcing.MaxEncodedSnapshotBytes)
	require.NoError(t, err)
	for _, p := range result.Inspection.Products {
		if p.Ref.ItemID != result.Proposal.RecommendedItemID {
			continue
		}
		head, err := reader.GetCurrentSnapshot(ctx, catalog.SnapshotIdentity{TenantID: "B", ProductKey: p.Ref.ProductKey})
		require.NoError(t, err)
		require.Equal(t, p.Ref.PublicationID, head.PublicationID)
		sourcePath := "attributes.0.uncertainty"
		if wanted == "variants.0.price" {
			sourcePath = "variants.0.uncertainty"
		}
		require.Equal(t, wanted == "variants.0.price", head.Snapshot.Variants[0].Trace.IsInferred)
		require.Equal(t, wanted == "attributes.0", head.Snapshot.Attributes[0].Trace.NeedsReview)
		var selected, uncertain string
		for _, fact := range p.Facts {
			if fact.Path == wanted {
				selected = fact.ID
			}
			if fact.Path == sourcePath {
				require.JSONEq(t, "true", string(fact.Value))
				uncertain = fact.ID
			}
		}
		require.NotEmpty(t, uncertain)
		require.Equal(t, cited[0], selected)
		require.NotEqual(t, selected, uncertain)
		return
	}
	t.Fatal("missing actual winning candidate")
}
