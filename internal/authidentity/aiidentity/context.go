// Package aiidentity carries provider-neutral AI execution correlation context.
// This package does not authenticate identities or grant authorization; the
// caller must establish and check authority through the existing auth owners.
package aiidentity

import (
	"context"
	"strings"
)

// Identity carries tenant/user scope and execution correlation for AI calls.
// Neither this value nor its presence in a context proves authorization.
type Identity struct {
	AgentRunID     string
	TenantID       string
	UserID         string
	BusinessTaskID string
	TraceID        string
}

type contextKey struct{}

func WithIdentity(ctx context.Context, identity Identity) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	identity.TenantID = strings.TrimSpace(identity.TenantID)
	identity.AgentRunID = strings.TrimSpace(identity.AgentRunID)
	identity.UserID = strings.TrimSpace(identity.UserID)
	identity.BusinessTaskID = strings.TrimSpace(identity.BusinessTaskID)
	identity.TraceID = strings.TrimSpace(identity.TraceID)
	return context.WithValue(ctx, contextKey{}, identity)
}

func FromContext(ctx context.Context) Identity {
	if ctx == nil {
		return Identity{}
	}
	identity, _ := ctx.Value(contextKey{}).(Identity)
	identity.AgentRunID = strings.TrimSpace(identity.AgentRunID)
	identity.TenantID = strings.TrimSpace(identity.TenantID)
	identity.UserID = strings.TrimSpace(identity.UserID)
	identity.BusinessTaskID = strings.TrimSpace(identity.BusinessTaskID)
	identity.TraceID = strings.TrimSpace(identity.TraceID)
	return identity
}
