package listingapp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

type podStagingFixture struct {
	calls int
	stage func([][]byte) ([]string, error)
}

func (f *podStagingFixture) StartDeadline() time.Time { return time.Now().Add(time.Minute) }
func (f *podStagingFixture) StageImages(_ context.Context, b [][]byte) ([]string, error) {
	f.calls++
	return f.stage(b)
}

func TestPODPrivateStagingUsesOneImmutableImageAndDoesNotCreate(t *testing.T) {
	ctx := context.Background()
	owner := collection.Scope{OrganizationID: "org-a", ActorID: "actor-a", MemberID: "member-a"}
	key := "user_input:" + collection.PODShopifyDraftSourcePlatform + ":" + uuid.NewString()
	var pngBytes bytes.Buffer
	require.NoError(t, png.Encode(&pngBytes, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	media := pngBytes.Bytes()
	spec := record.PODPrivateMainImage{ApprovedPrice: "19.95", ApprovedCurrency: "USD", Owner: owner, OperationID: uuid.NewString(), FinishedDigest: collection.Digest("finished"), PublicationID: uuid.NewString(), Version: 1, ProductKey: key, ApprovalID: uuid.NewString(), ArtifactID: uuid.NewString(), Slot: "main", SHA256: fmt.Sprintf("%x", sha256.Sum256(media)), MIME: "image/png", Size: int64(len(media))}
	merchant := storecenter.ProductMerchantBinding{Platform: storecenter.PlatformShopify, Site: "shopify", OrganizationID: owner.OrganizationID, StoreID: uuid.NewString(), ApplicationID: "gid://shopify/App/812", ApplicationRevision: "shopify-admin-2026-10", Shopify: storecenter.ShopifyMerchantBinding{ShopKey: uuid.NewString(), Currency: "USD"}, StoreVersion: 1, ConnectionRevision: 1, SupplierIdentityHash: collection.Digest("currency-and-installation")}
	base := record.TargetRecord{PODPrivateMainImage: &spec, Source: preparation.SourceItem{Source: collection.Source{Kind: "own", ProductKey: key, PublicationID: spec.PublicationID, Version: 1}}, EffectiveVersion: 1, Merchant: merchant, Input: record.TargetInput{StoreID: merchant.StoreID, Shopify: &shopify.Input{Currency: "USD", Prices: []string{"19.95"}}}, Shopify: &shopify.Draft{Title: "Tee", Currency: "USD", Variants: []shopify.DraftVariant{{SKU: "TEE-M", Price: "19.95"}}}, RulesHash: collection.Digest(merchant.Shopify)}
	require.True(t, record.PublicationReady(base))
	noPic := base
	noPic.PODPrivateMainImage = nil
	require.False(t, record.PublicationReady(noPic), "no recognized canonical POD image cannot become an image-less draft")
	require.True(t, record.ValidPlatformRecord(noPic), "historical read does not require fetching a private image")
	_, oldRaw, e := submission.ShopifyDraftPayload(base)
	require.NoError(t, e)
	require.NotContains(t, string(oldRaw), "podPrivateMainImage", "a private record never becomes Shopify wire content")
	changedDigest := base
	changed := spec
	changed.ApprovalID = uuid.NewString()
	changedDigest.PODPrivateMainImage = &changed
	expectIntent := submission.OfficialIntent{Owner: owner, RecordHash: collection.Digest(base), Binding: merchant}
	otherIntent := expectIntent
	otherIntent.RecordHash = collection.Digest(changedDigest)
	require.NotEqual(t, submission.OfficialIntentInputHash(expectIntent), submission.OfficialIntentInputHash(otherIntent))

	plain := noPic
	plain.Source.Source.ProductKey = "own-" + uuid.NewString()
	require.True(t, record.PublicationReady(plain))
	rawJson, e := json.Marshal(plain)
	require.NoError(t, e)
	require.NotContains(t, string(rawJson), "podPrivateMainImage")
	const resource = "https://shopify-staged-uploads.storage.googleapis.com/tmp/isolated/tee.png"
	for _, scenario := range []struct {
		name       string
		stageCalls int
		wantOK     bool
	}{
		{"ok", 1, true}, {"unknown_prior_effect", 0, false}, {"unapproved_store", 0, false}, {"other_slot", 0, false}, {"other_member", 0, false},
		{"other_hash", 0, false}, {"not_full_png", 0, false}, {"revoked_after_read", 0, false}, {"wrong_stager", 0, false}, {"wrong_store_after_staging", 1, false}, {"public_URL_instead_of_staging", 1, false}, {"two_staged_resources", 1, false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			saved := base
			img := spec
			input := bytes.Clone(media)
			saved.PODPrivateMainImage = &img
			if scenario.name == "other_slot" {
				img.Slot = "back"
			}
			if scenario.name == "other_member" {
				img.Owner.MemberID = "other"
			}
			if scenario.name == "other_hash" {
				input[len(input)-1] ^= 1
			}
			if scenario.name == "not_full_png" {
				input = input[:33]
				img.SHA256 = fmt.Sprintf("%x", sha256.Sum256(input))
				img.Size = int64(len(input))
			}
			expected := podPrivateImageFacts{Owner: owner, RecordHash: collection.Digest(saved), ApprovalHash: collection.Digest(img), BindingHash: collection.Digest(merchant), PartnerDevelopment: true, NoPriorEffectVerified: true}
			if scenario.name == "unknown_prior_effect" {
				expected.NoPriorEffectVerified = false
			}
			if scenario.name == "unapproved_store" {
				expected.PartnerDevelopment = false
			}
			called := false
			f := &podStagingFixture{stage: func(raw [][]byte) ([]string, error) {
				require.True(t, called)
				require.Equal(t, [][]byte{media}, raw)
				switch scenario.name {
				case "wrong_store_after_staging":
					expected.BindingHash = collection.Digest("different connection")
				case "public_URL_instead_of_staging":
					return []string{"https://cdn.example.com/private.png"}, nil
				case "two_staged_resources":
					return []string{resource, resource}, nil
				}
				return []string{resource}, nil
			}}
			result, err := stagePODPrivateMainImage(ctx, owner, saved, podPrivateImageTrialDeps{
				facts: func(context.Context) (podPrivateImageFacts, error) { return expected, nil },
				read: func(_ context.Context, s collection.Scope, ref record.PODPrivateMainImage) ([]byte, error) {
					require.Equal(t, owner, s)
					require.Equal(t, img, ref)
					if scenario.name == "revoked_after_read" {
						expected.ApprovalHash = collection.Digest("revoked")
					}
					return input, nil
				},
				verifiedStager: func(_ context.Context, s collection.Scope, b storecenter.ProductMerchantBinding) (podPrivateStagingLease, error) {
					require.Equal(t, owner, s)
					require.Equal(t, merchant, b)
					if scenario.name == "wrong_stager" {
						b.ConnectionRevision++
					}
					called = true
					return podPrivateStagingLease{Owner: s, Binding: b, PartnerDevelopment: true, Writer: f}, nil
				},
			})
			require.Equal(t, scenario.stageCalls, f.calls)
			require.Empty(t, saved.Shopify.Images)
			require.Zero(t, saved.Shopify.Variants[0].ImageIndex)
			if !scenario.wantOK {
				require.ErrorIs(t, err, record.ErrNotReady)
				require.Empty(t, result.Images)
				return
			}
			require.NoError(t, err)
			require.Equal(t, []shopify.DraftImage{{URL: resource}}, result.Images)
			require.Equal(t, 1, result.Variants[0].ImageIndex)
		})
	}
}
