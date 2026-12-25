package currentapplication

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"testing"
)

func TestShopifySigningKeyFileLoadsBothPKCS8KeyTypes(t *testing.T) {
	ecKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	rsaKey, err := rsa.GenerateKey(rand.Reader, 3072)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		key  any
	}{
		{name: "ES256", key: ecKey},
		{name: "RS256", key: rsaKey},
	} {
		t.Run(test.name, func(t *testing.T) {
			der, err := x509.MarshalPKCS8PrivateKey(test.key)
			if err != nil {
				t.Fatal(err)
			}
			encoded := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
			parsed, err := parseShopifySigningKey(encoded)
			if err != nil {
				t.Fatal(err)
			}
			actualDER, err := x509.MarshalPKCS8PrivateKey(parsed)
			if err != nil || !bytes.Equal(actualDER, der) {
				t.Fatal("parsed signing key differs from the configured key")
			}
			if _, err := parseShopifySigningKey(append(encoded, []byte("extra data")...)); err == nil {
				t.Fatal("accepted data after the private key")
			}
		})
	}
}

func syntheticShopifyStoreConfig(t *testing.T) ShopifyConfig {
	t.Helper()
	dir := t.TempDir()
	if runtime.GOOS == "windows" {
		current, err := user.Current()
		if err != nil {
			t.Fatal(err)
		}
		if output, err := exec.Command("icacls", dir, "/inheritance:r", "/grant:r",
			"*"+current.Uid+":(OI)(CI)(F)", "*S-1-5-18:(OI)(CI)(F)", "*S-1-5-32-544:(OI)(CI)(F)").CombinedOutput(); err != nil {
			t.Fatalf("set private fixture ACL: %v: %s", err, output)
		}
	}
	writePrivate := func(name string, contents []byte) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, contents, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	key, err := rsa.GenerateKey(rand.Reader, 3072)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	signingKey := writePrivate("signing.pem", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
	cfg := ShopifyConfig{
		ApplicationGID: "gid://shopify/App/1", ClientID: "fixture-client",
		InstallURL: "https://admin.shopify.com/fixture", CallbackURL: "https://localhost:37544/api/shopify/callback",
		ClientSecret: writePrivate("client", []byte("fixture-client-secret")),
		PairingKey:   writePrivate("pairing", []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32)))),
		PairingKeyID: "fixture-pairing", SigningKey: signingKey, SigningKeyID: "fixture-signing",
		StartedInstallation: true,
	}
	return cfg
}

func TestShopifyConfigPreparesWithRS256CredentialFile(t *testing.T) {
	cfg := syntheticShopifyStoreConfig(t)
	signingKey := cfg.SigningKey
	ctx := context.Background()
	registry, err := cfg.prepare(ctx, nil, false, nil)
	if err != nil || registry == nil {
		t.Fatalf("Shopify RS256 startup preparation failed: %v", err)
	}
	if _, err := readOfficialPrivateFile(ctx, signingKey); err == nil {
		t.Fatal("the ordinary Store credential file limit admitted a large signing key")
	}
	oversized := filepath.Join(filepath.Dir(signingKey), "oversized-signing.pem")
	if err := os.WriteFile(oversized, bytes.Repeat([]byte{'x'}, maxShopifySigningKeyBytes+1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readOfficialPrivateFileBounded(ctx, oversized, maxShopifySigningKeyBytes); err == nil {
		t.Fatalf("expected oversized signing file to fail before parsing: %v", err)
	}
}
