package shopify

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
)

type podTestTransport func(*http.Request) (*http.Response, error)

func (f podTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPODDraftProtocol(t *testing.T) {
	const identity = `{"shop":{"id":"gid://shopify/Shop/11","myshopifyDomain":"qa-fixture.myshopify.com","currencyCode":"USD"},"currentAppInstallation":{"id":"gid://shopify/AppInstallation/12","app":{"id":"gid://shopify/App/13"},"accessScopes":[{"handle":"read_products"},{"handle":"write_products"}]}}`
	const definition = `{"metafieldDefinition":{"id":"gid://shopify/MetafieldDefinition/14","namespace":"app--13","key":"pod_draft_source_id","ownerType":"PRODUCT","type":{"name":"id"},"capabilities":{"uniqueValues":{"enabled":true}},"access":{"admin":"MERCHANT_READ","storefront":"NONE","customerAccount":"NONE"}}}`
	const read = `{"productByIdentifier":{"id":"gid://shopify/Product/15","status":"DRAFT","metafield":{"namespace":"app--13","key":"pod_draft_source_id","type":"id","value":"SOURCE"},"media":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"gid://shopify/MediaImage/16","status":"READY","mediaContentType":"IMAGE"}]}}}`
	ackJSON := `{"productSet":{"product":{"id":"gid://shopify/Product/15"},"userErrors":[]}}`
	binding := podDraftBinding{Installation{ShopID: "gid://shopify/Shop/11", Domain: "qa-fixture.myshopify.com", Currency: "USD", ID: "gid://shopify/AppInstallation/12", AppID: "gid://shopify/App/13"}, "gid://shopify/MetafieldDefinition/14", PODOpaqueID{value: strings.Repeat("a", 64)}}
	draft := Draft{Title: "Offline POD", Currency: "USD", Images: []DraftImage{{URL: "https://" + stagedHost + "/tmp/design.png"}},
		Options: []DraftOption{{Name: "Size", Values: []string{"S", "M"}}}, Variants: []DraftVariant{{SKU: "SKU-S", Price: "12.00", Values: []string{"S"}}, {SKU: "SKU-M", Price: "13.00", Values: []string{"M"}}}}
	t.Run("reject legacy source at wire boundary", func(t *testing.T) {
		d := draft
		d.SourceKey = strings.Repeat("b", 64)
		p := newPODDraftProtocol(&http.Client{Transport: podTestTransport(func(_ *http.Request) (*http.Response, error) {
			t.Fatal("legacy source provided to Shopify transport")
			return nil, ErrInvalidRequest
		})})
		if id, err := p.createDraft(context.Background(), binding, "test", d); id != "" || !errors.Is(err, ErrInvalidRequest) {
			t.Fatal("legacy source accepted")
		}
	})
	for _, tc := range []struct {
		name, definition, read, create string
		createStatus                   int
		wrongVersion                   bool
		wantCreateErr, wantReadErr     error
		reads                          bool
		creates                        int
	}{
		{name: "DRAFT with one image and same ID", reads: true, creates: 1},
		{name: "editable definition", definition: strings.ReplaceAll(definition, "MERCHANT_READ", "MERCHANT_READ_WRITE"), wantCreateErr: ErrInstallationUnavailable},
		{name: "old PRIVATE contract", definition: strings.ReplaceAll(definition, "MERCHANT_READ", "PRIVATE"), wantCreateErr: ErrInstallationUnavailable},
		{name: "storefront exposure", definition: strings.ReplaceAll(definition, `"storefront":"NONE"`, `"storefront":"PUBLIC_READ"`), wantCreateErr: ErrInstallationUnavailable},
		{name: "customer account exposure", definition: strings.ReplaceAll(definition, `"customerAccount":"NONE"`, `"customerAccount":"READ"`), wantCreateErr: ErrInstallationUnavailable},
		{name: "historical field type incompatible", definition: strings.ReplaceAll(definition, `"name":"id"`, `"name":"single_line_text_field"`), wantCreateErr: ErrInstallationUnavailable},
		{name: "version unavailable", wrongVersion: true, wantCreateErr: ErrInstallationUnavailable},
		{name: "no redirect replay", createStatus: 307, wantCreateErr: ErrDraftOutcomeUnknown, creates: 1},
		{name: "rate limited result unknown", createStatus: 429, wantCreateErr: ErrDraftOutcomeUnknown, creates: 1},
		{name: "Shopify denial does not permit retry", create: `{"productSet":{"product":null,"userErrors":[{"code":"INVALID","field":["input"]}]}}`, wantCreateErr: ErrDraftOutcomeUnknown, creates: 1},
		{name: "read result disagrees with ACK", read: strings.ReplaceAll(read, "Product/15", "Product/17"), reads: true, wantReadErr: ErrDraftUnverified, creates: 1},
		{name: "media still processing", read: strings.ReplaceAll(read, "READY", "PROCESSING"), reads: true, wantReadErr: ErrDraftUnverified, creates: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			creates := 0
			p := newPODDraftProtocol(&http.Client{Transport: podTestTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != "POST" || r.URL.String() != "https://"+binding.installation.Domain+adminPath {
					t.Fatalf("unexpected request destination/method")
				}
				var wire struct {
					Query     string
					Variables map[string]json.RawMessage
				}
				if err := json.NewDecoder(r.Body).Decode(&wire); err != nil {
					t.Fatal(err)
				}
				payload, status := identity, 200
				switch wire.Query {
				case installationQuery:
				case podDraftDefinitionQuery:
					payload = definition
					if tc.definition != "" {
						payload = tc.definition
					}
				case podDraftCreateQuery:
					creates++
					if r.GetBody != nil || r.Header.Get("Idempotency-Key") != "" || r.Header.Get("X-Idempotency-Key") != "" {
						t.Fatal("create request has replay metadata")
					}
					if strings.Contains(wire.Query, "identifier") || len(wire.Variables) != 1 {
						t.Fatal("not create-only")
					}
					raw := string(wire.Variables["input"])
					if strings.Contains(raw, `"handle":`) || strings.Contains(raw, `"id":`) || strings.Contains(raw, sourceMetafield) ||
						!strings.Contains(raw, `"status":"DRAFT"`) || !strings.Contains(raw, `"sku":"SKU-S"`) || !strings.Contains(raw, `"price":"13.00"`) ||
						!strings.Contains(raw, `"metafields":[{"namespace":"app--13","key":"pod_draft_source_id","type":"id","value":"`+binding.opaqueID.value+`"}]`) {
						t.Fatal("unexpected draft contract")
					}
					var input struct {
						Files          []draftFile
						Variants       []draftVariant
						ProductOptions []draftOption
					}
					if err := json.Unmarshal(wire.Variables["input"], &input); err != nil || len(input.Files) != 1 || len(input.Variants) != 2 || len(input.ProductOptions) != 1 ||
						input.Files[0].URL != draft.Images[0].URL {
						t.Fatal("draft values were not preserved")
					}
					payload = ackJSON
					if tc.create != "" {
						payload = tc.create
					}
					if tc.createStatus != 0 {
						status = tc.createStatus
					}
				case podDraftReadQuery:
					identifier := string(wire.Variables["identifier"])
					if identifier != `{"customId":{"key":"pod_draft_source_id","namespace":"app--13","value":"`+binding.opaqueID.value+`"}}` {
						t.Fatal("did not use sole original identity")
					}
					payload = read
					if tc.read != "" {
						payload = tc.read
					}
					payload = strings.ReplaceAll(payload, "SOURCE", binding.opaqueID.value)
				default:
					t.Fatal("unexpected query")
				}
				h := make(http.Header)
				h.Set("X-Shopify-API-Version", podDraftAPIVersion)
				if tc.wrongVersion {
					h.Set("X-Shopify-API-Version", "2026-07")
				}
				if status == 307 {
					h.Set("Location", "https://"+binding.installation.Domain+"/redirect")
				}
				return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(`{"data":` + payload + `}`))}, nil
			})})
			id, err := p.createDraft(context.Background(), binding, "test-token", draft)
			if !errors.Is(err, tc.wantCreateErr) || creates != tc.creates {
				t.Fatalf("create outcome err=%v calls=%d", err, creates)
			}
			if tc.reads {
				e, err := p.readOriginal(context.Background(), binding, "test-token", id)
				if !errors.Is(err, tc.wantReadErr) {
					t.Fatalf("read err=%v", err)
				}
				if err == nil && (id != "gid://shopify/Product/15" || e.productID != id || e.mediaID != "gid://shopify/MediaImage/16") {
					t.Fatal("ACK/evidence mismatch")
				}
			}
		})
	}
}

func TestPODDraftOriginalEvidence(t *testing.T) {
	const body = "offline-immutable-approved-source"
	const hosted = "https://" + draftOriginalHost + "/original.png"
	e := podDraftEvidence{productID: "gid://shopify/Product/15", mediaID: "gid://shopify/MediaImage/16"}
	e.media.ID = e.mediaID
	e.media.Status = "READY"
	e.media.MediaContentType = "IMAGE"
	e.media.OriginalSource.URL = hosted
	e.media.OriginalSource.FileSize = json.Number(strconv.Itoa(len(body)))
	calls := 0
	client := &http.Client{Transport: podTestTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "GET" || r.URL.String() != hosted || r.Header.Get("X-Shopify-Access-Token") != "" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected original image read")
			return nil, ErrInvalidRequest
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}, nil
	})}
	proof := DraftMediaFingerprint{Size: int64(len(body)), Hash: sha256.Sum256([]byte(body))}
	if err := e.verifyOriginalMedia(context.Background(), client, proof); err != nil {
		t.Fatal(err)
	}
	proof.Hash = sha256.Sum256([]byte("different approved bytes"))
	if err := e.verifyOriginalMedia(context.Background(), client, proof); !errors.Is(err, ErrDraftUnverified) {
		t.Fatal("changed original was accepted")
	}
	e.media.OriginalSource.URL = ""
	if err := e.verifyOriginalMedia(context.Background(), client, proof); !errors.Is(err, ErrDraftUnverified) || calls != 2 {
		t.Fatal("READY without original should hold")
	}
}
