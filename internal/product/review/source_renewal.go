package review

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
)

// Only returned by the transaction's source read, before any publication,
// proposal or receipt write. Never retry a general denial or a storage error.
var errTransactionProofExpired = errors.New("transaction source proof elapsed")

// ErrAccessUnavailable is emitted by a failed authorization dependency. Only
// an explicit pre-write authorization site can request a new attempt. A store,
// publisher or composite error with the same public cause is never replayed.
var ErrAccessUnavailable = fmt.Errorf("%w: access lookup failed", ErrUnavailable)

// ErrAccessCheckFailed is a known failed lookup without a retry signal.
var ErrAccessCheckFailed = fmt.Errorf("%w: access check failed", ErrUnavailable)
var errRecheckAccess = fmt.Errorf("%w: before write", ErrAccessUnavailable)

func roleReadError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	switch err {
	case authz.ErrRolePolicyReadFailed:
		return ErrAccessCheckFailed
	case context.Canceled, context.DeadlineExceeded:
		return err
	default:
		return ErrUnavailable
	}
}

func accessReadError(err error) error {
	if err == ErrAccessUnavailable {
		return errRecheckAccess
	}
	return err
}

func renewableRead(err error) bool {
	return err == errTransactionProofExpired || err == errRecheckAccess
}

type renewalKey struct{}

// WithRenewalBudget shares one renewal across reads and writes in one
// request, including parallel or nested calls. It never carries grants.
func WithRenewalBudget(ctx context.Context) context.Context {
	if _, ok := ctx.Value(renewalKey{}).(*atomic.Bool); ok {
		return ctx
	}
	return context.WithValue(ctx, renewalKey{}, new(atomic.Bool))
}

// The entire attempt (including Store.Run and the execution gate) must unwind
// before any fresh live authorization. Both attempts share the same deadline.
func withSourceRenewal[T any](ctx context.Context, attempt func(context.Context) (T, error)) (T, error) {
	ctx, cancel := context.WithTimeout(WithRenewalBudget(ctx), Timeout)
	defer cancel()
	result, err := attempt(ctx)
	if !renewableRead(err) {
		return result, err
	}
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok && err == errRecheckAccess {
		return zero, ErrAccessUnavailable
	}
	if !ok || !time.Now().Before(identity.TokenExpiresAt) {
		return zero, ErrForbidden
	}
	used := ctx.Value(renewalKey{}).(*atomic.Bool)
	if !used.CompareAndSwap(false, true) {
		if err == errRecheckAccess {
			return zero, ErrAccessUnavailable
		}
		return zero, ErrUnavailable
	}
	result, err = attempt(sourcing.RequireSameReadRoles(ctx))
	if renewableRead(err) && ctx.Err() != nil {
		return zero, ctx.Err()
	}
	if err == errRecheckAccess {
		return zero, ErrAccessUnavailable
	}
	if err == errTransactionProofExpired {
		return zero, ErrUnavailable
	}
	return result, err
}

// Preserve the not-found/empty distinction while sharing the same retry
// budget as a single protected read.
func withLookupRenewal[T any](ctx context.Context, lookup func(context.Context) (T, bool, error)) (T, bool, error) {
	var found bool
	result, err := withSourceRenewal(ctx, func(ctx context.Context) (T, error) {
		v, ok, e := lookup(ctx)
		found = ok
		return v, e
	})
	return result, found && err == nil, err
}
