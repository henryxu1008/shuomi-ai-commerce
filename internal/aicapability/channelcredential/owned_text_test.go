package channelcredential

import "testing"

func TestOwnedTextOriginAndIdentity(t *testing.T) {
	base := EnterpriseBailianCatalogBase("llm-team1")
	if got := EnterpriseBailianInferenceBase(base); got != "https://llm-team1.cn-beijing.maas.aliyuncs.com/compatible-mode/v1" {
		t.Fatalf("bad inference endpoint %s", got)
	}
	for _, bad := range []string{base + "?x=1", base + "/", OfficialOpenAIBaseURL, "https://trial.cn-beijing.maas.aliyuncs.com/api/v1", ""} {
		if EnterpriseBailianInferenceBase(bad) != "" {
			t.Errorf("accepted %q", bad)
		}
	}
	m := Metadata{OrganizationID: "team", ConnectionID: "uc-82002760-53fd-83b6-bde6-3776beddc558", Provider: "openai", Channel: OfficialOpenAIChannel, Account: "default", Region: "global", BaseURL: OfficialOpenAIBaseURL, Enabled: true, KeyPresent: true, Revision: 1}.WithIdentity()
	if !m.OwnedTextAccount() {
		t.Fatal("official account rejected")
	}
	for _, mut := range []func(*Metadata){func(m *Metadata) { m.BaseURL += ".invalid" }, func(m *Metadata) { m.OrganizationID = PlatformOwner }, func(m *Metadata) { m.Enabled = false }, func(m *Metadata) { m.Channel = CompatibleOpenAIChannel }, func(m *Metadata) { m.KeyPresent = false }} {
		other := m
		mut(&other)
		if other.WithIdentity().OwnedTextAccount() {
			t.Fatal("wrong credential accepted")
		}
	}
}
