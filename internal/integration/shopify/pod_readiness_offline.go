//go:build podbrowserreadonly

package shopify

import (
	"context"
	"net/http"
)

// The readonly fixture returns classifications only. No token, URL, app
// identifiers, scope list, raw responses, writer or OAuth client is exposed.
type OfflineReadiness string

const (
	OfflineReadinessConfirmed OfflineReadiness = "READ_CHECKS_PASSED"
	OfflineInstallMismatch    OfflineReadiness = "INSTALLATION_UNVERIFIED"
	OfflineInstallScopes      OfflineReadiness = "INSTALLATION_SCOPE_NOT_READ_ONLY"
	OfflineDefinitionMissing  OfflineReadiness = "DEFINITION_NOT_FOUND"
	OfflineDefinitionMismatch OfflineReadiness = "DEFINITION_UNVERIFIED"
)

type PODOfflineReadinessReader struct{ client *AdminClient }

func NewPODOfflineReadinessReader(fake http.RoundTripper) *PODOfflineReadinessReader {
	if fake == nil {
		return nil
	}
	return &PODOfflineReadinessReader{client: &AdminClient{http: boundedClient(&http.Client{Transport: fake}), developmentStoresOnly: true, responseVersion: podDraftAPIVersion}}
}

// Inspect uses an explicit locally attested read-only fixture credential. The
// caller validates that attestation; accessScopes is installation evidence,
// not proof of the effective permissions of an issued credential.
func (r *PODOfflineReadinessReader) Inspect(ctx context.Context, expected Installation, definitionID, fixtureCredential string, stillAllowed func() bool) (OfflineReadiness, bool) {
	if r == nil || r.client == nil || stillAllowed == nil || !validGID(definitionID, "MetafieldDefinition") || !validGID(expected.ShopID, "Shop") || !validGID(expected.ID, "AppInstallation") {
		return OfflineInstallMismatch, false
	}
	actual, scopes, err := r.client.readInstallationScopes(ctx, expected.Domain, fixtureCredential, expected.AppID)
	if err != nil || actual != expected {
		return OfflineInstallMismatch, false
	}
	if len(scopes) != 1 || scopes[0] != "read_products" {
		return OfflineInstallScopes, false
	}
	if !stillAllowed() {
		return OfflineInstallMismatch, false
	}
	var data struct {
		Definition *struct {
			ID        string `json:"id"`
			Namespace string `json:"namespace"`
			Key       string `json:"key"`
			OwnerType string `json:"ownerType"`
			Type      struct {
				Name string `json:"name"`
			} `json:"type"`
			Capabilities struct {
				UniqueValues struct {
					Enabled bool `json:"enabled"`
				} `json:"uniqueValues"`
			} `json:"capabilities"`
			Access struct {
				Admin           string `json:"admin"`
				Storefront      string `json:"storefront"`
				CustomerAccount string `json:"customerAccount"`
			} `json:"access"`
		} `json:"metafieldDefinition"`
	}
	// Exact member-owned definition namespace, not a caller-supplied fallback.
	b := podDraftBinding{installation: expected}
	input := map[string]string{"ownerType": "PRODUCT", "namespace": b.namespace(), "key": podDraftIdentityKey}
	if err := r.client.query(ctx, expected.Domain, fixtureCredential, podDraftDefinitionQuery, map[string]any{"identifier": input}, &data); err != nil {
		return OfflineDefinitionMismatch, true
	}
	d := data.Definition
	if d == nil {
		return OfflineDefinitionMissing, true
	}
	if d.ID != definitionID || d.Namespace != b.namespace() || d.Key != podDraftIdentityKey || d.OwnerType != "PRODUCT" || d.Type.Name != "id" ||
		!d.Capabilities.UniqueValues.Enabled || d.Access.Admin != "MERCHANT_READ" || d.Access.Storefront != "NONE" || d.Access.CustomerAccount != "NONE" {
		return OfflineDefinitionMismatch, true
	}
	return OfflineReadinessConfirmed, true
}
