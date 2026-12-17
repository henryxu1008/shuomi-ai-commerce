package routeconfig

import (
	"strings"

	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

const EnterpriseBailianModelDraftLimit = 32
const enterpriseBailianDraftPrefix = "ai.models.enterprise-bailian-catalog-drafts."

func EnterpriseBailianCatalogDraftScope(org, connection string) Scope {
	return Scope{OrganizationID: org, Capability: enterpriseBailianDraftPrefix + connection}
}
func IsEnterpriseBailianCatalogDraftScope(scope Scope) bool {
	child, provided := strings.CutPrefix(scope.Capability, enterpriseBailianDraftPrefix)
	return provided && scope.OrganizationID != credential.PlatformOwner && credential.IsRegisteredConnection(child)
}

// Ordinary-chat drafts are administrative records only. There is no binding
// reference, platform authorization, billable price, or execution policy here.
type EnterpriseBailianModelDraft struct {
	Model              string `json:"model"`
	Version            string `json:"version"`
	CredentialRevision int64  `json:"credentialRevision,string"`
}
type EnterpriseBailianModelDrafts struct {
	ConnectionID string                        `json:"connectionId"`
	Models       []EnterpriseBailianModelDraft `json:"models"`
}

type EnterpriseBailianCatalogDraftRecord struct {
	Drafts       EnterpriseBailianModelDrafts `json:"drafts"`
	LastMemberID string                       `json:"lastMemberId"`
}

func (d EnterpriseBailianModelDrafts) Valid(connection, revision string) bool {
	if !credential.IsRegisteredConnection(connection) || d.ConnectionID != connection ||
		!ValidFact(revision, 128) || revision == NoRevision || len(d.Models) < 1 ||
		len(d.Models) > EnterpriseBailianModelDraftLimit || d.Models[len(d.Models)-1].Version != revision {
		return false
	}
	models, versions := map[string]bool{}, map[string]bool{}
	for _, m := range d.Models {
		if !credential.ValidEnterpriseBailianModel(m.Model) || models[m.Model] ||
			!ValidFact(m.Version, 128) || m.Version == NoRevision || versions[m.Version] ||
			m.CredentialRevision < 1 || m.CredentialRevision >= 1<<62 {
			return false
		}
		models[m.Model], versions[m.Version] = true, true
	}
	return true
}
