package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	zitadelruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/authruntime/zitadel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	reviewproposal "github.com/henryxu1008/shuomi-ai-commerce/internal/product/review/proposal"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestProductReviewHTTPCommittedResponseLost(t *testing.T) {
	f := newTitleFixture(t)
	normal := f.server(t)
	v := titleDecision(t, normal, titleCreate(t, f, "create"), "accept", "admin", "", 200)
	// Actual TCP close after the real handler commits but before response bytes.
	lost := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		response := httptest.NewRecorder()
		normal.Config.Handler.ServeHTTP(response, r)
		if response.Code != 200 {
			w.WriteHeader(response.Code)
			_, _ = w.Write(response.Body.Bytes())
			return
		}
		conn, _, e := w.(http.Hijacker).Hijack()
		if e == nil {
			_ = conn.Close()
		}
	}))
	defer lost.Close()
	_, _, err := titleRequest(lost, "POST", titleBasePath+"/"+v.ID+"/apply", "admin", "B", "lost", `{"expected_revision":2}`)
	require.Error(t, err)
	recovered := titleApply(t, f.server(t), v, "lost", 200)
	require.Equal(t, uint64(2), recovered.Receipt.ProductVersion)
	current, e := f.reader.GetCurrentSnapshot(context.Background(), f.base.Identity)
	require.NoError(t, e)
	require.Equal(t, uint64(2), current.Version)
}

func TestProductReviewHTTPReceiptNeverMakesFirstDecisionOrPublishes(t *testing.T) {
	f := newTitleFixture(t)
	s := f.server(t)
	v := titleCreate(t, f, "create")
	path := titleBasePath + "/" + v.ID
	const accept = `{"action":"accept","expected_revision":1}`
	const apply = `{"expected_revision":2}`
	check := func(action, key, body string, found bool) {
		t.Helper()
		code, raw, err := titleRequest(s, "POST", path+action+"/receipt", "admin", "B", key, body)
		require.NoError(t, err)
		require.Equal(t, 200, code, string(raw))
		require.JSONEq(t, fmt.Sprintf(`{"proposal_id":%q,"found":%t}`, v.ID, found), string(raw))
	}
	check("/decisions", "accept", accept, false)
	check("/decisions", "accept", accept, false)
	require.Equal(t, "pending", titleCall(t, s, "GET", path, "admin", "B", "", "", 200).State)
	titleCall(t, s, "POST", path+"/decisions/receipt", "operator", "B", "accept", accept, 403)
	v = titleCall(t, s, "POST", path+"/decisions", "admin", "B", "accept", accept, 200)
	check("/decisions", "accept", accept, true)
	check("/decisions", "another", accept, false)
	titleCall(t, s, "POST", path+"/decisions/receipt", "admin", "B", "accept", `{"action":"reject","expected_revision":1}`, 409)
	check("/apply", "publish", apply, false)
	current, err := f.reader.GetCurrentSnapshot(context.Background(), f.base.Identity)
	require.NoError(t, err)
	require.Equal(t, uint64(1), current.Version)
	require.Equal(t, "accepted", titleCall(t, s, "GET", path, "admin", "B", "", "", 200).State)
	titleApply(t, s, v, "publish", 200)
	check("/apply", "publish", apply, true)
	check("/decisions", "accept", accept, true)
	current, err = f.reader.GetCurrentSnapshot(context.Background(), f.base.Identity)
	require.NoError(t, err)
	require.Equal(t, uint64(2), current.Version)
}

func TestProductReviewHTTPBodyDeadline(t *testing.T) {
	f := newTitleFixture(t)
	server := f.server(t)
	v := titleCreate(t, f, "body-deadline-seed")
	// Compare the same public projection before and after the partial request.
	before := titleCall(t, server, "GET", titleBasePath+"/"+v.ID, "operator", "B", "", "", 200)
	conn, e := net.Dial("tcp", server.Listener.Addr().String())
	require.NoError(t, e)
	defer conn.Close()
	require.NoError(t, conn.SetDeadline(time.Now().Add(review.Timeout+4*time.Second)))
	_, e = fmt.Fprintf(conn, "POST %s/%s/decisions HTTP/1.1\r\nHost: localhost\r\nAuthorization: Bearer operator\r\nX-Requested-Organization-ID: B\r\nIdempotency-Key: slow\r\nContent-Length: 100\r\n\r\n{", titleBasePath, v.ID)
	require.NoError(t, e)
	response, e := http.ReadResponse(bufio.NewReader(conn), nil)
	require.NoError(t, e)
	defer response.Body.Close()
	require.Equal(t, 504, response.StatusCode)
	stored := titleCall(t, server, "GET", titleBasePath+"/"+v.ID, "operator", "B", "", "", 200)
	require.Equal(t, before, stored, "a body deadline must not mutate the candidate")
	var operations int64
	require.NoError(t, f.db.Table("product_title_operations").Where("operation_key = ?", "slow").Count(&operations).Error)
	require.Zero(t, operations)
}
func TestProductReviewPostgresCanceledLock(t *testing.T) {
	f := newTitleFixture(t)
	s := f.server(t)
	v := titleDecision(t, s, titleCreate(t, f, "create"), "accept", "admin", "", 200)
	lock := f.db.Begin()
	require.NoError(t, lock.Error)
	defer lock.Rollback()
	require.NoError(t, lock.Exec("SELECT 1 FROM product_title_proposals WHERE org = 'B' AND id = ? FOR UPDATE", v.ID).Error)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, "POST", s.URL+titleBasePath+"/"+v.ID+"/apply", strings.NewReader(`{"expected_revision":2}`))
	require.NoError(t, e)
	req.Header.Set("Authorization", "Bearer admin")
	req.Header.Set("X-Requested-Organization-ID", "B")
	req.Header.Set("Idempotency-Key", "canceled")
	_, e = s.Client().Do(req)
	require.Error(t, e)
	require.NoError(t, lock.Rollback().Error)
	result := titleApply(t, s, v, "canceled", 200)
	require.Equal(t, uint64(2), result.Receipt.ProductVersion)
	current, e := f.reader.GetCurrentSnapshot(context.Background(), f.base.Identity)
	require.NoError(t, e)
	require.Equal(t, uint64(2), current.Version)
}

type titleGrants struct {
	orgByActor      map[string]string
	acquisitionOnly atomic.Bool
	chatOnly        atomic.Bool
	revoked         atomic.Bool
	failed          atomic.Bool
	failAt          atomic.Int32
	failOnceAt      atomic.Int32
	timeoutOnceAt   atomic.Int32
	live            atomic.Int32
	cached          atomic.Int32
	revokeAt        atomic.Int32
	blockAt         atomic.Int32
	blocked         chan struct{}
	release         chan struct{}
	blockOnce       sync.Once
}

type providerResult struct {
	status int
	err    error
}

func (g *titleGrants) Load(ctx context.Context, source workbenchcontext.GrantSource, r workbenchcontext.GrantRequest) (workbenchcontext.GrantResult, error) {
	liveCall := int32(0)
	if source == workbenchcontext.GrantLive {
		liveCall = g.live.Add(1)
		if g.blockAt.Load() == liveCall {
			g.blockOnce.Do(func() { close(g.blocked) })
			select {
			case <-g.release:
			case <-ctx.Done():
				return workbenchcontext.GrantResult{}, ctx.Err()
			}
		}
	} else {
		g.cached.Add(1)
	}
	if liveCall > 0 && g.timeoutOnceAt.CompareAndSwap(liveCall, 0) {
		return workbenchcontext.GrantResult{}, context.DeadlineExceeded
	}
	if liveCall > 0 && g.failOnceAt.CompareAndSwap(liveCall, 0) {
		return workbenchcontext.GrantResult{}, workbenchcontext.ErrAuthorizationReadFailed
	}
	if g.failed.Load() || g.failAt.Load() > 0 && liveCall >= g.failAt.Load() {
		return workbenchcontext.GrantResult{}, workbenchcontext.ErrAuthorizationReadFailed
	}
	roles := []string{"listingkit_operator"}
	if r.Subject == "admin" || r.Subject == "admin2" {
		roles = []string{"listingkit_admin"}
	}
	if r.Subject == "viewer" {
		roles = []string{"listingkit_viewer"}
	}
	if r.Subject == "readonly" {
		roles = []string{"admin"}
	}
	grants := []authidentity.OrganizationGrant{{AuthorizationID: "member-B-" + r.Subject, OrganizationID: "B", ProjectID: "project", Roles: roles}, {AuthorizationID: "member-A-" + r.Subject, OrganizationID: "A", ProjectID: "project", Roles: []string{"listingkit_admin"}}}
	if organization := g.orgByActor[r.Subject]; organization != "" {
		for _, grant := range grants {
			if grant.OrganizationID == organization {
				grants = []authidentity.OrganizationGrant{grant}
				break
			}
		}
	}
	if g.revoked.Load() || g.revokeAt.Load() > 0 && liveCall >= g.revokeAt.Load() {
		grants = nil
	}
	return workbenchcontext.GrantResult{Source: source, Grants: grants}, nil
}
func (*titleGrants) Invalidate(string, string) {}

func (g *titleGrants) blockLiveCall(call int32) (<-chan struct{}, chan struct{}) {
	g.blocked = make(chan struct{})
	g.release = make(chan struct{})
	g.blockAt.Store(call)
	return g.blocked, g.release
}

type titleVerifier struct{ expiresAt time.Time }

func (verifier titleVerifier) Verify(_ context.Context, token string) (authidentity.AuthenticatedIdentity, error) {
	if token == "bad" {
		return authidentity.AuthenticatedIdentity{}, fmt.Errorf("bad token")
	}
	expiresAt := verifier.expiresAt
	if expiresAt.IsZero() {
		expiresAt = time.Now().Add(time.Hour)
	}
	return authidentity.AuthenticatedIdentity{UserID: token, HomeOrganizationID: "A", Roles: []string{"listingkit_admin"}, TokenExpiresAt: expiresAt}, nil
}

type titleFixture struct {
	candidateService *review.Service
	resolver         *workbenchcontext.Resolver
	verifier         zitadelruntime.Verifier
	otherBase        catalog.PublishedSnapshot
	otherSource      sourcing.SourceEnvelope
	db               *gorm.DB
	source           sourcing.SourceEnvelope
	sourceProducer   *sourcing.InternalProducer
	grants           *titleGrants
	publisher        *catalog.Publisher
	reader           catalog.Repository
	base             catalog.PublishedSnapshot
}

type titleSetupLiveAccess struct{}

func (titleSetupLiveAccess) ResolveLiveRoles(context.Context, string, string) ([]string, error) {
	return []string{"listingkit_admin"}, nil
}

func newTitleFixture(t *testing.T) *titleFixture {
	t.Helper()
	dsn := os.Getenv("ISSUE382_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL ISSUE382_TEST_DSN")
	}
	cfg := &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)}
	root, e := gorm.Open(postgres.Open(dsn), cfg)
	require.NoError(t, e)
	schema := "review333_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.NoError(t, root.Exec("CREATE SCHEMA "+schema).Error)
	db, e := gorm.Open(postgres.Open(dsn+" search_path="+schema), cfg)
	require.NoError(t, e)
	t.Cleanup(func() {
		raw, _ := db.DB()
		_ = raw.Close()
		_ = root.Exec("DROP SCHEMA " + schema + " CASCADE").Error
		raw, _ = root.DB()
		_ = raw.Close()
	})
	require.NoError(t, InstallProductReviewSchema(db))
	repo, e := catalogstore.NewRepository(db)
	require.NoError(t, e)
	publisher, e := catalog.NewPublisher(repo)
	require.NoError(t, e)
	authorizer, e := authz.NewListingKitAuthorizer([]string{"operator"}, nil)
	require.NoError(t, e)
	sourceProducer, e := productsourcing.NewInternalProducer(db, titleSetupLiveAccess{}, authorizer)
	require.NoError(t, e)
	source := sourcing.SourceEnvelope{Identity: sourcing.SourceIdentity{SourceType: sourcing.SourceTypeManualImport, SourcePlatform: "fixture", SourceID: "source1", SourceVersion: "v1"}, RawReference: sourcing.RawSourceReference{ReferenceType: "captured", ReferenceID: "evidence1", SnapshotID: "capture1", Checksum: sourcing.RawSnapshotChecksum("controlled evidence"), CapturedAt: time.Date(2026, 9, 6, 0, 0, 0, 0, time.UTC)}, ProductCandidate: sourcing.ProductCandidate{Title: "Original bottle", Description: "unchanged description", Brand: "unchanged brand", Variants: []sourcing.ProductVariantCandidate{{SourceID: "v1", SKU: "sku", Price: 12, Currency: "USD", Stock: 8}}}, AssetCandidates: []sourcing.AssetCandidate{{URL: "https://example.invalid/image.png", MediaType: "image"}}, Warnings: []sourcing.SourceWarning{{Code: "review", Message: "source needs review"}}}
	publish := func(org, actor, key, publicationID string, envelope sourcing.SourceEnvelope) catalog.PublishedSnapshot {
		ctx := authidentity.WithAuthenticatedIdentity(context.Background(), authidentity.AuthenticatedIdentity{
			TenantID: org, EffectiveOrganizationID: org, UserID: actor, Roles: []string{"listingkit_admin"}, TokenExpiresAt: time.Now().Add(time.Hour),
		})
		receipt, publishErr := sourceProducer.Publish(ctx, sourcing.PublicationCommand{
			PublicationID: publicationID,
			Producer:      sourcing.ProducerDescriptor{Kind: sourcing.ControlledSnapshotProducerKind, Version: sourcing.ControlledSnapshotProducerVersion},
			ProductKey:    key, Envelope: envelope,
		})
		require.NoError(t, publishErr)
		exactReader, readerErr := catalogstore.NewBoundedSnapshotReader(db, sourcing.MaxEncodedSnapshotBytes)
		require.NoError(t, readerErr)
		published, readErr := exactReader.GetSnapshot(context.Background(), catalog.SnapshotIdentity{TenantID: org, ProductKey: key}, receipt.CatalogVersion)
		require.NoError(t, readErr)
		return published
	}
	base := publish("B", "seed", "product", "controlled-initial", source)
	sourceA := source
	sourceA.Identity.SourceID = "source-a"
	sourceA.RawReference.ReferenceID = "evidence-a"
	sourceA.RawReference.SnapshotID = "capture-a"
	otherBase := publish("A", "seed", "product-a", "controlled-initial-a", sourceA)
	return &titleFixture{db: db, source: source, sourceProducer: sourceProducer, otherBase: otherBase, otherSource: sourceA, grants: &titleGrants{}, publisher: publisher, reader: repo, base: base}
}

func (f *titleFixture) publishSource(t *testing.T, org, key, publicationID string, source sourcing.SourceEnvelope) catalog.PublishedSnapshot {
	t.Helper()
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), authidentity.AuthenticatedIdentity{
		TenantID: org, EffectiveOrganizationID: org, UserID: "seed", Roles: []string{"listingkit_admin"}, TokenExpiresAt: time.Now().Add(time.Hour),
	})
	receipt, err := f.sourceProducer.Publish(ctx, sourcing.PublicationCommand{
		PublicationID: publicationID,
		Producer:      sourcing.ProducerDescriptor{Kind: sourcing.ControlledSnapshotProducerKind, Version: sourcing.ControlledSnapshotProducerVersion},
		ProductKey:    key, Envelope: source,
	})
	require.NoError(t, err)
	exactReader, err := catalogstore.NewBoundedSnapshotReader(f.db, sourcing.MaxEncodedSnapshotBytes)
	require.NoError(t, err)
	published, err := exactReader.GetSnapshot(context.Background(), catalog.SnapshotIdentity{TenantID: org, ProductKey: key}, receipt.CatalogVersion)
	require.NoError(t, err)
	return published
}
func (f *titleFixture) server(t *testing.T) *httptest.Server {
	return f.serverWithVerifier(t, titleVerifier{})
}

func (f *titleFixture) application(t *testing.T, verifier titleVerifier) *http.Server {
	t.Helper()
	auth, err := authz.NewListingKitAuthorizer([]string{"operator"}, nil)
	require.NoError(t, err)
	auth.SetRolePolicyReader(acquisitionCurrentPolicies{})
	resolver := workbenchcontext.NewResolver(acquisitionCurrentGrants{f.grants}, "project", "v1", nil)
	app, service, err := candidateReviewFixtureApplication(f.db, verifier, resolver, auth)
	require.NoError(t, err)
	f.candidateService, f.resolver, f.verifier = service, resolver, verifier
	return app
}

// Fixtures compose the existing candidate owner and current Review HTTP routes.
// There is no generator, seed endpoint, production factory or global registry.
func candidateReviewFixtureApplication(db *gorm.DB, verifier zitadelruntime.Verifier, resolver *workbenchcontext.Resolver, auth *authz.ListingKitAuthorizer) (*http.Server, *review.Service, error) {
	if verifier == nil {
		return nil, nil, review.ErrUnavailable
	}
	core, err := buildProductReviewCore(db, resolver, auth)
	if err != nil {
		return nil, nil, err
	}
	service, err := review.NewCandidateService(core.reader, core.sourceReader, core.store, auth)
	if err != nil {
		return nil, nil, err
	}
	binder := productReviewCapabilityBinder{now: time.Now}
	app := buildCurrentApplicationHTTPServer(productAgentReviewRoutes(service, binder.Bind), routeAuthDependencies{
		workbenchVerifier: verifier, organizationResolver: resolver, authorizer: auth,
	})
	return app, service, nil
}

func candidateReviewFixtureContext(ctx context.Context, verifier zitadelruntime.Verifier, resolver *workbenchcontext.Resolver, actor, org string) (context.Context, error) {
	identity, err := verifier.Verify(ctx, actor)
	if err != nil {
		return ctx, err
	}
	identity, err = resolver.Resolve(ctx, httproute.OrganizationAccessPolicyLiveWrite, workbenchcontext.ResolveInput{Identity: identity, BearerToken: actor, RequestedOrganizationID: org})
	if err != nil {
		return ctx, err
	}
	ctx = authidentity.WithAuthenticatedIdentity(ctx, identity)
	return (productReviewCapabilityBinder{now: time.Now}).Bind(ctx, "Bearer "+actor)
}

func titleCandidateInput(published catalog.PublishedSnapshot, source sourcing.SourceEnvelope, title string) (review.CandidateInput, error) {
	evidenceID, err := reviewproposal.CanonicalEvidenceID(source)
	if err != nil {
		return review.CandidateInput{}, err
	}
	return review.CandidateInput{Base: review.CreateInput{ProductKey: published.Identity.ProductKey, BaseVersion: published.Version}, PublicationID: published.PublicationID, PolicyVersion: "title-review-v1",
		Candidate: reviewproposal.Candidate{Changes: []reviewproposal.FieldChange{{Field: "title", Value: title, EvidenceIDs: []string{evidenceID}}}}}, nil
}

func (f *titleFixture) candidateInput(t *testing.T, org, product string) review.CandidateInput {
	t.Helper()
	base, source := f.base, f.source
	if org == "A" && product == "product-a" {
		base, source = f.otherBase, f.otherSource
	}
	require.Equal(t, org, base.Identity.TenantID)
	require.Equal(t, product, base.Identity.ProductKey)
	input, err := titleCandidateInput(base, source, "Suggested bottle title")
	require.NoError(t, err)
	return input
}

func (f *titleFixture) submitCandidate(ctx context.Context, key, actor, org string, input review.CandidateInput) (review.View, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, review.Timeout)
	defer cancel()
	ctx, err := candidateReviewFixtureContext(ctx, f.verifier, f.resolver, actor, org)
	if err != nil {
		return review.View{}, false, err
	}
	return f.candidateService.CreateFromCandidateWithTransactionAttempt(ctx, key, input)
}

func (f *titleFixture) serverWithVerifier(t *testing.T, verifier titleVerifier) *httptest.Server {
	t.Helper()
	app := f.application(t, verifier)
	ts := httptest.NewUnstartedServer(app.Handler)
	ts.Config.ReadTimeout = app.ReadTimeout
	ts.Config.WriteTimeout = app.WriteTimeout
	ts.Start()
	t.Cleanup(ts.Close)
	return ts
}

const titleBasePath = "/api/product/text-proposals"

func titleRequest(server *httptest.Server, method, path, subject, org, key, body string) (int, []byte, error) {
	req, e := http.NewRequest(method, server.URL+path, strings.NewReader(body))
	if e != nil {
		return 0, nil, e
	}
	if subject != "" {
		req.Header.Set("Authorization", "Bearer "+subject)
	}
	req.Header.Set("X-Requested-Organization-ID", org)
	req.Header.Set("X-User-Roles", "listingkit_admin")
	req.Header.Set("X-Tenant-ID", "forged")
	req.Header.Set("Idempotency-Key", key)
	response, e := server.Client().Do(req)
	if e != nil {
		return 0, nil, e
	}
	defer response.Body.Close()
	raw, e := io.ReadAll(response.Body)
	return response.StatusCode, raw, e
}
func titleCall(t *testing.T, server *httptest.Server, method, path, actor, org, key, body string, status int) review.View {
	t.Helper()
	code, raw, e := titleRequest(server, method, path, actor, org, key, body)
	require.NoError(t, e)
	require.Equal(t, status, code, string(raw))
	var v review.View
	if code == 200 {
		v = decodeTitleView(t, raw)
	}
	return v
}

func decodeTitleView(t *testing.T, raw []byte) review.View {
	t.Helper()
	var dto productReviewViewDTO
	require.NoError(t, json.Unmarshal(raw, &dto))
	if dto.Content == nil {
		require.Equal(t, productReviewSchemaVersion, dto.SchemaVersion)
		require.Equal(t, productReviewCoverage, dto.Coverage)
	} else {
		require.Equal(t, productContentReviewSchemaVersion, dto.SchemaVersion)
		require.Equal(t, productContentReviewCoverage, dto.Coverage)
	}
	baseVersion, err := strconv.ParseUint(dto.Input.BaseVersion, 10, 64)
	require.NoError(t, err)
	revision, err := strconv.ParseUint(dto.Revision, 10, 64)
	require.NoError(t, err)
	view := review.View{ID: dto.ProposalID, Owner: dto.Owner, Input: review.CreateInput{ProductKey: dto.Input.ProductKey, BaseVersion: baseVersion}, Before: dto.Before, Title: dto.After, OriginalTitle: dto.OriginalTitle, Policy: dto.Policy, State: dto.State, Revision: revision, Evidence: dto.Evidence, Quality: reviewproposal.QualityScore{Overall: dto.Quality.Overall, EvidenceCoverage: dto.Quality.EvidenceCoverage, RequiredFieldCoverage: dto.Quality.RequiredFieldCoverage}, Unresolved: dto.Unresolved}
	view.PolicyAdoption = dto.PolicyAdoption
	view.Content, view.Execution = dto.Content, dto.Execution
	for _, decision := range dto.Decisions {
		decisionRevision, parseErr := strconv.ParseUint(decision.Revision, 10, 64)
		require.NoError(t, parseErr)
		at, parseErr := time.Parse(time.RFC3339Nano, decision.At)
		require.NoError(t, parseErr)
		view.History = append(view.History, review.Decision{Action: decision.Action, Actor: decision.Actor, Revision: decisionRevision, Before: decision.Before, After: decision.After, At: at})
	}
	if dto.ApplyReceipt != nil {
		receiptRevision, parseErr := strconv.ParseUint(dto.ApplyReceipt.Revision, 10, 64)
		require.NoError(t, parseErr)
		productVersion, parseErr := strconv.ParseUint(dto.ApplyReceipt.ProductVersion, 10, 64)
		require.NoError(t, parseErr)
		at, parseErr := time.Parse(time.RFC3339Nano, dto.ApplyReceipt.At)
		require.NoError(t, parseErr)
		view.Receipt = &review.Receipt{ProposalID: dto.ApplyReceipt.ProposalID, Revision: receiptRevision, ProductVersion: productVersion, PublicationID: dto.ApplyReceipt.PublicationID, Actor: dto.ApplyReceipt.Actor, At: at}
	}
	return view
}

func titleCreate(t *testing.T, f *titleFixture, key string) review.View {
	t.Helper()
	return titleCreateFor(t, f, key, "operator", "B", "product")
}

func titleCreateFor(t *testing.T, f *titleFixture, key, actor, org, productKey string) review.View {
	t.Helper()
	input := f.candidateInput(t, org, productKey)
	view, _, err := f.submitCandidate(context.Background(), key, actor, org, input)
	require.NoError(t, err)
	return view
}
func titleDecision(t *testing.T, s *httptest.Server, v review.View, action, actor, title string, status int) review.View {
	raw, e := json.Marshal(review.DecisionInput{Action: action, ExpectedRevision: v.Revision, Title: title})
	require.NoError(t, e)
	return titleCall(t, s, "POST", titleBasePath+"/"+v.ID+"/decisions", actor, "B", uuid.NewString(), string(raw), status)
}
func titleApply(t *testing.T, s *httptest.Server, v review.View, key string, status int) review.View {
	return titleCall(t, s, "POST", titleBasePath+"/"+v.ID+"/apply", "admin", "B", key, fmt.Sprintf(`{"expected_revision":%d}`, v.Revision), status)
}
func TestProductReviewHTTPPostgresLifecycle(t *testing.T) {
	f := newTitleFixture(t)
	s := f.server(t)
	liveBeforeCreate := f.grants.live.Load()
	v := titleCreate(t, f, "create")
	require.Equal(t, liveBeforeCreate+4, f.grants.live.Load(), "candidate intake retains caller, proof, source-read and pre-transaction authorization")
	require.Equal(t, "Original bottle", v.Before)
	require.Equal(t, "pending", v.State)
	require.Len(t, v.Evidence, 1)
	require.Nil(t, v.Receipt)
	titleApply(t, s, v, "unaccepted", 409)
	titleCall(t, s, "GET", titleBasePath+"/"+v.ID, "other", "B", "", "", 404)
	titleCall(t, s, "GET", titleBasePath+"/"+v.ID, "admin", "A", "", "", 404)
	titleDecision(t, s, v, "accept", "operator", "", 403)
	titleDecision(t, s, v, "edit", "other", "hijack", 404)
	v = titleDecision(t, s, v, "accept", "admin", "", 200)
	accepted := v
	v = titleDecision(t, s, v, "edit", "operator", "Human revised title", 200)
	require.Equal(t, "pending", v.State)
	titleApply(t, s, accepted, "old-approval", 409)
	titleApply(t, s, v, "unreviewed-edit", 409)
	v = titleDecision(t, s, v, "accept", "admin", "", 200)
	applied := titleApply(t, s, v, "apply", 200)
	require.Equal(t, uint64(2), applied.Receipt.ProductVersion)
	require.Equal(t, "operator", applied.History[1].Actor)
	require.Equal(t, "Suggested bottle title", applied.History[1].Before)
	current, e := f.reader.GetCurrentSnapshot(context.Background(), f.base.Identity)
	require.NoError(t, e)
	expected := f.base.Snapshot
	expected.Title = "Human revised title"
	require.Equal(t, expected, current.Snapshot)
	// Advance head after successful Apply; replay must return the original receipt.
	_, e = f.publisher.Publish(context.Background(), catalog.PublishRequest{Identity: f.base.Identity, PublicationID: "later", Snapshot: catalog.ProductSnapshot{Title: "Another writer"}})
	require.NoError(t, e)
	s2 := f.server(t)
	replayed := titleApply(t, s2, v, "apply", 200)
	require.Equal(t, applied, replayed)
	read := titleCall(t, s2, "GET", titleBasePath+"/"+v.ID, "admin", "B", "", "", 200)
	require.Equal(t, applied, read)
	titleApply(t, s2, v, "different-op", 409)
	titleCall(t, s2, "POST", titleBasePath+"/"+v.ID+"/apply", "admin", "B", "apply", `{"expected_revision":1}`, 409)
	var proposalsBefore int64
	require.NoError(t, f.db.Table("product_title_proposals").Count(&proposalsBefore).Error)
	created := titleCreate(t, f, "create")
	require.Equal(t, uint64(1), created.Revision)
	var proposalsAfter int64
	require.NoError(t, f.db.Table("product_title_proposals").Count(&proposalsAfter).Error)
	require.Equal(t, proposalsBefore, proposalsAfter, "committed candidate replay must not create another proposal")
	f.grants.revoked.Store(true)
	titleApply(t, s2, v, "apply", 403)
	require.Positive(t, f.grants.live.Load())
	require.Positive(t, f.grants.cached.Load())
}

func TestProductReviewApplicationCallerOwnsServerListenerAndDatabaseLifecycle(t *testing.T) {
	f := newTitleFixture(t)
	app := f.application(t, titleVerifier{})
	rawDB, err := f.db.DB()
	require.NoError(t, err)

	closedListener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	require.NoError(t, closedListener.Close())
	require.Error(t, app.Serve(closedListener))
	require.NoError(t, rawDB.PingContext(context.Background()), "listen failure must not close the caller-owned database")

	listener, err := net.Listen("tcp", app.Addr)
	require.NoError(t, err)
	done := make(chan error, 1)
	go func() { done <- app.Serve(listener) }()
	response, err := http.Get("http://" + listener.Addr().String() + titleBasePath)
	require.NoError(t, err)
	require.NoError(t, response.Body.Close())
	require.Equal(t, http.StatusUnauthorized, response.StatusCode)

	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, app.Shutdown(shutdown))
	require.ErrorIs(t, <-done, http.ErrServerClosed)
	require.NoError(t, rawDB.PingContext(context.Background()), "server shutdown must not close the caller-owned database")

	rebuilt := f.application(t, titleVerifier{})
	rebuiltResponse := httptest.NewRecorder()
	rebuilt.Handler.ServeHTTP(rebuiltResponse, httptest.NewRequest(http.MethodGet, titleBasePath, nil))
	require.Equal(t, http.StatusUnauthorized, rebuiltResponse.Code)
	require.NoError(t, rawDB.PingContext(context.Background()), "application reconstruction must reuse the caller-owned database")
}

func TestProductReviewHTTPCreateUsesOneDatabaseConnection(t *testing.T) {
	f := newTitleFixture(t)
	raw, err := f.db.DB()
	require.NoError(t, err)
	raw.SetMaxOpenConns(1)
	raw.SetMaxIdleConns(1)

	s := f.server(t)
	v := titleCreate(t, f, "single-connection-create")
	require.Equal(t, "pending", v.State)
	require.Equal(t, uint64(1), v.Revision)
	v = titleDecision(t, s, v, "edit", "operator", "Single connection edit", 200)
	require.Equal(t, "pending", v.State)
	v = titleDecision(t, s, v, "accept", "admin", "", 200)
	require.Equal(t, "accepted", v.State)
	v = titleApply(t, s, v, "single-connection-apply", 200)
	require.Equal(t, "applied", v.State)
	require.Equal(t, uint64(2), v.Receipt.ProductVersion)
}

func TestProductReviewProviderRunsOutsideReviewLocksAndConnections(t *testing.T) {
	f := newTitleFixture(t)
	s := f.server(t)
	v := titleDecision(t, s, titleCreate(t, f, "provider-lock-create"), "accept", "admin", "", 200)

	blocked, release := f.grants.blockLiveCall(f.grants.live.Load() + 2)
	released := false
	defer func() {
		if !released {
			close(release)
		}
	}()
	done := make(chan providerResult, 1)
	go func() {
		status, _, err := titleRequest(s, "POST", titleBasePath+"/"+v.ID+"/apply", "admin", "B", "provider-lock-apply", fmt.Sprintf(`{"expected_revision":%d}`, v.Revision))
		done <- providerResult{status: status, err: err}
	}()
	select {
	case <-blocked:
	case <-time.After(3 * time.Second):
		t.Fatal("source authorization provider was not reached")
	}

	raw, err := f.db.DB()
	require.NoError(t, err)
	require.Zero(t, raw.Stats().InUse, "a blocked provider call must not retain a Review database connection")
	var advisoryLocks int64
	require.NoError(t, f.db.Raw("SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND database = (SELECT oid FROM pg_database WHERE datname = current_database())").Scan(&advisoryLocks).Error)
	require.Zero(t, advisoryLocks, "a blocked provider call must not retain the operation advisory lock")
	lock := f.db.Begin()
	require.NoError(t, lock.Error)
	var lockedID string
	require.NoError(t, lock.Raw("SELECT id FROM product_title_proposals WHERE org = ? AND id = ? FOR UPDATE NOWAIT", "B", v.ID).Scan(&lockedID).Error)
	require.Equal(t, v.ID, lockedID, "a blocked provider call must not retain the proposal row lock")
	require.NoError(t, lock.Rollback().Error)

	close(release)
	released = true
	result := <-done
	require.NoError(t, result.err)
	require.Equal(t, http.StatusOK, result.status)
}

func TestProductReviewCommittedReplayAndConflictSkipSourceRead(t *testing.T) {
	f := newTitleFixture(t)
	f.application(t, titleVerifier{})
	created := titleCreate(t, f, "preflight-create")
	beforeLive := f.grants.live.Load()
	replayed := titleCreate(t, f, "preflight-create")
	require.Equal(t, created, replayed)
	require.Equal(t, beforeLive+2, f.grants.live.Load(), "candidate replay retains caller and source-proof authorization before read-only preflight")
	beforeLive = f.grants.live.Load()
	changed := f.candidateInput(t, "B", "product")
	changed.Base.BaseVersion = 2
	_, attempted, err := f.submitCandidate(context.Background(), "preflight-create", "operator", "B", changed)
	require.ErrorIs(t, err, review.ErrConflict)
	require.False(t, attempted)
	require.Equal(t, beforeLive+2, f.grants.live.Load(), "changed payload conflicts before source lookup or a transaction attempt")
	var proposals, operations int64
	require.NoError(t, f.db.Table("product_title_proposals").Count(&proposals).Error)
	require.NoError(t, f.db.Table("product_title_operations").Count(&operations).Error)
	require.EqualValues(t, 1, proposals)
	require.EqualValues(t, 1, operations)
}

func TestProductReviewLockWaitRechecksIdentityAndProofExpiry(t *testing.T) {
	f := newTitleFixture(t)
	setup := f.server(t)
	v := titleDecision(t, setup, titleCreate(t, f, "proof-expiry-create"), "accept", "admin", "", 200)

	blocked, releaseProvider := f.grants.blockLiveCall(f.grants.live.Load() + 2)
	expiresAt := time.Now().Add(750 * time.Millisecond)
	s := f.serverWithVerifier(t, titleVerifier{expiresAt: expiresAt})
	done := make(chan providerResult, 1)
	go func() {
		status, _, err := titleRequest(s, "POST", titleBasePath+"/"+v.ID+"/apply", "admin", "B", "proof-expiry-apply", fmt.Sprintf(`{"expected_revision":%d}`, v.Revision))
		done <- providerResult{status: status, err: err}
	}()
	select {
	case <-blocked:
	case <-time.After(3 * time.Second):
		t.Fatal("source authorization provider was not reached")
	}
	proposalLock := f.db.Begin()
	require.NoError(t, proposalLock.Error)
	require.NoError(t, proposalLock.Exec("SELECT 1 FROM product_title_proposals WHERE org = ? AND id = ? FOR UPDATE", "B", v.ID).Error)
	close(releaseProvider)
	if wait := time.Until(expiresAt.Add(25 * time.Millisecond)); wait > 0 {
		<-time.After(wait)
	}
	require.NoError(t, proposalLock.Rollback().Error)
	result := <-done
	require.NoError(t, result.err)
	require.Equal(t, http.StatusForbidden, result.status)

	stored := titleCall(t, setup, "GET", titleBasePath+"/"+v.ID, "admin", "B", "", "", 200)
	require.Equal(t, "accepted", stored.State)
	require.Nil(t, stored.Receipt)
	current, err := f.reader.GetCurrentSnapshot(context.Background(), f.base.Identity)
	require.NoError(t, err)
	require.Equal(t, uint64(1), current.Version)
	var operations int64
	require.NoError(t, f.db.Table("product_title_operations").Where("operation_key = ?", "proof-expiry-apply").Count(&operations).Error)
	require.Zero(t, operations)
}

func TestProductReviewCandidateBoundedPoolBurstDoesNotStarve(t *testing.T) {
	f := newTitleFixture(t)
	raw, err := f.db.DB()
	require.NoError(t, err)
	raw.SetMaxOpenConns(2)
	raw.SetMaxIdleConns(2)
	f.application(t, titleVerifier{})
	const requests = 6
	start := make(chan struct{})
	views := make(chan review.View, requests)
	errors := make(chan error, requests)
	input := f.candidateInput(t, "B", "product")
	for index := 0; index < requests; index++ {
		go func(index int) {
			<-start
			view, _, requestErr := f.submitCandidate(context.Background(), fmt.Sprintf("bounded-pool-%d", index), "operator", "B", input)
			views <- view
			errors <- requestErr
		}(index)
	}
	close(start)
	for range requests {
		require.NoError(t, <-errors)
		require.Equal(t, "pending", (<-views).State)
	}
	var proposals int64
	require.NoError(t, f.db.Table("product_title_proposals").Count(&proposals).Error)
	require.Equal(t, int64(requests), proposals)
}

func TestProductReviewCandidateRevokedBetweenCallerAndSourceRead(t *testing.T) {
	f := newTitleFixture(t)
	f.application(t, titleVerifier{})
	f.grants.revokeAt.Store(f.grants.live.Load() + 2)
	_, attempted, err := f.submitCandidate(context.Background(), "revoked-second-check", "operator", "B", f.candidateInput(t, "B", "product"))
	require.ErrorIs(t, err, review.ErrForbidden)
	require.False(t, attempted)
}

func TestProductReviewCandidateRevokedAfterValidationWritesNothing(t *testing.T) {
	f := newTitleFixture(t)
	f.application(t, titleVerifier{})
	f.grants.revokeAt.Store(f.grants.live.Load() + 4)
	_, attempted, err := f.submitCandidate(context.Background(), "revoked-before-commit", "operator", "B", f.candidateInput(t, "B", "product"))
	require.ErrorIs(t, err, review.ErrForbidden)
	require.False(t, attempted)
	for _, table := range []string{"product_title_proposals", "product_title_operations"} {
		var count int64
		require.NoError(t, f.db.Table(table).Count(&count).Error)
		require.Zero(t, count, table)
	}
}

func TestProductReviewCandidateGrantFailureAfterValidationWritesNothing(t *testing.T) {
	f := newTitleFixture(t)
	f.application(t, titleVerifier{})
	f.grants.failAt.Store(f.grants.live.Load() + 4)
	_, attempted, err := f.submitCandidate(context.Background(), "dependency-before-commit", "operator", "B", f.candidateInput(t, "B", "product"))
	require.ErrorIs(t, err, review.ErrUnavailable)
	require.False(t, attempted)
	for _, table := range []string{"product_title_proposals", "product_title_operations"} {
		var count int64
		require.NoError(t, f.db.Table(table).Count(&count).Error)
		require.Zero(t, count, table)
	}
	current, err := f.reader.GetCurrentSnapshot(context.Background(), f.base.Identity)
	require.NoError(t, err)
	require.Equal(t, uint64(1), current.Version)
}

func TestProductReviewHTTPEachEvidenceUseRefreshesSourceAuthorizationWithoutSourceWrites(t *testing.T) {
	f := newTitleFixture(t)
	s := f.server(t)
	var sourceRowsBefore int64
	require.NoError(t, f.db.Table("product_source_publications").Count(&sourceRowsBefore).Error)

	before := f.grants.live.Load()
	v := titleCreate(t, f, "fresh-create")
	require.Equal(t, before+4, f.grants.live.Load())
	require.Equal(t, "pending", v.State)

	before = f.grants.live.Load()
	v = titleDecision(t, s, v, "edit", "operator", "Human reviewed title", 200)
	require.Equal(t, before+2, f.grants.live.Load())

	before = f.grants.live.Load()
	v = titleDecision(t, s, v, "accept", "admin", "", 200)
	require.Equal(t, before+2, f.grants.live.Load())

	before = f.grants.live.Load()
	titleApply(t, s, v, "fresh-apply", 200)
	require.Equal(t, before+2, f.grants.live.Load())

	rejected := titleCreate(t, f, "reject-without-source-recheck")
	before = f.grants.live.Load()
	titleDecision(t, s, rejected, "reject", "admin", "", 200)
	require.Equal(t, before+1, f.grants.live.Load(), "Reject needs only the route resolution, without an SRC recheck")

	var sourceRowsAfter int64
	require.NoError(t, f.db.Table("product_source_publications").Count(&sourceRowsAfter).Error)
	require.Equal(t, sourceRowsBefore, sourceRowsAfter, "Review must never write SRC-1 publications")
}

func TestProductReviewCandidateCorruptSourceEvidenceFailsClosed(t *testing.T) {
	f := newTitleFixture(t)
	require.NoError(t, f.db.Exec("UPDATE product_source_publications SET snapshot_json = ? WHERE organization_id = ? AND publication_id = ?", []byte(`{}`), "B", f.base.PublicationID).Error)
	f.application(t, titleVerifier{})
	_, attempted, err := f.submitCandidate(context.Background(), "corrupt-source", "operator", "B", f.candidateInput(t, "B", "product"))
	require.ErrorIs(t, err, review.ErrUnavailable)
	require.False(t, attempted)
}

func TestProductReviewApplicationRequiresExplicitSchema(t *testing.T) {
	dsn := os.Getenv("ISSUE382_TEST_DSN")
	if dsn == "" {
		t.Skip("requires isolated PostgreSQL ISSUE382_TEST_DSN")
	}
	cfg := &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)}
	root, err := gorm.Open(postgres.Open(dsn), cfg)
	require.NoError(t, err)
	schema := "review382_uninitialized_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.NoError(t, root.Exec("CREATE SCHEMA "+schema).Error)
	db, err := gorm.Open(postgres.Open(dsn+" search_path="+schema), cfg)
	require.NoError(t, err)
	t.Cleanup(func() {
		raw, _ := db.DB()
		_ = raw.Close()
		_ = root.Exec("DROP SCHEMA " + schema + " CASCADE").Error
		raw, _ = root.DB()
		_ = raw.Close()
	})
	authorizer, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	_, _, err = candidateReviewFixtureApplication(db, titleVerifier{}, workbenchcontext.NewResolver(&titleGrants{}, "project", "v1", nil), authorizer)
	require.ErrorIs(t, err, review.ErrUnavailable)
	rawDB, err := db.DB()
	require.NoError(t, err)
	require.NoError(t, rawDB.PingContext(context.Background()), "construction failure must not close the caller-owned database")
	var tableCount int64
	require.NoError(t, db.Raw("SELECT count(*) FROM information_schema.tables WHERE table_schema = ?", schema).Scan(&tableCount).Error)
	require.Zero(t, tableCount, "application construction must not execute DDL")

	require.NoError(t, InstallProductReviewSchema(db))
	app, service, err := candidateReviewFixtureApplication(db, titleVerifier{}, workbenchcontext.NewResolver(&titleGrants{}, "project", "v1", nil), authorizer)
	require.NoError(t, err)
	require.NotNil(t, app)
	require.NotNil(t, service)
}
func TestProductReviewRejectedStaleAndEvidence(t *testing.T) {
	f := newTitleFixture(t)
	s := f.server(t)
	rejected := titleDecision(t, s, titleCreate(t, f, "reject"), "reject", "admin", "", 200)
	titleApply(t, s, rejected, "apply-reject", 409)
	stale := titleDecision(t, s, titleCreate(t, f, "stale"), "accept", "admin", "", 200)
	_, e := f.publisher.Publish(context.Background(), catalog.PublishRequest{Identity: f.base.Identity, PublicationID: "concurrent", Snapshot: catalog.ProductSnapshot{Title: "other change"}})
	require.NoError(t, e)
	titleApply(t, s, stale, "stale-apply", 409)
	s2 := f.server(t)
	titleDecision(t, s2, stale, "edit", "operator", "edit after stale Catalog head", 200)
	// Version 2 was written directly through Catalog and has no SRC-1 evidence.
	// The exact source publication is missing, with no process-memory fallback.
	input := f.candidateInput(t, "B", "product")
	input.Base.BaseVersion, input.PublicationID = 2, "concurrent"
	_, attempted, err := f.submitCandidate(context.Background(), "unbound", "operator", "B", input)
	require.ErrorIs(t, err, review.ErrNotFound)
	require.False(t, attempted)
	current, e := f.reader.GetCurrentSnapshot(context.Background(), f.base.Identity)
	require.NoError(t, e)
	require.Equal(t, uint64(2), current.Version)
}

func TestProductReviewHTTPStrictInputsAndScope(t *testing.T) {
	f := newTitleFixture(t)
	s := f.server(t)
	v := titleCreate(t, f, "valid")
	decisions := titleBasePath + "/" + v.ID + "/decisions"
	for _, body := range []string{`{"action":"edit","expected_revision":1,"actor":"admin"}`, `{"action":"edit","expected_revision":1,"expected_revision":1}`, `{"action":"edit","expected_revision":-1}`, `{"action":"edit","expected_revision":18446744073709551616}`} {
		titleCall(t, s, "POST", decisions, "operator", "B", uuid.NewString(), body, 400)
	}
	titleCall(t, s, "GET", titleBasePath, "operator", "B", "", `null`, 400)
	for _, revision := range []uint64{0, 1 << 63} {
		input := f.candidateInput(t, "B", "product")
		input.Base.BaseVersion = revision
		_, attempted, err := f.submitCandidate(context.Background(), uuid.NewString(), "operator", "B", input)
		require.ErrorIs(t, err, review.ErrInvalid)
		require.False(t, attempted)
	}
	// Exact integers above JavaScript's safe range reach the current owner.
	large := f.candidateInput(t, "B", "product")
	large.Base.BaseVersion = 9007199254740993
	_, attempted, err := f.submitCandidate(context.Background(), "large-valid-version", "operator", "B", large)
	require.ErrorIs(t, err, catalog.ErrSnapshotNotReady)
	require.False(t, attempted)
	titleCall(t, s, "POST", decisions, "operator", "B", "large-valid-revision", `{"action":"edit","expected_revision":9007199254740993,"title":"exact revision"}`, 409)
	titleCall(t, s, "POST", decisions, "operator", "B", "large", strings.Repeat("x", 32769), 413)
	titleCall(t, s, "POST", decisions, "viewer", "B", "viewer", `{}`, 403)
	titleCall(t, s, "POST", decisions, "readonly", "B", "readonly", `{}`, 403)
	titleCall(t, s, "POST", decisions, "", "B", "anon", `{}`, 401)
	for _, body := range []string{"{\"action\":\"edit\",\"expected_revision\":1,\"title\":\"bad" + string([]byte{255}) + "\"}", `{"action":"edit","expected_revision":1,"title":"bad\ud800"}`, `{"action":"edit","expected_revision":1,"title":"bad\udc00"}`} {
		titleCall(t, s, "POST", decisions, "operator", "B", uuid.NewString(), body, 400)
	}
	titleDecision(t, s, v, "edit", "operator", strings.Repeat("x", 4097), 413)
	titleCall(t, s, "GET", titleBasePath+"/invalid", "operator", "B", "", "", 400)
	titleCall(t, s, "GET", titleBasePath+"/"+v.ID+"?org=A", "operator", "B", "", "", 400)
	changed := f.candidateInput(t, "B", "product")
	changed.Base.ProductKey = "other"
	_, attempted, err = f.submitCandidate(context.Background(), "valid", "operator", "B", changed)
	require.ErrorIs(t, err, review.ErrConflict)
	require.False(t, attempted)
	titleCall(t, s, "POST", titleBasePath, "operator", "B", "retired-generation", `{"product_key":"product","base_version":1}`, 404)
}
func TestProductReviewPostgresConcurrentApplyAndDecision(t *testing.T) {
	f := newTitleFixture(t)
	s1, s2 := f.server(t), f.server(t)
	v := titleCreate(t, f, "create")
	path := titleBasePath + "/" + v.ID
	run := func(action string, bodies []string, keys []string) []int {
		statuses := make([]int, 2)
		errs := make([]error, 2)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i, s := range []*httptest.Server{s1, s2} {
			wg.Add(1)
			go func(i int, s *httptest.Server) {
				defer wg.Done()
				<-start
				statuses[i], _, errs[i] = titleRequest(s, "POST", path+action, "admin", "B", keys[i], bodies[i])
			}(i, s)
		}
		close(start)
		wg.Wait()
		require.NoError(t, errs[0])
		require.NoError(t, errs[1])
		return statuses
	}
	statuses := run("/decisions", []string{`{"action":"accept","expected_revision":1}`, `{"action":"accept","expected_revision":1}`}, []string{"decision1", "decision2"})
	require.ElementsMatch(t, []int{200, 409}, statuses)
	statuses = run("/apply", []string{`{"expected_revision":2}`, `{"expected_revision":2}`}, []string{"apply", "apply"})
	require.Equal(t, []int{200, 200}, statuses)
	current, e := f.reader.GetCurrentSnapshot(context.Background(), f.base.Identity)
	require.NoError(t, e)
	require.Equal(t, uint64(2), current.Version)
}

func TestProductReviewPostgresTwoProposalsCompete(t *testing.T) {
	f := newTitleFixture(t)
	s1, s2 := f.server(t), f.server(t)
	a := titleDecision(t, s1, titleCreate(t, f, "a"), "accept", "admin", "", 200)
	b := titleDecision(t, s2, titleCreate(t, f, "b"), "accept", "admin", "", 200)
	statuses := make([]int, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i, v := range []review.View{a, b} {
		wg.Add(1)
		go func(i int, v review.View) {
			defer wg.Done()
			<-start
			statuses[i], _, errs[i] = titleRequest([]*httptest.Server{s1, s2}[i], "POST", titleBasePath+"/"+v.ID+"/apply", "admin", "B", v.ID, fmt.Sprintf(`{"expected_revision":%d}`, v.Revision))
		}(i, v)
	}
	close(start)
	wg.Wait()
	require.NoError(t, errs[0])
	require.NoError(t, errs[1])
	require.ElementsMatch(t, []int{200, 409}, statuses)
	current, e := f.reader.GetCurrentSnapshot(context.Background(), f.base.Identity)
	require.NoError(t, e)
	require.Equal(t, uint64(2), current.Version)
}

func TestProductReviewPostgresBoundedSnapshotRead(t *testing.T) {
	f := newTitleFixture(t)
	source := f.source
	source.ProductCandidate.Description = strings.Repeat("x", 2<<20)
	snapshot, e := sourcing.ToSnapshot(source)
	require.NoError(t, e)
	_, e = f.publisher.Publish(context.Background(), catalog.PublishRequest{Identity: f.base.Identity, ExpectedBaseVersion: &f.base.Version, PublicationID: "large", Snapshot: snapshot})
	require.NoError(t, e)
	f.application(t, titleVerifier{})
	input := f.candidateInput(t, "B", "product")
	input.Base.BaseVersion, input.PublicationID = 2, "large"
	_, attempted, err := f.submitCandidate(context.Background(), "bounded", "operator", "B", input)
	require.ErrorIs(t, err, catalog.ErrSnapshotTooLarge)
	require.False(t, attempted)
}

func TestProductReviewPostgresCapacityLeavesAcceptedApplyable(t *testing.T) {
	f := newTitleFixture(t)
	source := f.source
	source.RawReference.Metadata = map[string]string{}
	for index := 0; index < 8; index++ {
		source.RawReference.Metadata[fmt.Sprintf("controlled-large-metadata-%d", index)] = strings.Repeat("m", 7500)
	}
	published := f.publishSource(t, "B", "product", "large-evidence", source)
	s := f.server(t)
	input, err := titleCandidateInput(published, source, "Suggested bottle title")
	require.NoError(t, err)
	v, _, err := f.submitCandidate(context.Background(), "large-create", "operator", "B", input)
	require.NoError(t, err)
	var size int
	require.NoError(t, f.db.Raw("SELECT octet_length(payload) FROM product_title_proposals WHERE org = ? AND id = ?", "B", v.ID).Scan(&size).Error)
	require.Greater(t, size, 60000)
	v = titleDecision(t, s, v, "accept", "admin", "", 200)
	titleDecision(t, s, v, "edit", "operator", strings.Repeat("x", 4096), 413)
	stored := titleCall(t, s, "GET", titleBasePath+"/"+v.ID, "admin", "B", "", "", 200)
	require.Equal(t, v, stored)
	result := titleApply(t, s, v, "large-apply", 200)
	require.Equal(t, uint64(3), result.Receipt.ProductVersion)
}

func TestProductReviewJSONUnicode(t *testing.T) {
	for _, raw := range []string{`{"title":"emoji\ud83d\ude00"}`, `{"title":"literal \\ud800"}`, `{"title":"replacement �"}`, `{"title":"中文"}`} {
		require.True(t, validReviewJSONUnicode([]byte(raw)), raw)
	}
	for _, raw := range []string{`{"title":"\ud800"}`, `{"title":"\udc00"}`, `{"title":"\ud800\u0061"}`, `{"title":"` + string([]byte{255}) + `"}`} {
		require.False(t, validReviewJSONUnicode([]byte(raw)))
	}
}
func TestProductReviewPostgresPublisherRace(t *testing.T) {
	for i := 0; i < 6; i++ {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			f := newTitleFixture(t)
			s := f.server(t)
			v := titleDecision(t, s, titleCreate(t, f, "create"), "accept", "admin", "", 200)
			start := make(chan struct{})
			done := make(chan error, 1)
			go func() {
				<-start
				_, e := f.publisher.Publish(context.Background(), catalog.PublishRequest{Identity: f.base.Identity, PublicationID: "ordinary", Snapshot: catalog.ProductSnapshot{Title: "ordinary writer"}})
				done <- e
			}()
			close(start)
			code, raw, e := titleRequest(s, "POST", titleBasePath+"/"+v.ID+"/apply", "admin", "B", "apply", `{"expected_revision":2}`)
			require.NoError(t, e)
			require.Contains(t, []int{200, 409}, code, string(raw))
			require.NoError(t, <-done)
			current, e := f.reader.GetCurrentSnapshot(context.Background(), f.base.Identity)
			require.NoError(t, e)
			require.Equal(t, "ordinary writer", current.Snapshot.Title)
			if code == 200 {
				require.Equal(t, uint64(3), current.Version)
			} else {
				require.Equal(t, uint64(2), current.Version)
			}
		})
	}
}
func TestProductReviewPostgresAtomicFailuresAndLostResponse(t *testing.T) {
	for _, table := range []string{"product_title_proposals", "product_title_operations"} {
		t.Run(table, func(t *testing.T) {
			f := newTitleFixture(t)
			s := f.server(t)
			v := titleDecision(t, s, titleCreate(t, f, "create"), "accept", "admin", "", 200)
			// Trigger fails only after Catalog's INSERT/head update have run.
			require.NoError(t, f.db.Exec("CREATE FUNCTION reject_review_write() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'isolated injected failure'; END $$").Error)
			require.NoError(t, f.db.Exec("CREATE TRIGGER fail_review BEFORE INSERT OR UPDATE ON "+table+" FOR EACH ROW EXECUTE FUNCTION reject_review_write()").Error)
			titleApply(t, s, v, "apply", 503)
			current, e := f.reader.GetCurrentSnapshot(context.Background(), f.base.Identity)
			require.NoError(t, e)
			require.Equal(t, uint64(1), current.Version)
			read := titleCall(t, s, "GET", titleBasePath+"/"+v.ID, "admin", "B", "", "", 200)
			require.Equal(t, "accepted", read.State)
			require.Nil(t, read.Receipt)
			require.NoError(t, f.db.Exec("DROP TRIGGER fail_review ON "+table).Error)
			committed := titleApply(t, s, v, "apply", 200)
			// Discard committed response and reconstruct the application. Receipt alone
			// resolves the retry, without running generation/publication a second time.
			replay := titleApply(t, f.server(t), v, "apply", 200)
			require.Equal(t, committed, replay)
			current, e = f.reader.GetCurrentSnapshot(context.Background(), f.base.Identity)
			require.NoError(t, e)
			require.Equal(t, uint64(2), current.Version)
		})
	}
}

// The human identity remains valid past the five-second Sourcing proof. Force
// the locked proposal read, not a slow provider, to consume that short proof.
func TestProductReviewDelayedSourceRead(t *testing.T) {
	for _, revoke := range []bool{false, true} {
		t.Run(fmt.Sprintf("revoke=%t", revoke), func(t *testing.T) {
			f := newTitleFixture(t)
			s := f.server(t)
			v := titleCreate(t, f, "delayed-source-create")
			path := titleBasePath + "/" + v.ID + "/decisions"
			key := "delayed-source-accept"
			body := `{"action":"accept","expected_revision":1}`
			lock := f.db.Begin()
			require.NoError(t, lock.Error)
			defer lock.Rollback()
			var holder int
			require.NoError(t, lock.Raw("SELECT pg_backend_pid() FROM product_title_proposals WHERE org=? AND id=? FOR UPDATE", "B", v.ID).Scan(&holder).Error)
			require.Positive(t, holder)
			initial := f.grants.live.Load()
			blocked, release := f.grants.blockLiveCall(initial + 3)
			released := false
			defer func() {
				if !released {
					close(release)
				}
			}()
			done := make(chan providerResult, 1)
			go func() {
				status, _, err := titleRequest(s, "POST", path, "admin", "B", key, body)
				done <- providerResult{status: status, err: err}
			}()
			require.Eventually(t, func() bool {
				var waiting bool
				return f.db.Raw("SELECT EXISTS(SELECT FROM pg_stat_activity WHERE datname=current_database() AND ? = ANY(pg_blocking_pids(pid)))", holder).Scan(&waiting).Error == nil && waiting
			}, 2*time.Second, 20*time.Millisecond)
			require.Equal(t, initial+2, f.grants.live.Load())
			<-time.After(5100 * time.Millisecond)
			require.NoError(t, lock.Rollback().Error)
			select {
			case <-blocked:
				// Reauthorization must not retain a connection or either lock.
				pool, err := f.db.DB()
				require.NoError(t, err)
				require.Zero(t, pool.Stats().InUse)
				var held int64
				require.NoError(t, f.db.Raw("SELECT count(*) FROM pg_locks WHERE locktype='advisory' AND database=(SELECT oid FROM pg_database WHERE datname=current_database())").Scan(&held).Error)
				require.Zero(t, held)
				f.grants.revoked.Store(revoke)
				close(release)
				released = true
			case early := <-done:
				t.Fatalf("no live access recheck after delayed source read; HTTP %d (%v)", early.status, early.err)
			case <-time.After(3 * time.Second):
				t.Fatal("timed out waiting for a fresh source grant")
			}
			result := <-done
			require.NoError(t, result.err)
			var ops int64
			if revoke {
				require.Equal(t, http.StatusForbidden, result.status)
				f.grants.revoked.Store(false)
				require.Equal(t, "pending", titleCall(t, s, "GET", titleBasePath+"/"+v.ID, "admin", "B", "", "", 200).State)
			} else {
				require.Equal(t, http.StatusOK, result.status)
				again := titleCall(t, s, "POST", path, "admin", "B", key, body, 200)
				require.Equal(t, "accepted", again.State)
				require.EqualValues(t, 2, again.Revision)
			}
			require.NoError(t, f.db.Table("product_title_operations").Where("operation_key=?", key).Count(&ops).Error)
			if revoke {
				require.Zero(t, ops)
			} else {
				require.EqualValues(t, 1, ops)
			}
		})
	}
}
