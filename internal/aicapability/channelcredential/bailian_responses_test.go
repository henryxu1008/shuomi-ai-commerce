package channelcredential

import "testing"

func TestRegisterBailianResponsesForPlatform(t *testing.T) {
	input := RegistrationInput{
		Template: "bailian-responses-v1", Name: "Qwen text", APIKey: "fixture-key",
		BaseURL: "https://workspace.cn-beijing.maas.aliyuncs.com/",
	}
	cmd, err := NewRegistrationCommand(PlatformOwner, "actor", "key", input)
	if err != nil {
		t.Fatal(err)
	}
	if cmd.BaseURL != "https://workspace.cn-beijing.maas.aliyuncs.com/compatible-mode/v1" ||
		cmd.Provider != "bailian" || cmd.Channel != "bailian-responses" || cmd.Region != "cn-beijing" ||
		cmd.Validate() != nil {
		t.Fatal("registration did not bind the exact workspace Responses route")
	}
	if _, err := NewRegistrationCommand("tenant", "actor", "key", input); err == nil {
		t.Fatal("enterprise could register platform-only channel")
	}
	for _, endpoint := range []string{
		"https://dashscope.aliyuncs.com",
		"http://workspace.cn-beijing.maas.aliyuncs.com",
		"https://workspace.ap-southeast-1.maas.aliyuncs.com",
		"https://workspace.cn-beijing.maas.aliyuncs.com.evil.example",
		"https://workspace.cn-beijing.maas.aliyuncs.com:444",
		"https://x@workspace.cn-beijing.maas.aliyuncs.com",
		"https://workspace.cn-beijing.maas.aliyuncs.com/?",
		"https://workspace.cn-beijing.maas.aliyuncs.com/#",
		"https://workspace.cn-beijing.maas.aliyuncs.com/compatible-mode/v1/responses",
		"https://workspace.cn-beijing.maas.aliyuncs.com/%63ompatible-mode/v1",
	} {
		input.BaseURL = endpoint
		if _, err := NewRegistrationCommand(PlatformOwner, "actor", "key", input); err == nil {
			t.Errorf("accepted noncanonical endpoint %q", endpoint)
		}
	}
}
