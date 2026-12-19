package routeconfig

import (
	"encoding/base64"
	"encoding/hex"
	"slices"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

const maxPlatformTextModels = 32

type PlatformTextModelInput struct {
	Model         string   `json:"model"`
	PriceID       string   `json:"priceId"`
	Organizations []string `json:"organizations"`
}

type PlatformTextModel struct {
	PlatformTextModelInput
	// Set by the publication owner from exact verification evidence. An
	// unverified revision must not make this model fall back to a legacy plan.
	ProjectSellingPointsContract string `json:"projectSellingPointsContract,omitempty"`
	ProductPlanningContract      string `json:"productPlanningContract,omitempty"`
	Version                      string `json:"version"`
	PublicationVersion           string `json:"publicationVersion"`
}

func (m PlatformTextModelInput) Validate() error {
	if !ValidFact(m.Model, 128) || m.PriceID == "" && len(m.Organizations) != 0 ||
		m.PriceID != "" && !ValidFact(m.PriceID, 64) || !validPlatformOrganizations(m.Organizations) {
		return ErrInvalid
	}
	return nil
}

// SetTextModel is called under the platform connection publication lock.
func (r *PlatformChannel) SetTextModel(in PlatformTextModelInput, revision string) error {
	if r.PriceID != "" || len(r.Organizations) != 0 || !credential.IsRegisteredConnection(r.ConnectionID) ||
		!ValidFact(revision, 128) || in.Validate() != nil {
		return ErrInvalid
	}
	in.Organizations = append([]string{}, in.Organizations...)
	slices.Sort(in.Organizations)
	for i, old := range r.TextModels {
		if old.Model != in.Model {
			continue
		}
		if old.PriceID == in.PriceID && slices.Equal(old.Organizations, in.Organizations) {
			return nil
		}
		if old.PriceID != in.PriceID {
			old.Version = revision
		}
		old.PlatformTextModelInput, old.PublicationVersion = in, revision
		r.TextModels[i] = old
		return nil
	}
	if len(r.TextModels) >= maxPlatformTextModels {
		return ErrInvalid
	}
	r.TextModels = append(r.TextModels, PlatformTextModel{PlatformTextModelInput: in, Version: revision, PublicationVersion: revision})
	return nil
}

func (m PlatformTextModel) Reference(connection string) ModelBindingReference {
	if !credential.IsRegisteredConnection(connection) {
		return ModelBindingReference{}
	}
	return ModelBindingReference{ID: aicapability.PlatformTextBindingID(connection, m.Model), Version: m.Version}
}
func platformTextConnection(id string) string {
	first, second, ok := strings.Cut(strings.TrimPrefix(id, "pmt-"), ".")
	if !ok {
		return ""
	}
	decode := func(value string) (string, bool) {
		if len(value) != 22 {
			return "", false
		}
		data, err := base64.RawURLEncoding.Strict().DecodeString(value)
		if err != nil || len(data) != 16 {
			return "", false
		}
		raw := hex.EncodeToString(data)
		id := raw[:8] + "-" + raw[8:12] + "-" + raw[12:16] + "-" + raw[16:20] + "-" + raw[20:]
		if !aicapability.IsScopedCommandID("", id) {
			return "", false
		}
		return id, true
	}
	connection, ok := decode(first)
	if !ok {
		return ""
	}
	if _, ok := decode(second); !ok {
		return ""
	}
	return "uc-" + connection
}
