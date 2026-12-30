package review

import (
	"context"
	"errors"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
)

// Only returned by the transaction's source read, before any publication,
// proposal or receipt write. Never retry a general denial or a storage error.
var errTransactionProofExpired = errors.New("transaction source proof elapsed")

// The entire attempt (including Store.Run and the execution gate) must unwind
// before any fresh live authorization. Both attempts share the same deadline.
func withSourceRenewal[T any](ctx context.Context, attempt func(context.Context) (T, error)) (T, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	result, err := attempt(ctx)
	if err != errTransactionProofExpired {
		return result, err
	}
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	identity, ok := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !ok || !time.Now().Before(identity.TokenExpiresAt) {
		return zero, ErrForbidden
	}
	result, err = attempt(sourcing.RequireSameReadRoles(ctx))
	if err == errTransactionProofExpired {
		return zero, ErrUnavailable
	}
	return result, err
}
