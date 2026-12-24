package routeconfiguration

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
)

// Only this server-composed owner opens the additional ability. The HTTP
// layer must still supply a fresh tenant/member/channels.manage authorization.
func (s *PlatformChannels) OwnedCommerceActionEnabled(org string) bool {
	return s != nil && s.TextTests != nil && s.TextTests.ownedCommerceProject != "" && s.ProjectID == s.TextTests.ownedCommerceProject && credential.ValidID(org) && org != credential.PlatformOwner &&
		s.Management.CanRegister() && s.Reader != nil && s.Catalog != nil && s.Catalog.Managed != nil && s.Catalog.Managed.Metadata != nil && s.Catalog.Managed.Registrations != nil
}

func (s *PlatformChannels) ownedCommerceTestActor(ctx context.Context, op PlatformOpenAITextProbeOperator, authorize func(context.Context) bool) bool {
	return ctx != nil && ctx.Err() == nil && s.OwnedCommerceActionEnabled(op.Organization) && op.Project == s.ProjectID && credential.ValidID(op.Actor) && credential.ValidID(op.Member) && authorize != nil && authorize(ctx)
}

func (s *PlatformChannels) ownedCommerceActionTarget(ctx context.Context, org, conn, model string) (textTestTarget, error) {
	if !s.OwnedCommerceActionEnabled(org) {
		return textTestTarget{}, d.ErrNeedsConfiguration
	}
	a, err := s.readCommerceActionAccount(ctx, org, conn)
	if errors.Is(err, credential.ErrNotFound) {
		return textTestTarget{}, d.ErrNotFound
	}
	if err != nil {
		return textTestTarget{}, err
	}
	t, err := a.modelTarget(model)
	if err != nil {
		return t, err
	}
	if t.source != credential.OfficialMiniTemplate || t.meta.Provider != "openai" || t.meta.BaseURL != credential.OfficialOpenAIBaseURL || !t.meta.OwnedTextAccount() || !t.enterpriseOpenAI {
		return textTestTarget{}, d.ErrNeedsConfiguration
	}
	t.ability = ai.CommerceActionTestAbility
	return t, nil
}

func (p *TextTests) resolveOwnedCommerceAction(ctx context.Context, m credential.Metadata) (credential.Secret, error) {
	reader, ok := p.secrets.(interface {
		ResolveOwnedText(context.Context, credential.Metadata) (credential.Secret, error)
	})
	if !ok || p.ownedCommerceProject == "" || !m.OwnedTextAccount() || m.Provider != "openai" || m.BaseURL != credential.OfficialOpenAIBaseURL {
		return credential.Secret{}, credential.ErrUnavailable
	}
	return reader.ResolveOwnedText(ctx, m)
}

func (p *TextTests) commerceActionQuote(t textTestTarget, key string, r testrates.Observation, op PlatformOpenAITextProbeOperator, owned bool) (textTestQuote, string) {
	m := t.meta
	q := textTestQuote{price: r.Price, currency: "USD", input: ai.CommerceActionTestInput, output: ai.CommerceActionTestOutput}
	if !owned || p.ownedCommerceProject != op.Project || p.ownedCommerceProject == "" || m.OrganizationID != op.Organization || t.source != credential.OfficialMiniTemplate || !m.OwnedTextAccount() || r.Provider != "openai" || r.Model != t.model || r.EnterpriseMaxInput < q.input || r.ImageCandidate {
		return q, "unsupported-protocol"
	}
	if r.Input <= 0 || r.Output <= 0 || r.Cached < 0 || r.Cached > r.Input {
		return q, "price-missing"
	}
	snapshot := r.Snapshot
	if snapshot == "" {
		snapshot = t.model
	}
	if r.ConfirmedSnapshot == "" || r.ConfirmedSnapshot != snapshot {
		return q, "unsupported-protocol"
	}
	cost, ok := ai.TextTestCost(q.input, q.output, 0, r.Input, r.Output, r.Cached)
	if !ok || cost <= 0 || cost > ai.TestAbilityLimit(m.Provider, t.model, t.ability) {
		return q, "over-limit"
	}
	q.wire, ok = governed.NewOwnedCommerceActionTestWire(m.BaseURL, t.model, snapshot)
	if !ok {
		return q, "unsupported-protocol"
	}
	q.worst = cost
	raw, _ := json.Marshal([]any{op, ai.OwnedCommerceActionTestPolicy, key, t.source, m.ConnectionID, m.Revision, t.registration, m.Reference, m.EndpointDigest, t.version, r, q.currency, q.input, q.output, q.worst, q.wire.Digest()})
	q.id = ai.ScopedCommandID("oaip-offer-", ai.OwnedTextTestVersion, op.Organization, op.Actor, string(raw))
	return q, ""
}

// OwnedCommerceActionProof is an internal nonsecret fact from a current
// successful receipt. It never turns a short action probe into a certified
// context/output capacity or a qualified route. Failed/unknown later tests
// invalidate an earlier proof through the original AbilityProof owner.
func (s *PlatformChannels) OwnedCommerceActionProof(ctx context.Context, org, connection, model string) (string, error) {
	t, err := s.ownedCommerceActionTarget(ctx, org, connection, model)
	if err != nil {
		return "", err
	}
	f, ok, err := s.TextTests.ledger.AbilityProof(ctx, t.meta, model, t.version, ai.OwnedCommerceActionTestPolicy, s.ProjectID, t.ability, t.registration)
	if err != nil || !ok {
		return "", err
	}
	q := f.PlatformVerification.TextTest
	if q.Owned == nil || q.Owned.Template != t.source || q.Owned.InferenceSHA != t.meta.EndpointDigest || !q.ReplyOK || q.Owned.Snapshot == "" || !time.Now().Before(f.FinishedAt.Add(24*time.Hour)) {
		return "", nil
	}
	wire, ok := governed.NewOwnedCommerceActionTestWire(t.meta.BaseURL, t.model, q.Owned.Snapshot)
	if !ok || f.InputHash != wire.Digest() {
		return "", nil
	}
	raw, _ := json.Marshal([]any{t.meta.Reference, t.meta.EndpointDigest, t.registration, t.model, t.version, q.Owned.Snapshot, q.Owned.SourceSHA, ai.CommerceDecisionSchema, CommerceDecisionSchemaDigest(), "openai-text-v1", f.InputHash, f.FinishedAt.Unix(), f.InvocationID})
	return ai.ScopedCommandID("ability-", ai.OwnedCommerceActionTestPolicy, org, connection, string(raw)), nil
}

// PendingCommerceActionOptions use the already saved owned model records.
// They are purpose-specific and intentionally non-executable until an actual
// capacity owner can qualify the current strict receipt. Neither other model
// purposes nor ordinary chat receives these provisional references.
func (c *SharedCatalog) PendingCommerceActionOptions(ctx context.Context, org string) ([]d.ModelOption, error) {
	if c == nil || c.Platform == nil || !c.Platform.OwnedCommerceActionEnabled(org) {
		return nil, nil
	}
	s := c.Platform
	regs, err := s.Catalog.Managed.Registrations.Registrations(ctx, org)
	if err != nil {
		return nil, err
	}
	var options []d.ModelOption
	for _, reg := range regs {
		if reg.OrganizationID != org {
			return nil, d.ErrUnavailable
		}
		if reg.Template != credential.OfficialMiniTemplate {
			continue
		}
		a, err := s.readCommerceActionAccount(ctx, org, reg.ConnectionID)
		if errors.Is(err, d.ErrNeedsConfiguration) || errors.Is(err, credential.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, model := range a.drafts.Models {
			proof, err := s.OwnedCommerceActionProof(ctx, org, reg.ConnectionID, model.Model)
			if err != nil {
				return nil, err
			}
			ref := d.OwnedTextReference(org, reg.ConnectionID, model.Model, model.Version, "commerce-action-pending:"+a.meta.Reference)
			if ref.ID == "" {
				return nil, d.ErrUnavailable
			}
			reason := "MODEL_EVIDENCE_MISSING"
			if proof != "" {
				reason = "MODEL_CAPACITY_MISSING"
			}
			options = append(options, d.ModelOption{Reference: ref, Category: d.ModelCategoryText, Source: "enterprise", Channel: a.meta.Channel, ChannelName: a.registration.Name, Model: model.Model, Reason: reason})
		}
	}
	sort.Slice(options, func(i, j int) bool { return options[i].Reference.ID < options[j].Reference.ID })
	return options, nil
}
