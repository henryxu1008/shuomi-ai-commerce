package channelcredential

import (
	"regexp"
	"strings"
)

// EnterpriseBailianCatalog registers the directory origin. Inference requires
// separate owned-text admission and a derived same-workspace endpoint.
const EnterpriseBailianCatalog = "enterprise-bailian-beijing-catalog-v1"

const enterpriseBailianHostSuffix = ".cn-beijing.maas.aliyuncs.com"
const enterpriseBailianDirectoryBasePath = "/api/v1"

// Only admit the documented llm- workspace namespace. A DNS label alone
// also admits shared hosts such as trial. This deliberately narrow subset
// identifies a dedicated endpoint, not proof of access to that workspace.
var enterpriseBailianWorkspaceID = regexp.MustCompile("^llm-[a-z0-9]{1,59}$")

func EnterpriseBailianCatalogBase(workspace string) string {
	if !enterpriseBailianWorkspaceID.MatchString(workspace) {
		return ""
	}
	return "https://" + workspace + enterpriseBailianHostSuffix + enterpriseBailianDirectoryBasePath
}

func enterpriseBailianWorkspace(base string) string {
	workspace := strings.TrimSuffix(strings.TrimPrefix(base, "https://"), enterpriseBailianHostSuffix+enterpriseBailianDirectoryBasePath)
	if base == "" || EnterpriseBailianCatalogBase(workspace) != base {
		return ""
	}
	return workspace
}

func ValidEnterpriseBailianCatalogBase(base string) bool {
	return enterpriseBailianWorkspace(base) != ""
}

func (m Metadata) EnterpriseBailianCatalogAccount() bool {
	return ValidID(m.OrganizationID) && m.OrganizationID != PlatformOwner && IsRegisteredConnection(m.ConnectionID) &&
		m.Provider == BailianResponsesProvider && m.Channel == EnterpriseBailianCatalog && m.Region == BailianResponsesRegion &&
		m.Account == "default" && ValidEnterpriseBailianCatalogBase(m.BaseURL) && m.Enabled && m.KeyPresent && m.Revision > 0 && m.Revision < 1<<62 &&
		m == m.WithIdentity()
}

var enterpriseBailianModel = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$")

func ValidEnterpriseBailianModel(id string) bool { return enterpriseBailianModel.MatchString(id) }
