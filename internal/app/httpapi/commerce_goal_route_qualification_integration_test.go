//go:build integration

package httpapi

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	q "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

func (r goalRouteAccounts) qualify(t *testing.T) {
	t.Helper()
	c := r.f.platform.Catalog
	for _, ref := range []d.ModelBindingReference{r.platformRef, r.ownedRef} {
		b, err := c.QualifyExplicitText(t.Context(), "B", ref)
		require.NoError(t, err)
		require.True(t, b.Ready, b.Reason)
		p := b.TextProfiles[string(ai.OperationAIWorkbenchChatPlan)]
		require.Equal(t, ai.PlatformOpenAITextPolicy, p.AdapterPolicyVersion)
		owner, price := cred.PlatformOwner, b.Price.PriceVersion
		if p.BillingMode == ai.ModelUsageOnly {
			owner = "B"
			price = string(ai.ModelUsageOnly)
		}
		// The only extra fixture admission is a synthetic strict-envelope proof
		// pin. Account identity, terms, tariff and base text proof are real owners.
		c.CommerceDecisionEvidence = append(c.CommerceDecisionEvidence, q.CommerceDecisionEvidence{
			OrganizationID: "B", CredentialOwner: owner, Reference: ref, ConnectionID: p.ConnectionID, CredentialReference: p.CredentialVersion, Model: p.ModelID, Protocol: "openai-responses", SchemaVersion: ai.CommerceDecisionSchema, SchemaSHA256: q.CommerceDecisionSchemaDigest(), UsageMappingVersion: p.UsageMappingVersion, ProofSHA256: strings.Repeat("d", 64),
			Capacity: ai.TextCapacityEvidence{Version: "qualified-bounds-v1", PriceVersion: price, EndpointDigest: p.EndpointIdentityDigest, ValidUntil: time.Now().Add(time.Hour).Unix(), ContextTokens: 64000, InputTokens: 16000, OutputTokens: 256, WireBytes: 8192, ContextFraming: 8, BillingFraming: 8, OutputIncludesReasoning: true},
		})
	}
	require.NoError(t, q.ValidateCommerceDecisionEvidence(c.CommerceDecisionEvidence))
}
func (r goalRouteAccounts) choose(t *testing.T, ref d.ModelBindingReference) d.ModelQualification {
	t.Helper()
	const op = string(ai.OperationCommerceGoalDecision)
	s := r.f.service
	v, err := s.ModelPurposes(t.Context(), "B", op)
	require.NoError(t, err)
	for _, opt := range v.Options {
		if opt.Reference != ref {
			continue
		}
		require.True(t, opt.Ready, opt.Reason)
		require.NotEmpty(t, opt.Quote)
		_, err = s.ChooseModelPurpose(t.Context(), "B", "admin", uuid.NewString(), d.ModelPurposeInput{ExpectedRevision: v.Revision, Purpose: op, Reference: &ref, Quote: opt.Quote}, func(context.Context) error { return nil })
		require.NoError(t, err)
		q, _, err := s.CommerceDecisionRoute(t.Context(), "B")
		require.NoError(t, err)
		require.True(t, q.Ready)
		require.Equal(t, ref, q.Reference)
		return q
	}
	t.Fatalf("registered reference missing from decision options: %+v", v.Options)
	return d.ModelQualification{}
}
