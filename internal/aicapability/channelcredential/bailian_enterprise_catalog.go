package channelcredential

import (
	"regexp"
	"strings"
)

// EnterpriseBailianCatalog is directory-only; it is never an inference profile.
const EnterpriseBailianCatalog = "enterprise-bailian-beijing-catalog-v1"

const enterpriseBailianHostSuffix = ".cn-beijing.maas.aliyuncs.com"
const enterpriseBailianDirectoryBasePath = "/api/v1"

func EnterpriseBailianCatalogBase(workspace string) string {
	host := workspace + enterpriseBailianHostSuffix
	if !bailianResponsesHost.MatchString(host) {
		return ""
	}
	return "https://" + host + enterpriseBailianDirectoryBasePath
}

func enterpriseBailianWorkspace(base string) string {
	workspace := strings.TrimSuffix(strings.TrimPrefix(base, "https://"), enterpriseBailianHostSuffix+enterpriseBailianDirectoryBasePath)
	if base == "" || EnterpriseBailianCatalogBase(workspace) != base {
		return ""
	}
	return workspace
}

func (m Metadata) EnterpriseBailianCatalogAccount() bool {
	return ValidID(m.OrganizationID) && m.OrganizationID != PlatformOwner && IsRegisteredConnection(m.ConnectionID) &&
		m.Provider == BailianResponsesProvider && m.Channel == EnterpriseBailianCatalog && m.Region == BailianResponsesRegion &&
		enterpriseBailianWorkspace(m.BaseURL) != "" && m.Enabled && m.KeyPresent && m.Revision > 0 && m.Revision < 1<<62 &&
		m.Reference != "" && m.Reference == m.WithIdentity().Reference
}

var enterpriseBailianModel = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$")

func ValidEnterpriseBailianModel(id string) bool { return enterpriseBailianModel.MatchString(id) }
