package routeconfig

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

const platformBailianChatDraftPrefix = "ai.models.platform-bailian-chat-drafts."
const PlatformBailianChatDraftLimit = 32

func PlatformBailianChatDraftScope(connection string) Scope {
	return Scope{OrganizationID: credential.PlatformOwner, Capability: platformBailianChatDraftPrefix + connection}
}

// Ordinary-chat drafts are administrative records only. There is no binding
// reference, platform authorization, billable price, or execution policy here.
type PlatformBailianChatDraft struct {
	Model              string `json:"model"`
	Version            string `json:"version"`
	CredentialRevision int64  `json:"credentialRevision,string"`
}
type PlatformBailianChatDrafts struct {
	ConnectionID string                     `json:"connectionId"`
	Models       []PlatformBailianChatDraft `json:"models"`
}

func (d PlatformBailianChatDrafts) Valid(connection, revision string) bool {
	if !credential.IsRegisteredConnection(connection) || d.ConnectionID != connection ||
		!ValidFact(revision, 128) || revision == NoRevision || len(d.Models) < 1 ||
		len(d.Models) > PlatformBailianChatDraftLimit || d.Models[len(d.Models)-1].Version != revision {
		return false
	}
	models, versions := map[string]bool{}, map[string]bool{}
	for _, m := range d.Models {
		if !aicapability.ValidRegisteredPlainChatModel(m.Model) || models[m.Model] ||
			!ValidFact(m.Version, 128) || m.Version == NoRevision || versions[m.Version] ||
			m.CredentialRevision < 1 || m.CredentialRevision >= 1<<62 {
			return false
		}
		models[m.Model], versions[m.Version] = true, true
	}
	return true
}
