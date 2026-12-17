package pod

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func draftTestFacts(t *testing.T, plan Plan) (Operation, QualifiedFinished, ShopifyDraftReview, PinnedRender) {
	t.Helper()
	plan.Name = "T-shirt"
	m := MaterialReceipt{ID: "480953643", FileCode: "pattern.png", URL: "https://cdn.sdspod.com/images1000Thumbs/account/pattern.png?material_id=480953643", Width: 1200, Height: 1799, Hash: plan.Artwork.Hash, Name: MaterialName(plan.OperationID)}
	i, payload, err := BuildSync(plan, m)
	require.NoError(t, err)
	const render = "https://cdn.sdspod.com/out/123/test/t-shirt.jpg"
	f := FinishedRecord{ID: "70", KeyID: "finished-test", MerchantID: i.MerchantID, TaskID: "80", DesignTaskID: "80", ParentID: i.ParentID, VariantID: i.VariantID, PrototypeID: i.PrototypeID, BuildFinish: true, Status: 2, RenderURLs: []string{render}}
	ob := Observation{Finished: f, Design: SavedDesign{FinishedID: f.ID, ParentID: i.ParentID, VariantID: i.VariantID, PrototypeID: i.PrototypeID, GroupID: i.GroupID, Layers: i.Layers, RenderFileIDs: i.RenderFileIDs}, Task: TaskRecord{ID: f.TaskID, Status: 5, Complete: 1, Success: 1, RenderURLs: []string{render}}}
	q, err := QualifyFinished(i, []Observation{ob})
	require.NoError(t, err)
	ref := q.Reference()
	o := Operation{Plan: plan, Object: &ObjectReceipt{FileCode: m.FileCode, Hash: plan.Artwork.Hash}, Material: &m, Intent: &i, Payload: payload, Finished: &ref}
	var raw bytes.Buffer
	require.NoError(t, png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 4, 5))))
	h := sha256.Sum256(raw.Bytes())
	return o, q, ShopifyDraftReview{SKU: "TEE-BLK-M", Color: "Black", Size: "M", Price: "19.95", Currency: "USD"}, PinnedRender{OriginalURL: render, MediaURL: "https://shop-assets.example.org/contained/t-shirt.png", SHA256: hex.EncodeToString(h[:]), Bytes: raw.Bytes()}
}

func TestPODShopifyDraftCanonicalIdentityPreservesReviewedFacts(t *testing.T) {
	o, q, review, media := draftTestFacts(t, testPlan())
	got, err := PrepareShopifyDraftSource(o.Plan.Scope, o, q, review, media, "USD")
	require.NoError(t, err)
	require.Contains(t, got.ProductKey, ShopifyDraftPODSourcePlatform)
	require.Equal(t, []string{media.MediaURL}, got.Product.Images)
	require.Equal(t, review.SKU, got.Product.Variants[0].SKU)
	require.Nil(t, got.Product.Variants[0].Stock)
	require.Equal(t, "19.95", got.Price)
	p := testPlan()
	p.Scope.ActorID = "different-actor"
	p.Scope.MemberID = "different-member"
	p.Binding.Revision = "rotated-binding"
	another, aq, ar, am := draftTestFacts(t, p)
	again, err := PrepareShopifyDraftSource(another.Plan.Scope, another, aq, ar, am, "USD")
	require.NoError(t, err)
	require.Equal(t, got.ProductKey, again.ProductKey)
	require.Equal(t, got.VariantID, again.VariantID)
	p.Scope.OrganizationID = "different-organization"
	more, mq, mr, mm := draftTestFacts(t, p)
	different, err := PrepareShopifyDraftSource(more.Plan.Scope, more, mq, mr, mm, "USD")
	require.NoError(t, err)
	require.NotEqual(t, got.ProductKey, different.ProductKey)
}

func TestPODShopifyDraftRejectsUnreviewedOrChangedEvidence(t *testing.T) {
	o, q, review, media := draftTestFacts(t, testPlan())
	scope := o.Plan.Scope
	bad := scope
	bad.MemberID = "different-member"
	_, err := PrepareShopifyDraftSource(bad, o, q, review, media, "USD")
	require.ErrorIs(t, err, ErrConflict)
	_, err = PrepareShopifyDraftSource(scope, o, QualifiedFinished{}, review, media, "USD")
	require.ErrorIs(t, err, ErrConflict)
	_, err = PrepareShopifyDraftSource(scope, o, q, review, media, "EUR")
	require.ErrorIs(t, err, ErrInvalid)
	unreviewed := review
	unreviewed.SKU = ""
	_, err = PrepareShopifyDraftSource(scope, o, q, unreviewed, media, "USD")
	require.ErrorIs(t, err, ErrInvalid)
	other := media
	other.SHA256 = strings64ForTest()
	_, err = PrepareShopifyDraftSource(scope, o, q, review, other, "USD")
	require.ErrorIs(t, err, ErrInvalid)
	other = media
	other.MediaURL = media.OriginalURL
	_, err = PrepareShopifyDraftSource(scope, o, q, review, other, "USD")
	require.ErrorIs(t, err, ErrInvalid)
	o.Finished.EvidenceDigest = strings64ForTest()
	_, err = PrepareShopifyDraftSource(scope, o, q, review, media, "USD")
	require.ErrorIs(t, err, ErrConflict)
}
func strings64ForTest() string {
	return "1111111111111111111111111111111111111111111111111111111111111111"
}

func TestRestorePODDraftOriginalTerminalEvidence(t *testing.T) {
	o, q, _, _ := draftTestFacts(t, testPlan())
	c, err := StepCommand(o, StepSync, "worker")
	require.NoError(t, err)
	now := time.Now().UTC().Truncate(time.Microsecond)
	original, err := submission.NewExecutionReservation(c, uuid.Must(uuid.NewV7()).String(), "claim", now)
	require.NoError(t, err)
	a := original.Attempt
	a.Status = submission.ExecutionSucceeded
	a.FenceEpoch = 1
	a.Evidence = &submission.ExecutionEvidence{Kind: submission.EvidenceProviderReadBack, Outcome: submission.ExecutionSucceeded, Reference: o.Finished.ID, Fingerprint: o.Finished.EvidenceDigest, ObservedAt: now}
	a.FinishedAt = &now
	got, err := ConfirmStoredFinished(o.Plan.Scope, o, a)
	require.NoError(t, err)
	require.Equal(t, q.Reference(), got.Reference())
	bad := a
	bad.Target.SubjectID = "different-operation"
	_, err = ConfirmStoredFinished(o.Plan.Scope, o, bad)
	require.ErrorIs(t, err, ErrConflict)
	bad = a
	bad.Status = submission.ExecutionOutcomeUnknown
	_, err = ConfirmStoredFinished(o.Plan.Scope, o, bad)
	require.ErrorIs(t, err, ErrConflict)
	bad = a
	copied := *a.Evidence
	copied.Kind = submission.EvidenceManualResolution
	bad.Evidence = &copied
	_, err = ConfirmStoredFinished(o.Plan.Scope, o, bad)
	require.ErrorIs(t, err, ErrConflict)
}
