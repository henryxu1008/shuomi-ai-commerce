package operationscockpitauth

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	c "github.com/henryxu1008/shuomi-ai-commerce/internal/operationscockpit"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"testing"
	"time"
)

type resolverFixture struct {
	id            authidentity.AuthenticatedIdentity
	calls         int
	beforeResolve func(int)
}

type roleModulesFixture map[string]map[string][]string

func (f roleModulesFixture) RoleModules(_ context.Context, org string, keys []string) (map[string][]string, error) {
	result := map[string][]string{}
	for _, key := range keys {
		if modules, ok := f[org][key]; ok {
			result[key] = modules
		}
	}
	return result, nil
}

func TestCockpitConfiguredAdminUsesNativeScopedStoreAccess(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+uuid.NewString()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	require.NoError(t, storecenter.AutoMigrateStoreRepository(db))
	records, err := storecenter.NewGormStoreRepository(db)
	require.NoError(t, err)
	storeIDs := map[string]string{}
	for _, org := range []string{"org-a", "org-b"} {
		storeIDs[org] = uuid.NewString()
		store, err := storecenter.NewStore(storecenter.CreateStoreInput{ID: storeIDs[org], OrganizationID: org, ActorSubject: "fixture-owner", Name: "Store", Platform: "shein", Region: "SG", CreateIdempotencyKey: uuid.NewString(), OccurredAt: time.Now().UTC()})
		require.NoError(t, err)
		_, _, err = records.CreateOrReplay(context.Background(), org, store)
		require.NoError(t, err)
	}
	role := authz.EnterpriseRoleKey("org-a", 1)
	modules := roleModulesFixture{"org-a": {role: {"overview-stores"}}}
	identity := authidentity.AuthenticatedIdentity{UserID: "configured-platform-user", TenantID: "org-a", EffectiveOrganizationID: "org-a", EffectiveMemberID: "member-a", TokenExpiresAt: time.Now().Add(time.Hour), Roles: []string{role}}
	resolver := &resolverFixture{id: identity}
	scope := c.Scope{OrganizationID: "org-a", ActorID: identity.UserID}
	ctx, cancel := context.WithTimeout(authidentity.WithAuthenticatedIdentity(context.Background(), identity), time.Minute)
	defer cancel()
	for _, configured := range []bool{true, false} {
		name := "regular_member_without_grants"
		var admins []string
		if configured {
			name, admins = "configured_admin", []string{identity.UserID}
		}
		t.Run(name, func(t *testing.T) {
			policy, err := authz.NewListingKitAuthorizer(admins, nil)
			require.NoError(t, err)
			policy.SetRolePolicyReader(modules)
			a, err := New(resolver, policy, db)
			require.NoError(t, err)
			bound, err := a.Bind(ctx, "Bearer fixture-token")
			require.NoError(t, err)
			access, err := a.Current(bound, scope)
			require.NoError(t, err)
			require.True(t, access.StoresRead)
			require.True(t, access.FactsWrite)
			stores, err := a.ListStores(bound, scope)
			require.NoError(t, err)
			if configured {
				require.Len(t, stores, 1)
				require.Equal(t, storeIDs["org-a"], stores[0].ID)
				require.NoError(t, a.ReadStores(bound, scope, []string{storeIDs["org-a"]}))
			} else {
				require.Empty(t, stores)
				require.ErrorIs(t, a.ReadStores(bound, scope, []string{storeIDs["org-a"]}), c.ErrForbidden)
			}
			require.ErrorIs(t, a.ReadStores(bound, scope, []string{storeIDs["org-b"]}), c.ErrForbidden)
			tx := db.Begin()
			require.NoError(t, tx.Error)
			defer tx.Rollback()
			err = a.LockStores(bound, tx, scope, []string{storeIDs["org-a"]})
			if configured {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, c.ErrForbidden)
			}
			require.ErrorIs(t, a.LockStores(bound, tx, scope, []string{storeIDs["org-b"]}), c.ErrForbidden)
			if configured {
				modules["org-a"][role] = nil
				defer func() { modules["org-a"][role] = []string{"overview-stores"} }()
				access, err = a.Current(bound, scope)
				require.NoError(t, err)
				require.False(t, access.StoresRead)
				require.False(t, access.FactsWrite)
			}
		})
	}
	t.Run("last page, member grant and withdrawal", func(t *testing.T) {
		// Make the original store the oldest visible one for the administrator.
		now := time.Now().UTC().Add(time.Second)
		for i := 0; i < 500; i++ {
			id := uuid.NewString()
			shop, e := storecenter.NewStore(storecenter.CreateStoreInput{ID: id, OrganizationID: scope.OrganizationID, ActorSubject: "fixture-owner", Name: id, Platform: "shein", Region: "SG", CreateIdempotencyKey: uuid.NewString(), OccurredAt: now})
			require.NoError(t, e)
			_, _, e = records.CreateOrReplay(ctx, scope.OrganizationID, shop)
			require.NoError(t, e)
		}
		bind := func(admins []string) (*Authorizer, context.Context) {
			policy, e := authz.NewListingKitAuthorizer(admins, nil)
			require.NoError(t, e)
			policy.SetRolePolicyReader(modules)
			a, e := New(resolver, policy, db)
			require.NoError(t, e)
			bound, e := a.Bind(ctx, "Bearer fixture-token")
			require.NoError(t, e)
			return a, bound
		}
		admin, bound := bind([]string{identity.UserID})
		_, err := admin.ListStores(bound, scope)
		require.ErrorIs(t, err, c.ErrInvalid)
		first, next, err := admin.StorePage(bound, scope, 1)
		require.NoError(t, err)
		require.Len(t, first, 100)
		require.Equal(t, 2, next)
		last, next, err := admin.StorePage(bound, scope, 6)
		require.NoError(t, err)
		require.Len(t, last, 1)
		require.Zero(t, next)
		id := storeIDs["org-a"]
		require.Equal(t, id, last[0].ID)
		_, err = admin.GetStore(bound, scope, storeIDs["org-b"])
		require.ErrorIs(t, err, c.ErrForbidden)
		current, err := admin.stores(bound, scope, db)
		require.NoError(t, err)
		member, memberCtx := bind(nil)
		_, err = member.GetStore(memberCtx, scope, id)
		require.ErrorIs(t, err, c.ErrForbidden)
		grant := storecenter.MemberStoreGrantCommand{OrganizationID: scope.OrganizationID, StoreID: id, OperationID: uuid.NewString(), MemberID: identity.EffectiveMemberID, Active: true}
		require.ErrorIs(t, current.SetMemberGrant(bound, grant), storecenter.ErrNotFound, "the Cockpit reader cannot grant access")
		writer, err := storecenter.NewMemberScopedStoreRepository(db, memberAuthorization{storecenter.StoreMemberAccess{OrganizationID: scope.OrganizationID, ActorID: "fixture-admin", MemberID: "admin-member", Administrator: true, CanWrite: true}})
		require.NoError(t, err)
		require.NoError(t, writer.SetMemberGrant(bound, grant))
		ref, err := member.GetStore(memberCtx, scope, id)
		require.NoError(t, err)
		require.Equal(t, last[0], ref)
		grant.OperationID = uuid.NewString()
		grant.ExpectedVersion = 1
		grant.Active = false
		require.NoError(t, writer.SetMemberGrant(bound, grant))
		_, err = member.GetStore(memberCtx, scope, id)
		require.ErrorIs(t, err, c.ErrForbidden)
		shops, _, err := member.StorePage(memberCtx, scope, 1)
		require.NoError(t, err)
		require.Empty(t, shops)
		t.Run("the page is rechecked as a page", func(t *testing.T) {
			var reads int
			require.NoError(t, db.Callback().Query().After("gorm:query").Register("test:count-store-queries", func(tx *gorm.DB) {
				if tx.Statement.Table == "workbench_stores" {
					reads++
				}
			}))
			defer db.Callback().Query().Remove("test:count-store-queries")
			_, _, err := admin.StorePage(bound, scope, 1)
			require.NoError(t, err)
			require.LessOrEqual(t, reads, 4, "at most two counts and two bounded reads, independent of page size")
		})
		t.Run("status changed before page recheck", func(t *testing.T) {
			second := resolver.calls + 2
			resolver.beforeResolve = func(call int) {
				if call == second {
					update := db.Exec("UPDATE workbench_stores SET record_status='disabled', version=version+1 WHERE id = ?", id)
					require.NoError(t, update.Error)
					require.EqualValues(t, 1, update.RowsAffected)
					changed, e := records.Get(bound, scope.OrganizationID, id)
					require.NoError(t, e)
					require.Equal(t, storecenter.RecordStatusDisabled, changed.RecordStatus())
				}
			}
			defer func() { resolver.beforeResolve = nil }()
			rows, next, err := admin.StorePage(bound, scope, 6)
			require.Equal(t, second, resolver.calls)
			require.ErrorIs(t, err, c.ErrForbidden)
			require.Empty(t, rows)
			require.Zero(t, next)
		})
	})
}

func (r *resolverFixture) Resolve(_ context.Context, policy httproute.OrganizationAccessPolicy, input workbenchcontext.ResolveInput) (authidentity.AuthenticatedIdentity, error) {
	if policy != httproute.OrganizationAccessPolicyLiveWrite || input.BearerToken != "fixture-token" {
		return r.id, errors.New("fresh boundary absent")
	}
	r.calls++
	if r.beforeResolve != nil {
		r.beforeResolve(r.calls)
	}
	return r.id, nil
}
func TestCockpitEveryReadUsesFreshOriginalMembership(t *testing.T) {
	original := authidentity.AuthenticatedIdentity{UserID: "actor-a", TenantID: "org-a", EffectiveOrganizationID: "org-a", EffectiveMemberID: "member-a", TokenExpiresAt: time.Now().Add(time.Hour), Roles: []string{"listingkit_admin"}}
	resolver := &resolverFixture{id: original}
	a, err := New(resolver, authz.DefaultListingKitAuthorizer(), &gorm.DB{})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(authidentity.WithAuthenticatedIdentity(context.Background(), original), time.Minute)
	defer cancel()
	ctx, err = a.Bind(ctx, "Bearer fixture-token")
	if err != nil {
		t.Fatal(err)
	}
	scope := c.Scope{OrganizationID: "org-a", ActorID: "actor-a"}
	access, err := a.Current(ctx, scope)
	if err != nil || !access.GoalsManage {
		t.Fatalf("current manager denied: %+v %v", access, err)
	}
	resolver.id.Roles = []string{"listingkit_viewer"}
	access, err = a.Current(ctx, scope)
	if err != nil || access.GoalsManage || access.GoalsRead {
		t.Fatalf("stale JWT role retained: %+v %v", access, err)
	}
	resolver.id.EffectiveMemberID = "rejoined-member"
	if _, err = a.Current(ctx, scope); !errors.Is(err, c.ErrForbidden) {
		t.Fatalf("rejoined member inherited session: %v", err)
	}
	resolver.id = original
	resolver.id.EffectiveOrganizationID = "org-b"
	if _, err = a.Current(ctx, scope); !errors.Is(err, c.ErrForbidden) {
		t.Fatalf("cross-org response accepted: %v", err)
	}
	if resolver.calls != 4 {
		t.Fatalf("fresh calls %d", resolver.calls)
	}
	if _, err = a.Current(context.Background(), scope); !errors.Is(err, c.ErrForbidden) {
		t.Fatalf("unbound identity accepted: %v", err)
	}
}
