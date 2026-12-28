package routeconfig

import (
	"context"
	"strings"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

// CommerceActionConfiguration is a purpose selection fact, not a runnable
// ModelProfile or old operator-attested TextCapacityEvidence. An actual task
// must still authorize data and bind/calculate the full counted request.
type CommerceActionConfiguration struct {
	OriginWithoutCapacity                                  bool   `json:",omitempty"`
	SchemaVersion                                          string `json:",omitempty"`
	Capacity                                               ai.CommerceModelCapacity
	ReceiptProof                                           string
	CredentialReference                                    string
	ConnectionID                                           string
	CredentialRevision, RegistrationRevision               int64
	Model, ModelVersion                                    string
	PriceMaxInput, InputMicros, OutputMicros, CachedMicros int64
}

// Valid checks the recorded test, not the freshness of execution documents.
// Keep its original observation intact so purpose and historical digests agree.
func (e CommerceActionConfiguration) Valid(at time.Time) bool {
	_, protocolOK := ai.CommerceProtocolForSchema(ai.CommerceEvidenceSchema(e.SchemaVersion))
	return protocolOK && (!e.Capacity.Bounded() || e.SchemaVersion == ai.CommerceDecisionSchemaV2 && e.CachedMicros == 0 && e.PriceMaxInput >= e.Capacity.InputTokens) && e.Capacity.Valid() && e.Capacity.ObservedAt <= at.Unix() && ValidFact(e.ReceiptProof, 128) && ValidFact(e.CredentialReference, 128) && credential.IsRegisteredConnection(e.ConnectionID) &&
		e.CredentialRevision > 0 && e.RegistrationRevision > 0 && ai.ValidRegisteredPlatformTextModel(e.Model) && ValidFact(e.ModelVersion, 79) &&
		(e.Model == e.Capacity.PublicModel || e.Model == e.Capacity.Snapshot) && e.PriceMaxInput >= ai.CommerceActionTestInput && e.PriceMaxInput <= 1_000_000_000 && e.InputMicros > 0 && e.OutputMicros > 0 && e.CachedMicros >= 0 && e.CachedMicros <= e.InputMicros
}

// Distinct purpose-only namespace. The reference binds the credential and
// exact fixed model revision, not a recurring test's receipt ID or old anchor.
// Another current receipt of the same model can renew its factual evidence.
func CommerceActionReference(org, conn, model, version, credentialRef, snapshot string) ModelBindingReference {
	if !credential.ValidID(org) || org == credential.PlatformOwner || !credential.IsRegisteredConnection(conn) || !ai.ValidRegisteredPlatformTextModel(model) || !ValidFact(version, 79) || !ValidFact(credentialRef, 128) || !ai.ValidRegisteredPlatformTextModel(snapshot) {
		return ModelBindingReference{}
	}
	return ModelBindingReference{ID: ai.ScopedCommandID("um-commerce-", "enterprise-commerce-purpose-v1", org, conn, model+"\x00"+version+"\x00"+credentialRef+"\x00"+snapshot), Version: "commerce-v1-" + conn + "." + version}
}

func CommerceActionConnection(ref ModelBindingReference) string {
	conn, _ := CommerceActionRegistration(ref)
	return conn
}

// CommerceActionRegistration identifies a candidate, never proof of its current eligibility.
func CommerceActionRegistration(ref ModelBindingReference) (string, string) {
	tail, ok := strings.CutPrefix(ref.Version, "commerce-v1-")
	conn, version, found := strings.Cut(tail, ".")
	if !ok || !found || !credential.IsRegisteredConnection(conn) || !ValidFact(version, 79) || !ai.IsScopedCommandID("um-commerce-", ref.ID) {
		return "", ""
	}
	return conn, version
}

type commerceActionConfigurationCatalog interface {
	CommerceActionChoices(context.Context, string) ([]ModelQualification, error)
	QualifyOwnedCommerceAction(context.Context, string, ModelBindingReference) (ModelQualification, error)
}

// Do not let a configuration-only candidate flow through the general model
// qualification path, where Ready implies a real executable ModelProfile.
func validateCommerceActionConfiguration(org string, ref ModelBindingReference, q ModelQualification) (ModelQualification, error) {
	if CommerceActionConnection(ref) == "" || q.OrganizationID != org || q.Category != ModelCategoryText || q.Reference != ref || q.Source != "enterprise" || q.CredentialOwner != "" || !ValidFact(q.Channel, 128) || !ValidFact(q.Model, 128) || q.Text != nil || q.Image != nil || len(q.TextProfiles) != 0 || len(q.TextCapacities) != 0 || q.PlainChatReady || q.Price != (ai.OfficialModelTariff{}) {
		return ModelQualification{}, ErrInvalid
	}
	if !q.Ready {
		if q.CommerceConfiguration != nil || !ValidFact(q.Reason, 64) {
			return ModelQualification{}, ErrInvalid
		}
		return q, nil
	}
	e := q.CommerceConfiguration
	if e == nil || !e.Valid(time.Now()) || e.Capacity.Bounded() && e.Capacity.Channel != q.Channel || e.Model != q.Model || CommerceActionReference(org, e.ConnectionID, e.Model, e.ModelVersion, e.CredentialReference, e.Capacity.Snapshot) != ref || q.ProfileVersion != e.ModelVersion || q.BoundEvidenceVersion != e.ReceiptProof {
		return ModelQualification{}, ErrInvalid
	}
	return q, nil
}
