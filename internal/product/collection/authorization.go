package collection

import (
	"context"
	"fmt"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
)

// ErrReadAccessUnavailable identifies only an unavailable permissions lookup.
// A missing item, denied membership or invalid policy does not produce it.
var ErrAccessCheckFailed = fmt.Errorf("%w: permission check failed", ErrUnavailable)
var ErrReadAccessUnavailable = fmt.Errorf("%w: read access lookup failed", ErrUnavailable)

type ContextAuthorizer struct {
	live        sourcing.LiveOrganizationAccess
	permissions *authz.ListingKitAuthorizer
	now         func() time.Time
}

func NewContextAuthorizer(live sourcing.LiveOrganizationAccess, permissions *authz.ListingKitAuthorizer) (*ContextAuthorizer, error) {
	if live == nil || permissions == nil {
		return nil, ErrUnavailable
	}
	return &ContextAuthorizer{live: live, permissions: permissions, now: time.Now}, nil
}
func (a *ContextAuthorizer) Authorize(ctx context.Context, permission string) (Scope, error) {
	if ctx != nil && permission == PermissionRead && ctx.Err() != nil {
		return Scope{}, ctx.Err()
	}
	if ctx == nil || ctx.Err() != nil || a == nil || a.live == nil || a.permissions == nil {
		return Scope{}, ErrForbidden
	}
	if permission != PermissionRead && permission != PermissionManage {
		return Scope{}, ErrForbidden
	}
	identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	scope := Scope{OrganizationID: identity.EffectiveOrganizationID, ActorID: identity.UserID, MemberID: identity.EffectiveMemberID}
	if !ok || scope.Validate() != nil || identity.TenantID != scope.OrganizationID || !a.now().Before(identity.TokenExpiresAt) {
		return Scope{}, ErrForbidden
	}
	// Do not promote a denied, expired or cancelled read to a fresh attempt.
	// Keep existing errors for writes and unclassified failures.
	lookupFailure := func(err, lookup, hidden error) error {
		if permission != PermissionRead {
			return hidden
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		switch err {
		case context.Canceled, context.DeadlineExceeded:
			return err
		case lookup, sourcing.ErrAccessCheckFailed:
			if !a.now().Before(identity.TokenExpiresAt) {
				return ErrForbidden
			}
			if err != sourcing.ErrReadAccessUnavailable {
				return ErrAccessCheckFailed
			}
			return ErrReadAccessUnavailable
		default:
			return hidden
		}
	}
	roles, err := a.live.ResolveLiveRoles(ctx, scope.OrganizationID, scope.ActorID)
	if err != nil {
		return Scope{}, lookupFailure(err, sourcing.ErrReadAccessUnavailable, ErrForbidden)
	}
	allowed, err := authz.AuthorizeOrganization(ctx, a.permissions, scope.ActorID, scope.OrganizationID, roles, permission)
	if err != nil {
		return Scope{}, lookupFailure(err, authz.ErrRolePolicyReadFailed, ErrUnavailable)
	}
	if permission == PermissionRead && ctx.Err() != nil {
		return Scope{}, ctx.Err()
	}
	if !allowed || ctx.Err() != nil || !a.now().Before(identity.TokenExpiresAt) {
		return Scope{}, ErrForbidden
	}
	return scope, nil
}
