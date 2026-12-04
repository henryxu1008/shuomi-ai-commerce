package channelcredential

import "testing"

func TestOfficialResponsesRegistrationIsPlatformOnly(t *testing.T) {
	input := RegistrationInput{Template: "openai-responses-v1", Name: "Official text", APIKey: "synthetic-key"}
	cmd, err := NewRegistrationCommand(PlatformOwner, "actor", "request", input)
	if err != nil || cmd.Provider != "openai" || cmd.Channel != OfficialOpenAIChannel || cmd.BaseURL != OfficialOpenAIBaseURL {
		t.Fatalf("expected fixed official registration, got %v", err)
	}
	if err := cmd.Validate(); err != nil {
		t.Fatal(err)
	}
	if _, err := NewRegistrationCommand("enterprise", "actor", "request", input); err == nil {
		t.Fatal("enterprise was allowed to register the platform-only template")
	}
	input.BaseURL = "https://elsewhere.example/v1"
	if _, err := NewRegistrationCommand(PlatformOwner, "actor", "request", input); err == nil {
		t.Fatal("template accepted a custom endpoint")
	}
}
