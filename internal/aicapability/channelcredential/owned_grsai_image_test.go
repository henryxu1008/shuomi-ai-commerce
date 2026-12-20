package channelcredential

import (
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestOwnedGRSaiImageOnly(t *testing.T) {
	reg, err := NewRegistrationCommand("org", "actor", "register", RegistrationInput{Template: GRSaiImageTemplate, Name: "GRSai", APIKey: "synthetic"})
	require.NoError(t, err)
	m := Metadata{OrganizationID: "org", ConnectionID: reg.ConnectionID, Provider: reg.Provider, Channel: reg.Channel, Account: reg.Account, Region: reg.Region, BaseURL: reg.BaseURL, Revision: 1, KeyPresent: true, Enabled: true}.WithIdentity()
	require.True(t, m.OwnedGRSaiImageAccount())
	require.False(t, m.OwnedTextAccount())
	for _, change := range []func(*Metadata){
		func(x *Metadata) { x.OrganizationID = PlatformOwner },
		func(x *Metadata) { x.Region = "cn"; x.BaseURL = ai.GRSaiProductImageChinaBaseURL },
		func(x *Metadata) { x.BaseURL = GRSaiResponsesBaseURL },
		func(x *Metadata) { x.BaseURL += ".invalid" },
		func(x *Metadata) { x.Channel = GRSaiResponsesChannel },
		func(x *Metadata) { x.Provider = "openai" },
		func(x *Metadata) { x.KeyPresent = false },
		func(x *Metadata) { x.Enabled = false },
		func(x *Metadata) { x.Revision = 0 },
	} {
		other := m
		change(&other)
		require.False(t, other.WithIdentity().OwnedGRSaiImageAccount())
	}
	m.Revision++
	require.False(t, m.OwnedGRSaiImageAccount())
}
