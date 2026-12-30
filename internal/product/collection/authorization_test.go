package collection

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/stretchr/testify/require"
)

type liveAccess func(context.Context, string, string) ([]string, error)

func (f liveAccess) ResolveLiveRoles(ctx context.Context, org, actor string) ([]string, error) {
	return f(ctx, org, actor)
}
func TestContextAuthorizationRechecksTokenAfterLiveResolution(t *testing.T) {
	now := time.Now()
	permissions, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	authorizer, err := NewContextAuthorizer(liveAccess(func(context.Context, string, string) ([]string, error) {
		now = now.Add(time.Minute)
		return []string{"listingkit_admin"}, nil
	}), permissions)
	require.NoError(t, err)
	authorizer.now = func() time.Time { return now }
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", EffectiveMemberID: "member", UserID: "actor", TokenExpiresAt: now.Add(10 * time.Second)})
	_, err = authorizer.Authorize(ctx, PermissionManage)
	require.ErrorIs(t, err, ErrForbidden)
	authorizer.live = liveAccess(func(context.Context, string, string) ([]string, error) { return nil, errors.New("revoked") })
	_, err = authorizer.Authorize(ctx, PermissionRead)
	require.ErrorIs(t, err, ErrForbidden)
}

func TestReadItemKeepsOnlyLiveAccessFailuresDistinct(t *testing.T) {
	permissions, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	i := authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", EffectiveMemberID: "member", UserID: "actor", TokenExpiresAt: time.Now().Add(time.Hour)}
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), i)
	for _, tc := range []struct {
		name      string
		err, want error
	}{
		{"temporary", sourcing.ErrReadAccessUnavailable, ErrReadAccessUnavailable},
		{"mixed", errors.Join(sourcing.ErrReadAccessUnavailable, sourcing.ErrPublicationForbidden), ErrForbidden},
		{"unavailable", sourcing.ErrSourcePublicationUnavailable, ErrForbidden},
		{"denied", sourcing.ErrPublicationForbidden, ErrForbidden},
		{"deadline", context.DeadlineExceeded, context.DeadlineExceeded},
		{"canceled", context.Canceled, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			authorizer, err := NewContextAuthorizer(liveAccess(func(context.Context, string, string) ([]string, error) { return nil, tc.err }), permissions)
			require.NoError(t, err)
			_, err = authorizer.Authorize(ctx, PermissionRead)
			require.Equal(t, tc.want, err)
			if err == ErrReadAccessUnavailable {
				require.ErrorIs(t, err, ErrUnavailable)
			}
		})
	}
}

type readPolicyFailure struct{ malformed bool }

func (p readPolicyFailure) RoleModules(context.Context, string, []string) (map[string][]string, error) {
	if p.malformed {
		return map[string][]string{"unrequested-role": {"acquisition"}}, nil
	}
	return nil, errors.New("temporary read failure")
}
func TestReadItemDistinguishesRolePolicyFailureFromInvalidPolicy(t *testing.T) {
	permissions, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	i := authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", EffectiveMemberID: "member", UserID: "actor", TokenExpiresAt: time.Now().Add(time.Hour)}
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), i)
	authorizer, err := NewContextAuthorizer(liveAccess(func(context.Context, string, string) ([]string, error) {
		return []string{authz.EnterpriseRoleKey("org", 1)}, nil
	}), permissions)
	require.NoError(t, err)
	permissions.SetRolePolicyReader(readPolicyFailure{})
	_, err = authorizer.Authorize(ctx, PermissionRead)
	require.Equal(t, ErrReadAccessUnavailable, err)
	permissions.SetRolePolicyReader(readPolicyFailure{malformed: true})
	_, err = authorizer.Authorize(ctx, PermissionRead)
	require.Equal(t, ErrUnavailable, err)
}

func TestCollectionAccessLookupExpiryAndCancelDoNotSignalRetry(t *testing.T) {
	now := time.Now()
	permissions, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	i := authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", EffectiveMemberID: "member", UserID: "actor", TokenExpiresAt: now.Add(time.Minute)}
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), i)
	canceled, cancel := context.WithCancel(ctx)
	defer cancel()
	authorizer, err := NewContextAuthorizer(liveAccess(func(context.Context, string, string) ([]string, error) {
		return nil, sourcing.ErrReadAccessUnavailable
	}), permissions)
	require.NoError(t, err)
	authorizer.now = func() time.Time { return now }
	_, err = authorizer.Authorize(ctx, PermissionManage)
	require.Equal(t, ErrForbidden, err)
	cancel()
	_, err = authorizer.Authorize(canceled, PermissionRead)
	require.Equal(t, context.Canceled, err)
	authorizer.live = liveAccess(func(context.Context, string, string) ([]string, error) {
		now = i.TokenExpiresAt
		return nil, sourcing.ErrReadAccessUnavailable
	})
	_, err = authorizer.Authorize(ctx, PermissionRead)
	require.Equal(t, ErrForbidden, err)
}
