package routeconfiguration

import (
	"context"
	"errors"
	"regexp"
	"sync"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	c "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

const solCountExpiryLimit = time.Minute
const solCountRequestTimeout = 3 * time.Second

var solCountOriginalKey = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// OpenAISolCountTarget is a secret-free identity, bound to the already
// enrolled Sol model on the official platform account. Not an access grant.
type OpenAISolCountTarget struct {
	Operator                                                               PlatformOpenAITextProbeOperator
	ConnectionID, CredentialReference, EndpointDigest, ModelVersion, Payer string
	CredentialRevision, RegistrationRevision                               int64
}

func (s *PlatformChannels) ObserveOpenAISolCountTarget(ctx context.Context, op PlatformOpenAITextProbeOperator, connection string, authorize func(context.Context) bool) (OpenAISolCountTarget, error) {
	var z OpenAISolCountTarget
	if !s.openAIProbeActor(op, authorize, ctx) {
		return z, ErrModelQueryForbidden
	}
	if !c.IsRegisteredConnection(connection) {
		return z, d.ErrInvalid
	}
	if s.Catalog == nil || s.Catalog.Managed == nil || s.Catalog.Managed.Registrations == nil || s.Catalog.Managed.Metadata == nil || s.Reader == nil {
		return z, d.ErrUnavailable
	}
	registrations := s.Catalog.Managed.Registrations
	original, err := registrations.Registration(ctx, c.PlatformOwner, connection)
	if err != nil {
		return z, d.ErrNotFound
	}
	target, err := s.openAITextTarget(ctx, connection, governed.OpenAISolCountModel)
	if err != nil {
		return z, err
	}
	if !target.meta.Enabled || !target.meta.KeyPresent || !original.Matches(target.meta) {
		return z, d.ErrConflict
	}
	if _, err = s.currentOpenAIProbeTarget(ctx, op, target, authorize); err != nil {
		return z, err
	}
	fresh, err := registrations.Registration(ctx, c.PlatformOwner, connection)
	if err != nil || fresh != original {
		return z, d.ErrConflict
	}
	if !s.openAIProbeActor(op, authorize, ctx) {
		return z, ErrModelQueryForbidden
	}
	return OpenAISolCountTarget{Operator: op, ConnectionID: connection, CredentialReference: target.meta.Reference, EndpointDigest: target.meta.EndpointDigest,
		ModelVersion: target.model.Version, Payer: aicapability.OpenAITextProbeAccount, CredentialRevision: target.meta.Revision, RegistrationRevision: original.Revision}, nil
}

type OpenAISolCountPlan struct {
	Target              OpenAISolCountTarget
	RequestKey, Version string
	IssuedAt, ExpiresAt time.Time
}

// Resolve is a live, read-only owner lookup. It must verify the caller's
// membership and give the current target and plan revision on each call.
type ResolveOpenAISolCount func(context.Context) (OpenAISolCountTarget, string, error)

// CountOpenAISol is only an injectable seam. No startup or HTTP route installs
// a client. In isolation the implementation is a fake, with no network.
type CountOpenAISol func(context.Context, OpenAISolCountTarget, governed.OpenAISolCountWire) ([]byte, error)

type OpenAISolCountReceipt struct {
	RequestKey, PlanVersion, Status string
	InputTokens                     int64
	CountSHA, CreateSHA             string
	ExpiresAt                       time.Time
}

// OpenAISolCountPreparation lives only with the isolated plan, not a send
// owner or billing grant. One original key can start one operation. A counted
// result cannot feed production bounds, unlock generation, or create offers.
type OpenAISolCountPreparation struct {
	plan    OpenAISolCountPlan
	wire    governed.OpenAISolCountWire
	counter CountOpenAISol
	mu      sync.Mutex
	receipt OpenAISolCountReceipt
}

func NewOpenAISolCountPreparation(plan OpenAISolCountPlan, counter CountOpenAISol) (*OpenAISolCountPreparation, error) {
	t := plan.Target
	op := t.Operator
	if counter == nil || !solCountOriginalKey.MatchString(plan.RequestKey) || !d.ValidFact(plan.Version, 128) ||
		!d.ValidFact(op.Organization, 128) || op.Organization == c.PlatformOwner || !d.ValidFact(op.Project, 128) ||
		!d.ValidFact(op.Actor, 128) || !d.ValidFact(op.Member, 128) || !c.IsRegisteredConnection(t.ConnectionID) ||
		!d.ValidFact(t.CredentialReference, 128) || t.EndpointDigest != governed.EndpointIdentityDigest(c.OfficialOpenAIBaseURL) || t.Payer != aicapability.OpenAITextProbeAccount ||
		!d.ValidFact(t.ModelVersion, 128) || t.CredentialRevision < 1 || t.RegistrationRevision < 1 ||
		plan.IssuedAt.IsZero() || !plan.ExpiresAt.After(plan.IssuedAt) || plan.ExpiresAt.Sub(plan.IssuedAt) > solCountExpiryLimit {
		return nil, d.ErrInvalid
	}
	wire, err := governed.BuildOpenAISolCountWire()
	if err != nil {
		return nil, err
	}
	return &OpenAISolCountPreparation{plan: plan, wire: wire, counter: counter}, nil
}

func (p *OpenAISolCountPreparation) exact(ctx context.Context, op PlatformOpenAITextProbeOperator, key string, resolve ResolveOpenAISolCount) error {
	if p == nil || ctx == nil || resolve == nil || op != p.plan.Target.Operator || key != p.plan.RequestKey {
		return ErrModelQueryForbidden
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	current, version, err := resolve(ctx)
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if current != p.plan.Target || version != p.plan.Version {
		return d.ErrConflict
	}
	return nil
}

func (p *OpenAISolCountPreparation) Receipt(ctx context.Context, op PlatformOpenAITextProbeOperator, key string, resolve ResolveOpenAISolCount) (OpenAISolCountReceipt, error) {
	if err := p.exact(ctx, op, key, resolve); err != nil {
		return OpenAISolCountReceipt{}, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.receipt.Status == "" {
		return OpenAISolCountReceipt{}, d.ErrNotFound
	}
	return p.receipt, nil
}

func (p *OpenAISolCountPreparation) Prepare(ctx context.Context, op PlatformOpenAITextProbeOperator, key string, resolve ResolveOpenAISolCount) (OpenAISolCountReceipt, error) {
	if err := p.exact(ctx, op, key, resolve); err != nil {
		return OpenAISolCountReceipt{}, err
	}
	p.mu.Lock()
	if result := p.receipt; result.Status != "" {
		p.mu.Unlock()
		return result, nil
	}
	now := time.Now()
	if now.Before(p.plan.IssuedAt) || !now.Before(p.plan.ExpiresAt) {
		p.mu.Unlock()
		return OpenAISolCountReceipt{}, d.ErrConflict
	}
	initial := OpenAISolCountReceipt{RequestKey: key, PlanVersion: p.plan.Version, Status: "checking", ExpiresAt: p.plan.ExpiresAt}
	p.receipt = initial
	p.mu.Unlock()

	deadline := now.Add(solCountRequestTimeout)
	if p.plan.ExpiresAt.Before(deadline) {
		deadline = p.plan.ExpiresAt
	}
	bounded, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	type observed struct {
		status string
		count  int64
	}
	done := make(chan observed, 1)
	go func() {
		var result observed
		// No attempt after a stale role, target or plan; no retry even when the
		// original operation failed before the counter took effect.
		if err := p.exact(bounded, op, key, resolve); err != nil {
			result.status = "target-changed"
		} else {
			wire := p.wire
			wire.Body = append([]byte(nil), wire.Body...)
			raw, err := p.counter(bounded, p.plan.Target, wire)
			if err != nil {
				result.status = "count-unavailable"
			} else {
				count, err := governed.ReadOpenAISolCount(raw)
				switch {
				case errors.Is(err, governed.ErrOpenAISolCountLimit):
					result.status = "input-over-limit"
				case err != nil:
					result.status = "invalid-count"
				default:
					result.status, result.count = "counted-no-generation-proof", count
				}
			}
			if p.exact(bounded, op, key, resolve) != nil {
				result = observed{status: "target-changed"}
			}
		}
		done <- result
	}()
	var result observed
	select {
	case result = <-done:
		if bounded.Err() != nil {
			result = observed{status: "count-outcome-unknown"}
		}
	case <-bounded.Done():
		result.status = "count-outcome-unknown"
	}
	receipt := initial
	receipt.Status, receipt.InputTokens = result.status, result.count
	if receipt.InputTokens > 0 {
		receipt.CountSHA, receipt.CreateSHA = p.wire.CountSHA, p.wire.CreateSHA
	}
	p.mu.Lock()
	p.receipt = receipt
	p.mu.Unlock()
	// Detached/expired/rotated callers do not receive stale information. The
	// original local state remains for a later authorized read; never resend.
	if err := p.exact(ctx, op, key, resolve); err != nil {
		return OpenAISolCountReceipt{}, err
	}
	return receipt, nil
}
