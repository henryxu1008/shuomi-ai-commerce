//go:build podformaloffline

package shopify

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestPODOfflinePrivateTicketToOriginal(t *testing.T) {
	for _, acl := range []string{"private", "public-read", "missing"} {
		t.Run(acl, func(t *testing.T) {
			var src bytes.Buffer
			if err := png.Encode(&src, image.NewRGBA(image.Rect(0, 0, 12, 12))); err != nil {
				t.Fatal(err)
			}
			file := src.Bytes()
			key := strings.Repeat("a", 64)
			var staged, original []byte
			var filename, resource string
			var tickets, uploads, creates, verifiedReads int
			inst := Installation{ShopID: "gid://shopify/Shop/11", Domain: "qa-fixture.myshopify.com", Currency: "USD", ID: "gid://shopify/AppInstallation/12", AppID: "gid://shopify/App/13"}
			ad := podTestTransport(func(r *http.Request) (*http.Response, error) {
				var wire struct {
					Query     string
					Variables map[string]json.RawMessage
				}
				if err := json.NewDecoder(r.Body).Decode(&wire); err != nil {
					return nil, err
				}
				var payload string
				switch wire.Query {
				case installationQuery:
					payload = `{"shop":{"id":"gid://shopify/Shop/11","myshopifyDomain":"qa-fixture.myshopify.com","currencyCode":"USD"},"currentAppInstallation":{"id":"gid://shopify/AppInstallation/12","app":{"id":"gid://shopify/App/13"},"accessScopes":[{"handle":"read_products"},{"handle":"write_products"}]}}`
				case podDraftDefinitionQuery:
					payload = `{"metafieldDefinition":{"id":"gid://shopify/MetafieldDefinition/14","namespace":"app--13","key":"pod_draft_source_id","ownerType":"PRODUCT","type":{"name":"id"},"capabilities":{"uniqueValues":{"enabled":true}},"access":{"admin":"MERCHANT_READ","storefront":"NONE","customerAccount":"NONE"}}}`
				case stagedUploadsQuery:
					tickets++
					if r.GetBody != nil || r.Header.Get("Idempotency-Key") != "" {
						t.Fatal("ticket may be replayed")
					}
					var input []stagedImageInput
					if json.Unmarshal(wire.Variables["input"], &input) != nil || len(input) != 1 || input[0].MIMEType != stagedPNGMIMEType || input[0].Resource != "IMAGE" {
						t.Fatal("wrong ticket input")
					}
					filename = input[0].Filename
					resource = "https://" + stagedHost + "/tmp/fixture/" + filename
					params := []map[string]string{}
					for n, v := range map[string]string{"Content-Type": "image/png", "key": "tmp/fixture/" + filename, "x-goog-algorithm": "GOOG4-RSA-SHA256", "x-goog-date": "offline", "x-goog-credential": "offline", "x-goog-signature": "offline", "policy": "offline", "success_action_status": "201"} {
						params = append(params, map[string]string{"name": n, "value": v})
					}
					if acl != "missing" {
						params = append(params, map[string]string{"name": "acl", "value": acl})
					}
					raw, _ := json.Marshal(params)
					payload = fmt.Sprintf(`{"stagedUploadsCreate":{"stagedTargets":[{"url":%q,"resourceUrl":%q,"parameters":%s}],"userErrors":[]}}`, stagedPostURL, resource, raw)
				case podDraftCreateQuery:
					creates++
					if !strings.Contains(string(wire.Variables["input"]), resource) || !bytes.Equal(staged, file) {
						t.Fatal("create used different staged media")
					}
					original = bytes.Clone(staged)
					payload = `{"productSet":{"product":{"id":"gid://shopify/Product/15"},"userErrors":[]}}`
				case podDraftReadQuery:
					payload = `{"productByIdentifier":null}`
					if creates != 0 {
						payload = fmt.Sprintf(`{"productByIdentifier":{"id":"gid://shopify/Product/15","status":"DRAFT","metafield":{"namespace":"app--13","key":"pod_draft_source_id","type":"id","value":%q},"media":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"gid://shopify/MediaImage/16","status":"READY","mediaContentType":"IMAGE","originalSource":{"url":"https://%s/original.png","fileSize":%d}}]}}}`, key, draftOriginalHost, len(original))
					}
				default:
					t.Fatal("unrecognized wire request")
				}
				header := make(http.Header)
				header.Set("X-Shopify-API-Version", podDraftAPIVersion)
				return &http.Response{StatusCode: 200, Header: header, Body: io.NopCloser(strings.NewReader(`{"data":` + payload + `}`))}, nil
			})
			uploadsFake := podTestTransport(func(r *http.Request) (*http.Response, error) {
				uploads++
				if r.GetBody != nil || r.Header.Get("X-Shopify-Access-Token") != "" || r.URL.String() != stagedPostURL {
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
			originals := podTestTransport(func(r *http.Request) (*http.Response, error) {
				verifiedReads++
				if r.Method != "GET" || r.URL.Host != draftOriginalHost || r.Header.Get("X-Shopify-Access-Token") != "" || r.Header.Get("Authorization") != "" {
					t.Error("unexpected read")
					return nil, ErrInvalidRequest
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(original)), ContentLength: int64(len(original))}, nil
			})
			d := Draft{Title: "Offline POD", Currency: "USD", Variants: []DraftVariant{{SKU: "T-shirt", Price: "19.95"}}}
			p, err := NewPODOfflineTransport(ad, uploadsFake, originals, inst, "gid://shopify/MetafieldDefinition/14", "fake-only", d, int64(len(file)), fmt.Sprintf("%x", sha256.Sum256(file)))
			if err != nil {
				t.Fatal(err)
			}
			if r, err := p.Read(context.Background(), PODOpaqueID{value: key}, ""); err != nil || r.ProductID != "" {
				t.Fatal("null isn't not-observed")
			}
			err = p.Ticket(context.Background(), PODOpaqueID{value: key}, func() error { return nil })
			if acl != "private" {
				if err == nil || p.Bytes(context.Background(), file) == nil || uploads != 0 || creates != 0 {
					t.Fatal("nonprivate ticket reached an effect")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if err = p.Bytes(context.Background(), file); err != nil {
				t.Fatal(err)
			}
			ack, err := p.Create(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if r, err := p.Read(context.Background(), PODOpaqueID{value: key}, ""); err != nil || r.VerifiedImage.Size != 0 {
				t.Fatal("without ACK read is for observation only")
			}
			r, err := p.Read(context.Background(), PODOpaqueID{value: key}, ack)
			if err != nil || r.ProductID != ack || r.MediaID != "gid://shopify/MediaImage/16" || r.VerifiedImage.Hash != sha256.Sum256(file) {
				t.Fatalf("original cannot be confirmed: %v", err)
			}
			original[10] ^= 1
			if _, err = p.Read(context.Background(), PODOpaqueID{value: key}, ack); err == nil {
				t.Fatal("rewritten original didn't hold")
			}
			if tickets != 1 || uploads != 1 || creates != 1 || verifiedReads != 2 {
				t.Fatal("unexpected effect counts")
			}
		})
	}
}
