package routeconfiguration

import (
	"context"
	"errors"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
)

type PendingTextPrice struct {
	Model        string `json:"model"`
	ModelVersion string `json:"modelVersion"`
}

// Recovery may finish a structured Bailian test's original draft promotion.
// A published row always wins, even if an older estimate still exists.
func (p *TextTests) priceBlocksRecovery(book *d.PlatformPricesSnapshot, t textTestTarget) bool {
	if book == nil {
		return false
	}
	m := t.meta
	for _, row := range book.Prices {
		if row.PlatformConnectionID == m.ConnectionID && row.Model == t.model {
			return true
		}
	}
	a := findAuto(book, m.ConnectionID, t.model)
	if a == nil {
		return false
	}
	return !p.cfg.BailianEnterpriseText || t.source != providerpreset.PlatformBailianTextSetup ||
		m.Channel != t.source || m.Provider != cred.BailianResponsesProvider || a.CredentialRevision != m.Revision ||
		a.ModelVersion != t.version || a.Draft == nil || a.Draft.Currency != "CNY" || a.PriceID != "" || a.PriceVersion != ""
}

func (l priceLink) unpriced(model string) bool {
	if l.price != "" || l.channel.PriceID != "" || len(l.channel.Organizations) != 0 {
		return false
	}
	for _, m := range l.channel.TextModels {
		if m.Model == model {
			return m.PriceID == "" && len(m.Organizations) == 0
		}
	}
	return true // Fixed Mini or a qualified Bailian registration without a channel row.
}

func (p *TextTests) recoverable(t textTestTarget) bool {
	return t.meta.OrganizationID == cred.PlatformOwner && t.ability == "" && p.eligible(t, time.Now().UTC()) == "" &&
		(t.preset || t.enterpriseOpenAI || t.source == cred.OfficialMiniTemplate && t.model == miniModel ||
			t.source == providerpreset.PlatformBailianTextSetup && p.cfg.BailianEnterpriseText)
}

// Only the most recent settled test can finish its own price publication.
// Neither real chat evidence nor a capability or predecessor receipt suffices.
func (p *TextTests) priceProof(ctx context.Context, t textTestTarget) (*ai.TextTestEvidence, error) {
	f, ok, err := p.ledger.PlatformTextTestProof(ctx, t.meta, t.model, t.version, p.cfg.Version, p.cfg.Operator.Project, t.registration, "", "")
	if err != nil || !ok || !p.matchesPlatformTextTest(t, f) {
		return nil, err
	}
	return f.PlatformVerification.TextTest, nil
}

func (s *PlatformChannels) priceOperator(op PlatformOpenAITextProbeOperator) bool {
	p := s.TextTests
	return p != nil && p.cfg.EnterpriseRates && p.cfg.Operator == op && p.ledger != nil && p.rates != nil && s.Writer != nil && s.Reader != nil
}

// ProjectPendingTextPrices is a local read. Never look up public prices, expose
// receipt keys, or make a publication during list, test replay or receipt GET.
func (s *PlatformChannels) ProjectPendingTextPrices(ctx context.Context, op PlatformOpenAITextProbeOperator, rows []PlatformChannelView) {
	if !s.priceOperator(op) {
		return
	}
	head, err := s.enterprisePrices(ctx)
	if err != nil {
		return
	}
	for i, row := range rows {
		for _, model := range platformCategoryModels(row) {
			candidate := model.target
			conn := candidate.meta.ConnectionID
			if len(rows[i].PendingTextPrices) >= 128 || ctx.Err() != nil {
				break
			}
			if s.TextTests.priceBlocksRecovery(head.Payload.PlatformPrices, candidate) {
				continue
			}
			t, err := s.textTestTarget(ctx, conn, candidate.model)
			if err != nil || t.meta != candidate.meta || t.registration != candidate.registration || t.version != candidate.version || !s.TextTests.recoverable(t) {
				continue
			}
			proof, err := s.TextTests.priceProof(ctx, t)
			if err != nil || proof == nil {
				continue
			}
			if rate, ok := s.TextTests.rates.Current(t.meta.Provider, t.model, time.Now().UTC()); ok && snapshotChanged(proof.TextSnapshot, rate) {
				continue
			}
			link, err := readPriceLink(ctx, s.Reader, t, row.Connection.Registration.Template)
			if err == nil && link.unpriced(t.model) {
				rows[i].PendingTextPrices = append(rows[i].PendingTextPrices, PendingTextPrice{t.model, t.version})
			}
		}
	}
}

// A vendor response without a distinct alias is pinned to the exact model ID.
func textSnapshot(rate testrates.Observation) string {
	if rate.Snapshot != "" {
		return rate.Snapshot
	}
	return rate.Model
}

// An omitted snapshot in a public document is not a confirmed alias change.
func snapshotChanged(previous string, rate testrates.Observation) bool {
	return previous != "" && rate.ConfirmedSnapshot != "" && previous != rate.ConfirmedSnapshot
}

// Without explicit snapshot evidence, require the exact original offer. Its
// expiry is used only for comparison, never to authorize a new price.
func (p *TextTests) matchesPriceSnapshot(t textTestTarget, e *ai.TextTestEvidence, rate testrates.Observation) bool {
	if !t.enterpriseOpenAI {
		return true
	}
	if e.TextSnapshot != "" {
		if rate.ConfirmedSnapshot != "" {
			return rate.ConfirmedSnapshot == e.TextSnapshot && textSnapshot(rate) == e.TextSnapshot
		}
		if e.TextSnapshot != t.model || rate.Snapshot != "" || rate.PublicModel != t.model {
			return false
		}
	}
	rate.Until = e.Expires
	original, reason := p.quote(t, e.RequestKey, rate)
	return reason == "" && original.id == e.OfferID
}

// Read both current sides after races, lost responses or duplicate requests.
// Only the exact original first-link transition may span a version change.
func (s *PlatformChannels) priceState(ctx context.Context, t textTestTarget, expected string, book *d.PlatformPricesSnapshot) string {
	template := t.source
	if t.enterpriseOpenAI {
		template = cred.OfficialMiniTemplate
	}
	link, err := readPriceLink(ctx, s.Reader, t, template)
	if err != nil {
		return "pending"
	}
	a := findAuto(book, t.meta.ConnectionID, t.model)
	if t.version != expected {
		prior, _, err := s.firstTestPriceLink(ctx, t)
		if err != nil {
			return "pending"
		}
		if prior != expected {
			return "changed"
		}
	}
	if a != nil && a.Draft == nil && a.PriceID != "" && a.PriceID == link.price && a.ModelVersion == t.version && a.CredentialRevision == t.meta.Revision {
		return "linked"
	}
	if !link.unpriced(t.model) || s.TextTests.priceBlocksRecovery(book, t) {
		return "conflict"
	}
	if expected != t.version {
		return "changed"
	}
	return ""
}

// RecoverTextPrice has no model transport or credential lookup. The client
// supplies current identity guards only. The original charge and price keys
// are selected from the ledger by the server.
func (s *PlatformChannels) RecoverTextPrice(ctx context.Context, op PlatformOpenAITextProbeOperator, conn string, in PendingTextPrice, revision int64, authorize func(context.Context) bool) (TextTestView, error) {
	v := TextTestView{ConnectionID: conn, Model: in.Model, ModelVersion: in.ModelVersion, CredentialRevision: revision, Status: "pending"}
	if !s.openAIProbeActor(op, authorize, ctx) || !s.priceOperator(op) {
		return v, ErrModelQueryForbidden
	}
	if !cred.IsRegisteredConnection(conn) || !ai.ValidRegisteredPlatformTextModel(in.Model) || !d.ValidFact(in.ModelVersion, 128) || revision <= 0 {
		return v, d.ErrInvalid
	}
	p := s.TextTests
	readState := func() (textTestTarget, string) {
		t, err := s.textTestTarget(ctx, conn, in.Model)
		if err != nil || t.meta.Revision != revision || !p.recoverable(t) {
			return t, "changed"
		}
		head, err := s.enterprisePrices(ctx)
		if err != nil {
			return t, "pending"
		}
		return t, s.priceState(ctx, t, in.ModelVersion, head.Payload.PlatformPrices)
	}
	state := func() (textTestTarget, string) {
		t, status := readState()
		// A concurrent first link can commit between reading the book and
		// reading its channel. Reconcile both before returning a conflict.
		if status == "conflict" {
			return readState()
		}
		return t, status
	}
	t, status := state()
	if status != "" {
		v.Status = status
		return v, nil
	}
	e, err := p.priceProof(ctx, t)
	if err != nil {
		return v, nil
	}
	if e == nil {
		v.Status = "changed"
		return v, nil
	}
	if _, err = s.Writer.Receipt(ctx, d.PlatformPricesScope(), "auto-rate-"+e.RequestKey); !errors.Is(err, d.ErrNotFound) {
		if err == nil {
			_, v.Status = state()
			if v.Status == "" {
				v.Status = "conflict"
			}
		}
		return v, nil
	}
	live := func(c context.Context) bool {
		if s.TextTests != p || !s.openAIProbeActor(op, authorize, c) || !p.recoverable(t) {
			return false
		}
		target, err := s.textTestTarget(c, conn, in.Model)
		return err == nil && target == t
	}
	rate, why := p.rates.Resolve(ctx, t.meta.Provider, t.model, live)
	if why != "" {
		return v, nil
	}
	if !p.matchesPriceSnapshot(t, e, rate) {
		v.Status = "unconfirmed"
		if snapshotChanged(e.TextSnapshot, rate) {
			v.Status = "changed"
		}
		return v, nil
	}
	current := func(c context.Context) bool {
		if !live(c) {
			return false
		}
		proof, err := p.priceProof(c, t)
		return err == nil && proof != nil && proof.RequestKey == e.RequestKey && proof.OfferID == e.OfferID && proof.TextSnapshot == e.TextSnapshot
	}
	// A publish error may mean either rollback or a lost acknowledgement.
	// Report success only from current durable state, never the attempted write.
	_, _ = s.applyEnterprisePrice(ctx, t, rate, e.RequestKey, op.Actor, recoverPrice, current)
	if !s.openAIProbeActor(op, authorize, ctx) {
		return v, ErrModelQueryForbidden
	}
	_, status = state()
	if status != "" {
		v.Status = status
	}
	return v, nil
}
