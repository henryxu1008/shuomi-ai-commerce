package routeconfig

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
)

const (
	publicCapabilityPrefix = "ai.models.public-capabilities."
	publicCapabilityActor  = "public-capabilities-v1"
)

func publicProvider(provider string) bool {
	return provider == "openai" || provider == "bailian" || providerpreset.OfficialTextPriceURL(provider) != "" || ai.PresetImageProvider(provider)
}

func PublicCapabilityScope(provider string) Scope {
	return Scope{OrganizationID: cred.PlatformOwner, Capability: publicCapabilityPrefix + provider}
}

// PublicAbilities are descriptive only. There is deliberately no account,
// receipt, grant, rate, identity or invocation field in this record.
type PublicAbilities struct{ Text, Vision, Generation, Editing bool }
type PublicCapabilityRecord struct {
	Source   string                     `json:"source"`
	Provider string                     `json:"provider"`
	Models   map[string]PublicAbilities `json:"models"`
}
type PublicCapabilityIndex struct {
	PublicCapabilityRecord
	ID          string
	PublishedAt time.Time
}

func (p PublicCapabilityRecord) valid() bool {
	if p.Source != publicCapabilityActor || !publicProvider(p.Provider) || len(p.Models) == 0 || len(p.Models) > 8192 {
		return false
	}
	for id, h := range p.Models {
		if !ai.ValidRegisteredPlatformTextModel(id) || h == (PublicAbilities{}) {
			return false
		}
	}
	return true
}

func ReadPublicCapabilities(ctx context.Context, db CurrentReader, provider string) (PublicCapabilityIndex, error) {
	var index PublicCapabilityIndex
	scope := PublicCapabilityScope(provider)
	if db == nil || !scope.Valid() {
		return index, ErrInvalid
	}
	rev, err := db.Current(ctx, scope)
	if errors.Is(err, ErrNotFound) {
		return PublicCapabilityIndex{PublicCapabilityRecord: PublicCapabilityRecord{Provider: provider, Source: publicCapabilityActor, Models: map[string]PublicAbilities{}}, ID: NoRevision}, nil
	}
	if err != nil {
		return index, err
	}
	p := rev.Payload.PublicCapabilities
	if rev.Scope != scope || rev.SchemaVersion != 1 || rev.ID == "" || rev.ActorID != publicCapabilityActor || p == nil || rev.Payload != (Payload{PublicCapabilities: p}) || p.Provider != provider || !p.valid() {
		return index, ErrInvalid
	}
	return PublicCapabilityIndex{PublicCapabilityRecord: *p, ID: rev.ID, PublishedAt: rev.PublishedAt}, nil
}

// The head is read before collection. A losing collector cannot overwrite a
// newer document. Only complete per-ID facts replace previous observations.
func (index PublicCapabilityIndex) Update(ctx context.Context, db Repository, changes map[string]PublicAbilities) error {
	if db == nil || index.ID == "" {
		return ErrInvalid
	}
	next := index.PublicCapabilityRecord
	next.Models = maps.Clone(index.Models)
	if next.Models == nil {
		return ErrInvalid
	}
	maps.Copy(next.Models, changes)
	if maps.Equal(index.Models, next.Models) {
		return nil
	}
	if !next.valid() {
		return ErrInvalid
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(raw)
	fp := hex.EncodeToString(digest[:])
	scope := PublicCapabilityScope(next.Provider)
	cmd := Command{Scope: scope, ActorID: publicCapabilityActor, Key: ai.ScopedCommandID("public-", scope.Capability, scope.OrganizationID, index.ID, fp), Fingerprint: fp, Input: Input{ExpectedRevision: index.ID}}
	_, err = db.Publish(ctx, cmd, func(CredentialReader, string) (Payload, error) { return Payload{PublicCapabilities: &next}, nil })
	return err
}
