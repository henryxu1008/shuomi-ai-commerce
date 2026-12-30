package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/modulecontract"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	contextapi "github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext/httpapi"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
)

// External identity/grant substitutes exist only in this test binary. Tokens
// are generated per run; no production flag, handler or default role is added.
type browserFixtureActor struct {
	Subject string
	Role    string
	Revoked bool
}
type browserFixtureIdentity struct {
	actors map[string]browserFixtureActor
}

func (f browserFixtureIdentity) Verify(_ context.Context, token string) (authidentity.AuthenticatedIdentity, error) {
	a, ok := f.actors[token]
	if !ok {
		return authidentity.AuthenticatedIdentity{}, errors.New("unknown fixture token")
	}
	return authidentity.AuthenticatedIdentity{UserID: a.Subject, HomeOrganizationID: "200", TokenExpiresAt: time.Now().Add(time.Hour)}, nil
}

func (f browserFixtureIdentity) Load(ctx context.Context, source workbenchcontext.GrantSource, request workbenchcontext.GrantRequest) (workbenchcontext.GrantResult, error) {
	if request.Subject == "slow" {
		<-ctx.Done()
		return workbenchcontext.GrantResult{}, ctx.Err()
	}
	if request.Subject == "unavailable" {
		return workbenchcontext.GrantResult{}, errors.New("synthetic external grant outage")
	}
	// The authenticated subject selects only predeclared synthetic grants.
	var grants []authidentity.OrganizationGrant
	for _, a := range f.actors {
		if a.Subject == request.Subject && !a.Revoked {
			grants = []authidentity.OrganizationGrant{
				{OrganizationID: "200", OrganizationName: "Fixture A", ProjectID: "project", Roles: []string{a.Role}},
				{OrganizationID: "100", OrganizationName: "Fixture B", ProjectID: "project", Roles: []string{a.Role}},
				{OrganizationID: "300", OrganizationName: "Fixture C", ProjectID: "project", Roles: []string{a.Role}},
			}
			break
		}
	}
	return workbenchcontext.GrantResult{Source: source, Grants: grants}, nil
}
func (browserFixtureIdentity) Invalidate(string, string) {}

// These are the production role checks with a synthetic identity provider.
// The two module-only members have no listing-record permission. The fixed
// admin role has record read but not record write in this application.
type diagnosticIdentity struct{ browserFixtureIdentity }

func diagnosticRoles(subject, org, role string) []string {
	switch role {
	case "tasks":
		return []string{authz.EnterpriseRoleKey(org, 1)}
	case "stores":
		return []string{authz.EnterpriseRoleKey(org, 2)}
	case "admin":
		if subject == "owner" {
			return []string{role, authz.EnterpriseRoleKey(org, 1)}
		}
	}
	return []string{role}
}

func (f diagnosticIdentity) Load(ctx context.Context, source workbenchcontext.GrantSource, request workbenchcontext.GrantRequest) (workbenchcontext.GrantResult, error) {
	result, err := f.browserFixtureIdentity.Load(ctx, source, request)
	for i := range result.Grants {
		g := &result.Grants[i]
		g.AuthorizationID = "member-" + request.Subject + "-" + g.OrganizationID
		g.Roles = diagnosticRoles(request.Subject, g.OrganizationID, g.Roles[0])
	}
	return result, err
}

func (diagnosticIdentity) RoleModules(_ context.Context, org string, keys []string) (map[string][]string, error) {
	modules := map[string][]string{}
	for _, key := range keys {
		switch key {
		case authz.EnterpriseRoleKey(org, 1):
			modules[key] = []string{"tasks"}
		case authz.EnterpriseRoleKey(org, 2):
			modules[key] = []string{"stores"}
		}
	}
	return modules, nil
}

// TestSheinDiagnosticBrowserFixture is a bounded standalone fixture, not a
// normal suite dependency. The launcher owns a fresh Docker PG container and
// supplies its explicit loopback DSN and an exclusive temporary control dir.
func TestSheinDiagnosticBrowserFixture(t *testing.T) {
	dir, dsn := os.Getenv("ISSUE323_FIXTURE_DIR"), os.Getenv("ISSUE323_FIXTURE_DSN")
	if dir == "" && dsn == "" {
		t.Skip("standalone fixture: use web/listingkit-ui/scripts/shein-diagnostic-fixture.mjs")
	}
	require.NotEmpty(t, dir)
	require.True(t, regexp.MustCompile(`^host=127\.0\.0\.1 port=[1-9][0-9]{0,4} user=postgres password=[a-f0-9]{48} dbname=issue323_fixture sslmode=disable$`).MatchString(dsn), "only explicit task-isolated loopback PostgreSQL")
	t.Setenv("ISSUE376_TEST_DSN", dsn)
	db := recordTestDB(t)
	publishRecordProduct(t, db, "200", "product")
	published300 := publishRecordProductOnly(t, db, "300", "product")
	const organization300StoreID = "33333333-3333-4333-8333-333333333333"
	prepareRecordStoreID(t, db, "300", organization300StoreID)
	prepareApprovedAssets(t, db, "300", "product", published300.Version)
	f := diagnosticIdentity{browserFixtureIdentity{actors: map[string]browserFixtureActor{}}}
	readers := diagnosticIdentity{browserFixtureIdentity{actors: map[string]browserFixtureActor{}}}
	tokens := map[string]string{}
	roles := map[string][]string{}
	for name, role := range map[string]string{
		"owner": "admin", "other": "tasks", "admin": "listingkit_admin", "readonly": "admin",
		"store": "stores", "revoked": "admin", "slow": "admin", "unavailable": "admin",
	} {
		token := uuid.NewString()
		tokens[name] = token
		roles[name] = diagnosticRoles(name, "200", role)
		readers.actors[token] = browserFixtureActor{Subject: name, Role: role, Revoked: name == "revoked"}
		// Only these synthetic record producers require write access, only
		// before the browser server and session manifest are made available.
		if name == "owner" || name == "other" || name == "readonly" {
			f.actors[token] = browserFixtureActor{Subject: name, Role: "listingkit_admin"}
		}
	}
	authorizer, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	authorizer.SetRolePolicyReader(readers)
	resolver := workbenchcontext.NewResolver(f, "project", "v1", nil)
	application := func() *http.Server {
		app, _, e := func() (*http.Server, record.Reader, error) {
			deps := routeAuthDependencies{workbenchVerifier: f, organizationResolver: resolver, authorizer: authorizer}
			routes, reader, err := buildLocalTrialListingRoutes(db, deps.authorizer, nil)
			if err != nil {
				return nil, nil, err
			}
			return buildCurrentApplicationHTTPServer(routes, deps), reader, nil
		}()
		require.NoError(t, e)
		return app
	}
	first := application()
	var current atomic.Pointer[http.Server]
	current.Store(first)
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { current.Load().Handler.ServeHTTP(w, r) }))
	ts.Config.ReadTimeout, ts.Config.WriteTimeout = first.ReadTimeout, first.WriteTimeout
	ts.Start()
	t.Cleanup(ts.Close)
	status, wire := recordPost(t, ts, tokens["owner"], "fixture-post", recordBody)
	require.Equal(t, 201, status, string(wire))
	var receipt record.Receipt
	require.NoError(t, json.Unmarshal(wire, &receipt))
	// The completed-work producer is a committed operation, not a synthetic Task.
	// A real retry must return the same result and never add another list item.
	status, replayWire := recordPost(t, ts, tokens["owner"], "fixture-post", recordBody)
	require.Equal(t, 201, status, string(replayWire))
	var replay record.Receipt
	require.NoError(t, json.Unmarshal(replayWire, &replay))
	require.Equal(t, receipt.RecordID, replay.RecordID)
	ownerRecordIDs := []string{receipt.RecordID}
	for i := 1; i < 22; i++ {
		status, wire = recordPost(t, ts, tokens["owner"], fmt.Sprintf("fixture-owner-%02d", i), recordBody)
		require.Equal(t, 201, status, string(wire))
		var created record.Receipt
		require.NoError(t, json.Unmarshal(wire, &created))
		ownerRecordIDs = append(ownerRecordIDs, created.RecordID)
	}
	otherRecordIDs := make([]string, 0, 3)
	for i := 0; i < 3; i++ {
		status, wire = recordPost(t, ts, tokens["other"], fmt.Sprintf("fixture-other-%02d", i), recordBody)
		require.Equal(t, 201, status, string(wire))
		var created record.Receipt
		require.NoError(t, json.Unmarshal(wire, &created))
		otherRecordIDs = append(otherRecordIDs, created.RecordID)
	}
	status, readWire := recordPost(t, ts, tokens["readonly"], "readonly-seed", recordBody)
	require.Equal(t, 201, status, string(readWire))
	var readReceipt record.Receipt
	require.NoError(t, json.Unmarshal(readWire, &readReceipt))
	status, organizationWire := recordPostForOrganization(t, ts, tokens["owner"], "fixture-organization-300", "300", strings.Replace(recordBody, recordStoreID, organization300StoreID, 1))
	require.Equal(t, 201, status, string(organizationWire))
	var organizationReceipt record.Receipt
	require.NoError(t, json.Unmarshal(organizationWire, &organizationReceipt))
	before := diagnosticBusinessState(t, db)
	f = readers
	resolver = workbenchcontext.NewResolver(f, "project", "v1", nil)
	current.Store(application()) // new app, reader, repository and evaluator after actual POST
	for _, name := range []string{"owner", "other", "readonly", "store"} {
		denied, _ := recordPost(t, ts, tokens[name], "forbidden-"+name, recordBody)
		require.Equal(t, http.StatusForbidden, denied, name)
	}
	registry := modulecontract.NewRegistry()
	require.NoError(t, contextapi.NewModule(contextapi.NewHandlerWithWorkbenchAuthorizer(authorizer)).Register(registry))
	contextApp := buildHTTPServerFromRoutesAtWithAuthDependencies("127.0.0.1", 0, registry.Routes(), routeAuthDependencies{workbenchVerifier: f, organizationResolver: resolver, authorizer: authorizer, auditRecorder: workbenchcontext.NewStructuredAuditRecorder(logrus.New())})
	contextServer := httptest.NewServer(contextApp.Handler)
	t.Cleanup(contextServer.Close)
	manifest, err := json.Marshal(map[string]any{"goOrigin": ts.URL, "contextOrigin": contextServer.URL, "recordId": receipt.RecordID, "roles": roles, "recordCount": len(ownerRecordIDs) + len(otherRecordIDs) + 1, "ownerRecordCount": len(ownerRecordIDs), "otherRecordCount": len(otherRecordIDs), "readonlyRecordId": readReceipt.RecordID, "organization300RecordId": organizationReceipt.RecordID, "tokens": tokens})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.json"), manifest, 0600))
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.NewTimer(30 * time.Minute)
	defer deadline.Stop()
	for {
		select {
		case <-deadline.C:
			t.Fatal("fixture maximum lifetime reached")
		case <-ticker.C:
			if _, e := os.Stat(filepath.Join(dir, "restart")); e == nil {
				current.Store(application())
				require.NoError(t, os.Remove(filepath.Join(dir, "restart")))
				require.NoError(t, os.WriteFile(filepath.Join(dir, "restarted"), []byte("ok"), 0600))
			}
			if _, e := os.Stat(filepath.Join(dir, "stop")); e == nil {
				require.Equal(t, before, diagnosticBusinessState(t, db), "BFF GET/browser run changed business tables or row versions")
				require.NoError(t, os.WriteFile(filepath.Join(dir, "checked"), []byte("ok"), 0600))
				return
			}
		}
	}
}
