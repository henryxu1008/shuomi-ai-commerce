package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSupplyFeatureCommandRequiresExplicitExclusiveConfirmation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	binary := buildProductAcquisitionInit(t, ctx)

	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"price exact database", []string{"--align-acquisition-price-snapshot", "--confirm-database", "wrong_product"}, "price snapshot alignment refused"},
		{"price mixed mode", []string{"--align-acquisition-price-snapshot", "--enable-shein-us-trial"}, "mutually exclusive"},
		{"price empty mode", []string{"--align-acquisition-price-snapshot", "--confirm-empty-database", "product_acquisition"}, "cannot be combined"},
		{"explicit feature", []string{"--enable-supply-chain", "--confirm-database", "retained_product", "--config", filepath.Join(t.TempDir(), "missing.json")}, "supply chain initialization refused"},
		{"empty database mode", []string{"--enable-supply-chain", "--confirm-empty-database", "retained_product"}, "cannot be combined"},
		{"completion mode", []string{"--enable-supply-chain", "--enable-completion-drafts"}, "mutually exclusive"},
		{"plan mode", []string{"--enable-supply-chain", "--enable-acquisition-plans"}, "mutually exclusive"},
		{"trial mixed mode", []string{"--enable-shein-us-trial", "--enable-supply-chain"}, "mutually exclusive"},
		{"trial requires exact Product name", []string{"--enable-shein-us-trial", "--confirm-database", "wrong_product"}, "SHEIN trial ledger initialization refused"},
		{"Shopify mixed mode", []string{"--enable-shopify-channel-trial", "--enable-supply-chain"}, "mutually exclusive"},
		{"Shopify empty mode", []string{"--enable-shopify-channel-trial", "--confirm-empty-database", "retained_product"}, "cannot be combined"},
		{"Shopify requires exact Product name", []string{"--enable-shopify-channel-trial", "--confirm-database", "wrong_product"}, "Shopify channel preparation refused"},
		{"positional input", []string{"--enable-supply-chain", "retained_product"}, "unexpected positional arguments"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output, err := exec.CommandContext(ctx, binary, tc.args...).CombinedOutput()
			require.Error(t, err, "invalid requests must not reach a database")
			require.Contains(t, string(output), tc.want)
		})
	}
}

func buildProductAcquisitionInit(t *testing.T, ctx context.Context) string {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "product-acquisition-init")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	output, err := exec.CommandContext(ctx, "go", "build", "-o", binary, ".").CombinedOutput()
	require.NoError(t, err, "%s", output)
	return binary
}
