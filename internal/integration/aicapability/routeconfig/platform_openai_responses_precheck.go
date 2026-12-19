package routeconfiguration

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

// A precheck is an observation of local contract metadata: it is not a probe,
// an offer, a receipt, a supplier claim or a permission to send anything.
type PlatformOpenAIResponsesPrecheckTarget struct {
	Model                string
	ModelVersion         string
	CredentialRevision   int64
	RegistrationRevision int64
}

type PlatformOpenAIResponsesPrecheck struct {
	ConnectionID         string `json:"connectionId"`
	Model                string `json:"model"`
	ModelVersion         string `json:"modelVersion"`
	CredentialRevision   int64  `json:"credentialRevision,string"`
	RegistrationRevision int64  `json:"registrationRevision,string"`
	ModelRegistration    string `json:"modelRegistration"`
	LocalContract        string `json:"localContract"`
	Account              string `json:"account"`
	Authorization        string `json:"authorization"`
	TariffEvidence       string `json:"tariffEvidence"`
}

type openAIResponsesPrecheckRow struct {
	meta                credential.Metadata
	reg                 credential.Registration
	rowID, modelVersion string
}

func (s *PlatformChannels) readOpenAIResponsesPrecheckRow(ctx context.Context, connection, model string) (openAIResponsesPrecheckRow, error) {
	var out openAIResponsesPrecheckRow
	if s.Catalog == nil || s.Catalog.Managed == nil || s.Reader == nil {
		return out, d.ErrUnavailable
	}
	m := s.Catalog.Managed
	reg, err := m.Registrations.Registration(ctx, credential.PlatformOwner, connection)
	if err != nil {
		if errors.Is(err, credential.ErrNotFound) {
			return out, d.ErrNotFound
		}
		return out, d.ErrUnavailable
	}
	if reg.OrganizationID != credential.PlatformOwner || reg.ConnectionID != connection ||
		(reg.Template != credential.OfficialMiniTemplate && reg.Template != credential.OpenAIResponsesTemplate) {
		return out, d.ErrNotFound
	}
	meta, err := m.Metadata.Metadata(ctx, credential.PlatformOwner, connection)
	if err != nil || meta.OrganizationID != credential.PlatformOwner || meta.ConnectionID != connection {
		return out, d.ErrUnavailable
	}
	out.meta, out.reg, out.modelVersion = meta, reg, d.NoRevision
	// Read only the one authoritative scope for this account template.
	row, rev, err := readPlatformChannelInScope(ctx, s.Reader, connection, reg.Template == credential.OfficialMiniTemplate)
	if errors.Is(err, d.ErrNotFound) {
		return out, nil
	}
	if err != nil {
		return openAIResponsesPrecheckRow{}, err
	}
	out.rowID = rev
	if i := slices.IndexFunc(row.TextModels, func(x d.PlatformTextModel) bool { return x.Model == model }); i >= 0 {
		out.modelVersion = row.TextModels[i].Version
	}
	return out, nil
}

func (s *PlatformChannels) InspectOpenAIResponsesPrecheck(ctx context.Context, op PlatformOpenAITextProbeOperator, connection string, expected PlatformOpenAIResponsesPrecheckTarget, authorize func(context.Context) bool) (PlatformOpenAIResponsesPrecheck, error) {
	var empty PlatformOpenAIResponsesPrecheck
	if !s.openAIProbeActor(op, authorize, ctx) {
		return empty, ErrModelQueryForbidden
	}
	if !credential.IsRegisteredConnection(connection) || !aicapability.ValidRegisteredPlatformTextModel(expected.Model) ||
		!d.ValidFact(expected.ModelVersion, 128) || expected.CredentialRevision <= 0 || expected.RegistrationRevision <= 0 {
		return empty, d.ErrInvalid
	}
	row, err := s.readOpenAIResponsesPrecheckRow(ctx, connection, expected.Model)
	if err != nil {
		return empty, err
	}
	if row.meta.Revision != expected.CredentialRevision || row.reg.Revision != expected.RegistrationRevision || row.modelVersion != expected.ModelVersion {
		return empty, d.ErrConflict
	}
	out := PlatformOpenAIResponsesPrecheck{
		ConnectionID: connection, Model: expected.Model, ModelVersion: row.modelVersion,
		CredentialRevision: row.meta.Revision, RegistrationRevision: row.reg.Revision,
		ModelRegistration: "registered", LocalContract: "official-responses", Account: "configured",
		Authorization: "not-checked", TariffEvidence: "not-checked",
	}
	if row.modelVersion == d.NoRevision {
		out.ModelRegistration = "not-registered"
	}
	meta := row.meta
	if !row.reg.Matches(meta) || meta != meta.WithIdentity() || meta.Provider != "openai" || meta.Channel != credential.OfficialOpenAIChannel ||
		meta.BaseURL != credential.OfficialOpenAIBaseURL || meta.Region != "global" {
		out.LocalContract = "mismatch"
	}
	if !meta.Enabled {
		out.Account = "disabled"
	} else if !meta.KeyPresent {
		out.Account = "missing-key"
	}
	if out.ModelRegistration == "registered" && out.LocalContract == "official-responses" {
		out.Authorization, out.TariffEvidence = s.openAIResponsesLocalEvidence(row, expected.Model, time.Now())
	}
	fresh, err := s.readOpenAIResponsesPrecheckRow(ctx, connection, expected.Model)
	if !s.openAIProbeActor(op, authorize, ctx) {
		return empty, ErrModelQueryForbidden
	}
	if err != nil || fresh != row {
		return empty, d.ErrConflict
	}
	return out, nil
}

// Only inspect held review evidence; a configured grant, provider price page,
// or local estimate is insufficient. Do not construct a request or call SDK,
// credential resolver, invocation ledger, or supplier from this path.
func (s *PlatformChannels) openAIResponsesLocalEvidence(row openAIResponsesPrecheckRow, model string, now time.Time) (string, string) {
	p := s.OpenAITextProbe
	if p == nil || p.purpose() != "" || !p.Grant.ValidForReceiptRead() {
		return "not-active", "unproven"
	}
	active := p.Grant.Policy().Active(now)
	for _, target := range p.Grant.Targets {
		if target.ConnectionID != row.meta.ConnectionID || target.CredentialRevision != row.meta.Revision || target.Model != model {
			continue
		}
		proof, reviewed := p.Grant.Bounds.ReviewedRate(model, target.Price.ServiceTier, target.WireSHA, target.BoundsProofVersion,
			int64(target.MaximumInputTokens), int64(target.MaximumOutputTokens))
		if !reviewed || !target.Price.MatchesReviewed(proof) || !target.Price.Active(now) {
			return "not-active", "unproven"
		}
		if !active || !row.meta.Enabled || !row.meta.KeyPresent {
			return "not-active", "recorded"
		}
		// This deliberately says only that records exist. The formal owner
		// still checks the actual wire, payer and original-confirmation slot.
		return "recorded", "recorded"
	}
	return "not-active", "unproven"
}
