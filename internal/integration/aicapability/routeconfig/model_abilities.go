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
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/testrates"
)

type DirectoryHint = testrates.DirectoryHint

type AccountAbilities struct {
	CommerceActionTestEnabled bool             `json:"commerceActionTestEnabled,omitempty"`
	CommerceActionCurrent     bool             `json:"commerceActionCurrent,omitempty"`
	CommerceDocumentsPending  bool             `json:"commerceDocumentsPending,omitempty"`
	TextVerified              bool             `json:"textVerified,omitempty"`
	TextPricePending          bool             `json:"textPricePending,omitempty"`
	TextRate                  *DirectoryRate   `json:"textRate,omitempty"`
	PriceUnavailable          bool             `json:"priceUnavailable,omitempty"`
	ConnectionID              string           `json:"connectionId"`
	Model                     string           `json:"model"`
	CredentialRevision        int64            `json:"credentialRevision,string"`
	ModelVersion              string           `json:"modelVersion"`
	Revision                  string           `json:"revision"`
	Available                 []string         `json:"availableOrganizations,omitempty"`
	Text                      bool             `json:"text"`
	Abilities                 []AccountAbility `json:"abilities"`
}

// Directory metadata is a display hint, never test evidence. Keep all
// previously opened abilities visible for withdrawal after a policy change.
func (v *AccountAbilities) projectHints(h DirectoryHint) {
	if h != (DirectoryHint{}) && !h.Text {
		v.Text = false
	}
	// A shared image tariff can be a candidate for both endpoints. Retain
	// existing access for revocation even when only one is verified.
	supports := func(kind string) bool {
		return kind == "generation" && h.Generation || kind == "editing" && h.Editing || kind == "vision" && h.Vision
	}
	v.Abilities = slices.DeleteFunc(v.Abilities, func(a AccountAbility) bool {
		return !a.PricePending && len(a.Organizations) == 0 && (a.Reason == "unsupported-protocol" || a.Reason == "price-missing") && !supports(a.Ability)
	})
	for _, kind := range []string{"generation", "editing", "vision"} {
		if !supports(kind) {
			continue
		}
		if !slices.ContainsFunc(v.Abilities, func(a AccountAbility) bool { return a.Ability == kind }) {
			v.Abilities = append(v.Abilities, AccountAbility{Ability: kind, Reason: "unsupported-protocol", Organizations: []string{}})
		}
	}
}

type AccountAbility struct {
	PresetPrice        *ImagePrice               `json:"presetPrice,omitempty"`
	ImageTokens        *testrates.ImageTokenRate `json:"imageTokens,omitempty"`
	Ability            string                    `json:"ability"`
	Verified           bool                      `json:"verified"`
	PricePending       bool                      `json:"pricePending,omitempty"`
	PublicationBlocked bool                      `json:"publicationBlocked,omitempty"`
	Stale              bool                      `json:"stale,omitempty"`
	Organizations      []string                  `json:"organizations"`
	Proof              string                    `json:"proof,omitempty"`
	Reason             string                    `json:"reason,omitempty"`
	Input              int64                     `json:"inputText,omitempty"`
	Output             int64                     `json:"outputText,omitempty"`
	Image              int64                     `json:"imageMicros,omitempty"`
	Currency           string                    `json:"currency,omitempty"`
}
type AbilityChange struct {
	Model                      string   `json:"model"`
	Ability                    string   `json:"ability"`
	ExpectedRevision           string   `json:"expectedRevision"`
	ExpectedModelVersion       string   `json:"expectedModelVersion"`
	ExpectedCredentialRevision int64    `json:"expectedCredentialRevision,string"`
	ExpectedProof              string   `json:"expectedProof"`
	Organizations              []string `json:"organizations"`
}

func currentAbilities(ctx context.Context, reader d.CurrentReader, conn string) (d.ModelAbilityPublication, string, error) {
	empty := d.ModelAbilityPublication{ConnectionID: conn}
	scope := d.ModelAbilityScope(conn)
	r, e := reader.Current(ctx, scope)
	if errors.Is(e, d.ErrNotFound) {
		return empty, d.NoRevision, nil
	}
	if e != nil {
		return empty, "", e
	}
	p := r.Payload.ModelAbilities
	if r.SchemaVersion != 1 || r.Scope != scope || p == nil || !p.Valid(conn) || r.Payload != (d.Payload{ModelAbilities: p}) {
		return empty, "", d.ErrUnavailable
	}
	return *p, r.ID, nil
}

func (s *PlatformChannels) abilityReceipt(ctx context.Context, t textTestTarget, policy, project string) (ai.InvocationRecord, bool, error) {
	ledger := s.TextTests.ledger
	if t.meta.OrganizationID != cred.PlatformOwner || t.ability == "" {
		return ledger.AbilityProof(ctx, t.meta, t.model, t.version, policy, project, t.ability, t.registration)
	}
	prior, _, err := s.firstTestPriceLink(ctx, t)
	if err != nil {
		return ai.InvocationRecord{}, false, err
	}
	return ledger.PlatformAbilityProof(ctx, t.meta, t.model, t.version, policy, project, t.ability, t.registration, prior)
}

func (s *PlatformChannels) abilityProof(ctx context.Context, t textTestTarget, rate *testrates.Observation) (string, error) {
	proof, _, err := s.mediaProof(ctx, t, rate)
	return proof, err
}

// The grant and any saved choice identify the tested version. Keep the live
// target separate for eligibility, publication and locking checks.
func (s *PlatformChannels) mediaProof(ctx context.Context, t textTestTarget, rate *testrates.Observation) (string, string, error) {
	evidence, err := s.mediaEvidence(ctx, t, rate)
	return evidence.proof, evidence.version, err
}

// A missing alias mapping can suppress a redundant test but must never
// supply the credential for a grant, saved choice or execution.
type mediaEvidence struct {
	proof, version  string
	snapshotPending bool
}

func (s *PlatformChannels) mediaEvidence(ctx context.Context, t textTestTarget, rate *testrates.Observation) (mediaEvidence, error) {
	p := s.TextTests
	m, op := t.meta, p.cfg.Operator
	f, ok, e := s.abilityReceipt(ctx, t, p.cfg.Version, op.Project)
	if e != nil {
		return mediaEvidence{}, d.ErrUnavailable
	}
	if !ok {
		return mediaEvidence{}, nil
	}
	if m.OrganizationID == cred.PlatformOwner && (f.TenantID != op.Organization || f.UserID != op.Actor || f.MemberID != op.Member) {
		return mediaEvidence{}, nil
	}
	if m.OrganizationID != cred.PlatformOwner && (f.PlatformVerification.TextTest.Owned == nil || f.PlatformVerification.TextTest.Owned.Template != t.source) {
		return mediaEvidence{}, nil
	}
	// A nil price is a cheap preliminary filter before fetching public rates.
	snapshot := f.PlatformVerification.TextTest.VisionSnapshot
	if rate != nil && snapshot != t.visionSnapshot(*rate) {
		pending := t.unconfirmedVision(*rate) && snapshot != "" && !p.rates.OwnedTextSnapshotChanged(t.model, snapshot)
		return mediaEvidence{snapshotPending: pending}, nil
	}
	// Only a current, successful receipt reaches this point. Retesting the
	// same wire does not silently withdraw the enterprise's existing grant.
	identity, _ := json.Marshal([]any{m.Reference, m.EndpointDigest, m.Revision, t.registration, t.source, t.model, f.ConfigurationVersion, t.ability, op.Project, p.cfg.Version, f.InputHash, f.PromptVersion, snapshot})
	var frozen []byte
	if t.ability == "vision" && t.preset {
		if rate != nil && !rate.VisionInput {
			return mediaEvidence{}, nil
		}
		wire, ok := governed.NewAbilityProbe(m.Provider, m.BaseURL, t.model, "", "vision")
		if !ok || f.InputHash != wire.Digest() {
			return mediaEvidence{}, nil
		}
	} else if t.presetImage() {
		plan := f.PlatformVerification.TextTest.PresetImage
		if !plan.Matches(m.Provider, t.model, t.ability) || rate != nil && rate.Preset != plan {
			return mediaEvidence{}, nil
		}
		base := m.BaseURL
		if m.OrganizationID != cred.PlatformOwner {
			base = ownedInferenceBase(m)
		}
		wire, ok := governed.NewPresetImageProbe(plan, base)
		if !ok || f.InputHash != wire.Digest() {
			return mediaEvidence{}, nil
		}
		frozen, _ = json.Marshal([]any{plan, d.PresetImageProtocol})
	} else if t.openAIImageTest() {
		e := f.PlatformVerification.TextTest
		if e.ImageSnapshot == "" || rate != nil && (!rate.ImageCandidate || e.ImageSnapshot != rate.Snapshot || e.ImageRates != openAIImageRates(*rate)) {
			return mediaEvidence{}, nil
		}
		wire, ok := governed.NewAbilityProbe(m.Provider, m.BaseURL, t.model, e.ImageSnapshot, t.ability)
		if !ok || f.InputHash != wire.Digest() {
			return mediaEvidence{}, nil
		}
		frozen, _ = json.Marshal([]any{e.ImageRates, e.ImageSnapshot, d.OpenAIAbilityImageProtocol})
	}
	proof := ai.ScopedCommandID("ability-", "ability-proof-v1", m.OrganizationID, m.ConnectionID, string(identity)+string(frozen))
	return mediaEvidence{proof: proof, version: f.ConfigurationVersion}, nil
}

func (t textTestTarget) unconfirmedVision(r testrates.Observation) bool {
	return t.ability == "vision" && t.meta.Provider == "openai" && r.Provider == t.meta.Provider && r.Model == t.model &&
		r.Snapshot == "" && r.ConfirmedSnapshot == ""
}

func (s *PlatformChannels) permitsAbilityPublication(ctx context.Context, kind string, rate testrates.Observation) bool {
	if rate.Preset.Provider != "" {
		p := rate.Preset
		tariff, ok := presetTariff(p, s.publishedImageFX(ctx), true)
		if !ok || !p.Matches(rate.Provider, rate.Model, kind) || s.AbilityMaximumMicropoints < ai.OpenAIImageMaxMicropoints {
			return false
		}
		tariff.PriceVersion = "eligibility"
		cost, err := tariff.ReservationMicropoints(p.Bound)
		return err == nil && cost <= ai.OpenAIImageMaxMicropoints
	}
	if rate.ImageCandidate {
		p, ok := lowImageTariff(rate, s.publishedImageFX(ctx), true)
		if !ok || s.AbilityMaximumMicropoints < ai.OpenAIImageMaxMicropoints {
			return false
		}
		p.PriceVersion = "eligibility"
		est, err := p.ReservationMicropoints(ai.OpenAIImageEstimate(kind == "editing"))
		return err == nil && est <= ai.OpenAIImageMaxMicropoints
	}
	if kind == "vision" {
		return true
	}
	return rate.ImageMicros > 0 && rate.ImageMicros <= s.AbilityMaximumMicropoints/100
}

func (s *PlatformChannels) AccountAbilities(ctx context.Context, op PlatformOpenAITextProbeOperator, conn, model string, owned bool, authorize func(context.Context) bool) (AccountAbilities, error) {
	var zero AccountAbilities
	p := s.TextTests
	allowed := func(c context.Context) bool {
		if p == nil || p != s.TextTests {
			return false
		}
		if owned {
			return s.ownedTestActor(c, op, authorize)
		}
		return s.openAIProbeActor(op, authorize, c) && op == p.cfg.Operator
	}
	if !allowed(ctx) {
		return zero, ErrModelQueryForbidden
	}
	t, err := s.abilityTarget(ctx, op.Organization, conn, model, "", owned)
	if err != nil {
		return zero, err
	}
	m := t.meta
	v := AccountAbilities{ConnectionID: conn, Model: model, CredentialRevision: m.Revision, ModelVersion: t.version, Revision: d.NoRevision, Abilities: []AccountAbility{}}
	var publication d.ModelAbilityPublication
	if !owned {
		publication, v.Revision, err = currentAbilities(ctx, s.Reader, conn)
		if err != nil {
			return zero, err
		}
		if org := s.PresetEnterpriseOrganization(); org != "" {
			v.Available = []string{org}
		}
	}
	live := func(c context.Context) bool {
		if !allowed(c) {
			return false
		}
		now, err := s.abilityTarget(c, op.Organization, conn, model, "", owned)
		return err == nil && now == t
	}
	// Presets must still be enrolled when reading anonymous material.
	// The owned target already enforces the current registration and window.
	canReadPrices := func(c context.Context) bool {
		return live(c) && (owned || m.Provider == "openai" || m.Provider == "bailian" ||
			t.preset && p.eligible(t, s.Catalog.now()) == "")
	}
	// Only the active model is inspected, without reading an API key.
	var hint DirectoryHint
	if s.DirectoryHint != nil {
		hint = s.DirectoryHint(conn, m.Revision, model)
	}
	if hint == (DirectoryHint{}) && !m.OwnedGRSaiImageAccount() {
		var why string
		hint, why = p.rates.PublicHint(ctx, m.Provider, model, canReadPrices)
		v.PriceUnavailable = why == "price-unavailable"
	}
	// A separate generation/editing tariff is not evidence against image input.
	if p.rates.SupportsAbility(m.Provider, "vision") || ai.PresetImageProvider(m.Provider) {
		for _, kind := range []string{"generation", "editing", "vision"} {
			if !p.rates.SupportsAbility(m.Provider, kind) {
				continue
			}
			candidate := s.withAbility(t, kind)
			a := AccountAbility{Ability: kind, Organizations: []string{}}
			var openedProof string
			for _, g := range publication.Grants {
				if g.Model == model && g.Ability == kind {
					openedProof = g.Proof
					a.Organizations = append(a.Organizations, g.Organization)
				}
			}
			rate, why := p.rates.ResolveAbility(ctx, m.Provider, model, kind, canReadPrices)
			// A settled test can survive a missing document. Only the normal
			// current-price path below can populate Verified and Proof.
			if why == "price-missing" || why == "price-unavailable" {
				a.PricePending = s.abilityRateEvidence(ctx, candidate).id != ""
			}
			if rate.ImageCandidate {
				if !a.PricePending && rate.ImageTokens != (testrates.ImageTokenRate{}) {
					a.ImageTokens = &rate.ImageTokens
					a.Currency = "USD"
				}
			}
			if why != "" {
				if why == "price-unavailable" {
					v.PriceUnavailable = true
				}
				// A failed attempt at finding an image or vision price
				// is not evidence that the model supports that modality.
				if !a.PricePending && len(a.Organizations) == 0 && !rate.ImageCandidate && !(kind == "vision" && hint.Vision) {
					continue
				}
				a.Reason = "price-missing"
				if why == "unsupported-protocol" {
					a.Reason = why
				}
			} else {
				q, reason := p.quoteFor(candidate, "preview", rate, op, owned)
				a.Input, a.Output, a.Image, a.Currency = rate.Input, rate.Output, rate.ImageMicros, q.currency
				if rate.Preset.Valid() {
					pr := imagePrice(rate.Preset)
					a.PresetPrice = &pr
				}
				if candidate.controlledImage() && s.openAIImageStopped(ctx, m) {
					reason = "image-spend-stopped"
				}
				a.Reason = reason
				a.PublicationBlocked = !owned && !s.permitsAbilityPublication(ctx, kind, rate)
				if reason == "" && (rate.ImageCandidate || rate.Preset.Valid()) && a.PublicationBlocked {
					a.Reason = "image-fx-unavailable"
				}
				if reason == "" {
					evidence, err := s.mediaEvidence(ctx, candidate, &rate)
					if err != nil {
						return zero, err
					}
					if evidence.snapshotPending {
						a.PricePending, a.Reason = true, "price-missing"
						a.Input, a.Output, a.Currency = 0, 0, ""
					}
					a.Proof = evidence.proof
					a.Verified = a.Proof != ""
				}
			}
			a.Stale = len(a.Organizations) > 0 && (a.Proof != openedProof || a.PublicationBlocked)
			v.Abilities = append(v.Abilities, a)
		}
	}
	// Use the same local evidence as the list, after the authorized detail
	// read. Keep a withdrawn or unpriced grant visible for removal.
	categories := s.modelCategories(ctx, []categoryModel{{target: t, text: s.hasPublishedTextPrice(ctx, t)}})[model]
	hint = DirectoryHint{Text: slices.Contains(categories, "text"), Vision: slices.Contains(categories, "vision"),
		Generation: slices.Contains(categories, "generation"), Editing: slices.Contains(categories, "editing")}
	if !owned && hint.Text && p.eligible(t, s.Catalog.now()) == "" && ai.TestAbilityLimit(m.Provider, model, "") > 0 {
		var rate *testrates.Observation
		if r, ok := p.rates.CurrentAbility(m.Provider, model, "", s.Catalog.now()); ok {
			rate = &r
		}
		v.TextVerified, err = s.testVerified(ctx, t, rate)
		if err != nil {
			return zero, err
		}
		if p.platformCommerceEnabled(t, s.Catalog.now()) && p.ownedCommerceProject == s.ProjectID {
			v.CommerceActionTestEnabled = true
			candidate := s.withAbility(t, ai.CommerceActionTestAbilityV2)
			q, err := s.commerceTestQualification(ctx, candidate, "")
			if err != nil {
				return zero, err
			}
			v.CommerceActionCurrent = q.BoundEvidenceVersion != ""
			v.CommerceDocumentsPending = v.CommerceActionCurrent
			if q.Ready && q.CommerceConfiguration != nil {
				_, _, available := s.Catalog.CommerceExecutionDocumentsCurrent(*q.CommerceConfiguration)
				v.CommerceDocumentsPending = !available
			}
		}
	}
	v.Text = hint.Text
	v.projectHints(hint)
	if owned {
		v.projectOwnedTextPrice(ctx, s, t, op)
		v.Text = v.Text || v.TextPricePending || v.TextRate != nil
	}
	if !live(ctx) {
		return zero, d.ErrConflict
	}
	return v, nil
}

func (s *PlatformChannels) PublishAbility(ctx context.Context, op PlatformOpenAITextProbeOperator, conn, key string, in AbilityChange, authorize func(context.Context) bool) error {
	p := s.TextTests
	live := func(c context.Context) error {
		if p == nil || p != s.TextTests || !s.openAIProbeActor(op, authorize, c) || op != p.cfg.Operator {
			return ErrModelQueryForbidden
		}
		return nil
	}
	if e := live(ctx); e != nil {
		return e
	}
	if s.Writer == nil || s.Reader == nil {
		return d.ErrUnavailable
	}
	org := s.PresetEnterpriseOrganization()
	if !cred.IsRegisteredConnection(conn) || !ai.ValidRegisteredPlatformTextModel(in.Model) || !ai.ValidOpenAIResponsesRequestKey(key) || !ValidMediaAbility(in.Ability) || in.Organizations == nil || len(in.Organizations) > 1 || !d.ValidFact(in.ExpectedRevision, 128) || !d.ValidFact(in.ExpectedModelVersion, 128) || in.ExpectedCredentialRevision <= 0 {
		return d.ErrInvalid
	}
	grant := len(in.Organizations) > 0
	if grant && (org == "" || in.Organizations[0] != org || in.ExpectedProof == "") {
		return ErrModelQueryForbidden
	}
	scope := d.ModelAbilityScope(conn)
	raw, _ := json.Marshal([]any{op, conn, in})
	hash := sha256.Sum256(raw)
	cmd := d.Command{Scope: scope, ActorID: op.Actor, Key: key, Fingerprint: hex.EncodeToString(hash[:]), AuthorizeWrite: live, Input: d.Input{ExpectedRevision: in.ExpectedRevision}}
	var rate testrates.Observation
	if grant {
		// Never fetch a price under the publication transaction's locks.
		t, err := s.abilityTarget(ctx, op.Organization, conn, in.Model, in.Ability, false)
		if err != nil {
			return err
		}
		var why string
		rate, why = p.rates.ResolveAbility(ctx, t.meta.Provider, in.Model, in.Ability, func(c context.Context) bool { return live(c) == nil })
		if why != "" {
			return d.ErrNeedsConfiguration
		}
	}
	_, e := s.Writer.Publish(ctx, cmd, func(tx d.CredentialReader, id string) (d.Payload, error) {
		var z d.Payload
		tr, ok := tx.(interface {
			d.CurrentReader
			LockPlatformSettingsOrigin(context.Context, string) (cred.Registration, cred.Metadata, error)
		})
		if !ok {
			return z, d.ErrUnavailable
		}
		reg, m, err := tr.LockPlatformSettingsOrigin(ctx, conn)
		if err != nil {
			return z, err
		}
		if err = live(ctx); err != nil {
			return z, err
		}
		if m.Revision != in.ExpectedCredentialRevision || !reg.Matches(m) {
			return z, d.ErrConflict
		}
		next, rev, err := currentAbilities(ctx, tr, conn)
		if err != nil {
			return z, err
		}
		if rev != in.ExpectedRevision {
			return z, d.ErrConflict
		}
		next.Grants = slices.DeleteFunc(slices.Clone(next.Grants), func(g d.ModelAbilityGrant) bool { return g.Model == in.Model && g.Ability == in.Ability })
		if grant {
			locked := *s
			locked.Reader = tr
			t, err := locked.abilityTarget(ctx, op.Organization, conn, in.Model, in.Ability, false)
			if err != nil || t.meta != m || t.registration != reg.Revision || t.version != in.ExpectedModelVersion || !p.cfg.unifiedAccount(m, time.Now()) {
				return z, d.ErrConflict
			}
			proof, err := locked.abilityProof(ctx, t, &rate)
			if err != nil {
				return z, err
			}
			current, valid := p.rates.CurrentAbility(m.Provider, t.model, t.ability, time.Now())
			if !valid || current != rate || proof != in.ExpectedProof {
				return z, d.ErrConflict
			}
			if _, why := p.quoteFor(t, key, rate, op, false); why != "" || !s.permitsAbilityPublication(ctx, t.ability, rate) || t.controlledImage() && s.openAIImageStopped(ctx, m) {
				return z, d.ErrNeedsConfiguration
			}
			next.Grants = append(next.Grants, d.ModelAbilityGrant{Model: t.model, Ability: t.ability, Organization: org, Version: id, Proof: proof})
		}
		if !next.Valid(conn) {
			return z, d.ErrInvalid
		}
		return d.Payload{ModelAbilities: &next}, nil
	})
	return e
}
