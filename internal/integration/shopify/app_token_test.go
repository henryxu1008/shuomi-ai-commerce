package shopify

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"net/http"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v4"
)

func TestApplicationTokenUsesFreshShopBoundAssertion(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("ES256", func(t *testing.T) {
		checkFreshShopBoundAssertion(t, key, "ES256")
	})
	t.Run("RS256", func(t *testing.T) {
		key, err := rsa.GenerateKey(rand.Reader, 3072)
		if err != nil {
			t.Fatal(err)
		}
		checkFreshShopBoundAssertion(t, key, "RS256")
	})
}

func checkFreshShopBoundAssertion(t *testing.T, key crypto.Signer, algorithm string) {
	t.Helper()
	seen := make(map[string]bool)
	admin := &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		if req.ParseForm() != nil || req.Form.Get("client_secret") != "" || req.Form.Get("scope") != "" ||
			req.Form.Get("grant_type") != "client_credentials" || req.Form.Get("client_id") != "fixture-client" ||
			req.Form.Get("client_assertion_type") != "urn:ietf:params:oauth:client-assertion-type:jwt-bearer" {
			t.Fatal("incorrect assertion token request")
		}
		claims := &assertionClaims{}
		token, e := jwt.ParseWithClaims(req.Form.Get("client_assertion"), claims, func(token *jwt.Token) (any, error) {
			return key.Public(), nil
		}, jwt.WithValidMethods([]string{algorithm}))
		if e != nil || !token.Valid || token.Header["kid"] != "fixture-key" || claims.Issuer != "fixture-client" ||
			claims.Subject != claims.Issuer || claims.Audience != req.URL.String() || claims.ID == "" || seen[claims.ID] ||
			claims.ExpiresAt == nil || claims.IssuedAt == nil || claims.ExpiresAt.Sub(claims.IssuedAt.Time) != time.Minute {
			t.Fatalf("malformed or replayed assertion: %v", e)
		}
		seen[claims.ID] = true
		return fixtureResponse(http.StatusOK, `{"access_token":"fixture-token","scope":"write_products","expires_in":3599}`), nil
	})}
	issuer, err := NewAppTokenIssuer(admin, "fixture-client", "fixture-key", key)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		token, err := issuer.Issue(context.Background(), fixtureShop)
		if err != nil || token.Value != "fixture-token" || !time.Now().Before(token.ExpiresAt) {
			t.Fatalf("application token unavailable: %v", err)
		}
	}
}

func TestApplicationTokenRejectsUnadmittedSigningKeys(t *testing.T) {
	weakKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		key  crypto.Signer
	}{
		{name: "RSA below provider minimum", key: weakKey},
		{name: "malformed RSA", key: &rsa.PrivateKey{}},
		{name: "nil RSA", key: (*rsa.PrivateKey)(nil)},
		{name: "nil EC", key: (*ecdsa.PrivateKey)(nil)},
	} {
		t.Run(test.name, func(t *testing.T) {
			transport := &http.Client{Transport: transportFunc(func(*http.Request) (*http.Response, error) {
				t.Fatal("unadmitted signing key initiated a request")
				return nil, ErrInvalidRequest
			})}
			if issuer, err := NewAppTokenIssuer(transport, "fixture-client", "fixture-key", test.key); issuer != nil || err != ErrInvalidRequest {
				t.Fatalf("expected invalid key, got %v, %v", issuer, err)
			}
		})
	}
}

func TestUninitializedApplicationTokenIssuerFailsClosed(t *testing.T) {
	var issuer AppTokenIssuer
	if _, err := issuer.Issue(context.Background(), fixtureShop); err != ErrTokenUnavailable {
		t.Fatalf("expected unavailable token, got %v", err)
	}
}

func TestApplicationTokenHasBoundedColdConnectionBudget(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		deadline, ok := req.Context().Deadline()
		if budget := time.Until(deadline); !ok || budget < 9*time.Second || budget > 10*time.Second {
			t.Fatalf("application token request budget %v", budget)
		}
		return fixtureResponse(http.StatusOK, `{"access_token":"fixture-token","scope":"write_products","expires_in":3599}`), nil
	})}
	issuer, err := NewAppTokenIssuer(transport, "fixture-client", "fixture-key", key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := issuer.Issue(context.Background(), fixtureShop); err != nil {
		t.Fatal(err)
	}
}
