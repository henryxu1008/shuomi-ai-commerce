package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/currentapplication"
)

func inspectPlatformChatVerification(args []string, output io.Writer) error {
	return writePlatformChatInspection(args, output, currentapplication.LoadConfig, func(ctx context.Context, cfg *currentapplication.Config, openai, bailian currentapplication.PlatformChatPreflightTarget) currentapplication.PlatformChatPreflight {
		return currentapplication.InspectPlatformChatVerification(ctx, cfg, openai, bailian, nil)
	})
}

// Keep the inspector an early-return command even on malformed arguments. Do
// not print private file paths, raw manifest errors or backend driver errors.
func writePlatformChatInspection(args []string, output io.Writer,
	load func(string) (*currentapplication.Config, error),
	inspect func(context.Context, *currentapplication.Config, currentapplication.PlatformChatPreflightTarget, currentapplication.PlatformChatPreflightTarget) currentapplication.PlatformChatPreflight) error {
	flags := flag.NewFlagSet("inspect-platform-chat-verification", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var path, openai, bailian string
	bindExact := func(name, usage string, dest *string) {
		seen := false
		flags.Func(name, usage, func(value string) error {
			if seen {
				return errors.New("duplicate inspection flag")
			}
			seen, *dest = true, value
			return nil
		})
	}
	bindExact("config", "absolute private manifest", &path)
	bindExact("openai", "registered connection/model", &openai)
	bindExact("bailian", "registered connection/model", &bailian)
	result := currentapplication.PlatformChatPreflight{Status: "invalid_arguments"}
	if flags.Parse(args) == nil && flags.NArg() == 0 && path != "" && flags.NFlag() == 3 {
		a, okA := currentapplication.ParsePlatformChatPreflightTarget(openai)
		b, okB := currentapplication.ParsePlatformChatPreflightTarget(bailian)
		if okA && okB && a.Connection != b.Connection {
			cfg, err := load(path)
			result.Status = "configuration_unavailable"
			if err == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
				defer cancel()
				result = inspect(ctx, cfg, a, b)
			}
		}
	}
	if err := json.NewEncoder(output).Encode(result); err != nil {
		return errors.New("platform chat inspection output could not be written")
	}
	return nil
}
