package httpapi

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	listinghttp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing/httpapi"
	storeapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/storecenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authruntime/zitadel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const (
	firstDraftDomain  = "first-draft-fixture.myshopify.com"
	firstDraftApp     = "gid://shopify/App/812"
	firstDraftProduct = "gid://shopify/Product/55"
)

type firstShopifyDraftFixture struct {
	access             *storeapp.OfficialProductAccess
	execution          listingapp.OfficialShopifyExecutionStore
	binding            storecenter.ProductMerchantBinding
	provider           *firstShopifyDraftTransport
	scope              collection.Scope
	operationAuthority listingapp.OperationExecutionAuthorization
}

type firstDraftAuthority struct{ scope collection.Scope }

func (a firstDraftAuthority) AuthorizeStoreMember(_ context.Context, org string) (storecenter.StoreMemberAccess, error) {
	if org != a.scope.OrganizationID {
		return storecenter.StoreMemberAccess{}, storecenter.ErrNotFound
	}
	return storecenter.StoreMemberAccess{OrganizationID: org, ActorID: a.scope.ActorID, MemberID: a.scope.MemberID, CanWrite: true, Administrator: true}, nil
}

func (a firstDraftAuthority) AuthorizeProductExecution(ctx context.Context, subject storecenter.ProductExecutionSubject) (storecenter.ProductExecutionAuthorization, error) {
	access, err := a.AuthorizeStoreMember(ctx, subject.OrganizationID)
	return storecenter.ProductExecutionAuthorization{
		Access: access, Allowed: err == nil && subject.ActorID == access.ActorID && subject.MemberID == access.MemberID,
	}, err
}

func newFirstShopifyDraftFixture(t *testing.T, ctx context.Context, db *gorm.DB, scope collection.Scope) *firstShopifyDraftFixture {
	t.Helper()
	pool, err := db.DB()
	require.NoError(t, err)
	tx, err := pool.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer tx.Rollback()
	require.NoError(t, storecenter.InstallCurrentSchemaTx(ctx, tx))
	require.NoError(t, storecenter.InstallShopifySchemaTx(ctx, tx))
	require.NoError(t, storecenter.InstallShopifyLifecycleSchemaTx(ctx, tx))
	require.NoError(t, tx.Commit())

	authority := firstDraftAuthority{scope}
	repo, err := storecenter.NewMemberScopedStoreRepository(db, authority)
	require.NoError(t, err)
	repo = repo.WithShopifyLifecycle(true)
	provider := &firstShopifyDraftTransport{}
	client := &http.Client{Transport: provider}
	const secret = "synthetic-shopify-secret"
	oauth, err := wire.NewOAuthClient(client, "fixture-client", secret, "https://workbench.example/api/shopify/callback")
	require.NoError(t, err)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	issuer, err := wire.NewAppTokenIssuer(client, "fixture-client", "fixture-signing-key", key)
	require.NoError(t, err)
	protection, err := wire.NewPairingProtection("fixture-pairing-key", []byte(strings.Repeat("k", 32)))
	require.NoError(t, err)
	apps, err := storeapp.WithShopifyApplication(nil, storeapp.ShopifyApplication{
		AppID: firstDraftApp, InstallURL: "https://apps.shopify.com/fixture",
		OAuth: oauth, Issuer: issuer, Admin: wire.NewDevelopmentAdminClient(client), Protection: protection,
		StartedInstallation: true, LifecycleNotifications: true,
	})
	require.NoError(t, err)
	connections, err := apps.ShopifyConnections(repo)
	require.NoError(t, err)
	now := time.Now().UTC().Truncate(time.Microsecond)
	store, err := storecenter.NewStore(storecenter.CreateStoreInput{
		ID: uuid.NewString(), OrganizationID: scope.OrganizationID, ActorSubject: scope.ActorID,
		Name: "Isolated Shopify", Platform: "shopify", Region: "US", CreateIdempotencyKey: uuid.NewString(), OccurredAt: now,
	})
	require.NoError(t, err)
	store, _, err = repo.CreateOrReplay(ctx, scope.OrganizationID, store)
	require.NoError(t, err)
	browser, state := strings.Repeat("b", 43), strings.Repeat("s", 43)
	signed := func(params url.Values) string {
		params.Set("shop", firstDraftDomain)
		params.Set("timestamp", strconv.FormatInt(time.Now().Unix(), 10))
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(params.Encode()))
		params.Set("hmac", hex.EncodeToString(mac.Sum(nil)))
		return params.Encode()
	}
	command := storecenter.OfficialConnectionCommand{
		OrganizationID: scope.OrganizationID, StoreID: store.ID(), AttemptID: uuid.NewString(), ExpectedStoreVersion: store.Version(),
	}
	_, err = connections.BeginStartedInstallation(ctx, command.AttemptID, browser, state, signed(url.Values{}))
	require.NoError(t, err)
	_, err = connections.StageStartedInstallation(ctx, command.AttemptID, browser, state, signed(url.Values{"state": {state}, "code": {"fixture-code"}}))
	require.NoError(t, err)
	paired, err := connections.ConfirmStartedInstallation(ctx, command, browser)
	require.NoError(t, err)
	store, err = repo.Get(ctx, scope.OrganizationID, store.ID())
	require.NoError(t, err)
	require.Equal(t, storecenter.ServiceStatusPendingActivation, store.ServiceStatus())
	require.Nil(t, store.ServiceExpiresAt())
	permissions, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	iam := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"pagination":{"totalResult":"1"},"authorizations":[{"id":%q,"project":{"id":"project"},"organization":{"id":%q},"user":{"id":%q},"state":"STATE_ACTIVE","roles":[{"key":"listingkit_admin"}]}]}`,
			scope.MemberID, scope.OrganizationID, scope.ActorID)
	}))
	t.Cleanup(iam.Close)
	productAuthority := listingapp.OrganizationExecutionAuthorizer{Client: zitadel.NewAuthorizationClient(iam.URL, iam.Client()),
		ServiceToken: func(context.Context) (string, error) { return "isolated-shopify-iam", nil }, ProjectID: "project", Permissions: permissions}
	access, err := storeapp.NewOfficialProductAccess(repo, productAuthority, apps)
	require.NoError(t, err)
	execution := listingapp.OfficialShopifyExecutionStore{Access: access}
	_, err = execution.Binding(ctx, scope, store.ID(), storecenter.ProductPurposePublish)
	require.ErrorIs(t, err, storeapp.ErrProductAccessChanged, "ordinary paid operations still need an active service period")
	writes, _, _ := provider.outcome()
	require.Zero(t, writes)
	binding, err := execution.ShopifyTargetBinding(ctx, scope, store.ID())
	require.NoError(t, err)
	require.True(t, binding.ServiceExpiresAt.IsZero())
	require.Equal(t, paired.ShopKey, binding.Shopify.ShopKey)
	for _, purpose := range []string{storecenter.ProductPurposeRules, storecenter.ProductPurposeStatus, storecenter.ProductPurposeShopifyChannel} {
		_, err = execution.Binding(ctx, scope, store.ID(), purpose)
		require.ErrorIs(t, err, storeapp.ErrProductAccessChanged)
	}
	changed := db.Exec(`UPDATE workbench_stores SET service_status='expired', service_started_at=?, service_expires_at=? WHERE id=? AND organization_id=?`,
		now.Add(-48*time.Hour), now.Add(-24*time.Hour), store.ID(), scope.OrganizationID)
	require.NoError(t, changed.Error)
	require.EqualValues(t, 1, changed.RowsAffected)
	expired, err := execution.ShopifyTargetBinding(ctx, scope, store.ID())
	require.NoError(t, err)
	require.Equal(t, now.Add(-24*time.Hour), expired.ServiceExpiresAt)
	for _, status := range []string{"suspended", "pending_activation"} {
		require.NoError(t, db.Exec(`UPDATE workbench_stores SET service_status=?, service_started_at=NULL, service_expires_at=NULL WHERE id=? AND organization_id=?`,
			status, store.ID(), scope.OrganizationID).Error)
		if status == "suspended" {
			_, err = execution.Binding(ctx, scope, store.ID(), storecenter.ProductPurposeShopifyDraftWrite)
			require.ErrorIs(t, err, storeapp.ErrProductAccessChanged)
		}
	}
	foreign := scope
	foreign.OrganizationID = "A"
	_, err = execution.ShopifyTargetBinding(ctx, foreign, store.ID())
	require.ErrorIs(t, err, storeapp.ErrProductAccessChanged)
	_, err = execution.ShopifyTargetBinding(ctx, scope, uuid.NewString())
	require.ErrorIs(t, err, storeapp.ErrProductAccessChanged)
	return &firstShopifyDraftFixture{access: access, execution: execution, binding: binding, provider: provider, scope: scope,
		operationAuthority: listingapp.OperationExecutionAuthorization{OrganizationExecutionAuthorizer: productAuthority, Stores: repo}}
}

type firstShopifyDraftTransport struct {
	mu              sync.Mutex
	writes, lookups int
	source          string
	input           firstShopifyDraftInput
}

type firstShopifyDraftInput struct {
	Title, Status string
	Metafields    []struct{ Value string }
	Variants      []struct{ SKU, Price string }
}

func (f *firstShopifyDraftTransport) outcome() (int, int, firstShopifyDraftInput) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.writes, f.lookups, f.input
}

func (f *firstShopifyDraftTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Scheme != "https" || r.URL.Host != firstDraftDomain {
		return nil, errors.New("unexpected synthetic Shopify host")
	}
	reply := func(body string) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	}
	switch r.URL.Path {
	case "/admin/oauth/access_token":
		if err := r.ParseForm(); err != nil {
			return nil, err
		}
		switch {
		case r.Form.Get("code") == "fixture-code":
			return reply(`{"access_token":"owner-token","expires_in":3600,"scope":"write_products","associated_user_scope":"write_products","associated_user":{"account_owner":true}}`)
		case r.Form.Get("grant_type") == "client_credentials" && r.Form.Get("client_assertion") != "":
			return reply(`{"access_token":"app-token","scope":"write_products","expires_in":3600}`)
		}
	case "/admin/api/2026-10/graphql.json":
		var body struct {
			Query     string
			Variables struct {
				Input      json.RawMessage
				ID         string
				Identifier struct{ CustomID struct{ Value string } }
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			return nil, err
		}
		token := r.Header.Get("X-Shopify-Access-Token")
		if strings.Contains(body.Query, "currentAppInstallation") && (token == "owner-token" || token == "app-token") {
			return reply(`{"data":{"shop":{"id":"gid://shopify/Shop/19","myshopifyDomain":"` + firstDraftDomain + `","currencyCode":"USD","plan":{"partnerDevelopment":true}},"currentAppInstallation":{"id":"gid://shopify/AppInstallation/27","app":{"id":"` + firstDraftApp + `"},"accessScopes":[{"handle":"write_products"}]}}}`)
		}
		if token != "app-token" {
			return nil, errors.New("unexpected synthetic Shopify token")
		}
		switch {
		case strings.Contains(body.Query, "metafieldDefinition"):
			return reply(`{"data":{"metafieldDefinition":{"type":{"name":"single_line_text_field"},"capabilities":{"uniqueValues":{"enabled":true}},"access":{"storefront":"NONE"}}}}`)
		case strings.Contains(body.Query, "productSet"):
			f.writes++
			if err := json.Unmarshal(body.Variables.Input, &f.input); err != nil {
				return nil, err
			}
			if f.writes != 1 || f.input.Status != "DRAFT" || len(f.input.Metafields) != 1 {
				return nil, errors.New("expected one DRAFT mutation with a source key")
			}
			f.source = f.input.Metafields[0].Value
			return nil, io.ErrUnexpectedEOF // Shopify has accepted the draft, but its reply was lost.
		case strings.Contains(body.Query, "productByIdentifier"):
			f.lookups++
			if f.source == "" || body.Variables.Identifier.CustomID.Value != f.source {
				return nil, errors.New("readback did not use the original Shopify source key")
			}
			return reply(fmt.Sprintf(`{"data":{"productByIdentifier":{"id":%q,"status":"DRAFT","metafield":{"value":%q},"media":{"pageInfo":{"hasNextPage":false},"nodes":[]}}}}`, firstDraftProduct, f.source))
		case strings.Contains(body.Query, "ReadKnownShopifyProduct"):
			if f.source == "" || body.Variables.ID != firstDraftProduct {
				return nil, errors.New("wrong product for retained draft status")
			}
			return reply(fmt.Sprintf(`{"data":{"product":{"id":%q,"status":"DRAFT","media":{"pageInfo":{"hasNextPage":false},"nodes":[]}}}}`, firstDraftProduct))
		}
	}
	return nil, fmt.Errorf("unexpected synthetic Shopify request: %s", r.URL.Path)
}

type firstDraftUsageSnapshot struct {
	Resources                                           string
	Operations, Events, Reservations, ServiceOperations int
}

func firstDraftUsage(t *testing.T, db *gorm.DB, org string) firstDraftUsageSnapshot {
	t.Helper()
	var snapshot firstDraftUsageSnapshot
	require.NoError(t, db.Raw(`SELECT
		(SELECT COALESCE(jsonb_agg(to_jsonb(b) ORDER BY b.resource_type)::text,'[]')
			FROM saas_organization_resource_buckets b WHERE organization_id=?) AS resources,
		(SELECT count(*) FROM saas_organization_resource_operations WHERE organization_id=?) AS operations,
		(SELECT count(*) FROM saas_organization_resource_events WHERE organization_id=?) AS events,
		(SELECT count(*) FROM saas_organization_resource_reservations WHERE organization_id=?) AS reservations,
		(SELECT count(*) FROM workbench_store_service_operations WHERE organization_id=?) AS service_operations`,
		org, org, org, org, org).Scan(&snapshot).Error)
	return snapshot
}

func (f *titleToShopifyFixture) firstDraftUsageBeforeListing(t *testing.T) firstDraftUsageSnapshot {
	t.Helper()
	org := f.shop.firstDraft.scope.OrganizationID
	require.NoError(t, f.ownerDB.Exec(`INSERT INTO saas_organization_resource_buckets
		(organization_id,resource_type,quantity_unit,available,allocated,reserved,consumed,created_at,updated_at)
		VALUES (?,'store_renewal_period','',1,0,0,0,now(),now())`, org).Error)
	before := firstDraftUsage(t, f.ownerDB, org)
	require.Contains(t, before.Resources, "ai_point")
	require.Contains(t, before.Resources, "store_renewal_period")
	require.Zero(t, before.ServiceOperations)
	return before
}

func (f *titleToShopifyFixture) checkFirstShopifyDraft(t *testing.T, server *httptest.Server, plan preparation.UploadPlanInput, rules record.TargetInput, title string, skus, prices []string, before firstDraftUsageSnapshot) {
	t.Helper()
	fixture := f.shop.firstDraft
	err := fixture.operationAuthority.AuthorizeOperationExecution(f.ctx, preparation.Operation{
		Owner: fixture.scope, Input: preparation.OperationInput{
			PreparationID: plan.PreparationID, ExpectedRevision: plan.ExpectedRevision, Action: preparation.OperationUpload,
			StoreID: plan.StoreID, SourceIDs: plan.SourceIDs,
		},
	})
	require.ErrorIs(t, err, collection.ErrForbidden, "a bare upload operation is not a confirmed single-item Shopify plan")
	var created preparation.UploadPlanReceipt
	plansPath := listinghttp.ListingBasePath + "/upload-plans"
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, server, http.MethodPost, plansPath, uuid.NewString(), plan, http.StatusOK), &created))
	planID := created.Plan.ID
	require.NotEmpty(t, planID)
	advance := preparation.UploadPlanContinueInput{ExpectedRevision: 1, SourceIDs: plan.SourceIDs}
	var preview struct{ Hash string }
	previewPath := plansPath + "/" + planID + "/preview"
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, server, http.MethodPost, previewPath, "", advance, http.StatusOK), &preview))
	require.NotEmpty(t, preview.Hash)
	writes, _, _ := fixture.provider.outcome()
	require.Zero(t, writes)
	advance.PreviewHash = preview.Hash
	key := uuid.NewString()
	body, err := json.Marshal(advance)
	require.NoError(t, err)
	type confirmation struct {
		status int
		body   []byte
		err    error
	}
	confirmed := make(chan confirmation, 2)
	for range 2 {
		go func() {
			status, response, err := acquisitionHTTPRequest(server, http.MethodPost, plansPath+"/"+planID+"/continue",
				fixture.scope.ActorID, fixture.scope.OrganizationID, key, string(body))
			confirmed <- confirmation{status, response, err}
		}()
	}
	for range 2 {
		result := <-confirmed
		require.NoError(t, result.err)
		require.Equal(t, http.StatusOK, result.status, string(result.body))
	}
	var original preparation.UploadPlanAdvanceReceipt
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, server, http.MethodGet, plansPath+"/"+planID+"/commands/"+key, "", nil, http.StatusOK), &original))
	require.Len(t, original.OperationIDs, 1)
	processed, err := f.worker.Process(f.ctx, listingapp.OperationExecution{
		OrganizationID: fixture.scope.OrganizationID, OperationID: original.OperationIDs[0],
	}, plan.SourceIDs[0])
	require.NoError(t, err)
	require.Equal(t, preparation.ItemUnknown, processed.Status, processed.Note)

	var after, refreshed listingapp.PublicationView
	statusPath := listinghttp.ListingBasePath + "/sources/" + plan.SourceIDs[0] + "/publications/" + plan.StoreID + "/status"
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, server, http.MethodGet, statusPath, "", nil, http.StatusOK), &after))
	require.NotNil(t, after.Shopify)
	require.Equal(t, firstDraftProduct, after.Shopify.ID)
	require.Equal(t, "DRAFT", after.Shopify.Status)
	require.Equal(t, "https://"+firstDraftDomain+"/admin/products/55", after.ShopifyAdminURL)
	require.NotEmpty(t, after.ReceiptID)
	require.Equal(t, processed.ResultReference, after.ShopifyAttemptID)
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, server, http.MethodGet, statusPath+"/"+after.ReceiptID, "", nil, http.StatusOK), &refreshed))
	require.Equal(t, after.Shopify, refreshed.Shopify)
	require.Equal(t, after.ReceiptID, refreshed.ReceiptID)
	require.Equal(t, after.RecordID, refreshed.RecordID)
	require.Equal(t, after.StoreID, refreshed.StoreID)
	require.Equal(t, after.ShopifyAdminURL, refreshed.ShopifyAdminURL)
	require.Zero(t, f.shop.activates)
	require.Zero(t, f.shop.publishes)
	writes, lookups, sent := fixture.provider.outcome()
	require.Equal(t, 1, writes)
	require.Equal(t, 1, lookups)
	require.Equal(t, title, sent.Title)
	require.Len(t, sent.Variants, len(skus))
	for i, variant := range sent.Variants {
		require.Equal(t, skus[i], variant.SKU)
		require.Equal(t, prices[i], variant.Price)
	}
	require.Equal(t, before, firstDraftUsage(t, f.ownerDB, fixture.scope.OrganizationID))

	var service struct {
		ServiceStatus                      string
		ServiceStartedAt, ServiceExpiresAt *time.Time
	}
	require.NoError(t, f.ownerDB.Raw(`SELECT service_status,service_started_at,service_expires_at
		FROM workbench_stores WHERE organization_id=? AND id=?`, fixture.scope.OrganizationID, plan.StoreID).Scan(&service).Error)
	require.Equal(t, string(storecenter.ServiceStatusPendingActivation), service.ServiceStatus)
	require.Nil(t, service.ServiceStartedAt)
	require.Nil(t, service.ServiceExpiresAt)

	// A changed Store version cannot turn the original result into a new send.
	changed := f.ownerDB.Exec(`UPDATE workbench_stores SET service_status='active',service_started_at=now(),
		service_expires_at=now()+interval '30 days',version=version+1 WHERE organization_id=? AND id=?`,
		fixture.scope.OrganizationID, plan.StoreID)
	require.NoError(t, changed.Error)
	require.EqualValues(t, 1, changed.RowsAffected)
	var afterServiceChange listingapp.PublicationView
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, server, http.MethodGet, statusPath+"/"+after.ReceiptID, "", nil, http.StatusOK), &afterServiceChange))
	require.Equal(t, after.Shopify, afterServiceChange.Shopify)
	require.Equal(t, after.ReceiptID, afterServiceChange.ReceiptID)
	currentBinding, err := fixture.execution.ShopifyTargetBinding(f.ctx, fixture.scope, plan.StoreID)
	require.NoError(t, err)
	require.Equal(t, fixture.binding.StoreVersion+1, currentBinding.StoreVersion)

	revoked := f.ownerDB.Exec(`UPDATE workbench_store_shopify_authorizations SET revoked_at=now() WHERE organization_id=? AND shop_key=? AND generation=?`,
		fixture.scope.OrganizationID, fixture.binding.Shopify.ShopKey, fixture.binding.ConnectionRevision)
	require.NoError(t, revoked.Error)
	require.EqualValues(t, 1, revoked.RowsAffected)
	_, err = fixture.execution.VerifyDraftWrite(f.ctx, fixture.scope, currentBinding)
	require.ErrorIs(t, err, storeapp.ErrProductAccessChanged)
	rulesBody, err := json.Marshal(rules)
	require.NoError(t, err)
	status, denied, err := acquisitionHTTPRequest(server, http.MethodPost, listinghttp.ListingBasePath+"/target-rules",
		fixture.scope.ActorID, fixture.scope.OrganizationID, "", string(rulesBody))
	require.NoError(t, err)
	require.GreaterOrEqual(t, status, http.StatusBadRequest, string(denied))
	require.Less(t, status, http.StatusInternalServerError, string(denied))
	writes, _, _ = fixture.provider.outcome()
	require.Equal(t, 1, writes)
	require.Equal(t, before, firstDraftUsage(t, f.ownerDB, fixture.scope.OrganizationID))
}
