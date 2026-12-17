package shopify

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	market "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

type isolatedPODGrant struct {
	binding                storecenter.ProductMerchantBinding
	scope                  collection.Scope
	product, publicationID string
	version                uint64
	confirmed              bool
}

func TestPODIsolatedOwnProductCreatesOneDraftAndVerifiesOnlyThatGID(t *testing.T) {
	ctx := context.Background()
	const gid = "gid://shopify/Product/55"
	const variant = "gid://shopify/ProductVariant/15"
	const imageID = "gid://shopify/MediaImage/9"
	const original = "https://shopify-shop-assets.storage.googleapis.com/files/fixture.png"
	const display = "https://product-assets.example.org/controlled/t-shirt.png"
	const prepared = "11111111-1111-4111-8111-111111111111"
	var pixels bytes.Buffer
	if err := png.Encode(&pixels, image.NewNRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(pixels.Bytes())
	imageHash := hex.EncodeToString(h[:])
	env, err := collection.OwnEnvelope(prepared, collection.OwnProduct{Title: "T-shirt", Images: []string{display}, Variants: []collection.OwnVariant{{SourceID: "approved-tee", Title: "T-shirt", SKU: "TEE-BLACK-M", Currency: "USD", Price: 19.95, Attributes: map[string]string{"Color": "Black", "Size": "M"}}}})
	if err != nil {
		t.Fatal(err)
	}
	env.Identity.SourcePlatform = collection.PODShopifyDraftSourcePlatform
	snap, err := sourcing.ToSnapshot(env)
	if err != nil {
		t.Fatal(err)
	}
	model, err := market.BuildDraft(market.Input{Currency: "USD", Prices: []string{"19.95"}, ImageIDs: []string{"approved-display"}}, snap, asset.ApprovedAssetInventory{Assets: []asset.ApprovedAsset{{ID: "approved-display", Role: asset.RoleMain, URL: display}}}, "USD")
	if err != nil {
		t.Fatal(err)
	}
	binding := storecenter.ProductMerchantBinding{Platform: storecenter.PlatformShopify, Site: "shopify", OrganizationID: "fixture-tenant", StoreID: "22222222-2222-4222-8222-222222222222",
		ApplicationID: productInstallation().AppID, ApplicationRevision: "shopify-admin-2026-10", Shopify: storecenter.ShopifyMerchantBinding{ShopKey: "33333333-3333-4333-8333-333333333333", Currency: "USD"}, StoreVersion: 3, ConnectionRevision: 5, SupplierIdentityHash: strings.Repeat("c", 64)}
	expected := isolatedPODGrant{binding: binding, scope: collection.Scope{OrganizationID: binding.OrganizationID, ActorID: "fixture-operator", MemberID: "fixture-member"}, product: env.Identity.SourceKey(), publicationID: prepared, version: 1, confirmed: true}
	target, err := submission.ShopifyDraftTarget(binding, expected.product)
	if err != nil || target.StoreID != binding.Shopify.ShopKey {
		t.Fatalf("invalid fixture target %+v %v", target, err)
	}
	key, err := submission.ShopifyDraftSourceKey(binding, expected.product)
	if err != nil {
		t.Fatal(err)
	}
	d := Draft{SourceKey: key, Title: model.Title, DescriptionHTML: model.DescriptionHTML, Currency: model.Currency}
	for _, x := range model.Options {
		d.Options = append(d.Options, DraftOption{Name: x.Name, Values: x.Values})
	}
	for _, x := range model.Variants {
		d.Variants = append(d.Variants, DraftVariant{SKU: x.SKU, Price: x.Price, Values: x.Values, ImageIndex: x.ImageIndex})
	}
	for _, x := range model.Images {
		d.Images = append(d.Images, DraftImage{URL: x.URL, Alt: x.Alt})
	}
	const page = `"pageInfo":{"hasNextPage":false}`
	opts := `"selectedOptions":[{"name":"Color","value":"Black"},{"name":"Size","value":"M"}]`
	sku, price, state := "TEE-BLACK-M", "19.95", "DRAFT"
	lookups, mutations := 0, 0
	installationReply := installationFixture
	client := NewAdminClient(&http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		if req.URL.Hostname() != productInstallation().Domain || req.Header.Get("X-Shopify-Access-Token") != "fixture-token" {
			t.Fatal("test hit a host outside frozen Shopify fixture")
		}
		var body struct {
			Query     string
			Variables map[string]json.RawMessage
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		switch {
		case strings.Contains(body.Query, "ConfirmInstallation"):
			return fixtureResponse(200, installationReply), nil
		case strings.Contains(body.Query, "metafieldDefinition"):
			return fixtureResponse(200, sourceDefinitionFixture), nil
		case strings.Contains(body.Query, "mutation"):
			mutations++
			in := string(body.Variables["input"])
			if mutations != 1 || !strings.Contains(body.Query, "productSet") || !strings.Contains(in, `"status":"DRAFT"`) ||
				!strings.Contains(in, `"price":"19.95"`) || !strings.Contains(in, `"sku":"TEE-BLACK-M"`) ||
				!strings.Contains(in, display) || !strings.Contains(in, `"optionName":"Color","name":"Black"`) ||
				!strings.Contains(in, `"optionName":"Size","name":"M"`) || strings.Contains(in, "inventoryQuantities") {
				t.Fatalf("unexpected non-draft or duplicate mutation %s %s", body.Query, in)
			}
			return fixtureResponse(200, `{"data":{"productSet":{"product":`+productFixture("DRAFT", key)+`,"userErrors":[]}}}`), nil
		case strings.Contains(body.Query, "ChannelDraftProduct"), strings.Contains(body.Query, "InspectDraftMedia"):
			lookups++
			if string(body.Variables["id"]) != `"`+gid+`"` {
				t.Fatal("readback attempted a different GID")
			}
			media := `{"id":"` + imageID + `","status":"READY","mediaContentType":"IMAGE","originalSource":{"url":"` + original + `","fileSize":"` + strconv.Itoa(pixels.Len()) + `"}}`
			v := `{"id":"` + variant + `","sku":"` + sku + `","price":"` + price + `",` + opts + `,"media":{` + page + `,"nodes":[]}}`
			product := `{"id":"` + gid + `","status":"` + state + `","title":"T-shirt","descriptionHtml":"","metafield":{"value":"` + key + `"},"media":{` + page + `,"nodes":[` + media + `]},"variants":{` + page + `,"nodes":[` + v + `]}}`
			return fixtureResponse(200, `{"data":{"product":`+product+`}}`), nil
		default:
			t.Fatalf("unexpected fixture request %s", body.Query)
			return nil, errors.New("unexpected request")
		}
	})})
	images := &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method != "GET" || req.URL.String() != original || req.Header.Get("X-Shopify-Access-Token") != "" {
			t.Fatal("image read outside known media or forwarded credentials")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(pixels.Bytes())), Header: http.Header{"Content-Type": {"image/png"}}}, nil
	})}
	// Test-only grant. It is not wired to the application or to submission.
	// A stable Shopify effect identity alone does not authorize a new connection.
	execute := func(current isolatedPODGrant) (ProductObservation, error) {
		if !current.confirmed || current != expected {
			return ProductObservation{}, ErrInvalidRequest
		}
		writer, e := client.VerifyDraftWrite(ctx, productInstallation(), "fixture-token")
		if e != nil {
			return ProductObservation{}, e
		}
		return writer.Create(ctx, d)
	}
	onlyPrepared := expected
	onlyPrepared.confirmed = false
	if _, err = execute(onlyPrepared); !errors.Is(err, ErrInvalidRequest) || mutations != 0 {
		t.Fatal("prepared input was reported or sent as a draft")
	}
	if err = client.verifyPODDraft(ctx, productInstallation(), "fixture-token", "", d, imageHash, images); !errors.Is(err, ErrDraftUnverified) || lookups != 0 {
		t.Fatal("readback proceeded without an existing draft receipt")
	}
	for i, edit := range []func(*isolatedPODGrant){
		func(x *isolatedPODGrant) { x.binding.StoreVersion++ }, func(x *isolatedPODGrant) { x.binding.ConnectionRevision++ },
		func(x *isolatedPODGrant) { x.binding.Shopify.ShopKey = x.binding.StoreID }, func(x *isolatedPODGrant) { x.version++ },
		func(x *isolatedPODGrant) { x.scope.ActorID = "another" }, func(x *isolatedPODGrant) { x.product = "another" },
	} {
		changed := expected
		edit(&changed)
		if _, err = execute(changed); !errors.Is(err, ErrInvalidRequest) || mutations != 0 {
			t.Fatalf("changed grant %d crossed boundary", i)
		}
	}
	got, err := execute(expected)
	if err != nil || got.ID != gid || got.Status != "DRAFT" || mutations != 1 {
		t.Fatalf("draft result %+v %v", got, err)
	}
	if err = client.verifyPODDraft(ctx, productInstallation(), "fixture-token", got.ID, d, imageHash, images); err != nil || lookups != 2 || mutations != 1 {
		t.Fatalf("strict readback: %v (reads=%d writes=%d)", err, lookups, mutations)
	}
	installationReply = strings.Replace(installationFixture, `"USD"`, `"CAD"`, 1)
	if err = client.verifyPODDraft(ctx, productInstallation(), "fixture-token", got.ID, d, imageHash, images); !errors.Is(err, ErrDraftUnverified) || lookups != 2 || mutations != 1 {
		t.Fatalf("mismatched currency must stop before reading the GID: %v", err)
	}
	installationReply = strings.Replace(installationFixture, `,{"handle":"write_products"}`, "", 1)
	if err = client.verifyPODDraft(ctx, productInstallation(), "fixture-token", got.ID, d, imageHash, images); err != nil || lookups != 4 || mutations != 1 {
		t.Fatalf("exact GID readback must work with read-only product scope: %v", err)
	}
	for _, tc := range []struct {
		name, wantHash string
		alter, reset   func()
	}{
		{"changed SKU", imageHash, func() { sku = "WRONG" }, func() { sku = "TEE-BLACK-M" }},
		{"changed price", imageHash, func() { price = "19.96" }, func() { price = "19.95" }},
		{"changed size", imageHash, func() { opts = strings.Replace(opts, `"M"`, `"S"`, 1) }, func() { opts = strings.Replace(opts, `"S"`, `"M"`, 1) }},
		{"already active", imageHash, func() { state = "ACTIVE" }, func() { state = "DRAFT" }},
		{"changed media", strings.Repeat("0", 64), func() {}, func() {}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.alter()
			defer tc.reset()
			if err := client.verifyPODDraft(ctx, productInstallation(), "fixture-token", got.ID, d, tc.wantHash, images); !errors.Is(err, ErrChannelProductChanged) || mutations != 1 {
				t.Fatalf("changed readback must not authorize another write: %v", err)
			}
		})
	}
}

func TestPODIsolatedLostAcknowledgementUsesOnlyOriginalSourceRead(t *testing.T) {
	ctx := context.Background()
	creates, originalReads := 0, 0
	d := productDraft()
	c := NewAdminClient(&http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		var doc struct {
			Query     string
			Variables map[string]json.RawMessage
		}
		if req.URL.Hostname() != productInstallation().Domain || json.NewDecoder(req.Body).Decode(&doc) != nil {
			t.Fatal("unexpected fixture request")
		}
		switch {
		case strings.Contains(doc.Query, "ConfirmInstallation"):
			if creates > 0 {
				return fixtureResponse(200, strings.Replace(installationFixture, `,{"handle":"write_products"}`, "", 1)), nil
			}
			return fixtureResponse(200, installationFixture), nil
		case strings.Contains(doc.Query, "metafieldDefinition"):
			return fixtureResponse(200, sourceDefinitionFixture), nil
		case strings.Contains(doc.Query, "mutation"):
			creates++
			return nil, errors.New("isolated acknowledgement lost")
		case strings.Contains(doc.Query, "productByIdentifier"):
			if !strings.Contains(string(doc.Variables["identifier"]), d.SourceKey) {
				t.Fatal("lookup did not use original source")
			}
			originalReads++
			if originalReads == 1 {
				return fixtureResponse(200, `{"data":{"productByIdentifier":null}}`), nil
			}
			return fixtureResponse(200, `{"data":{"productByIdentifier":`+productFixture("DRAFT", d.SourceKey)+`}}`), nil
		default:
			t.Fatalf("unexpected request: %s", doc.Query)
			return nil, errors.New("unexpected fixture request")
		}
	})})
	w, err := c.VerifyDraftWrite(ctx, productInstallation(), "fixture-token")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Create(ctx, d); !errors.Is(err, ErrDraftOutcomeUnknown) {
		t.Fatalf("no proven reply must be UNKNOWN: %v", err)
	}
	if _, err = c.FindReadOnlyPODDraftBySource(ctx, productInstallation(), "fixture-token", d.SourceKey); !errors.Is(err, ErrDraftUnverified) {
		t.Fatalf("empty does not mean not sent: %v", err)
	}
	if _, err = w.Create(ctx, d); !errors.Is(err, ErrInvalidRequest) {
		t.Fatalf("consumed handle may not be retried: %v", err)
	}
	got, err := c.FindReadOnlyPODDraftBySource(ctx, productInstallation(), "fixture-token", d.SourceKey)
	if err != nil || got.ID != "gid://shopify/Product/55" || got.Status != "DRAFT" || creates != 1 || originalReads != 2 {
		t.Fatalf("recover original draft only: %+v %v creates=%d reads=%d", got, err, creates, originalReads)
	}
}
