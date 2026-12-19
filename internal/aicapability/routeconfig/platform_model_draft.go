package routeconfig

import credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"

const platformModelDraftPrefix = "ai.models.platform-channel-model-draft."

// PlatformModelDraftScope is management-only. A draft must not advance the
// existing publication head: that revision contributes to usage eligibility
// and quotes for the already configured channel.
func PlatformModelDraftScope(connection string) Scope {
	return Scope{OrganizationID: credential.PlatformOwner, Capability: platformModelDraftPrefix + connection}
}

// PlatformModelDraft deliberately cannot carry executable policy, price,
// organization grants or a binding reference.
type PlatformModelDraft struct {
	ConnectionID string `json:"connectionId"`
	Model        string `json:"model"`
	Version      string `json:"version"`
}

func (d PlatformModelDraft) Valid(connection, revision string) bool {
	return credential.IsRegisteredConnection(connection) && d.ConnectionID == connection &&
		d.Model == credential.OpenAIResponsesModel && d.Version == revision &&
		ValidFact(revision, 128) && revision != NoRevision
}
