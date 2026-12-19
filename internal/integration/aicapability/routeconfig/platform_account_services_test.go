package routeconfiguration

import (
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestPlatformAccountServicesAreNotAuthorization(t *testing.T) {
	const id = "uc-90000000-0000-8000-8000-000000000081"
	row := credential.ManagedConnection{OrganizationID: credential.PlatformOwner, ConnectionID: id, Provider: "openai", Channel: credential.OfficialOpenAIChannel, Region: "global", BaseURL: credential.OfficialOpenAIBaseURL, Registration: &credential.Registration{OrganizationID: credential.PlatformOwner, ConnectionID: id, Template: credential.OfficialMiniTemplate}}
	// Even a disabled account may describe its setup surface; there is no enabled or ready flag in this projection.
	require.Equal(t, PlatformAccountServices{Text: "organizations", Vision: "platform-default", Images: "platform-default"}, platformAccountServices(row))
	row.Registration.Template = credential.OpenAIResponsesTemplate
	require.Equal(t, PlatformAccountServices{Text: "organizations"}, platformAccountServices(row))
	row.Registration.Template = credential.OfficialMiniTemplate
	bad := row
	bad.BaseURL = "https://different.invalid/v1"
	require.Empty(t, platformAccountServices(bad))
	bad = row
	bad.OrganizationID = "org-a"
	require.Empty(t, platformAccountServices(bad))
	row.Registration = nil
	require.Empty(t, platformAccountServices(row))
}
