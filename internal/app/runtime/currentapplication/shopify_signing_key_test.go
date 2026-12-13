package currentapplication

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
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
