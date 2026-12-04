package routeconfig

import (
	"encoding/base64"
	"slices"
	"strings"

	"github.com/google/uuid"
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
	Version            string `json:"version"`
	PublicationVersion string `json:"publicationVersion"`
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
	connectionUUID, err := uuid.Parse(strings.TrimPrefix(connection, "uc-"))
	if err != nil || !credential.IsRegisteredConnection(connection) {
		return ModelBindingReference{}
	}
	modelID := aicapability.ScopedCommandID("", "platform-text-model-v1", connection, credential.PlatformOwner, m.Model)
	modelUUID := uuid.MustParse(modelID)
	compact := base64.RawURLEncoding
	return ModelBindingReference{ID: "pmt-" + compact.EncodeToString(connectionUUID[:]) + "." + compact.EncodeToString(modelUUID[:]), Version: m.Version}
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
		if err != nil {
			return "", false
		}
		parsed, err := uuid.FromBytes(data)
		if err != nil || !aicapability.IsScopedCommandID("", parsed.String()) {
			return "", false
		}
		return parsed.String(), true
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
