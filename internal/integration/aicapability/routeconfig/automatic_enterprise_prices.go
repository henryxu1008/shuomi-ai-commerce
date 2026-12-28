package routeconfiguration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
)

const maintenanceActor = "platform-official-text-prices"

var errPriceUnchanged = errors.New("no publication needed")

// RefreshEnterprisePrices has no model transport or test submission path.
// Missing prices can only be enrolled by the original verified submission.
func (s *PlatformChannels) RefreshEnterprisePrices(ctx context.Context) error {
	p := s.TextTests
	if p == nil || !p.cfg.EnterpriseRates || s.Writer == nil {
		return nil
	}
	head, err := s.enterprisePrices(ctx)
	if err != nil {
		return err
	}
	snapshot := head.Payload.PlatformPrices
	if snapshot == nil {
		return nil
	}
	rows := slices.Clone(snapshot.Automatic)
	if pin := p.cfg.AdoptPriceVersion; pin != "" {
		for _, v := range snapshot.Prices {
			if v.Version == pin && v.Model == miniModel && v.SourceURL == miniPriceSource && findAuto(snapshot, v.PlatformConnectionID, v.Model) == nil {
				rows = append(rows, d.AutomaticTextPrice{ConnectionID: v.PlatformConnectionID, Model: v.Model, PriceID: v.ID, PriceVersion: v.Version})
			}
		}
	}
	var failed error
	for _, row := range rows {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		t, e := s.textTestTarget(ctx, row.ConnectionID, row.Model)
		if e != nil || p.eligible(t, time.Now().UTC()) != "" || row.CredentialRevision != 0 && row.CredentialRevision != t.meta.Revision {
			continue
		}
		allow := func(c context.Context) bool {
			if c.Err() != nil || s.TextTests != p || p.eligible(t, time.Now().UTC()) != "" {
				return false
			}
			current, err := s.textTestTarget(c, row.ConnectionID, row.Model)
			return err == nil && current == t
		}
		r, why := p.rates.Resolve(ctx, t.meta.Provider, t.model, allow)
		if why != "" {
			failed = d.ErrUnavailable
			continue
		}
		k := ai.ScopedCommandID("", "refresh-text-rate", row.ConnectionID, head.ID, row.Model+r.Until.UTC().Format(time.RFC3339Nano))
		if _, e = s.applyEnterprisePrice(ctx, t, r, k, maintenanceActor, renewPrice, allow); e != nil {
			failed = e
		}
	}
	return failed
}

type priceTransaction interface {
	d.CurrentReader
	LockPlatformSettingsOrigin(context.Context, string) (credential.Registration, credential.Metadata, error)
	PublishPriceLink(context.Context, d.Command, func(d.CredentialReader, string) (d.Payload, error)) (d.Revision, error)
}

func (s *PlatformChannels) enterprisePrices(ctx context.Context) (d.Revision, error) {
	service := d.PlatformPricesService{Repository: s.Writer}
	r, err := service.Current(ctx)
	if errors.Is(err, d.ErrNotFound) {
		return d.Revision{ID: d.NoRevision}, nil
	}
	return r, err
}

func findAuto(snapshot *d.PlatformPricesSnapshot, conn, model string) *d.AutomaticTextPrice {
	if snapshot != nil {
		for i := range snapshot.Automatic {
			a := &snapshot.Automatic[i]
			if a.ConnectionID == conn && a.Model == model {
				return a
			}
		}
	}
	return nil
}

type priceWriteMode uint8

const (
	initialPrice priceWriteMode = iota
	renewPrice
	recoverPrice
)

// Initial publication and its authorized continuation share one command key.
// Unattended maintenance may only renew an existing row or the pinned adoption.
func (s *PlatformChannels) applyEnterprisePrice(ctx context.Context, t textTestTarget, r testrates.Observation, key, actor string, mode priceWriteMode, allow func(context.Context) bool) (string, error) {
	refresh := mode == renewPrice
	p := s.TextTests
	if p == nil || s.Writer == nil || !p.cfg.EnterpriseRates || !allow(ctx) || r.EnterpriseMaxInput <= 0 ||
		r.Model != t.model || r.Provider != t.meta.Provider || r.Input <= 0 || r.Output <= 0 || r.Input > 1e12 || r.Output > 1e12 {
		return "", d.ErrNeedsConfiguration
	}
	head, err := s.enterprisePrices(ctx)
	if err != nil {
		return "", err
	}
	old := head.Payload.PlatformPrices
	conn := t.meta.ConnectionID
	valid := func(c context.Context) error {
		now := time.Now().UTC()
		if c.Err() != nil || s.TextTests != p || p.eligible(t, now) != "" || !allow(c) {
			return d.ErrConflict
		}
		if cached, ok := p.rates.Current(t.meta.Provider, t.model, now); !ok || cached != r {
			return d.ErrPublicationExpired
		}
		return nil
	}
	deadline := r.Until
	if p.cfg.Until.Before(deadline) {
		deadline = p.cfg.Until
	}
	raw, _ := json.Marshal([]any{actor, key, head.ID, conn, t.meta.Reference, t.model, t.version, r, refresh, deadline})
	digest := sha256.Sum256(raw)
	cmd := d.Command{Scope: d.PlatformPricesScope(), ActorID: actor, Key: "auto-rate-" + key, Fingerprint: hex.EncodeToString(digest[:]), Input: d.Input{ExpectedRevision: head.ID}, NotAfter: deadline, AuthorizeWrite: valid}
	status := "automatic"
	result, err := s.Writer.Publish(ctx, cmd, func(reader d.CredentialReader, id string) (d.Payload, error) {
		tx, ok := reader.(priceTransaction)
		if !ok {
			return d.Payload{}, d.ErrUnavailable
		}
		reg, m, e := tx.LockPlatformSettingsOrigin(ctx, conn)
		if e != nil || reg.Revision != t.registration || m != t.meta || !reg.Matches(m) || valid(ctx) != nil {
			return d.Payload{}, d.ErrConflict
		}
		// Every registration writer takes this same account lock. The target
		// check also includes the currently saved model and credential versions.
		live, e := s.textTestTarget(ctx, conn, t.model)
		if e != nil || live != t {
			return d.Payload{}, d.ErrConflict
		}
		now := time.Now().UTC()
		observed := r.Until.Add(-time.Minute)
		until := observed.Add(7 * 24 * time.Hour)
		if !r.ValidBefore.IsZero() && r.ValidBefore.Before(until) {
			until = r.ValidBefore
		}
		if !now.Before(until) {
			return d.Payload{}, d.ErrPublicationExpired
		}
		if p.cfg.Until.Before(until) {
			until = p.cfg.Until
		}
		source := sha256.Sum256(append(r.Document[:], r.Detail[:]...))
		a := d.AutomaticTextPrice{ConnectionID: conn, Model: t.model, ModelVersion: t.version, CredentialRevision: m.Revision, MaxInput: r.EnterpriseMaxInput, SourceDigest: hex.EncodeToString(source[:])}
		prior := findAuto(old, conn, t.model)
		if prior != nil && (prior.CredentialRevision != m.Revision && (refresh || !p.cfg.UnifiedText) || prior.ModelVersion != t.version && (prior.Draft != nil || t.source != credential.OfficialMiniTemplate)) {
			return d.Payload{}, d.ErrConflict
		}
		input := d.PlatformPricesInput{ExpectedRevision: head.ID}
		if old != nil {
			input.Prices = slices.Clone(old.Prices)
			input.FX = slices.Clone(old.FX)
			for i := range input.Prices {
				input.Prices[i].Version = ""
			}
			for i := range input.FX {
				input.FX[i].Version = ""
			}
		}
		renew := func(expires time.Time) bool { return expires.Sub(now) < 48*time.Hour && until.After(expires) }
		currency := "USD"
		if t.preset {
			profile, ok := providerpreset.PlatformTextProfile(m.Channel)
			if !ok || profile.BillingService != m.Provider || r.Source != providerpreset.OfficialTextPriceURL(m.Provider) || r.EnterpriseMaxInput < 16384 ||
				refresh && (prior == nil || prior.PresetProtocol != providerpreset.PresetTextPolicy) {
				return d.Payload{}, d.ErrNeedsConfiguration
			}
			a.PresetProtocol = providerpreset.PresetTextPolicy
			currency = profile.Currency
		} else if m.Provider == "bailian" {
			currency = "CNY"
		}
		// Maintenance can renew an existing qualification, never promote an
		// earlier plain-text test. Only a verified structured POST may do that.
		paid := t.source == providerpreset.PlatformBailianTextSetup && p.cfg.BailianEnterpriseText &&
			(!refresh || prior != nil && prior.Draft == nil)
		if paid && r.EnterpriseMaxInput < 16384 {
			return d.Payload{}, d.ErrNeedsConfiguration
		}
		if t.source == "model-draft" || t.source == providerpreset.PlatformBailianTextSetup && !paid {
			status = "draft"
			if refresh && prior == nil {
				return d.Payload{}, d.ErrConflict
			}
			if prior != nil {
				b := prior.Draft
				if b == nil || observed.Before(b.VerifiedAt) {
					return d.Payload{}, d.ErrConflict
				}
				if b.InputText == r.Input && b.OutputText == r.Output && a.MaxInput == prior.MaxInput && !renew(b.EffectiveUntil) {
					return d.Payload{}, errPriceUnchanged
				}
			}
			a.Draft = &d.DraftTextEstimate{Currency: currency, InputText: r.Input, OutputText: r.Output, VerifiedAt: observed, EffectiveUntil: until}
		} else {
			link, linkErr := readPriceLink(ctx, tx, t, reg.Template)
			if linkErr != nil {
				return d.Payload{}, linkErr
			}
			if mode == recoverPrice && (!link.unpriced(t.model) || p.priceBlocksRecovery(old, t)) {
				return d.Payload{}, d.ErrConflict
			}
			row := d.PublishedModelPrice{ID: link.price, PlatformConnectionID: conn, Region: m.Region, Channel: m.Channel, Model: t.model, Provider: m.Provider, ServiceType: "standard-sync", Currency: currency, UsageVersion: ai.ReferenceTextTotalsV1,
				Rates: ai.OfficialModelRates{InputText: r.Input, OutputText: r.Output}, SourceURL: r.Source, VerifiedAt: observed, EffectiveFrom: observed, EffectiveUntil: until}
			switch {
			case link.mini:
				if r.PublicModel != "gpt-5.4-mini" || r.Cached <= 0 || r.Cached > r.Input {
					return d.Payload{}, d.ErrNeedsConfiguration
				}
				row.SourceURL = miniPriceSource
				row.UsageVersion = "openai-text-v1"
				row.Rates.CachedInputText = r.Cached
			case refresh && prior != nil && prior.OpenAIProtocol == ai.PlatformOpenAITextPolicy && prior.OpenAISnapshot != "" && r.ConfirmedSnapshot == "":
				// An omitted alias is neither a confirmed change nor proof for renewal.
				return d.Payload{}, errPriceUnchanged
			case t.enterpriseOpenAI && (!refresh || prior != nil && prior.OpenAIProtocol == ai.PlatformOpenAITextPolicy && prior.OpenAISnapshot == r.Snapshot):
				// Refresh can preserve an exact tested snapshot, never sign another.
				// A changed snapshot falls back to an unqualified price until a new test.
				if !link.registered || r.EnterpriseMaxInput < 16384 || r.Cached < 0 || r.Cached > r.Input {
					return d.Payload{}, d.ErrNeedsConfiguration
				}
				row.UsageVersion = "openai-text-v1"
				row.Rates.CachedInputText = r.Cached
				a.OpenAIProtocol, a.OpenAISnapshot = ai.PlatformOpenAITextPolicy, r.Snapshot
			case m.Provider == "bailian":
				if !paid && (!r.EnterpriseSharedMode || m.Channel != credential.BailianResponsesChannel || t.model != credential.BailianResponsesModel) {
					return d.Payload{}, d.ErrNeedsConfiguration
				}
				row.Provider = "qwen"
			case t.source != "registered-text":
				return d.Payload{}, d.ErrInvalid
			}
			index := -1
			for i, v := range input.Prices {
				if v.PlatformConnectionID == conn && v.Model == t.model && v.Channel == row.Channel || v.ID == link.price {
					if v.ID == link.price && v.Model == t.model && v.PlatformConnectionID == conn && v.Channel == row.Channel && index < 0 {
						index = i
						continue
					}
					status = "pending"
					return d.Payload{}, errPriceUnchanged
				}
			}
			if link.price == "" {
				if refresh || prior != nil && (!paid || prior.Draft == nil || observed.Before(prior.Draft.VerifiedAt)) {
					return d.Payload{}, d.ErrConflict
				}
				row.ID = ai.ScopedCommandID("text-", "auto-price-v1", conn, actor, t.model)
				version, e := link.attach(ctx, tx, cmd, t, row.ID)
				if e != nil {
					return d.Payload{}, e
				}
				if !paid {
					a.ModelVersion = version
				}
				input.Prices = append(input.Prices, row)
			} else {
				if index < 0 {
					return d.Payload{}, d.ErrConflict
				}
				before := old.Prices[index]
				if prior == nil {
					if !link.mini || p.cfg.AdoptPriceVersion == "" || before.Version != p.cfg.AdoptPriceVersion {
						if !now.Before(before.EffectiveFrom) && now.Before(before.EffectiveUntil) {
							status = "manual"
						} else {
							status = "pending"
						}
						return d.Payload{}, errPriceUnchanged
					}
					if !sameOfficialRate(before, row) || now.Before(before.EffectiveFrom) || !now.Before(before.EffectiveUntil) {
						return d.Payload{}, d.ErrConflict
					}
					// Adoption preserves the current immutable version and active quotes.
					if !renew(before.EffectiveUntil) && !before.EffectiveUntil.After(p.cfg.Until) {
						row = input.Prices[index]
					}
				} else {
					if prior.PriceID != before.ID || prior.PriceVersion != before.Version || observed.Before(before.VerifiedAt) {
						return d.Payload{}, d.ErrConflict
					}
					if prior.CredentialRevision == m.Revision && prior.PresetProtocol == a.PresetProtocol && (r.ValidBefore.IsZero() || !before.EffectiveUntil.After(r.ValidBefore)) && sameOfficialRate(before, row) && prior.MaxInput == a.MaxInput && prior.OpenAIProtocol == a.OpenAIProtocol && prior.OpenAISnapshot == a.OpenAISnapshot && !renew(before.EffectiveUntil) {
						return d.Payload{}, errPriceUnchanged
					}
				}
				input.Prices[index] = row
			}
			a.PriceID = row.ID
		}
		snapshot, e := d.FreezePlatformPrices(input, id, old, now)
		if e != nil {
			return d.Payload{}, e
		}
		for _, price := range snapshot.Prices {
			if price.ID == a.PriceID && price.Model == a.Model && price.PlatformConnectionID == conn {
				a.PriceVersion = price.Version
			}
		}
		snapshot.Automatic = slices.DeleteFunc(snapshot.Automatic, func(x d.AutomaticTextPrice) bool { return x.ConnectionID == conn && x.Model == t.model })
		snapshot.Automatic = append(snapshot.Automatic, a)
		if e = snapshot.Validate(now); e != nil {
			return d.Payload{}, e
		}
		return d.Payload{PlatformPrices: &snapshot}, nil
	})
	if errors.Is(err, errPriceUnchanged) {
		return status, nil
	}
	if err != nil {
		return "", err
	}
	if findAuto(result.Payload.PlatformPrices, conn, t.model) == nil {
		return "", d.ErrOutcomeUnknown
	}
	return status, nil
}

func sameOfficialRate(a, b d.PublishedModelPrice) bool {
	a.Version = b.Version
	a.VerifiedAt, a.EffectiveFrom, a.EffectiveUntil = b.VerifiedAt, b.EffectiveFrom, b.EffectiveUntil
	return a == b
}

type priceLink struct {
	channel          d.PlatformChannel
	revision, price  string
	mini, registered bool
}

func readPriceLink(ctx context.Context, tx d.CurrentReader, t textTestTarget, template string) (priceLink, error) {
	l := priceLink{mini: template == credential.OfficialMiniTemplate && t.model == miniModel}
	l.registered = t.preset || template == credential.OfficialMiniTemplate && !l.mini
	conn := t.meta.ConnectionID
	c, rev, e := readPlatformChannelInScope(ctx, tx, conn, l.registered)
	paid := template == providerpreset.PlatformBailianTextSetup && t.source == template
	if (paid || l.mini && t.version == d.NoRevision) && errors.Is(e, d.ErrNotFound) {
		c, rev, e = d.PlatformChannel{ConnectionID: conn, Organizations: []string{}}, d.NoRevision, nil
	}
	if e != nil {
		return l, e
	}
	l.channel, l.revision = c, rev
	if l.mini {
		if len(c.TextModels) > 0 || rev != t.version {
			return l, d.ErrConflict
		}
		l.price = c.PriceID
		return l, nil
	}
	for _, x := range c.TextModels {
		if x.Model == t.model && (paid || x.Version == t.version) {
			l.price = x.PriceID
			return l, nil
		}
	}
	if paid {
		return l, nil
	}
	return l, d.ErrConflict
}

func (l priceLink) attach(ctx context.Context, tx priceTransaction, cmd d.Command, t textTestTarget, priceID string) (string, error) {
	c := l.channel
	cmd.Scope = d.PlatformChannelScope(c.ConnectionID)
	if l.registered {
		cmd.Scope = d.PlatformRegisteredTextScope(c.ConnectionID)
	}
	cmd.Input.ExpectedRevision = l.revision
	if l.price != "" || len(c.Organizations) != 0 {
		return "", d.ErrConflict
	}
	r, err := tx.PublishPriceLink(ctx, cmd, func(_ d.CredentialReader, rev string) (d.Payload, error) {
		v := d.Payload{PlatformChannel: &c}
		if l.mini {
			c.PriceID = priceID
		} else {
			if err := c.SetTextModel(d.PlatformTextModelInput{Model: t.model, PriceID: priceID, Organizations: []string{}}, rev); err != nil {
				return d.Payload{}, err
			}
			if l.registered {
				v.PlatformRegisteredTextCredentialRevision = t.meta.Revision
			}
		}
		return v, c.Validate(t.meta.ConnectionID)
	})
	return r.ID, err
}
