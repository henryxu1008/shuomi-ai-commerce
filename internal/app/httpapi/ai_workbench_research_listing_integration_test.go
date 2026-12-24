package httpapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	ps "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench/projectcenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/analysis"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/selection"
	"github.com/stretchr/testify/require"
)

// The existing full PG + Gin draft fixture reuses this actual market read run.
// No manually written command/assistant receipt, model text-to-SKU inference,
// second workflow, external credential, or real provider transport.
func (f *titleToShopifyFixture) startResearchGoal(t *testing.T, a *aiWorkbenchApplication, s *httptest.Server, chat, item string) *syntheticListingGoal {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	require.NoError(t, ps.InstallSchema(f.ownerDB))
	store, err := ps.New(f.ownerDB)
	require.NoError(t, err)
	pa := &projectSources{resolver: a.agent.resolver, policy: a.agent.authorizer}
	projects := &pc.Service{Store: store, Authorize: pa.authorize}
	scope := pc.Scope{OrganizationID: "B", ActorID: "admin"}
	project, err := store.Commit(ctx, scope, uuid.NewString(), pc.Command{Operation: "create", Fields: &pc.Fields{Title: "美国收纳样本", Goal: "核对现有资料", Kind: "PRODUCT_RESEARCH"}}, nil)
	require.NoError(t, err)
	o := newSavedGoalOwner(t, f.ownerDB, project.ID)
	now := time.Now().UTC().Truncate(time.Second)
	// Deliberate title collision: a market observation has the exact same name,
	// but a different source ID, price and image. Text equality grants nothing.
	owned, err := f.collections.ReadItem(f.ctx, item)
	require.NoError(t, err)
	require.NotEmpty(t, owned.Product.Title)
	sameName := goalStorageSample("B000123456", owned.Product.Title, "1 piece", 29.99, now)
	sameName.MainImage = "https://m.media-amazon.com/images/I/research-competitor-only.jpg"
	for _, image := range owned.Product.Images {
		require.NotEqual(t, sameName.MainImage, image.URL)
	}
	samples := o.save(t, true, sameName, goalStorageSample("B000123457", "Fixed under-sink organizer", "1 piece", 24.99, now))
	require.Len(t, samples, 2)
	var sameNameIndex = -1
	for n, market := range samples {
		if market.Observation != nil && market.Observation.ASIN == sameName.ASIN {
			require.Equal(t, owned.Product.Title, market.Observation.Title)
			sameNameIndex = n
		}
	}
	require.GreaterOrEqual(t, sameNameIndex, 0)
	owners := researchProjects{service: projects, auth: pa}
	o.research.Projects = owners
	// Built-in owner grants remain; any custom fixture role only adds the
	// original goal tool permissions, not a listing or product bypass.
	a.agent.authorizer.SetRolePolicyReader(goalListingFixtureModules{})
	model := &observingGoalModel{}
	profile := CommerceGoalProfile{ProjectID: project.ID, RouteID: "offline-goal", Revision: "v1", Limits: agent.Limits{Steps: 16, ModelCalls: 8, Tokens: 400, CostMicros: 100, Currency: "USD", Runtime: time.Minute}}
	models := &CommerceGoalModels{Resolve: func(_ context.Context, id agent.ExecutionIdentity, c string) (CommerceGoalProfile, bool, error) {
		return profile, id == (agent.ExecutionIdentity{OrganizationID: "B", ActorID: "admin", MemberID: "member-B-admin"}) && c == chat, nil
	}, Bind: func(_ context.Context, p CommerceGoalProfile, _ []aicapability.PlainReplyTurn) (agent.GovernedModel, error) {
		require.Equal(t, profile, p)
		return model, nil
	}}
	require.NoError(t, a.attachCommerceGoals(models, owners, o.research, analysis.Inspector{Research: o.research, Products: selection.Inspector{Collections: o.products}}, a.agent.store))
	a.plainReplyOrganizationID = "B"
	base := workbenchChatBase + "/" + chat
	key := uuid.NewString()
	body := map[string]string{"content": savedMarketGoal, "plainReply": aiworkbench.PlainReplyVersion}
	raw := titleListingHTTP(t, s, "POST", base+"/messages", key, body, 200)
	var cmd struct{ State, UserMessageID, AssistantMessageID string }
	require.NoError(t, json.Unmarshal(raw, &cmd))
	require.Equal(t, "COMPLETE", cmd.State, string(raw))
	require.NotEmpty(t, cmd.UserMessageID)
	require.NotEmpty(t, cmd.AssistantMessageID)
	before := model.decisions.Load()
	require.Positive(t, before)
	read := func() []projectedWorkbenchMessage {
		var page struct{ Messages []projectedWorkbenchMessage }
		require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "GET", base, "", nil, 200), &page))
		return page.Messages
	}
	var user, answer bool
	for _, m := range read() {
		if m.ID == cmd.UserMessageID {
			user = m.ListingResearchSuggested && !m.ListingSuggested && !m.ListingManualAllowed
		}
		if m.ID == cmd.AssistantMessageID {
			answer = m.Kind == aiworkbench.CommerceGoalMessageKind && m.CommerceGoal != nil && m.CommerceGoal.DraftSourceMessageID == cmd.UserMessageID
		}
	}
	require.True(t, user)
	require.True(t, answer)
	require.Equal(t, before, model.decisions.Load())
	path := base + "/listing/goals/" + cmd.UserMessageID + "/selection"
	chosen := map[string]string{"itemId": item, "storeId": f.shop.binding.StoreID}
	require.False(t, readSyntheticGoal(t, s, path).Selected)
	// The market observation is not an owned listing candidate, even when the
	// same organization can read its collection sample.
	sampleSelection := samples[sameNameIndex].Observation.Ref.Selection
	sample := sampleSelection.ItemID
	require.NotEqual(t, item, sample)
	titleListingHTTP(t, s, "POST", path, uuid.NewString(), map[string]string{"itemId": sample, "storeId": f.shop.binding.StoreID}, 404)
	titleListingHTTP(t, s, "POST", base+"/listing/goals/"+cmd.AssistantMessageID+"/selection", uuid.NewString(), chosen, 404)
	titleListingHTTP(t, s, "POST", base+"/listing/messages/"+cmd.UserMessageID, uuid.NewString(), chosen, 409)
	// Revoked store cannot freeze a choice and the same original message is retryable.
	f.shop.readDenied.Store(true)
	titleListingHTTP(t, s, "POST", path, uuid.NewString(), chosen, 404)
	f.shop.readDenied.Store(false)
	o.access.denied = true
	titleListingHTTP(t, s, "GET", path, "", nil, 404)
	titleListingHTTP(t, s, "POST", path, uuid.NewString(), chosen, 404)
	titleListingHTTP(t, s, "POST", base+"/listing/messages/"+cmd.UserMessageID, uuid.NewString(), chosen, 409)
	o.access.denied = false
	selectionKey := uuid.NewString()
	if os.Getenv("RESEARCH_LISTING_EDGE") == "1" {
		product, err := f.collections.ReadItem(f.ctx, item)
		require.NoError(t, err)
		runResearchListingBrowser(t, s.URL, chat, cmd.UserMessageID, cmd.AssistantMessageID, item, product.Item.BatchID, f.shop.binding.StoreID)
		require.NoError(t, f.ownerDB.Table("ai_workbench.message_listing_goal_selections").Select("request_key").Where("message_id=?", cmd.UserMessageID).Scan(&selectionKey).Error)
	}
	selected := titleListingHTTP(t, s, "POST", path, selectionKey, chosen, 200)
	require.JSONEq(t, string(selected), string(titleListingHTTP(t, s, "POST", path, selectionKey, chosen, 200)))
	titleListingHTTP(t, s, "POST", path, uuid.NewString(), chosen, 409)
	v := readSyntheticGoal(t, s, path)
	require.True(t, v.Selected)
	require.Equal(t, item, v.ItemID)
	require.Equal(t, f.shop.binding.StoreID, v.StoreID)
	require.EqualValues(t, 1, v.ItemVersion)
	require.Empty(t, v.ChildMessageIDs)
	require.False(t, v.MainImageApproved)
	require.JSONEq(t, string(raw), string(titleListingHTTP(t, s, "GET", base+"/plain-replies/"+key, "", nil, 200)))
	require.Equal(t, before, model.decisions.Load())
	f.researchGoalRevoke = func(archive bool) {
		// An actual archived sample invalidates new research continuation, but the
		// independently authorized historical draft remains readable.
		var prior, after messageListingView
		receipt := base + "/listing/messages/" + cmd.UserMessageID
		require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "GET", receipt, "", nil, 200), &prior))
		if archive {
			_, e := o.products.Mutate(o.actor, uuid.NewString(), collection.Mutation{Action: "archive_item", ItemID: sample, ExpectedRevision: sampleSelection.Revision})
			require.NoError(t, e)
		} else {
			o.access.denied = true
			defer func() { o.access.denied = false }()
		}
		titleListingHTTP(t, s, "GET", path, "", nil, 404)
		history := titleListingHTTP(t, s, "GET", receipt, "", nil, 200)
		require.NoError(t, json.Unmarshal(history, &after))
		require.Equal(t, prior.Draft, after.Draft)
		for _, secret := range []string{sameName.MainImage, "29.99", "24.99", sample} {
			require.NotContains(t, string(history), secret)
		}
		// A revoked source cannot become visible again via independent receipt
		// projection. On historical archive the only permitted text is the neutral
		// historical notice, never the previous source-dependent reply.
		var assistantFound bool
		for _, m := range read() {
			if m.ID != cmd.AssistantMessageID {
				continue
			}
			assistantFound = true
			if archive && m.CommerceGoal != nil {
				require.Equal(t, "这条回复引用的经营评估已成为历史记录，不能据此作当前判断。", m.CommerceGoal.Text)
				require.Empty(t, m.CommerceGoal.DraftSourceMessageID)
			} else {
				require.Nil(t, m.CommerceGoal)
			}
		}
		require.True(t, assistantFound)
		if !archive {
			require.NotNil(t, after.Draft)
			require.NotNil(t, after.Draft.Shopify)
			titleListingHTTP(t, s, "POST", receipt+"/continue-draft", "", nil, 404)
			if os.Getenv("RESEARCH_LISTING_EDGE") == "1" {
				product, e := f.collections.ReadItem(f.ctx, item)
				require.NoError(t, e)
				runResearchListingBrowser(t, s.URL, chat, cmd.UserMessageID, cmd.AssistantMessageID, item, product.Item.BatchID, f.shop.binding.StoreID, after.Draft.Shopify.ID)
			}
			writes, lookups, _ := f.shop.firstDraft.provider.outcome()
			require.Equal(t, 1, writes)
			require.Equal(t, 1, lookups)
		}
		require.Equal(t, before, model.decisions.Load())
	}
	return &syntheticListingGoal{id: cmd.UserMessageID, selection: path}
}

type goalListingFixtureModules struct{}

func (goalListingFixtureModules) RoleModules(ctx context.Context, org string, keys []string) (map[string][]string, error) {
	base, err := acquisitionCurrentPolicies{}.RoleModules(ctx, org, keys)
	if err != nil {
		return nil, err
	}
	extra, err := goalAgentCustomModule{}.RoleModules(ctx, org, keys)
	if err != nil {
		return nil, err
	}
	for key, v := range extra {
		base[key] = append(base[key], v...)
	}
	return base, nil
}
