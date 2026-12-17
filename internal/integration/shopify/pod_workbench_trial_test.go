package shopify

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/pod/shopifytrial"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	market "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

// The fixture adapters are in _test.go and are never available to the runtime.
type trialSource struct{ frozen shopifytrial.Frozen }

func (s *trialSource) Inspect(_ context.Context, scope collection.Scope, id string, review shopifytrial.Review) (shopifytrial.Frozen, error) {
	if s.frozen.Scope != scope || s.frozen.OperationID != id || s.frozen.Review != review {
		return shopifytrial.Frozen{}, errors.New("original scope changed")
	}
	return s.frozen, nil
}

type trialJournal struct {
	mu   sync.Mutex
	path string
}
type trialRow struct {
	Claim  shopifytrial.Claim
	Result shopifytrial.Receipt
}

func (s *trialJournal) load() (map[string]trialRow, error) {
	raw, e := os.ReadFile(s.path)
	if errors.Is(e, os.ErrNotExist) {
		return map[string]trialRow{}, nil
	}
	if e != nil {
		return nil, e
	}
	rows := map[string]trialRow{}
	e = json.Unmarshal(raw, &rows)
	return rows, e
}
func (s *trialJournal) save(rows map[string]trialRow) error {
	raw, e := json.Marshal(rows)
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(s.path), "isolated-journal")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(raw); e != nil {
		_ = f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		_ = f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(f.Name(), s.path)
}
func (s *trialJournal) Begin(_ context.Context, c shopifytrial.Claim) (shopifytrial.Receipt, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, e := s.load()
	if e != nil {
		return shopifytrial.Receipt{}, false, e
	}
	if r, ok := rows[c.Target]; ok {
		if r.Claim != c {
			return shopifytrial.Receipt{}, false, errors.New("already attempted")
		}
		return r.Result, false, nil
	}
	r := shopifytrial.Receipt{Key: c.Key, Status: "OUTCOME_UNKNOWN"}
	rows[c.Target] = trialRow{Claim: c, Result: r}
	if e = s.save(rows); e != nil {
		return shopifytrial.Receipt{}, false, e
	}
	return r, true, nil
}
func (s *trialJournal) Finish(_ context.Context, c shopifytrial.Claim, result shopifytrial.Receipt) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, e := s.load()
	if e != nil {
		return e
	}
	r, ok := rows[c.Target]
	if !ok || r.Claim != c || r.Result.Key != result.Key || r.Result.Status != "OUTCOME_UNKNOWN" {
		return errors.New("wrong receipt")
	}
	rows[c.Target] = trialRow{Claim: c, Result: result}
	return s.save(rows)
}
func (s *trialJournal) Get(_ context.Context, scope collection.Scope, operation, key string) (shopifytrial.Receipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, e := s.load()
	if e != nil {
		return shopifytrial.Receipt{}, e
	}
	for _, r := range rows {
		if r.Claim.Key == key && r.Claim.Frozen.OperationID == operation && r.Claim.Frozen.Scope == scope {
			return r.Result, nil
		}
	}
	return shopifytrial.Receipt{}, errors.New("not found")
}

type trialWork struct {
	adopt  func(context.Context, shopifytrial.Frozen) (collection.Receipt, error)
	send   func(context.Context, shopifytrial.Claim, collection.Receipt) (string, error)
	verify func(context.Context, shopifytrial.Frozen, string) error
}

func (w trialWork) Adopt(ctx context.Context, f shopifytrial.Frozen) (collection.Receipt, error) {
	return w.adopt(ctx, f)
}
func (w trialWork) Send(ctx context.Context, c shopifytrial.Claim, r collection.Receipt) (string, error) {
	return w.send(ctx, c, r)
}
func (w trialWork) Verify(ctx context.Context, f shopifytrial.Frozen, id string) error {
	return w.verify(ctx, f, id)
}

func TestPODWorkbenchIsolatedConfirmAndReceiptAcrossHTTPRequests(t *testing.T) {
	for _, lost := range []bool{false, true} {
		t.Run(map[bool]string{false: "draft_verified", true: "lost_ack_does_not_resend"}[lost], func(t *testing.T) {
			const gid = "gid://shopify/Product/55"
			const variant = "gid://shopify/ProductVariant/15"
			const imageID = "gid://shopify/MediaImage/9"
			const original = "https://shopify-shop-assets.storage.googleapis.com/files/pod-workbench.png"
			const display = "https://product-assets.example.org/controlled/t-shirt.png"
			const operation = "11111111-1111-4111-8111-111111111111"
			const publication = "22222222-2222-4222-8222-222222222222"
			const confirmKey = "44444444-4444-4444-8444-444444444444"
			const otherKey = "55555555-5555-4555-8555-555555555555"
			raw := []byte("fixture media bytes previously approved")
			hash := sha256.Sum256(raw)
			sha := hex.EncodeToString(hash[:])
			scope := collection.Scope{OrganizationID: "org-a", ActorID: "owner", MemberID: "member-a"}
			binding := storecenter.ProductMerchantBinding{Platform: storecenter.PlatformShopify, Site: "shopify", OrganizationID: scope.OrganizationID, StoreID: "66666666-6666-4666-8666-666666666666",
				ApplicationID: productInstallation().AppID, ApplicationRevision: "shopify-admin-2026-10", Shopify: storecenter.ShopifyMerchantBinding{ShopKey: "33333333-3333-4333-8333-333333333333", Currency: "USD"}, StoreVersion: 3, ConnectionRevision: 5, SupplierIdentityHash: strings.Repeat("c", 64)}
			review := shopifytrial.Review{StoreID: binding.StoreID, SKU: "TEE-BLACK-M", Currency: "USD", Price: "19.95", Color: "Black", Size: "M"}
			productKey := "user_input:" + collection.PODShopifyDraftSourcePlatform + ":" + publication
			source := &trialSource{frozen: shopifytrial.Frozen{Scope: scope, OperationID: operation, FinishedDigest: strings.Repeat("a", 64), OwnerPublicationID: publication, OwnerVersion: 1, CanonicalProductKey: productKey, MainImageHash: sha, Binding: binding, Review: review}}
			path := filepath.Join(t.TempDir(), "receipt.json")
			draft := Draft{}
			writes, adoptions, reads := 0, 0, 0
			c := NewAdminClient(&http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.Hostname() != productInstallation().Domain {
					t.Fatal("unexpected host")
				}
				var doc struct {
					Query     string
					Variables map[string]json.RawMessage
				}
				if err := json.NewDecoder(req.Body).Decode(&doc); err != nil {
					t.Fatal(err)
				}
				switch {
				case strings.Contains(doc.Query, "ConfirmInstallation"):
					return fixtureResponse(200, installationFixture), nil
				case strings.Contains(doc.Query, "metafieldDefinition"):
					return fixtureResponse(200, sourceDefinitionFixture), nil
				case strings.Contains(doc.Query, "mutation"):
					writes++
					if writes > 1 || !strings.Contains(string(doc.Variables["input"]), `"status":"DRAFT"`) {
						t.Fatal("multiple writes or not draft")
					}
					if lost {
						return nil, errors.New("isolated response lost")
					}
					return fixtureResponse(200, `{"data":{"productSet":{"product":`+productFixture("DRAFT", draft.SourceKey)+`,"userErrors":[]}}}`), nil
				case strings.Contains(doc.Query, "ChannelDraftProduct"), strings.Contains(doc.Query, "InspectDraftMedia"):
					reads++
					if string(doc.Variables["id"]) != `"`+gid+`"` {
						t.Fatal("wrong GID")
					}
					const page = `"pageInfo":{"hasNextPage":false}`
					media := `{"id":"` + imageID + `","status":"READY","mediaContentType":"IMAGE","originalSource":{"url":"` + original + `","fileSize":"` + strconv.Itoa(len(raw)) + `"}}`
					v := `{"id":"` + variant + `","sku":"TEE-BLACK-M","price":"19.95","selectedOptions":[{"name":"Color","value":"Black"},{"name":"Size","value":"M"}],"media":{` + page + `,"nodes":[]}}`
					p := `{"id":"` + gid + `","status":"DRAFT","title":"T-shirt","descriptionHtml":"","metafield":{"value":"` + draft.SourceKey + `"},"media":{` + page + `,"nodes":[` + media + `]},"variants":{` + page + `,"nodes":[` + v + `]}}`
					return fixtureResponse(200, `{"data":{"product":`+p+`}}`), nil
				default:
					t.Fatal("unexpected request", doc.Query)
					return nil, errors.New("unexpected request")
				}
			})})
			images := &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
				if req.URL.String() != original || req.Method != "GET" {
					t.Fatal("unexpected media request")
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(raw))}, nil
			})}
			work := trialWork{
				adopt: func(_ context.Context, f shopifytrial.Frozen) (collection.Receipt, error) {
					adoptions++
					if f != source.frozen {
						return collection.Receipt{}, errors.New("original changed")
					}
					env, e := collection.OwnEnvelope(publication, collection.OwnProduct{Title: "T-shirt", Images: []string{display}, Variants: []collection.OwnVariant{{SourceID: "confirmed-tee", Title: "T-shirt", SKU: f.Review.SKU, Price: 19.95, Currency: f.Review.Currency, Attributes: map[string]string{"Color": f.Review.Color, "Size": f.Review.Size}}}})
					if e != nil {
						return collection.Receipt{}, e
					}
					env.Identity.SourcePlatform = collection.PODShopifyDraftSourcePlatform
					if env.Identity.SourceKey() != f.CanonicalProductKey {
						return collection.Receipt{}, errors.New("wrong own key")
					}
					snap, e := sourcing.ToSnapshot(env)
					if e != nil {
						return collection.Receipt{}, e
					}
					body, e := market.BuildDraft(market.Input{Currency: f.Review.Currency, Prices: []string{f.Review.Price}, ImageIDs: []string{"approved-image"}}, snap, asset.ApprovedAssetInventory{Assets: []asset.ApprovedAsset{{ID: "approved-image", Role: asset.RoleMain, URL: display}}}, f.Binding.Shopify.Currency)
					if e != nil {
						return collection.Receipt{}, e
					}
					key, e := submission.ShopifyDraftSourceKey(f.Binding, f.CanonicalProductKey)
					if e != nil {
						return collection.Receipt{}, e
					}
					draft = Draft{SourceKey: key, Title: body.Title, Currency: body.Currency}
					for _, x := range body.Options {
						draft.Options = append(draft.Options, DraftOption{Name: x.Name, Values: x.Values})
					}
					for _, x := range body.Variants {
						draft.Variants = append(draft.Variants, DraftVariant{SKU: x.SKU, Price: x.Price, Values: x.Values, ImageIndex: x.ImageIndex})
					}
					for _, x := range body.Images {
						draft.Images = append(draft.Images, DraftImage{URL: x.URL, Alt: x.Alt})
					}
					return collection.Receipt{OperationID: operation, ItemID: publication, Revision: 1}, nil
				},
				send: func(ctx context.Context, claim shopifytrial.Claim, owned collection.Receipt) (string, error) {
					if claim.Key != confirmKey || owned.ItemID != publication || claim.Frozen != source.frozen {
						return "", errors.New("wrong approved claim")
					}
					w, e := c.VerifyDraftWrite(ctx, productInstallation(), "fixture-token")
					if e != nil {
						return "", e
					}
					got, e := w.Create(ctx, draft)
					return got.ID, e
				},
				verify: func(ctx context.Context, f shopifytrial.Frozen, id string) error {
					return c.verifyPODDraft(ctx, productInstallation(), "fixture-token", id, draft, f.MainImageHash, images)
				},
			}
			makeHandler := func() http.Handler {
				return shopifytrial.IsolatedHandler(shopifytrial.Service{Source: source, Work: work, Journal: &trialJournal{path: path},
					Authorize: func(r *http.Request) (collection.Scope, error) {
						v := scope
						if r.Header.Get("Fixture-Member") == "other" {
							v.MemberID = "other"
						}
						return v, nil
					}})
			}
			h := makeHandler()
			call := func(h http.Handler, method, suffix, key, member string, obj any) *httptest.ResponseRecorder {
				var b io.Reader
				if obj != nil {
					raw, _ := json.Marshal(obj)
					b = bytes.NewReader(raw)
				}
				req := httptest.NewRequest(method, "/api/v1/workbench/pod/designs/"+operation+"/shopify-draft/"+suffix, b)
				if obj != nil {
					req.Header.Set("Content-Type", "application/json")
				}
				req.Header.Set("Idempotency-Key", key)
				req.Header.Set("Fixture-Member", member)
				res := httptest.NewRecorder()
				h.ServeHTTP(res, req)
				return res
			}
			before := call(h, "GET", "receipts/"+confirmKey, "", "", nil)
			if before.Code != 404 || writes != 0 {
				t.Fatal("prepared-only does not have a receipt")
			}
			out := call(h, "POST", "preview", "", "", review)
			var preview struct {
				PreviewHash string `json:"previewHash"`
			}
			if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &preview) != nil || len(preview.PreviewHash) != 64 || adoptions != 0 || writes != 0 {
				t.Fatalf("preview %d %s", out.Code, out.Body)
			}
			req := shopifytrial.Confirmation{Review: review, PreviewHash: preview.PreviewHash}
			source.frozen.OwnerVersion++
			if res := call(h, "POST", "confirm", confirmKey, "", req); res.Code != 409 || writes != 0 {
				t.Fatal("changed owner version allowed confirmation")
			}
			source.frozen.OwnerVersion--
			if res := call(h, "POST", "confirm", confirmKey, "other", req); res.Code != 409 || writes != 0 {
				t.Fatal("different member allowed confirmation")
			}
			res := call(h, "POST", "confirm", confirmKey, "", req)
			wantStatus, wantID, wantCode := "DRAFT_VERIFIED", gid, 200
			if lost {
				wantStatus, wantID, wantCode = "OUTCOME_UNKNOWN", "", 202
			}
			assertReceipt := func(r *httptest.ResponseRecorder, wantCode int) {
				var got shopifytrial.Receipt
				if r.Code != wantCode || json.Unmarshal(r.Body.Bytes(), &got) != nil || got.Key != confirmKey || got.Status != wantStatus || got.ProductID != wantID {
					t.Fatalf("expected %d %s %s, got %d %s", wantCode, wantStatus, wantID, r.Code, r.Body)
				}
			}
			assertReceipt(res, wantCode)
			h = makeHandler() // only the original durable fixture receipt carries across.
			assertReceipt(call(h, "GET", "receipts/"+confirmKey, "", "", nil), 200)
			assertReceipt(call(h, "POST", "confirm", confirmKey, "", req), 200)
			if r := call(h, "POST", "confirm", otherKey, "", req); r.Code != 409 {
				t.Fatal("fresh key reopened a stable target")
			}
			if r := call(h, "GET", "receipts/"+confirmKey, "", "other", nil); r.Code != 404 {
				t.Fatal("different member could read the receipt")
			}
			if adoptions != 1 || writes != 1 || !lost && reads != 2 || lost && reads != 0 {
				t.Fatalf("adopt %d write %d read %d", adoptions, writes, reads)
			}
		})
	}
}
