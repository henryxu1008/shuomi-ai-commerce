package main

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/currentapplication"
	"github.com/stretchr/testify/require"
)

func TestPlatformChatInspectionArgumentsNeverStartRun(t *testing.T) {
	c := func(id string) string {
		return aicapability.ScopedCommandID("uc-", "inspection-test", "org", "actor", id)
	}
	valid := []string{"-config", "private", "-openai", c("openai") + "/test-openai", "-bailian", c("bailian") + "/team/test-qwen"}
	for _, tc := range []struct {
		args   []string
		status string
		loadOK bool
	}{
		{[]string{"-bogus=never-print-this"}, "invalid_arguments", false},
		{append(append([]string{}, valid...), "-shutdown-file", "never-print-this"), "invalid_arguments", false},
		{append(append([]string{}, valid...), "-openai", "never-print-this"), "invalid_arguments", false},
		{append(append([]string{}, valid...), "never-print-this"), "invalid_arguments", false},
		{valid, "configuration_unavailable", false},
		{valid, "blocked", true},
	} {
		var buf bytes.Buffer
		loads, inspections := 0, 0
		err := writePlatformChatInspection(tc.args, &buf, func(string) (*currentapplication.Config, error) {
			loads++
			if !tc.loadOK {
				return nil, errors.New("never-print-this")
			}
			return &currentapplication.Config{}, nil
		}, func(ctx context.Context, cfg *currentapplication.Config, openai, bailian currentapplication.PlatformChatPreflightTarget) currentapplication.PlatformChatPreflight {
			inspections++
			_, bounded := ctx.Deadline()
			require.True(t, bounded)
			require.Equal(t, "test-openai", openai.Model)
			require.Equal(t, "team/test-qwen", bailian.Model)
			return currentapplication.PlatformChatPreflight{Status: "blocked"}
		})
		require.NoError(t, err)
		require.Contains(t, buf.String(), `"status":"`+tc.status+`"`)
		require.Contains(t, buf.String(), `"dispatchEnabled":false`)
		require.NotContains(t, buf.String(), "never-print-this")
		if tc.status == "invalid_arguments" {
			require.Zero(t, loads)
		} else {
			require.Equal(t, 1, loads)
		}
		if tc.loadOK {
			require.Equal(t, 1, inspections)
		} else {
			require.Zero(t, inspections)
		}
	}
}
