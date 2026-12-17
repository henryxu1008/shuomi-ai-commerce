//go:build podbrowserreadonly

package listingapp

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	admin "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

const podReadinessAudience = "shuomi-pod-readiness-offline-v1"

type readinessScope struct {
	Org    string `json:"org"`
	Actor  string `json:"actor"`
	Member string `json:"member"`
	Target string `json:"target"`
	Shop   string `json:"shop"`
}

type readinessResult struct {
	Identity     readinessScope `json:"identity"`
	Status       string         `json:"status"`
	Installation string         `json:"installation"`
	Credential   string         `json:"credential"`
}

type readOnlyCredentialEvidence struct {
	Scope   []string
	Expires time.Time
}
type testReadinessOwner struct {
	want       storecenter.ProductExecutionSubject
	binding    storecenter.ShopifyBinding
	validUntil time.Time
	scenario   string
	checked    bool
}

func (o *testReadinessOwner) AuthorizeProductExecution(_ context.Context, s storecenter.ProductExecutionSubject) (storecenter.ProductExecutionAuthorization, error) {
	if s != o.want || o.scenario == "role" || o.scenario == "revoked" || o.scenario == "mid_revoke" && o.checked {
		return storecenter.ProductExecutionAuthorization{}, storecenter.ErrNotFound
	}
	if !time.Now().Before(o.validUntil) || o.scenario == "expired" {
		return storecenter.ProductExecutionAuthorization{}, errOfflineAuthorityExpired
	}
	return storecenter.ProductExecutionAuthorization{Allowed: true, Access: storecenter.StoreMemberAccess{
		OrganizationID: s.OrganizationID, ActorID: s.ActorID, MemberID: s.MemberID,
	}}, nil
}
func (o *testReadinessOwner) ReadProductExecution(ctx context.Context, s storecenter.ProductExecutionSubject,
	storeID string, auth storecenter.ProductExecutionAuthorizer, _ time.Time) (storecenter.ProductExecutionMaterial, error) {
	if s != o.want || storeID != o.binding.StoreID {
		return storecenter.ProductExecutionMaterial{}, storecenter.ErrNotFound
	}
	grant, e := auth.AuthorizeProductExecution(ctx, s)
	if e != nil {
		return storecenter.ProductExecutionMaterial{}, e
	}
	if !grant.Allowed || grant.Access.CanWrite || grant.Access.OrganizationID != s.OrganizationID ||
		grant.Access.ActorID != s.ActorID || grant.Access.MemberID != s.MemberID {
		return storecenter.ProductExecutionMaterial{}, storecenter.ErrNotFound
	}
	b := o.binding
	if o.scenario == "missing" {
		return storecenter.ProductExecutionMaterial{Platform: storecenter.PlatformShopify, StoreVersion: 2}, nil
	}
	if o.scenario == "binding" {
		b.Generation++
	}
	return storecenter.ProductExecutionMaterial{Platform: storecenter.PlatformShopify, StoreVersion: 2, Shopify: &b}, nil
}

var errOfflineAuthorityExpired = errors.New("offline authority expired")

const readinessDefinition = "gid://shopify/MetafieldDefinition/14"
const readinessCredential = "synthetic-fixture-query-only"

type readinessPort struct {
	auth    storecenter.ProductExecutionAuthorizer
	reader  storecenter.ProductExecutionReader
	exact   storecenter.ShopifyBinding
	subject storecenter.ProductExecutionSubject
	grant   readOnlyCredentialEvidence
	shop    *admin.PODOfflineReadinessReader
}

func (p readinessPort) current(ctx context.Context) string {
	if p.subject.Purpose != storecenter.ProductPurposeListingTarget ||
		p.exact.OrganizationID != p.subject.OrganizationID || p.exact.Generation < 1 {
		return "BINDING_UNVERIFIED"
	}
	a, e := p.auth.AuthorizeProductExecution(ctx, p.subject)
	if errors.Is(e, errOfflineAuthorityExpired) {
		return "AUTHORITY_EXPIRED"
	}
	if e != nil || !a.Allowed || a.Access.CanWrite || a.Access.OrganizationID != p.subject.OrganizationID ||
		a.Access.ActorID != p.subject.ActorID || a.Access.MemberID != p.subject.MemberID {
		return "AUTHORITY_DENIED"
	}
	m, e := p.reader.ReadProductExecution(ctx, p.subject, p.exact.StoreID, p.auth, time.Now())
	if errors.Is(e, errOfflineAuthorityExpired) {
		return "AUTHORITY_EXPIRED"
	}
	if e != nil {
		return "AUTHORITY_DENIED"
	}
	if m.Shopify == nil {
		return "BINDING_MISSING"
	}
	if m.Platform != storecenter.PlatformShopify || m.StoreVersion != 2 || *m.Shopify != p.exact {
		return "BINDING_UNVERIFIED"
	}
	return ""
}
func (p readinessPort) check(ctx context.Context, id readinessScope) readinessResult {
	out := readinessResult{Identity: id, Installation: "NOT_CHECKED", Credential: "NOT_CHECKED"}
	if status := p.current(ctx); status != "" {
		out.Status = status
		return out
	}
	if len(p.grant.Scope) == 0 || p.grant.Expires.IsZero() {
		out.Status, out.Credential = "CREDENTIAL_UNVERIFIED", "UNVERIFIED"
		return out
	}
	if !time.Now().Before(p.grant.Expires) {
		out.Status, out.Credential = "CREDENTIAL_EXPIRED", "EXPIRED"
		return out
	}
	if !slices.Equal(p.grant.Scope, []string{"read_products"}) {
		out.Status, out.Credential = "CREDENTIAL_NOT_READ_ONLY", "NOT_READ_ONLY"
		return out
	}
	out.Credential = "SYNTHETIC_READ_ONLY"
	value := p.exact.ShopifyInstallation
	expected := admin.Installation{ShopID: value.ShopID, Domain: value.Domain, Currency: value.Currency, ID: value.InstallationID, AppID: value.AppID}
	status, readOnly := p.shop.Inspect(ctx, expected, readinessDefinition, readinessCredential, func() bool { return p.current(ctx) == "" })
	if changed := p.current(ctx); changed != "" {
		return readinessResult{Identity: id, Status: changed, Installation: "NOT_CHECKED", Credential: "NOT_CHECKED"}
	}
	out.Status = string(status)
	switch {
	case readOnly:
		out.Installation = "READ_ONLY"
	case status == admin.OfflineInstallScopes:
		out.Installation = "NOT_READ_ONLY"
	default:
		out.Installation = "UNVERIFIED"
	}
	return out
}

type readinessRoundTripper func(*http.Request) (*http.Response, error)

func (f readinessRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func readinessHash(s []byte) string                                               { return fmt.Sprintf("%x", sha256.Sum256(s)) }
func readinessMAC(secret string, args ...string) string {
	m := hmac.New(sha256.New, []byte(secret))
	_, _ = m.Write([]byte(strings.Join(args, "\n")))
	return hex.EncodeToString(m.Sum(nil))
}

func TestPODReadinessFixtureServer(t *testing.T) {
	addr, key, scopePath, stopPath := os.Getenv("POD_PREVIEW_GO_ADDR"), os.Getenv("POD_PREVIEW_BROKER_KEY"), os.Getenv("POD_PREVIEW_IDENTITY_FILE"), os.Getenv("POD_PREVIEW_STOP_FILE")
	if addr == "" {
		t.Skip("dedicated loopback fixture only")
	}
	host, port, e := net.SplitHostPort(addr)
	if e != nil || host != "127.0.0.1" || port == "0" || len(key) != 64 || scopePath == "" || stopPath == "" {
		t.Fatal("missing loopback fixture configuration")
	}
	scenario := os.Getenv("POD_READINESS_SCENARIO")
	id := readinessScope{"qa-org-fixture", "qa-actor-fixture", "qa-member-fixture", uuid.NewString(), uuid.NewString()}
	scope, _ := json.Marshal(id)
	model := storecenter.ShopifyBinding{OrganizationID: id.Org, StoreID: id.Target, ShopKey: id.Shop, Generation: 7, ShopifyInstallation: storecenter.ShopifyInstallation{
		ShopID: "gid://shopify/Shop/11", AppID: "gid://shopify/App/13", InstallationID: "gid://shopify/AppInstallation/12", Domain: "qa-fixture.myshopify.com", Currency: "USD",
	}}
	user := storecenter.ProductExecutionSubject{OrganizationID: id.Org, ActorID: id.Actor, MemberID: id.Member, Purpose: storecenter.ProductPurposeListingTarget}
	owner := &testReadinessOwner{want: user, binding: model, scenario: scenario, validUntil: time.Now().Add(6 * time.Minute)}
	grant := readOnlyCredentialEvidence{Scope: []string{"read_products"}, Expires: time.Now().Add(6 * time.Minute)}
	switch scenario {
	case "credential_write":
		grant.Scope = []string{"read_products", "write_products"}
	case "credential_unknown":
		grant = readOnlyCredentialEvidence{}
	case "credential_expired":
		grant.Expires = time.Now().Add(-time.Minute)
	}
	identityN, definitionN := 0, 0
	rt := readinessRoundTripper(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != "https://qa-fixture.myshopify.com/admin/api/2026-10/graphql.json" || r.Method != "POST" ||
			r.Header.Get("X-Shopify-Access-Token") != readinessCredential {
			return nil, errors.New("fixture destination or credential rejected")
		}
		var in struct {
			Query     string `json:"query"`
			Variables any    `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			return nil, err
		}
		var payload string
		switch {
		case strings.HasPrefix(in.Query, "query ConfirmInstallation {"):
			identityN++
			owner.checked = true
			payload = `{"shop":{"id":"gid://shopify/Shop/11","myshopifyDomain":"qa-fixture.myshopify.com","currencyCode":"USD","plan":{"partnerDevelopment":true}},"currentAppInstallation":{"id":"gid://shopify/AppInstallation/12","app":{"id":"gid://shopify/App/13"},"accessScopes":[{"handle":"read_products"}]}}`
			switch scenario {
			case "shop":
				payload = strings.ReplaceAll(payload, "Shop/11", "Shop/99")
			case "installation":
				payload = strings.ReplaceAll(payload, "AppInstallation/12", "AppInstallation/99")
			case "app":
				payload = strings.ReplaceAll(payload, "App/13", "App/99")
			case "scope_write":
				payload = strings.ReplaceAll(payload, `{"handle":"read_products"}`, `{"handle":"read_products"},{"handle":"write_products"}`)
			case "scope_unknown":
				payload = strings.ReplaceAll(payload, `[{"handle":"read_products"}]`, `[]`)
			}
		case strings.HasPrefix(in.Query, "query ReadPODDraftDefinition("):
			definitionN++
			vars, _ := json.Marshal(in.Variables)
			if string(vars) != `{"identifier":{"key":"pod_draft_source_id","namespace":"app--13","ownerType":"PRODUCT"}}` {
				return nil, errors.New("unknown definition request")
			}
			payload = `{"metafieldDefinition":{"id":"gid://shopify/MetafieldDefinition/14","namespace":"app--13","key":"pod_draft_source_id","ownerType":"PRODUCT","type":{"name":"id"},"capabilities":{"uniqueValues":{"enabled":true}},"access":{"admin":"MERCHANT_READ","storefront":"NONE","customerAccount":"NONE"}}}`
			switch scenario {
			case "legacy":
				payload = strings.ReplaceAll(payload, `"name":"id"`, `"name":"single_line_text_field"`)
			case "owner":
				payload = strings.ReplaceAll(payload, "app--13", "app--89")
			case "public":
				payload = strings.ReplaceAll(payload, "MERCHANT_READ", "MERCHANT_READ_WRITE")
			case "undefined":
				payload = `{"metafieldDefinition":null}`
			}
		default:
			return nil, errors.New("no other query permitted in readiness fixture")
		}
		h := make(http.Header)
		h.Set("X-Shopify-API-Version", "2026-10")
		if scenario == "version" {
			h.Set("X-Shopify-API-Version", "2026-07")
		}
		return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(strings.NewReader(`{"data":` + payload + `}`))}, nil
	})
	p := readinessPort{auth: owner, reader: owner, exact: model, subject: user, grant: grant, shop: admin.NewPODOfflineReadinessReader(rt)}
	listener, e := net.Listen("tcp4", addr)
	if e != nil {
		t.Fatal(e)
	}
	defer listener.Close()
	if e = os.WriteFile(scopePath, scope, 0600); e != nil {
		t.Fatal(e)
	}
	defer os.Remove(scopePath)
	var lock sync.Mutex
	seen := map[string]int64{}
	server := &http.Server{ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 18 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		peer, _, _ := net.SplitHostPort(r.RemoteAddr)
		if peer != "127.0.0.1" || r.Host != addr || r.Method != "GET" || r.URL.RequestURI() != "/shopify-readiness" ||
			r.ContentLength != 0 || len(r.TransferEncoding) != 0 || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			http.NotFound(w, r)
			return
		}
		by := r.Header.Get("X-POD-Session")
		sent := r.Header.Get("X-POD-Time")
		nonce := r.Header.Get("X-POD-Nonce")
		stamp, se := strconv.ParseInt(sent, 10, 64)
		n, ne := uuid.Parse(nonce)
		sid, ie := uuid.Parse(by)
		now := time.Now().Unix()
		if se != nil || ne != nil || ie != nil || n.String() != nonce || sid.String() != by || n == uuid.Nil || sid == uuid.Nil || stamp < now-15 || stamp > now+3 ||
			r.Header.Get("X-POD-Audience") != podReadinessAudience ||
			!hmac.Equal([]byte(r.Header.Get("X-POD-Signature")), []byte(readinessMAC(key, podReadinessAudience, "GET", "/shopify-readiness", sent, nonce, by, readinessHash(scope)))) {
			http.NotFound(w, r)
			return
		}
		lock.Lock()
		defer lock.Unlock()
		for k, expiry := range seen {
			if expiry < now {
				delete(seen, k)
			}
		}
		pair := by + "/" + nonce
		if seen[pair] != 0 || len(seen) >= 128 {
			http.NotFound(w, r)
			return
		}
		seen[pair] = now + 20
		raw, _ := json.Marshal(p.check(r.Context(), id))
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-POD-Response-Signature", readinessMAC(key, "response", podReadinessAudience, nonce, by, readinessHash(raw)))
		_, _ = w.Write(raw)
	})}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	timer := time.NewTimer(6 * time.Minute)
	defer timer.Stop()
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case e := <-done:
			if !errors.Is(e, http.ErrServerClosed) {
				t.Fatal(e)
			}
			return
		case <-tick.C:
			if _, e := os.Stat(stopPath); e == nil {
				_ = server.Shutdown(context.Background())
				t.Logf("readonly provider queries: installation=%d definition=%d", identityN, definitionN)
				return
			}
		case <-timer.C:
			_ = server.Shutdown(context.Background())
			t.Fatal("fixture stop deadline")
		}
	}
}
