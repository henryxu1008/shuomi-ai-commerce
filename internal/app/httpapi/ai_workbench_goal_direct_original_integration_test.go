package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
)

type directPhoto struct{ ID, URL, Label, SelectionDigest string }
type directPhotos struct {
	State, Reason, RequestKey string
	ItemVersion               uint64
	Originals                 []directPhoto
}
type directPhotoRequest struct {
	ItemVersion             uint64 `json:"itemVersion"`
	OriginalID              string `json:"originalId"`
	ExpectedSelectionDigest string `json:"expectedSelectionDigest"`
}

func directSelection(v directPhotos) directPhotoRequest {
	return directPhotoRequest{v.ItemVersion, v.Originals[0].ID, v.Originals[0].SelectionDigest}
}
func directPhotoView(t *testing.T, s *httptest.Server, path string) directPhotos {
	t.Helper()
	var v directPhotos
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "GET", path+"originals", "", nil, 200), &v))
	return v
}

// A stale selection may be replaced only when the owner explicitly says this
// exact command was not accepted. An arbitrary 409 is not that proof.
func requireNoOriginalRejectionProof(t *testing.T, raw []byte) {
	t.Helper()
	var body map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &body))
	require.NotContains(t, body, "commandAccepted")
	require.NotEqual(t, `"ORIGINAL_SELECTION_STALE"`, string(body["code"]))
}

func requireOriginalRejectionProof(t *testing.T, raw []byte, key string) {
	t.Helper()
	require.JSONEq(t, fmt.Sprintf(`{"code":"ORIGINAL_SELECTION_STALE","commandAccepted":false,"requestKey":%q}`, key), string(raw))
}
func (f *titleToShopifyFixture) directCounts(t *testing.T) (actions, sources, approvals int64) {
	t.Helper()
	for table, dest := range map[string]*int64{
		"ai_workbench.message_listing_goal_image_actions": &actions,
		"listing_preparation_sources":                     &sources,
		"product_approval_receipts":                       &approvals,
	} {
		require.NoError(t, f.ownerDB.Table(table).Count(dest).Error)
	}
	return
}

// The first transfer of a chosen photo is already durable but its asset owner
// has not answered yet. Other tabs can read the same receipt; they cannot approve
// a second photo on the strength of a missing response.
type directHeldSource struct {
	imageapp.ImageSetSourceReader
	armed   atomic.Bool
	entered chan struct{}
	resume  chan struct{}
}

func (r *directHeldSource) ReadImageSetSource(ctx context.Context, id imageagent.ExecutionIdentity, input imageagent.PrepareImageSetInput) (imageagent.ImageSetPreparation, error) {
	if input.ContextKind == imageagent.ImageSourceListing && r.armed.CompareAndSwap(true, false) {
		close(r.entered)
		select {
		case <-ctx.Done():
			return imageagent.ImageSetPreparation{}, ctx.Err()
		case <-r.resume:
		}
	}
	return r.ImageSetSourceReader.ReadImageSetSource(ctx, id, input)
}
func (f *titleToShopifyFixture) checkGoalDirectOriginal(t *testing.T, a *aiWorkbenchApplication, s *httptest.Server, chat, item string) {
	t.Helper()
	// No image-agent runtime, templates, quotes or workflow transports are installed.
	require.Nil(t, a.messageListings.contentImages)
	require.NotNil(t, a.messageListings.originals)
	src := &directHeldSource{ImageSetSourceReader: a.messageListings.originals.sources, entered: make(chan struct{}), resume: make(chan struct{})}
	a.attachGoalOriginals(src, "")
	detail, err := f.collections.ReadItem(f.ctx, item)
	require.NoError(t, err)
	require.NotEmpty(t, detail.Product.Images)
	base := workbenchChatBase + "/" + chat
	path := base + "/listing/goals/" + f.goal.id + "/image/"
	goalPath := base + "/listing/messages/" + f.goal.id
	first := directPhotoView(t, s, path)
	require.Equal(t, "originals", first.State, first.Reason)
	require.NotEmpty(t, first.Originals)
	p := first.Originals[0]
	require.Equal(t, detail.Product.Images[0].URL, p.URL)
	require.NotEmpty(t, p.Label)
	require.Regexp(t, "^[0-9a-f]{64}$", p.SelectionDigest)
	post := func(key string, body any, want int) []byte {
		t.Helper()
		return titleListingHTTP(t, s, "POST", path+"adopt-original", key, body, want)
	}
	// A different active member cannot view or adopt an existing member's selection.
	func() {
		resolver := a.agent.resolver
		a.agent.resolver = storeChoiceApprovalResolver(func(ctx context.Context, policy httproute.OrganizationAccessPolicy, in workbenchcontext.ResolveInput) (authidentity.AuthenticatedIdentity, error) {
			i, e := resolver.Resolve(ctx, policy, in)
			i.EffectiveMemberID = "member-B-replacement"
			return i, e
		})
		defer func() { a.agent.resolver = resolver }()
		require.NotContains(t, string(titleListingHTTP(t, s, "GET", path+"originals", "", nil, 404)), p.ID)
		post(uuid.NewString(), directSelection(first), 404)
	}()
	f.shop.readDenied.Store(true)
	titleListingHTTP(t, s, "GET", path+"originals", "", nil, 404)
	post(uuid.NewString(), directSelection(first), 404)
	f.shop.readDenied.Store(false)
	f.snapshots.headUnknown.Store(true)
	titleListingHTTP(t, s, "GET", path+"originals", "", nil, 409)
	requireNoOriginalRejectionProof(t, post(uuid.NewString(), directSelection(first), 409))
	f.snapshots.headUnknown.Store(false)
	bad := directSelection(first)
	bad.ItemVersion++
	requireNoOriginalRejectionProof(t, post(uuid.NewString(), bad, 409))
	bad = directSelection(first)
	bad.OriginalID = uuid.NewString()
	requireNoOriginalRejectionProof(t, post(uuid.NewString(), bad, 409))
	for _, extra := range []string{"url", "sourceId", "actorId", "itemId", "storeId", "cost"} {
		post(uuid.NewString(), map[string]any{"itemVersion": 1, "originalId": p.ID, "expectedSelectionDigest": p.SelectionDigest, extra: "not-authoritative"}, 400)
	}
	initialActions, initialSources, initialApprovals := f.directCounts(t)
	require.Zero(t, initialActions)
	require.Zero(t, initialSources)
	staleLedger := snapshotOwnedChannelPointLedger(t, f.ownerDB)
	// The actual original is adopted as a secondary by a different asset owner.
	// The previously seen UUID is still authorized, but is no longer selectable.
	_, err = f.listing.Assets.(asset.Repository).CommitApproval(f.ctx, asset.ApprovalCommit{TenantID: "B", ProductKey: detail.Item.Source.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: 1, ActionID: uuid.NewString(), Assets: []asset.ApprovedAsset{{
		ID: uuid.NewString(), SourceAssetID: p.ID, URL: p.URL, Role: asset.RoleGallery, SourceApproval: &asset.SourceApprovalProvenance{OriginalPublicationID: detail.Item.Source.PublicationID, OriginalSnapshotVersion: 1, ActorID: "admin", MemberID: "member-B-admin", ReferenceHash: asset.ReferenceHash(p.ID, p.URL)},
	}}})
	require.NoError(t, err)
	sideKey := uuid.NewString()
	requireOriginalRejectionProof(t, post(sideKey, directSelection(first), 409), sideKey)
	for _, option := range directPhotoView(t, s, path).Originals {
		require.NotEqual(t, p.ID, option.ID)
	}
	f.seedDirectSecondary(t, detail.Item.Source, item, 2)
	changedKey := uuid.NewString()
	requireOriginalRejectionProof(t, post(changedKey, directSelection(first), 409), changedKey)
	n, ns, nr := f.directCounts(t)
	require.Equal(t, []int64{initialActions, initialSources, initialApprovals + 2}, []int64{n, ns, nr})
	require.Equal(t, staleLedger, snapshotOwnedChannelPointLedger(t, f.ownerDB))
	// The operator now previews two secondary photos and chooses this authorized
	// original. A concurrent inventory writer fills the last slot before POST.
	beforeFull := directPhotoView(t, s, path)
	require.Equal(t, "originals", beforeFull.State)
	require.Equal(t, p.ID, beforeFull.Originals[0].ID)
	require.NotEqual(t, p.SelectionDigest, beforeFull.Originals[0].SelectionDigest)
	f.seedDirectSecondary(t, detail.Item.Source, item, 40)
	staleKey := uuid.NewString()
	requireOriginalRejectionProof(t, post(staleKey, directSelection(beforeFull), 409), staleKey)
	requireNoOriginalRejectionProof(t, post(uuid.NewString(), bad, 409)) // full alone cannot certify an unauthorized UUID
	full := directPhotoView(t, s, path)
	require.Equal(t, "blocked", full.State, full.Reason)
	require.Contains(t, full.Reason, "40")
	require.Empty(t, full.Originals)
	require.Empty(t, full.RequestKey)
	n, ns, nr = f.directCounts(t)
	require.Equal(t, initialActions, n)
	require.Equal(t, initialSources, ns)
	require.Equal(t, initialApprovals+3, nr)
	require.Equal(t, staleLedger, snapshotOwnedChannelPointLedger(t, f.ownerDB))
	prior := f.seedDirectSecondary(t, detail.Item.Source, item, 39)
	n, ns, nr = f.directCounts(t)
	require.Equal(t, initialActions, n)
	require.Equal(t, initialSources, ns)
	require.Equal(t, initialApprovals+4, nr)
	require.Equal(t, staleLedger, snapshotOwnedChannelPointLedger(t, f.ownerDB))
	// Refresh after that rejection, then explicitly choose from the new head with a fresh key.
	choice := directPhotoView(t, s, path)
	require.Equal(t, "originals", choice.State, choice.Reason)
	require.Equal(t, p.ID, choice.Originals[0].ID)
	require.NotEqual(t, beforeFull.Originals[0].SelectionDigest, choice.Originals[0].SelectionDigest)

	// A second selected root for the exact same item will see the existing
	// approved main later; it must never create or claim an action for itself.
	otherChat := openDirectGoalChat(t, s)
	other := f.startSyntheticGoal(t, a, s, otherChat, aiworkbench.TaskSelection{Subject: aiworkbench.Subject{ID: item}})
	otherPath := workbenchChatBase + "/" + otherChat + "/listing/goals/" + other.id + "/image/"
	otherBefore := directPhotoView(t, s, otherPath)
	require.Equal(t, "originals", otherBefore.State)
	in := directSelection(choice)
	key := uuid.NewString()
	require.NotEqual(t, staleKey, key)
	raw := string(mustEncodeGoalFixture(t, in))
	type result struct {
		code int
		body []byte
		err  error
	}
	done := make(chan result, 1)
	src.armed.Store(true)
	go func() {
		code, b, e := acquisitionHTTPRequest(s, "POST", path+"adopt-original", "admin", "B", key, raw)
		done <- result{code, b, e}
	}()
	func() {
		defer close(src.resume)
		select {
		case <-src.entered:
		case out := <-done:
			t.Fatalf("adoption returned before supply read: %d %s %v", out.code, out.body, out.err)
		case <-time.After(10 * time.Second):
			t.Fatal("first admission did not reach supply owner")
		}
		unknown := directPhotoView(t, s, path)
		require.Equal(t, "unknown", unknown.State, unknown.Reason)
		require.Equal(t, key, unknown.RequestKey)
		var pending directPhotos
		require.NoError(t, json.Unmarshal(post(key, in, 200), &pending))
		require.Equal(t, unknown, pending)
		requireNoOriginalRejectionProof(t, post(uuid.NewString(), in, 409))
		requireNoOriginalRejectionProof(t, post(staleKey, directSelection(beforeFull), 409))
		requireNoOriginalRejectionProof(t, titleListingHTTP(t, s, "POST", path+"prepare", uuid.NewString(), map[string]any{"itemVersion": 1, "originalId": p.ID, "optionId": strings.Repeat("c", 64)}, 409))
		heldActions, heldSources, heldApprovals := f.directCounts(t)
		require.Equal(t, n+1, heldActions)
		require.Equal(t, ns+1, heldSources)
		require.Equal(t, nr, heldApprovals)
	}()
	select {
	case out := <-done:
		require.NoError(t, out.err)
		require.Equal(t, 200, out.code, string(out.body))
	case <-time.After(10 * time.Second):
		t.Fatal("adoption did not complete")
	}
	// Forget POST's response. Both tabs reopen via GET only.
	require.Equal(t, "approved", directPhotoView(t, s, path).State)
	require.Equal(t, "approved", directPhotoView(t, s, otherPath).State)
	beforeReplay, beforeSource, beforeReceipt := f.directCounts(t)
	require.Equal(t, initialActions+1, beforeReplay)
	require.Equal(t, initialSources+1, beforeSource)
	require.Equal(t, nr+1, beforeReceipt)
	otherKey := uuid.NewString()
	requireOriginalRejectionProof(t, titleListingHTTP(t, s, "POST", otherPath+"adopt-original", otherKey, directSelection(otherBefore), 409), otherKey)
	requireNoOriginalRejectionProof(t, titleListingHTTP(t, s, "POST", otherPath+"adopt-original", uuid.NewString(), bad, 409))
	otherApproved := directPhotoView(t, s, otherPath)
	require.Equal(t, "approved", otherApproved.State)
	require.Empty(t, otherApproved.RequestKey, "another root's approval is not this command's receipt")
	post(key, in, 200)
	requireNoOriginalRejectionProof(t, post(uuid.NewString(), in, 409))
	differentDigest := in
	differentDigest.ExpectedSelectionDigest = strings.Repeat("b", 64)
	requireNoOriginalRejectionProof(t, post(key, differentDigest, 409))
	if len(choice.Originals) > 1 {
		different := in
		different.OriginalID = choice.Originals[1].ID
		different.ExpectedSelectionDigest = choice.Originals[1].SelectionDigest
		post(key, different, 409)
	}
	n, ns, nr = f.directCounts(t)
	require.Equal(t, []int64{beforeReplay, beforeSource, beforeReceipt}, []int64{n, ns, nr})
	actual, e := f.listing.Assets.GetApprovedInventory(f.ctx, asset.InventoryScope{TenantID: "B", ProductKey: detail.Item.Source.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: 1})
	require.NoError(t, e)
	require.Len(t, actual.Assets, 40)
	var main asset.ApprovedAsset
	var secondary []asset.ApprovedAsset
	for _, img := range actual.Assets {
		if img.Role == asset.RoleMain {
			require.Empty(t, main.ID)
			main = img
		} else {
			secondary = append(secondary, img)
		}
	}
	require.Equal(t, p.URL, main.URL)
	require.Equal(t, p.ID, main.SourceAssetID)
	require.NotNil(t, main.SourceApproval)
	require.Nil(t, main.SourceApproval.ManualMedia)
	require.Equal(t, asset.ReferenceHash(p.ID, p.URL), main.SourceApproval.ReferenceHash)
	require.Equal(t, detail.Product.Images[0].Width, main.Width)
	require.Equal(t, detail.Product.Images[0].Height, main.Height)
	require.Nil(t, main.GenerationEvidence)
	require.Empty(t, main.RunID)
	require.Len(t, secondary, len(prior.Assets))
	// Snapshot row IDs may be regenerated. Verify every original approved role,
	// group, receipt, source identity and relative order instead of just counts.
	for i, img := range secondary {
		old := prior.Assets[i]
		require.NotEqual(t, old.ID, img.ID)
		img.ID = old.ID
		if img.Presentation != nil && img.Presentation.Group == "carousel" && img.Presentation.Color == "" {
			img.Presentation.Order--
		}
		if old.SourceApproval == nil && old.SelectionReceipt == nil {
			require.NotNil(t, img.SelectionReceipt)
			require.Equal(t, old.ID, img.SelectionReceipt.AssetID)
			require.NotEmpty(t, img.SelectionReceipt.ActionID)
			img.SelectionReceipt = nil
		}
		require.Equal(t, old, img)
	}
	version := uint64(1)
	bind := bindMessageListingInput{ItemID: item, StoreID: f.shop.binding.StoreID, GoalItemVersion: &version}
	var b, reopened messageListingView
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "POST", goalPath, uuid.NewString(), bind, 200), &b))
	require.NotEmpty(t, b.SourceID)
	require.NotEmpty(t, b.PreparationID)
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "GET", goalPath, "", nil, 200), &reopened))
	require.Equal(t, b.SourceID, reopened.SourceID)
	require.Equal(t, b.PreparationID, reopened.PreparationID)
	sent := f.confirmSyntheticGoalDraft(t, s, goalPath, b, record.TargetInput{SourceID: b.SourceID, StoreID: b.StoreID, EffectiveVersion: 1, Shopify: &shopify.Input{Currency: "USD", Prices: []string{"12.50", "13.50"}, ImageIDs: []string{main.ID}}})
	require.Equal(t, "DRAFT", sent.Status)
	require.Len(t, sent.Files, 1)
	require.Equal(t, p.URL, sent.Files[0].OriginalSource)
	// Product generation remains unavailable throughout. No quote, work or debit
	// can be used to turn a human approval into a billable edit.
	require.Nil(t, a.messageListings.contentImages)
	f.checkArchivedGoal(t, s, base, goalPath)
	c, _, e := acquisitionHTTPRequest(s, "POST", path+"adopt-original", "admin", "B", key, raw)
	require.NoError(t, e)
	require.Contains(t, []int{404, 409}, c)
	n, ns, nr = f.directCounts(t)
	require.Equal(t, []int64{beforeReplay, beforeSource, beforeReceipt}, []int64{n, ns, nr})
	f.checkDirectManagedPhoto(t, a, s)
	f.checkOriginalConflictAfterClaim(t, a, s)
}

func (f *titleToShopifyFixture) checkOriginalConflictAfterClaim(t *testing.T, a *aiWorkbenchApplication, s *httptest.Server) {
	t.Helper()
	item, e := f.collections.Mutate(f.ctx, uuid.NewString(), collection.Mutation{Action: "create_product", Product: &collection.OwnProduct{Title: "Owner contention fixture", Images: []string{"https://photos.example.test/owner-contention.jpg"}}})
	require.NoError(t, e)
	detail, e := f.collections.ReadItem(f.ctx, item.ItemID)
	require.NoError(t, e)
	chat := openDirectGoalChat(t, s)
	goal := f.startSyntheticGoal(t, a, s, chat, aiworkbench.TaskSelection{Subject: aiworkbench.Subject{ID: item.ItemID}})
	path := workbenchChatBase + "/" + chat + "/listing/goals/" + goal.id + "/image/"
	choice := directPhotoView(t, s, path)
	require.Equal(t, "originals", choice.State)
	holder := &directHeldSource{ImageSetSourceReader: a.messageListings.originals.sources, entered: make(chan struct{}), resume: make(chan struct{})}
	a.attachGoalOriginals(holder, "")
	defer a.attachGoalOriginals(holder.ImageSetSourceReader, "")
	before, sources, receipts := f.directCounts(t)
	key := uuid.NewString()
	body := string(mustEncodeGoalFixture(t, directSelection(choice)))
	var code int
	var raw []byte
	var err error
	done := make(chan struct{})
	holder.armed.Store(true)
	go func() {
		defer close(done)
		code, raw, err = acquisitionHTTPRequest(s, "POST", path+"adopt-original", "admin", "B", key, body)
	}()
	func() {
		defer close(holder.resume)
		select {
		case <-holder.entered:
		case <-done:
			t.Fatalf("did not reach claimed transfer: %d %s (%v)", code, raw, err)
		case <-time.After(10 * time.Second):
			t.Fatal("claim wait timed out")
		}
		n, ns, nr := f.directCounts(t)
		require.Equal(t, []int64{before + 1, sources + 1, receipts}, []int64{n, ns, nr})
		// An unrelated owner changes only secondary photos while our original
		// request is between the durable claim and the guarded approval write.
		f.seedDirectSecondary(t, detail.Item.Source, item.ItemID, 2)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("post-claim conflict did not resolve")
	}
	require.NoError(t, err)
	require.Equal(t, 409, code, string(raw))
	requireNoOriginalRejectionProof(t, raw)
	unknown := directPhotoView(t, s, path)
	require.Equal(t, "unknown", unknown.State, unknown.Reason)
	require.Equal(t, key, unknown.RequestKey)
	var replay directPhotos
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "POST", path+"adopt-original", key, directSelection(choice), 200), &replay))
	require.Equal(t, unknown, replay)
	n, ns, nr := f.directCounts(t)
	require.Equal(t, []int64{before + 1, sources + 1, receipts + 1}, []int64{n, ns, nr}, "only the other owner's receipt exists")
}

func (f *titleToShopifyFixture) seedDirectSecondary(t *testing.T, orig collection.Source, item string, count int) asset.ApprovedAssetInventory {
	t.Helper()
	pre := asset.ApprovalCommit{TenantID: "B", ProductKey: orig.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: 1, ActionID: uuid.NewString()}
	for i := 0; i < count; i++ {
		id := fmt.Sprintf("saved-photo-%s-%02d", pre.ActionID, i+1)
		u := "https://photos.example.test/" + id + ".jpg"
		p := asset.ApprovedAsset{ID: id, URL: u, Role: asset.RoleGallery, Width: 900, Height: 850}
		if i%2 == 0 {
			p.Role = asset.RoleDesign
			p.SourceAssetID = id
			p.SourceApproval = &asset.SourceApprovalProvenance{OriginalPublicationID: orig.PublicationID, OriginalSnapshotVersion: 1, ActorID: "admin", MemberID: "member-B-admin", ReferenceHash: asset.ReferenceHash(id, u)}
			p.Presentation = &asset.ImagePresentation{Group: "carousel", Order: i/2 + 1}
		} else {
			p.Role = asset.RoleWhiteBackground
			p.RunID, p.SlotID, p.Attempt, p.PlanRevision = "saved-run", id, 1, 1
			p.GenerationEvidence = &asset.GenerationEvidence{ArtifactHash: strings.Repeat("c", 64)}
			p.Presentation = &asset.ImagePresentation{Group: "detail", Color: "red", Order: i/2 + 1}
			if i%4 == 1 {
				p.SelectionReceipt = &asset.SelectionReceipt{ActionID: "earlier-approved", AssetID: "earlier-" + id}
			}
		}
		pre.Assets = append(pre.Assets, p)
	}
	repo := f.listing.Assets.(asset.Repository)
	_, e := repo.CommitApproval(f.ctx, pre)
	require.NoError(t, e)
	inv, e := repo.GetApprovedInventory(f.ctx, asset.InventoryScope{TenantID: "B", ProductKey: orig.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: 1})
	require.NoError(t, e)
	require.Len(t, inv.Assets, count)
	return inv
}
