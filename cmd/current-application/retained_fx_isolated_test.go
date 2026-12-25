//go:build shuomi_isolated_fx

package main

import (
	"bufio"
	"context"
	"errors"
	"net"
	"strings"
	"testing"
)

func TestIsolatedFXArtifactIsNonServingAndStrict(t *testing.T) {
	if isolatedOriginalFXEntry == nil || isolatedOriginalFXEntry([]string{"-config", "/private"}) == nil {
		t.Fatal("serving command admitted")
	}
	if !isolationMatches([]net.Interface{{Flags: net.FlagLoopback | net.FlagUp}}) || isolationMatches([]net.Interface{{Flags: net.FlagLoopback | net.FlagUp}, {Name: "eth0"}}) || isolationMatches([]net.Interface{{Flags: net.FlagUp}}) {
		t.Fatal("nonisolated network admitted")
	}
	if proofDigest("default") || !proofDigest(strings.Repeat("f", 64)) || proofDigest(strings.Repeat("F", 64)) {
		t.Fatal("unbound identity")
	}
	for _, tc := range []struct {
		input string
		ok    bool
	}{
		{"{\"Installation\":\"exact\",\"Nonce\":\"one\"}\n", true},
		{"{\"Nonce\":\"one\",\"Skip\":true}\n", false},
		{"{} {}\n", false}, {"{}\n", true}, {"", false}, {"{}", false},
	} {
		var frame fxApproval
		e := readIsolatedFrame(context.Background(), bufio.NewReader(strings.NewReader(tc.input)), &frame)
		if tc.ok != (e == nil) {
			t.Fatalf("strict frame: %v", e)
		}
	}
}

func TestIsolatedFXFailureReportsOnlySafeStage(t *testing.T) {
	e := isolatedFXFailure(errors.New("private-credential-value"))
	if !errors.Is(e, errIsolatedFX) || !strings.Contains(e.Error(), "stage=owner-prerequisite-or-unclassified") || strings.Contains(e.Error(), "private-credential-value") {
		t.Fatal("isolated artifact exposed unclassified error data")
	}
}
