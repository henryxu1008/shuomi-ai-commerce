package routeconfig

import (
	"context"
	"errors"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"net/url"
	"slices"
	"strings"
	"time"
)

const PlatformPricesCapability = "ai.models.official-prices"
const PlatformPricesOrganization = "platform-ai-models"

func PlatformPricesScope() Scope {
	return Scope{OrganizationID: PlatformPricesOrganization, Capability: PlatformPricesCapability}
}

type OfficialImagePriceScope struct {
	ReferenceEstimate aicapability.ReferenceImageEstimate `json:"referenceEstimate,omitzero"`
	Width             int                                 `json:"width"`
	Height            int                                 `json:"height"`
	Quality           string                              `json:"quality"`
}
type PublishedModelPrice struct {
	PlatformConnectionID string                          `json:"platformConnectionId,omitempty"`
	Region               string                          `json:"region"`
	ServiceType          string                          `json:"serviceType"`
	Image                *OfficialImagePriceScope        `json:"image,omitempty"`
	ID                   string                          `json:"id"`
	Version              string                          `json:"version,omitempty"`
	Provider             string                          `json:"provider"`
	Channel              string                          `json:"channel"`
	Model                string                          `json:"model"`
	Currency             string                          `json:"currency"`
	UsageVersion         string                          `json:"usageVersion"`
	Rates                aicapability.OfficialModelRates `json:"rates"`
	SourceURL            string                          `json:"sourceUrl"`
	VerifiedAt           time.Time                       `json:"verifiedAt"`
	EffectiveFrom        time.Time                       `json:"effectiveFrom"`
	EffectiveUntil       time.Time                       `json:"effectiveUntil"`
}
type PublishedFXRate struct {
	Version                  string    `json:"version,omitempty"`
	Currency                 string    `json:"currency"`
	CNYMicrosPerCurrencyUnit int64     `json:"cnyMicrosPerCurrencyUnit"`
	SourceURL                string    `json:"sourceUrl"`
	RateDate                 string    `json:"rateDate"`
	VerifiedAt               time.Time `json:"verifiedAt"`
	EffectiveFrom            time.Time `json:"effectiveFrom"`
	EffectiveUntil           time.Time `json:"effectiveUntil"`
}
type PlatformPricesSnapshot struct {
	Automatic     []AutomaticTextPrice  `json:"automatic,omitempty"`
	SchemaVersion int                   `json:"schemaVersion"`
	UnitVersion   string                `json:"unitVersion"`
	Prices        []PublishedModelPrice `json:"prices"`
	FX            []PublishedFXRate     `json:"fx"`
}
type PlatformPricesInput struct {
	ExpectedRevision string                `json:"expectedRevision"`
	Prices           []PublishedModelPrice `json:"prices"`
	FX               []PublishedFXRate     `json:"fx"`
}

func validPriceInterval(verified, from, until, now time.Time) bool {
	return !verified.IsZero() && !verified.After(now) && !from.IsZero() && until.After(from)
}
func officialPriceHost(raw, provider string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || len(raw) > 2048 {
		return false
	}
	if raw == providerpreset.OfficialTextPriceURL(provider) {
		return true
	}
	h := strings.ToLower(u.Hostname())
	switch provider {
	case "grsai":
		return strings.EqualFold(u.Host, "grsai.ai") && u.EscapedPath() == "/models" && !u.ForceQuery && u.RawQuery == ""
	case "openai":
		return h == "developers.openai.com" || h == "openai.com"
	case "google":
		return h == "ai.google.dev" || h == "aistudio.google.com" || h == "cloud.google.com"
	case "anthropic":
		return h == "anthropic.com" || h == "www.anthropic.com" || h == "platform.claude.com"
	case "qwen", "bailian":
		return h == "help.aliyun.com"
	case "deepseek":
		return h == "api-docs.deepseek.com" || h == "deepseek.com" || h == "www.deepseek.com"
	case "cfets":
		return h == "www.chinamoney.com.cn" || h == "chinamoney.com.cn"
	}
	return false
}
func FreezePlatformPrices(in PlatformPricesInput, revision string, previous *PlatformPricesSnapshot, now time.Time) (PlatformPricesSnapshot, error) {
	out := PlatformPricesSnapshot{SchemaVersion: 1, UnitVersion: aicapability.AIPointMicrounitV1, Prices: append([]PublishedModelPrice{}, in.Prices...), FX: append([]PublishedFXRate{}, in.FX...)}
	if !ValidFact(revision, 96) || len(out.Prices) > 32 || len(out.FX) > 8 || now.IsZero() {
		return out, ErrInvalid
	}
	if previous != nil && (previous.SchemaVersion != 1 || previous.UnitVersion != out.UnitVersion) {
		return out, ErrInvalid
	}
	for i := range out.Prices {
		p := &out.Prices[i]
		if p.Image != nil {
			copy := *p.Image
			p.Image = &copy
			if p.UsageVersion == aicapability.ReferenceImagesTotalsV1 {
				if p.Model != aicapability.FlareImageModel || p.Provider != "openai" || p.Channel != "openai-direct" || p.ServiceType != "image-sync" ||
					p.Image.ReferenceEstimate.Validate() != nil || p.Image.Width != 1024 || p.Image.Height != 1024 || p.Image.Quality != "auto" {
					return out, ErrInvalid
				}
			} else if p.Image.ReferenceEstimate != (aicapability.ReferenceImageEstimate{}) {
				return out, ErrInvalid
			}
		}
		if p.Version != "" || !ValidFact(p.Region, 64) || !ValidFact(p.ServiceType, 64) || !ValidFact(p.ID, 64) || !ValidFact(p.Model, 128) || !ValidFact(p.Channel, 128) || !officialPriceHost(p.SourceURL, p.Provider) || !validPriceInterval(p.VerifiedAt, p.EffectiveFrom, p.EffectiveUntil, now) {
			return out, ErrInvalid
		}
		if p.Channel == aicapability.GRSaiPlatformImageChannel || p.UsageVersion == aicapability.GRSaiImageCountV1 {
			if !credential.IsRegisteredConnection(p.PlatformConnectionID) ||
				p.Provider != "grsai" || p.Channel != aicapability.GRSaiPlatformImageChannel || p.Region != "cn" ||
				p.Model != aicapability.GRSaiFlareProductImageModel || p.ServiceType != "image-async" ||
				p.UsageVersion != aicapability.GRSaiImageCountV1 || p.Currency != "CNY" ||
				p.Image == nil || p.Image.Width != 1024 || p.Image.Height != 1024 || p.Image.Quality != "auto" {
				return out, ErrInvalid
			}
		} else if p.Channel == aicapability.GRSaiPublicProductImagePriceChannel {
			if !credential.IsRegisteredConnection(p.PlatformConnectionID) || p.Provider != "grsai" ||
				p.Model != aicapability.GRSaiProductVisionModel || p.Region != "global" || p.Currency != "CNY" ||
				p.ServiceType != "standard-sync" || p.Image != nil || p.UsageVersion != aicapability.ReferenceTextTotalsV1 {
				return out, ErrInvalid
			}
		} else if p.Channel == aicapability.BailianProductVisionChannel {
			if !credential.IsRegisteredConnection(p.PlatformConnectionID) || p.Provider != "qwen" ||
				p.Model != aicapability.BailianProductVisionModel || p.Region != credential.BailianResponsesRegion || p.Currency != "CNY" ||
				p.ServiceType != "standard-sync" || p.Image != nil || p.UsageVersion != "openai-text-v1" ||
				!aicapability.ValidBailianProductVisionRates(p.Rates) {
				return out, ErrInvalid
			}
		} else if p.Channel == aicapability.BailianSystemOneChoiceAdapter {
			if !credential.IsRegisteredConnection(p.PlatformConnectionID) || p.Provider != credential.BailianResponsesProvider ||
				p.Model != aicapability.BailianSystemOneChoiceModel || p.Region != credential.BailianResponsesRegion || p.Currency != "CNY" ||
				p.ServiceType != "standard-sync" || p.Image != nil || p.UsageVersion != aicapability.BailianSystemOneChoiceUsageV1 {
				return out, ErrInvalid
			}
		} else if p.Channel == aicapability.BailianPlainChatVerificationPriceChannel {
			if !credential.IsRegisteredConnection(p.PlatformConnectionID) || p.Provider != "qwen" || !aicapability.ValidRegisteredPlainChatModel(p.Model) ||
				p.Region != credential.BailianResponsesRegion || p.Currency != "CNY" || p.ServiceType != "ordinary-chat-verification" || p.Image != nil || p.UsageVersion != aicapability.ReferenceTextTotalsV1 {
				return out, ErrInvalid
			}
		} else if profile, preset := providerpreset.PlatformTextProfile(p.Channel); preset {
			if !credential.IsRegisteredConnection(p.PlatformConnectionID) || p.Provider != profile.BillingService || !aicapability.ValidRegisteredPlatformTextModel(p.Model) || p.Region != profile.Region || p.Currency != profile.Currency ||
				p.ServiceType != "standard-sync" || p.Image != nil || p.UsageVersion != aicapability.ReferenceTextTotalsV1 || p.SourceURL != providerpreset.OfficialTextPriceURL(p.Provider) ||
				p.Rates != (aicapability.OfficialModelRates{InputText: p.Rates.InputText, OutputText: p.Rates.OutputText}) || p.Rates.InputText <= 0 || p.Rates.OutputText <= 0 {
				return out, ErrInvalid
			}
		} else if p.Channel == providerpreset.PlatformBailianTextSetup {
			if !credential.IsRegisteredConnection(p.PlatformConnectionID) || p.Provider != "qwen" || !aicapability.ValidRegisteredPlatformTextModel(p.Model) ||
				p.Region != credential.BailianResponsesRegion || p.Currency != "CNY" || p.ServiceType != "standard-sync" || p.Image != nil || p.UsageVersion != aicapability.ReferenceTextTotalsV1 {
				return out, ErrInvalid
			}
		} else if p.Channel == credential.BailianResponsesChannel {
			if !credential.IsRegisteredConnection(p.PlatformConnectionID) || p.Provider != "qwen" ||
				p.Model != credential.BailianResponsesModel || p.Region != credential.BailianResponsesRegion || p.Currency != "CNY" ||
				p.ServiceType != "standard-sync" || p.Image != nil || p.UsageVersion != aicapability.ReferenceTextTotalsV1 {
				return out, ErrInvalid
			}
		} else if p.PlatformConnectionID != "" && (!credential.IsRegisteredConnection(p.PlatformConnectionID) || p.Provider != "openai" ||
			p.ServiceType != "standard-sync" || p.Image != nil || (p.Channel != credential.OfficialOpenAIChannel && p.Channel != credential.CompatibleOpenAIChannel && p.Channel != credential.GRSaiResponsesChannel)) {
			return out, ErrInvalid
		}
		if p.Channel == credential.GRSaiResponsesChannel && (p.PlatformConnectionID == "" || p.UsageVersion != aicapability.ReferenceTextTotalsV1) {
			return out, ErrInvalid
		}
		imagePrice := p.UsageVersion == "qwen-image-count-v1" || strings.Contains(p.UsageVersion, "images")
		if imagePrice != (p.Image != nil) {
			return out, ErrInvalid
		}
		if p.Image != nil && (p.Image.Width < 1 || p.Image.Width > 8192 || p.Image.Height < 1 || p.Image.Height > 8192 || !ValidFact(p.Image.Quality, 64)) {
			return out, ErrInvalid
		}
		// This validates dimensions, not a real FX publication. Only Resolve can
		// construct an executable price with the separately published applicable FX.
		shape := aicapability.OfficialModelTariff{UnitVersion: out.UnitVersion, PriceVersion: "shape", FXVersion: "shape", Currency: p.Currency, CNYMicrosPerCurrencyUnit: 1000000, Model: p.Model, Channel: p.Channel, UsageVersion: p.UsageVersion, Rates: p.Rates}
		if shape.Validate() != nil {
			return out, ErrInvalid
		}
		for j := 0; j < i; j++ {
			q := out.Prices[j]
			if (q.ID == p.ID || q.Model == p.Model && q.Channel == p.Channel && q.PlatformConnectionID == p.PlatformConnectionID) && p.EffectiveFrom.Before(q.EffectiveUntil) && q.EffectiveFrom.Before(p.EffectiveUntil) {
				return out, ErrInvalid
			}
		}
		digest, _ := sharedDigest(*p)
		p.Version = revision + ":" + digest[:16]
		if previous != nil {
			for _, old := range previous.Prices {
				version := old.Version
				old.Version = ""
				oldDigest, _ := sharedDigest(old)
				if oldDigest == digest {
					p.Version = version
					break
				}
			}
		}
	}
	for i := range out.FX {
		f := &out.FX[i]
		day, err := time.Parse("2006-01-02", f.RateDate)
		if err != nil || day.Format("2006-01-02") > f.VerifiedAt.In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02") || f.Version != "" || len(f.Currency) != 3 || f.Currency == "CNY" || !officialPriceHost(f.SourceURL, "cfets") || f.CNYMicrosPerCurrencyUnit <= 0 || f.CNYMicrosPerCurrencyUnit > 1000000000000 || !validPriceInterval(f.VerifiedAt, f.EffectiveFrom, f.EffectiveUntil, now) {
			return out, ErrInvalid
		}
		for _, r := range f.Currency {
			if r < 'A' || r > 'Z' {
				return out, ErrInvalid
			}
		}
		for j := 0; j < i; j++ {
			q := out.FX[j]
			if q.Currency == f.Currency && f.EffectiveFrom.Before(q.EffectiveUntil) && q.EffectiveFrom.Before(f.EffectiveUntil) {
				return out, ErrInvalid
			}
		}
		digest, _ := sharedDigest(*f)
		f.Version = revision + ":" + digest[:16]
		if previous != nil {
			for _, old := range previous.FX {
				version := old.Version
				old.Version = ""
				oldDigest, _ := sharedDigest(old)
				if oldDigest == digest {
					f.Version = version
					break
				}
			}
		}
	}
	out.inheritAutomatic(previous)
	return out, nil
}

// Validate verifies stored facts without replacing their frozen versions.
func (s PlatformPricesSnapshot) Validate(now time.Time) error {
	if s.SchemaVersion != 1 || s.UnitVersion != aicapability.AIPointMicrounitV1 || !s.validAutomatic(now) {
		return ErrInvalid
	}
	in := PlatformPricesInput{Prices: append([]PublishedModelPrice(nil), s.Prices...), FX: append([]PublishedFXRate(nil), s.FX...)}
	for i := range in.Prices {
		if !ValidFact(in.Prices[i].Version, 128) {
			return ErrInvalid
		}
		in.Prices[i].Version = ""
	}
	for i := range in.FX {
		if !ValidFact(in.FX[i].Version, 128) {
			return ErrInvalid
		}
		in.FX[i].Version = ""
	}
	_, err := FreezePlatformPrices(in, "validation", nil, now)
	return err
}
func (s PlatformPricesSnapshot) Resolve(id, model, channel string, now time.Time) (aicapability.OfficialModelTariff, error) {
	invalid := aicapability.OfficialModelTariff{}
	if s.Validate(now) != nil {
		return invalid, ErrNeedsConfiguration
	}
	var found *PublishedModelPrice
	for i := range s.Prices {
		p := &s.Prices[i]
		if p.ID == id && p.Model == model && p.Channel == channel && !now.Before(p.EffectiveFrom) && now.Before(p.EffectiveUntil) {
			if found != nil {
				return invalid, ErrNeedsConfiguration
			}
			found = p
		}
	}
	if found == nil || !ValidFact(found.Version, 128) {
		return invalid, ErrNeedsConfiguration
	}
	p := *found
	// This model uses the admitted basic-totals estimate, not a supplier clock
	// or a generic cache-partition claim.
	if p.Model == "deepseek-v4.1-flash" && p.UsageVersion != aicapability.ReferenceTextTotalsV1 {
		return invalid, ErrNeedsConfiguration
	}
	result := aicapability.OfficialModelTariff{UnitVersion: s.UnitVersion, PriceVersion: p.Version, Currency: p.Currency, Model: p.Model, Channel: p.Channel, UsageVersion: p.UsageVersion, Rates: p.Rates}
	if p.Currency == "CNY" {
		result.CNYMicrosPerCurrencyUnit = 1000000
		result.FXVersion = "cny-identity-v1"
	} else {
		count := 0
		for _, f := range s.FX {
			if f.Currency == p.Currency && !now.Before(f.EffectiveFrom) && now.Before(f.EffectiveUntil) {
				count++
				result.FXVersion = f.Version
				result.CNYMicrosPerCurrencyUnit = f.CNYMicrosPerCurrencyUnit
			}
		}
		if count != 1 {
			return invalid, ErrNeedsConfiguration
		}
	}
	if result.Validate() != nil {
		return invalid, ErrNeedsConfiguration
	}
	return result, nil
}

type PlatformPricesService struct {
	Repository Repository
	Now        func() time.Time
}

func (s *PlatformPricesService) Current(ctx context.Context) (Revision, error) {
	if s == nil || s.Repository == nil {
		return Revision{}, ErrUnavailable
	}
	r, err := s.Repository.Current(ctx, PlatformPricesScope())
	if err != nil {
		return r, err
	}
	p := r.Payload
	if r.Scope != PlatformPricesScope() || r.SchemaVersion != 1 || p.PlatformPrices == nil || p.SharedModels != nil || p.Text != nil || p.Image != nil || p.Optional || p.BindingID != "" || p.CredentialVersion != "" || p.Rates != (Rates{}) || p.PlatformPrices.SchemaVersion != 1 || p.PlatformPrices.UnitVersion != aicapability.AIPointMicrounitV1 {
		return Revision{}, ErrInvalid
	}
	now := time.Now().UTC()
	if s.Now != nil {
		now = s.Now().UTC()
	}
	if p.PlatformPrices.Validate(now) != nil {
		return Revision{}, ErrInvalid
	}
	return r, nil
}

// PlatformPricesFingerprint is the canonical receipt identity for an exact
// platform publication, including actor, expected revision and full input.
func PlatformPricesFingerprint(actor string, input PlatformPricesInput) (string, error) {
	return sharedDigest(struct {
		Scope Scope
		Actor string
		Input PlatformPricesInput
	}{PlatformPricesScope(), actor, input})
}

// PlatformPricesDeadlineFingerprint binds an automatic publication deadline to
// the same original request and receipt. Manual publication remains unchanged.
func PlatformPricesDeadlineFingerprint(actor string, input PlatformPricesInput, notAfter time.Time) (string, error) {
	return sharedDigest(struct {
		Scope    Scope
		Actor    string
		Input    PlatformPricesInput
		NotAfter time.Time
	}{PlatformPricesScope(), actor, input, notAfter.UTC()})
}

func (s *PlatformPricesService) Publish(ctx context.Context, actor, key string, input PlatformPricesInput) (Revision, error) {
	return s.publish(ctx, actor, key, input, time.Time{})
}

// PublishBefore is reserved for trusted server-side automatic FX publication.
// The deadline is persisted in the original request fingerprint.
func (s *PlatformPricesService) PublishBefore(ctx context.Context, actor, key string, input PlatformPricesInput, notAfter time.Time) (Revision, error) {
	if notAfter.IsZero() {
		return Revision{}, ErrInvalid
	}
	return s.publish(ctx, actor, key, input, notAfter.UTC())
}

func (s *PlatformPricesService) publish(ctx context.Context, actor, key string, input PlatformPricesInput, notAfter time.Time) (Revision, error) {
	if s == nil || s.Repository == nil || ctx == nil || ctx.Err() != nil || !ValidFact(actor, 128) || !ValidFact(key, 128) || !ValidFact(input.ExpectedRevision, 128) {
		return Revision{}, ErrInvalid
	}
	scope := PlatformPricesScope()
	fingerprint, err := PlatformPricesFingerprint(actor, input)
	if !notAfter.IsZero() {
		fingerprint, err = PlatformPricesDeadlineFingerprint(actor, input, notAfter)
	}
	if err != nil {
		return Revision{}, err
	}
	// Only build depends on mutable current data. Original receipt replay still
	// takes priority inside Repository.Publish, including after an ACK loss.
	previous, readErr := s.Current(ctx)
	var old *PlatformPricesSnapshot
	if readErr == nil {
		old = previous.Payload.PlatformPrices
	}
	cmd := Command{Scope: scope, ActorID: actor, Key: key, Fingerprint: fingerprint, Input: Input{ExpectedRevision: input.ExpectedRevision}, NotAfter: notAfter}
	return s.Repository.Publish(ctx, cmd, func(reader CredentialReader, revision string) (Payload, error) {
		if readErr != nil && !errors.Is(readErr, ErrNotFound) {
			return Payload{}, readErr
		}
		expected := previous.ID
		if errors.Is(readErr, ErrNotFound) {
			expected = NoRevision
		}
		if input.ExpectedRevision != expected {
			return Payload{}, errors.Join(ErrConflict, ErrStaleSnapshot)
		}
		now := time.Now().UTC()
		if s.Now != nil {
			now = s.Now().UTC()
		}
		snapshot, err := FreezePlatformPrices(input, revision, old, now)
		if err != nil {
			return Payload{}, err
		}
		// The editor may carry forward qualified automatic rows while changing
		// other prices or FX, but must not create, remove or edit their evidence.
		if old != nil {
			for _, v := range old.Prices {
				if (v.Channel == providerpreset.PlatformBailianTextSetup || slices.ContainsFunc(old.Automatic, func(a AutomaticTextPrice) bool {
					return (a.OpenAIProtocol != "" || a.PresetProtocol != "") && a.matches(v)
				})) && !slices.Contains(snapshot.Prices, v) {
					return Payload{}, ErrNeedsConfiguration
				}
			}
		}
		for _, price := range snapshot.Prices {
			if _, preset := providerpreset.PlatformTextProfile(price.Channel); preset || price.Channel == providerpreset.PlatformBailianTextSetup {
				if old == nil || !slices.Contains(old.Prices, price) || !slices.ContainsFunc(snapshot.Automatic, func(a AutomaticTextPrice) bool { return a.matches(price) }) {
					return Payload{}, ErrNeedsConfiguration
				}
				continue
			}
			if !credential.IsRegisteredConnection(price.PlatformConnectionID) {
				continue
			}
			if reader == nil {
				return Payload{}, ErrUnavailable
			}
			meta, e := reader.Credential(ctx, credential.PlatformOwner, price.PlatformConnectionID)
			if e != nil {
				return Payload{}, e
			}
			if price.Channel == aicapability.BailianPlainChatVerificationPriceChannel &&
				(meta.Provider != credential.BailianResponsesProvider || meta.Channel != credential.BailianResponsesChannel ||
					meta.Region != credential.BailianResponsesRegion || meta.EndpointDigest == "") {
				return Payload{}, ErrNeedsConfiguration
			}
			if providerpreset.IsPlatformTextSetup(meta.Channel) {
				return Payload{}, ErrNeedsConfiguration
			}
		}
		return Payload{PlatformPrices: &snapshot}, nil
	})
}
