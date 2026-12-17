//go:build podformaloffline

package listingapp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	officialstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/official"
	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	effectsstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/submission"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	admin "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	target "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var podBrowserFixture func(*testing.T, podFormalJournal, podFormalBinding, uuid.UUID, string, string, []byte, func() podFormalTypedFixture)

type podFormalTypedFixture struct{ p *admin.PODOfflineTransport }

func (f podFormalTypedFixture) ticket(c context.Context, opaque admin.PODOpaqueID, fresh func() error) error {
	return f.p.Ticket(c, opaque, fresh)
}
func (f podFormalTypedFixture) bytes(c context.Context, b []byte) error  { return f.p.Bytes(c, b) }
func (f podFormalTypedFixture) create(c context.Context) (string, error) { return f.p.Create(c) }
func (f podFormalTypedFixture) read(c context.Context, key admin.PODOpaqueID, ack string) (podFormalObservation, error) {
	o, e := f.p.Read(c, key, ack)
	if e != nil || o.ProductID == "" {
		return podFormalObservation{}, e
	}
	return podFormalObservation{GID: o.ProductID, MediaID: o.MediaID, OpaqueID: o.OpaqueID, Draft: true, ImageSize: o.VerifiedImage.Size, ImageSHA: fmt.Sprintf("%x", o.VerifiedImage.Hash)}, nil
}

func TestPODFormalOfflineThroughExistingProductOwners(t *testing.T) {
	path := os.Getenv("POD_SELECTED_PNG")
	if path == "" || os.Getenv("POD_PREP_TEST_DSN") == "" {
		t.Skip("requires private selected fixture and disposable PG")
	}
	selected, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, expectedPODFixtureImageSHA(t), fmt.Sprintf("%x", sha256.Sum256(selected)))
	epoch := uuid.New()
	var b podFormalBinding
	runPODCompositionPG(t, &podPGCompositionHooks{selectedPNG: selected,
		beforeTarget: func(c context.Context, db *gorm.DB, owner collection.Scope, m storecenter.ProductMerchantBinding, s preparation.SourceItem, snapshot catalog.PublishedSnapshot, img target.PODPrivateMainImage) {
			require.NoError(t, effectsstore.InstallSchema(db))
			require.NoError(t, officialstore.InstallOfficialSchema(db))
			b = podFormalBinding{Owner: owner, Merchant: m, ProductKey: s.Source.ProductKey, PublicationID: s.Source.PublicationID, Version: s.Source.Version, SnapshotHash: collection.Digest(snapshot.Snapshot),
				ImageSHA: img.SHA256, ImageSize: img.Size, ShopGID: "gid://shopify/Shop/11", InstallationGID: "gid://shopify/AppInstallation/12", DefinitionGID: "gid://shopify/MetafieldDefinition/14"}
			require.NoError(t, bootstrapPODFormal(c, db, b, epoch))
		},
		afterTarget: func(ctx context.Context, db *gorm.DB, owner collection.Scope, s target.TargetRecord, file []byte, frozenSnapshot catalog.PublishedSnapshot, rereadImage func(context.Context, *gorm.DB, catalog.PublishedSnapshot) (target.PODPrivateMainImage, error), revoke func()) {
			b.RecordHash = collection.Digest(s)
			authorize := func(c context.Context, tx *gorm.DB, frozen podFormalBinding) error {
				if frozen != b {
					return errPODFormalHold
				}
				repo, e := recordstore.NewRepository(c, tx)
				if e != nil {
					return e
				}
				current, e := repo.ReadTargetHead(c, owner, s.TargetID)
				if e != nil || collection.Digest(current) != b.RecordHash || current.Merchant != b.Merchant || current.Source.Source.PublicationID != b.PublicationID || current.Source.Source.Version != b.Version {
					return errPODFormalHold
				}
				// Listing may still read the retained source version, but this
				// one-shot effect requires the current canonical Product head.
				heads, e := catalogstore.NewBoundedSnapshotReader(tx, 2<<20)
				if e != nil {
					return errPODFormalHold
				}
				head, e := heads.GetCurrentSnapshot(c, frozenSnapshot.Identity)
				if e != nil || head.Identity != frozenSnapshot.Identity || head.Identity.TenantID != owner.OrganizationID || head.Identity.ProductKey != b.ProductKey ||
					head.PublicationID != b.PublicationID || head.Version != b.Version ||
					collection.Digest(head.Snapshot) != b.SnapshotHash {
					return errPODFormalHold
				}
				img, e := rereadImage(c, tx, head)
				if e != nil || current.PODPrivateMainImage == nil || *current.PODPrivateMainImage != img || img.SHA256 != b.ImageSHA || img.Size != b.ImageSize {
					return errPODFormalHold
				}
				return nil
			}
			separate, e := gorm.Open(postgres.Open(os.Getenv("POD_PREP_TEST_DSN")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
			require.NoError(t, e)
			sepPool, e := separate.DB()
			require.NoError(t, e)
			defer sepPool.Close()
			one, two := podFormalJournal{db: db, authorize: authorize}, podFormalJournal{db: separate, authorize: authorize}
			advanceHead := func() {
				publisher, err := catalogstore.NewRepository(separate)
				require.NoError(t, err)
				revised := frozenSnapshot.Snapshot
				revised.Title += " revised"
				newer, err := publisher.PublishSnapshot(ctx, catalog.PublishRequest{Identity: frozenSnapshot.Identity, PublicationID: uuid.NewString(), ExpectedBaseVersion: &frozenSnapshot.Version, Snapshot: revised})
				require.NoError(t, err)
				require.Equal(t, frozenSnapshot.Version+1, newer.Version)
				heads, err := catalogstore.NewBoundedSnapshotReader(separate, 2<<20)
				require.NoError(t, err)
				history, err := heads.GetSnapshot(ctx, frozenSnapshot.Identity, frozenSnapshot.Version)
				require.NoError(t, err)
				require.Equal(t, collection.Digest(frozenSnapshot), collection.Digest(history))
				current, err := heads.GetCurrentSnapshot(ctx, frozenSnapshot.Identity)
				require.NoError(t, err)
				require.Equal(t, newer.PublicationID, current.PublicationID)
			}
			headMode := os.Getenv("POD_FORMAL_HEAD_MODE")
			browser := podBrowserFixture != nil && os.Getenv("POD_PREVIEW_GO_ADDR") != ""
			key, e := submission.ShopifyDraftSourceKey(b.Merchant, b.ProductKey)
			require.NoError(t, e)
			observePhase := func(want string) {
				state, err := two.read(ctx, b, epoch)
				require.NoError(t, err)
				require.Equal(t, want, state.phase)
			}
			const acl = "private"
			var staged, original []byte
			var filename, resource, remoteOpaque string
			var tickets, uploads, creates, verifiedReads int
			var readFence func()

			ad := podFixtureTransport(func(r *http.Request) (*http.Response, error) {
				var wire struct {
					Query     string
					Variables map[string]json.RawMessage
				}
				if err := json.NewDecoder(r.Body).Decode(&wire); err != nil {
					return nil, err
				}
				for _, value := range wire.Variables {
					for _, local := range []string{key, b.ProductKey, b.Owner.OrganizationID, b.Owner.ActorID, b.Owner.MemberID, b.RecordHash, b.SnapshotHash, b.ImageSHA} {
						if bytes.Contains(value, []byte(local)) {
							t.Fatal("local source, ownership or approval metadata leaked to Shopify variables")
						}
					}
				}
				var payload string
				switch {
				case strings.Contains(wire.Query, "query ConfirmInstallation"):
					payload = `{"shop":{"id":"gid://shopify/Shop/11","myshopifyDomain":"qa-fixture.myshopify.com","currencyCode":"USD"},"currentAppInstallation":{"id":"gid://shopify/AppInstallation/12","app":{"id":"gid://shopify/App/812"},"accessScopes":[{"handle":"read_products"},{"handle":"write_products"}]}}`
				case strings.Contains(wire.Query, "query ReadPODDraftDefinition"):
					payload = `{"metafieldDefinition":{"id":"gid://shopify/MetafieldDefinition/14","namespace":"app--812","key":"pod_draft_source_id","ownerType":"PRODUCT","type":{"name":"id"},"capabilities":{"uniqueValues":{"enabled":true}},"access":{"admin":"MERCHANT_READ","storefront":"NONE","customerAccount":"NONE"}}}`
				case strings.Contains(wire.Query, "mutation StageShopifyDraftImages"):
					tickets++
					observePhase("ticket")
					if headMode == "during_ticket" {
						advanceHead()
					}
					if r.GetBody != nil || r.Header.Get("Idempotency-Key") != "" {
						t.Fatal("ticket may be replayed")
					}
					var input []struct {
						Filename string
						MIMEType string
						Resource string
					}
					if json.Unmarshal(wire.Variables["input"], &input) != nil || len(input) != 1 || input[0].MIMEType != "image/png" || input[0].Resource != "IMAGE" {
						t.Fatal("wrong ticket input")
					}
					filename = input[0].Filename
					resource = "https://" + "shopify-staged-uploads.storage.googleapis.com" + "/tmp/fixture/" + filename
					params := []map[string]string{}
					for n, v := range map[string]string{"Content-Type": "image/png", "key": "tmp/fixture/" + filename, "x-goog-algorithm": "GOOG4-RSA-SHA256", "x-goog-date": "offline", "x-goog-credential": "offline", "x-goog-signature": "offline", "policy": "offline", "success_action_status": "201"} {
						params = append(params, map[string]string{"name": n, "value": v})
					}
					if acl != "missing" {
						params = append(params, map[string]string{"name": "acl", "value": acl})
					}
					raw, _ := json.Marshal(params)
					payload = fmt.Sprintf(`{"stagedUploadsCreate":{"stagedTargets":[{"url":%q,"resourceUrl":%q,"parameters":%s}],"userErrors":[]}}`, "https://shopify-staged-uploads.storage.googleapis.com/", resource, raw)
				case strings.Contains(wire.Query, "mutation CreatePODDraft"):
					creates++
					observePhase("create")
					if remoteOpaque == "" || !strings.Contains(string(wire.Variables["input"]), remoteOpaque) || !strings.Contains(string(wire.Variables["input"]), resource) || !strings.Contains(string(wire.Variables["input"]), "TEE-M") || !strings.Contains(string(wire.Variables["input"]), "19.95") || !bytes.Equal(staged, file) {
						t.Fatal("create used different staged media")
					}
					original = bytes.Clone(staged)
					if browser && os.Getenv("POD_PREVIEW_LOST_ACK") == "true" {
						return nil, io.ErrUnexpectedEOF
					}
					payload = `{"productSet":{"product":{"id":"gid://shopify/Product/15"},"userErrors":[]}}`
				case strings.Contains(wire.Query, "query ReadPODDraft"):
					var identifier struct {
						CustomID struct {
							Value string `json:"value"`
						} `json:"customId"`
					}
					require.NoError(t, json.Unmarshal(wire.Variables["identifier"], &identifier))
					_, err := admin.ParsePODOpaqueID(identifier.CustomID.Value)
					require.NoError(t, err)
					require.True(t, key != identifier.CustomID.Value, "canonical source leaked")
					if remoteOpaque == "" {
						claim, err := two.read(ctx, b, epoch)
						require.NoError(t, err)
						opaque, parseErr := admin.ParsePODOpaqueID(identifier.CustomID.Value)
						require.NoError(t, parseErr)
						require.True(t, claim.phase == "ticket" && claim.opaque == opaque, "remote query before committed original identity")
						remoteOpaque = identifier.CustomID.Value
					}
					require.True(t, remoteOpaque == identifier.CustomID.Value, "opaque identity changed")
					if headMode == "during_preflight" && creates == 0 {
						advanceHead()
					}
					payload = `{"productByIdentifier":null}`
					if creates != 0 {
						payload = fmt.Sprintf(`{"productByIdentifier":{"id":"gid://shopify/Product/15","status":"DRAFT","metafield":{"namespace":"app--812","key":"pod_draft_source_id","type":"id","value":%q},"media":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"gid://shopify/MediaImage/16","status":"READY","mediaContentType":"IMAGE","originalSource":{"url":"https://%s/original.png","fileSize":%d}}]}}}`, remoteOpaque, "shopify-shop-assets.storage.googleapis.com", len(original))
					}
				default:
					t.Fatal("unrecognized wire request")
				}
				header := make(http.Header)
				header.Set("X-Shopify-API-Version", "2026-10")
				return &http.Response{StatusCode: 200, Header: header, Body: io.NopCloser(strings.NewReader(`{"data":` + payload + `}`))}, nil
			})
			uploadsFake := podFixtureTransport(func(r *http.Request) (*http.Response, error) {
				uploads++
				observePhase("bytes")
				if r.GetBody != nil || r.Header.Get("X-Shopify-Access-Token") != "" || r.URL.String() != "https://shopify-staged-uploads.storage.googleapis.com/" {
					t.Fatal("unexpected upload boundary")
				}
				multi, err := r.MultipartReader()
				if err != nil {
					return nil, err
				}
				var gotACL, gotKey string
				for {
					p, err := multi.NextPart()
					if err == io.EOF {
						break
					}
					if err != nil {
						return nil, err
					}
					raw, err := io.ReadAll(p)
					if err != nil {
						return nil, err
					}
					switch p.FormName() {
					case "file":
						if p.FileName() != filename {
							t.Fatal("crossed upload filename")
						}
						staged = raw
					case "acl":
						gotACL = string(raw)
					case "key":
						gotKey = string(raw)
					}
				}
				if gotACL != "private" || gotKey != "tmp/fixture/"+filename || !bytes.Equal(staged, file) {
					t.Fatal("private multipart upload lost approved binding")
				}
				return &http.Response{StatusCode: 201, Body: io.NopCloser(strings.NewReader(""))}, nil
			})
			originals := podFixtureTransport(func(r *http.Request) (*http.Response, error) {
				verifiedReads++
				if readFence != nil {
					readFence()
				}
				if r.Method != "GET" || r.URL.Host != "shopify-shop-assets.storage.googleapis.com" || r.Header.Get("X-Shopify-Access-Token") != "" || r.Header.Get("Authorization") != "" {
					t.Error("unexpected read")
					return nil, admin.ErrInvalidRequest
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(original)), ContentLength: int64(len(original))}, nil
			})

			inst := admin.Installation{ShopID: b.ShopGID, Domain: "qa-fixture.myshopify.com", Currency: b.Merchant.Shopify.Currency, ID: b.InstallationGID, AppID: b.Merchant.ApplicationID}
			d := admin.Draft{Title: s.Shopify.Title, DescriptionHTML: s.Shopify.DescriptionHTML, Currency: s.Shopify.Currency}
			for _, o := range s.Shopify.Options {
				d.Options = append(d.Options, admin.DraftOption{Name: o.Name, Values: o.Values})
			}
			for _, v := range s.Shopify.Variants {
				d.Variants = append(d.Variants, admin.DraftVariant{SKU: v.SKU, Price: v.Price, Values: v.Values, ImageIndex: 1})
			}
			openWire := func() podFormalTypedFixture {
				w, e := admin.NewPODOfflineTransport(ad, uploadsFake, originals, inst, b.DefinitionGID, "offline-only-fixture", d, b.ImageSize, b.ImageSHA)
				require.NoError(t, e)
				return podFormalTypedFixture{w}
			}
			if browser {
				if headMode == "before_first" {
					advanceHead()
				}
				if headMode == "during_confirmed_read" {
					readFence = func() {
						if verifiedReads == 2 {
							advanceHead()
						}
					}
				}
				if headMode == "during_confirmed_revoke" {
					readFence = func() {
						if verifiedReads == 2 {
							revoke()
						}
					}
				}
				if headMode == "during_confirmed_image" {
					readFence = func() {
						if verifiedReads == 2 {
							original[10] ^= 1
						}
					}
				}
				podBrowserFixture(t, one, b, epoch, s.TargetID, s.Shopify.Title, file, openWire)
				t.Logf("offline effects: ticket=%d upload=%d create=%d original-read=%d", tickets, uploads, creates, verifiedReads)
				return
			}
			if headMode == "before_first" {
				advanceHead()
			}
			id, e := runPODFormal(ctx, one, b, epoch, openWire(), file)
			if headMode == "before_first" || headMode == "during_ticket" || headMode == "during_preflight" {
				require.ErrorIs(t, e, errPODFormalHold)
				require.Empty(t, id)
				count := 0
				if headMode == "during_ticket" {
					count = 1
				}
				require.Equal(t, [4]int{count, 0, 0, 0}, [4]int{tickets, uploads, creates, verifiedReads})
				id, e = runPODFormal(ctx, two, b, epoch, openWire(), file)
				require.ErrorIs(t, e, errPODFormalHold)
				require.Empty(t, id)
				require.Equal(t, [4]int{count, 0, 0, 0}, [4]int{tickets, uploads, creates, verifiedReads})
				return
			}
			require.NoError(t, e)
			require.Equal(t, "gid://shopify/Product/15", id)
			pool, e := db.DB()
			require.NoError(t, e)
			require.NoError(t, pool.Close())
			reread, e := runPODFormal(ctx, two, b, epoch, openWire(), file)
			require.NoError(t, e)
			require.Equal(t, id, reread)
			require.Equal(t, [4]int{1, 1, 1, 2}, [4]int{tickets, uploads, creates, verifiedReads})
			original[10] ^= 1
			held, e := runPODFormal(ctx, two, b, epoch, openWire(), file)
			require.ErrorIs(t, e, errPODFormalHold)
			require.Empty(t, held)
			require.Equal(t, [4]int{1, 1, 1, 3}, [4]int{tickets, uploads, creates, verifiedReads})
			original[10] ^= 1
			readFence = revoke
			if headMode == "during_confirmed_read" {
				readFence = advanceHead
			}
			held, e = runPODFormal(ctx, two, b, epoch, openWire(), file)
			require.ErrorIs(t, e, errPODFormalHold)
			require.Empty(t, held)
			require.Equal(t, [4]int{1, 1, 1, 4}, [4]int{tickets, uploads, creates, verifiedReads})
		}})
}

func expectedPODFixtureImageSHA(t *testing.T) string {
	t.Helper()
	switch os.Getenv("POD_E2E_SYNTHETIC_IMAGE") {
	case "":
		return "ea4bea8d0641172da9fa8d9bb9dfb8f851e48e277c39622c72550aee9cf28920"
	case "true":
		// Exact synthetic fixture generated by e2e/pod-offline/synthetic-png.mjs.
		return "3c33df41995e90ea03a1953a81d26eaf4bcfd1b876eeada778c50e27832bb7f6"
	default:
		t.Fatal("unrecognized offline image selection")
		return ""
	}
}
