package httpapi

import (
	"context"
	"errors"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
)

type productReviewResolverStub struct {
	mu     sync.Mutex // Concurrent HTTP requests share this recorder.
	policy httproute.OrganizationAccessPolicy
	input  workbenchcontext.ResolveInput
	value  authidentity.AuthenticatedIdentity
	err    error
}

func (stub *productReviewResolverStub) Resolve(_ context.Context, policy httproute.OrganizationAccessPolicy, input workbenchcontext.ResolveInput) (authidentity.AuthenticatedIdentity, error) {
	stub.mu.Lock()
	stub.policy, stub.input = policy, input
	stub.mu.Unlock()
	return stub.value, stub.err
}

func TestProductReviewRequestCapabilityPerformsFreshLiveWriteResolution(t *testing.T) {
	now := time.Date(2026, 9, 10, 1, 0, 0, 0, time.UTC)
	identity := authidentity.AuthenticatedIdentity{
		TenantID: "org", EffectiveOrganizationID: "org", HomeOrganizationID: "home", UserID: "actor",
		Roles: []string{"cached-role"}, OrganizationGrants: []authidentity.OrganizationGrant{{OrganizationID: "org", Roles: []string{"cached-role"}}},
		TokenExpiresAt: now.Add(time.Hour),
	}
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), identity)
	ctx, err := (productReviewCapabilityBinder{now: func() time.Time { return now }}).Bind(ctx, "Bearer request-secret")
	require.NoError(t, err)

	resolver := &productReviewResolverStub{value: authidentity.AuthenticatedIdentity{
		TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", Roles: []string{"fresh-role"}, TokenExpiresAt: identity.TokenExpiresAt,
	}}
	roles, err := (&productReviewLiveOrganizationAccess{resolver: resolver, now: func() time.Time { return now }}).ResolveLiveRoles(ctx, "org", "actor")
	require.NoError(t, err)
	require.Equal(t, []string{"fresh-role"}, roles)
	require.Equal(t, httproute.OrganizationAccessPolicyLiveWrite, resolver.policy)
	require.Equal(t, "request-secret", resolver.input.BearerToken)
	require.Equal(t, "org", resolver.input.RequestedOrganizationID)
	require.Equal(t, "actor", resolver.input.Identity.UserID)
	require.Equal(t, "home", resolver.input.Identity.HomeOrganizationID)
	require.Nil(t, resolver.input.Identity.Roles)
	require.Nil(t, resolver.input.Identity.OrganizationGrants)
}

func TestProductReviewRequestCapabilityRejectsReplayOutsideBoundRequest(t *testing.T) {
	now := time.Date(2026, 9, 10, 1, 0, 0, 0, time.UTC)
	identity := authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", TokenExpiresAt: now.Add(time.Hour)}
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), identity)
	resolver := &productReviewResolverStub{}
	access := &productReviewLiveOrganizationAccess{resolver: resolver, now: func() time.Time { return now }}

	_, err := access.ResolveLiveRoles(ctx, "org", "actor")
	require.ErrorIs(t, err, sourcing.ErrPublicationForbidden)
	ctx, err = (productReviewCapabilityBinder{now: func() time.Time { return now }}).Bind(ctx, "Bearer request-secret")
	require.NoError(t, err)
	_, err = access.ResolveLiveRoles(ctx, "other", "actor")
	require.ErrorIs(t, err, sourcing.ErrPublicationForbidden)

	expired := authidentity.WithAuthenticatedIdentity(context.Background(), authidentity.AuthenticatedIdentity{
		TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", TokenExpiresAt: now,
	})
	_, err = (productReviewCapabilityBinder{now: func() time.Time { return now }}).Bind(expired, "Bearer request-secret")
	require.ErrorIs(t, err, review.ErrForbidden)
	identity.TokenExpiresAt = time.Time{}
	_, err = (productReviewCapabilityBinder{now: func() time.Time { return now }}).Bind(authidentity.WithAuthenticatedIdentity(context.Background(), identity), "Bearer request-secret")
	require.ErrorIs(t, err, review.ErrForbidden, "a durable worker subject cannot become a browser request capability")
}

func TestProductReviewRequestCapabilityMapsLiveRevocation(t *testing.T) {
	now := time.Date(2026, 9, 10, 1, 0, 0, 0, time.UTC)
	identity := authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", TokenExpiresAt: now.Add(time.Hour)}
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), identity)
	ctx, err := (productReviewCapabilityBinder{now: func() time.Time { return now }}).Bind(ctx, "Bearer request-secret")
	require.NoError(t, err)
	resolver := &productReviewResolverStub{err: workbenchcontext.ErrOrganizationAccessRevoked}
	_, err = (&productReviewLiveOrganizationAccess{resolver: resolver, now: func() time.Time { return now }}).ResolveLiveRoles(ctx, "org", "actor")
	require.ErrorIs(t, err, sourcing.ErrPublicationForbidden)
}

func TestProductReviewLiveRolesRejectChangedMembershipWithSameUserAndRoles(t *testing.T) {
	now := time.Now()
	identity := authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", EffectiveMemberID: "original-membership", UserID: "actor", TokenExpiresAt: now.Add(time.Hour)}
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), identity)
	ctx, err := (productReviewCapabilityBinder{now: func() time.Time { return now }}).Bind(ctx, "Bearer request-secret")
	require.NoError(t, err)
	resolved := identity
	resolved.EffectiveMemberID = "rejoined-membership"
	resolved.Roles = []string{"listingkit_operator"}
	resolver := &productReviewResolverStub{value: resolved}
	_, err = (&productReviewLiveOrganizationAccess{resolver: resolver, now: func() time.Time { return now }}).ResolveLiveRoles(ctx, "org", "actor")
	require.ErrorIs(t, err, sourcing.ErrPublicationForbidden)
}

type unavailableReviewRoleReader struct{}

func (unavailableReviewRoleReader) RoleModules(context.Context, string, []string) (map[string][]string, error) {
	return nil, errors.New("cannot read role policy")
}

func TestProductReviewAccessFailureIsNotRevocation(t *testing.T) {
	i := authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member", TokenExpiresAt: time.Now().Add(time.Hour)}
	ctx, err := (productReviewCapabilityBinder{now: time.Now}).Bind(authidentity.WithAuthenticatedIdentity(context.Background(), i), "Bearer fixture")
	require.NoError(t, err)
	permissions, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	permissions.SetRolePolicyReader(unavailableReviewRoleReader{})
	resolver := &productReviewResolverStub{value: i}
	check := func() (authidentity.AuthenticatedIdentity, error) {
		return freshLiveAgentIdentity(ctx, resolver, permissions, func(string) bool { return true })
	}
	for _, tc := range []struct{ cause, want error }{
		{workbenchcontext.ErrAuthorizationDependencyUnavailable, review.ErrUnavailable},
		{workbenchcontext.ErrAuthorizationReadFailed, review.ErrAccessUnavailable},
		{errors.Join(workbenchcontext.ErrAuthorizationReadFailed, workbenchcontext.ErrOrganizationAccessRevoked), review.ErrForbidden},
		{workbenchcontext.ErrOrganizationAccessRevoked, review.ErrForbidden},
		{context.DeadlineExceeded, context.DeadlineExceeded},
		{errors.New("unknown dependency"), review.ErrUnavailable},
	} {
		resolver.err = tc.cause
		got, e := check()
		require.Empty(t, got.UserID)
		require.ErrorIs(t, e, tc.want)
	}
	resolver.err = nil
	resolver.value.Roles = []string{authz.EnterpriseRoleKey("org", 1)}
	_, err = check()
	require.ErrorIs(t, err, review.ErrUnavailable)
	require.NotErrorIs(t, err, review.ErrAccessUnavailable, "an opaque role policy error cannot restart the operation")
	resolver.value.Roles = []string{"listingkit_admin"}
	resolver.value.EffectiveMemberID = "other"
	_, err = check()
	require.ErrorIs(t, err, review.ErrForbidden)
}
