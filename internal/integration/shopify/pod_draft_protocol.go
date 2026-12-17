package shopify

import (
	"context"
	"encoding/json"
	"net/http"

	"slices"
	"strings"
)

const podDraftIdentityKey = "pod_draft_source_id"
const podDraftAPIVersion = "2026-10"

const podDraftDefinitionQuery = `query ReadPODDraftDefinition($identifier: MetafieldDefinitionIdentifierInput!) {
  metafieldDefinition(identifier: $identifier) {
    id namespace key ownerType type { name }
    capabilities { uniqueValues { enabled } }
    access { admin storefront customerAccount }
  }
}`

const podDraftCreateQuery = `mutation CreatePODDraft($input: ProductSetInput!) {
  productSet(input: $input, synchronous: true) {
    product { id }
    userErrors { code field }
  }
}`

const podDraftReadQuery = `query ReadPODDraft($identifier: ProductIdentifierInput!, $namespace: String!, $key: String!) {
  productByIdentifier(identifier: $identifier) {
    id status
    metafield(namespace: $namespace, key: $key) { namespace key type value }
    media(first: 2) {
      pageInfo { hasNextPage }
      nodes { id status mediaContentType }
    }
  }
}`

// podDraftProtocol is unhooked. The caller of a future integration must commit
// the durable one-shot CREATE claim before createDraft, and persist the ACK
// before reconciliation. This protocol conveys neither business approval nor
// retry authorization; a missing lookup result is not evidence of a fresh send.
type podDraftProtocol struct{ client *AdminClient }

func newPODDraftProtocol(transport *http.Client) podDraftProtocol {
	return podDraftProtocol{&AdminClient{http: boundedClient(transport), responseVersion: podDraftAPIVersion}}
}

type podDraftBinding struct {
	installation Installation
	definitionID string
	sourceKey    string
}

func (b podDraftBinding) namespace() string {
	return "app--" + strings.TrimPrefix(b.installation.AppID, "gid://shopify/App/")
}

func (p podDraftProtocol) checkBinding(ctx context.Context, b podDraftBinding, token string, write bool) error {
	if p.client == nil || !validGID(b.definitionID, "MetafieldDefinition") || !sourceKeyPattern.MatchString(b.sourceKey) {
		return ErrInvalidRequest
	}
	current, scopes, err := p.client.readInstallationScopes(ctx, b.installation.Domain, token, b.installation.AppID)
	if err != nil || current != b.installation || !slices.Contains(scopes, "read_products") || write && !slices.Contains(scopes, productWriteScope) {
		return ErrInstallationUnavailable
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
	input := map[string]string{"ownerType": "PRODUCT", "namespace": b.namespace(), "key": podDraftIdentityKey}
	if err := p.client.query(ctx, b.installation.Domain, token, podDraftDefinitionQuery, map[string]any{"identifier": input}, &data); err != nil {
		return ErrInstallationUnavailable
	}
	d := data.Definition
	if d == nil || d.ID != b.definitionID || d.Namespace != b.namespace() || d.Key != podDraftIdentityKey ||
		d.OwnerType != "PRODUCT" || d.Type.Name != "id" || !d.Capabilities.UniqueValues.Enabled ||
		d.Access.Admin != "PRIVATE" || d.Access.Storefront != "NONE" || d.Access.CustomerAccount != "NONE" {
		return ErrInstallationUnavailable
	}
	return nil
}

type podDraftCreateInput struct {
	draftInput
	Metafields []podDraftIDInput `json:"metafields"`
}

type podDraftIDInput struct {
	Namespace string `json:"namespace"`
	Key       string `json:"key"`
	Type      string `json:"type"`
	Value     string `json:"value"`
}

func (p podDraftProtocol) createDraft(ctx context.Context, b podDraftBinding, token string, approved Draft) (string, error) {
	if approved.SourceKey != b.sourceKey || approved.Currency != b.installation.Currency ||
		len(approved.Images) != 1 || !ValidStagedDraftImageResource(approved.Images[0].URL) ||
		approved.InventoryLocation != "" || len(approved.InventoryIDs) != 0 {
		return "", ErrInvalidRequest
	}
	input, err := approved.input()
	if err != nil {
		return "", err
	}
	if err := p.checkBinding(ctx, b, token, true); err != nil {
		return "", err
	}
	variables := map[string]podDraftCreateInput{"input": {
		draftInput: input,
		Metafields: []podDraftIDInput{{b.namespace(), podDraftIdentityKey, "id", b.sourceKey}},
	}}
	var data struct {
		Result *struct {
			Product *struct {
				ID string `json:"id"`
			} `json:"product"`
			UserErrors *[]json.RawMessage `json:"userErrors"`
		} `json:"productSet"`
	}
	if err := p.client.query(ctx, b.installation.Domain, token, podDraftCreateQuery, variables, &data); err != nil ||
		data.Result == nil || data.Result.UserErrors == nil || len(*data.Result.UserErrors) != 0 ||
		data.Result.Product == nil || !validGID(data.Result.Product.ID, "Product") {
		return "", ErrDraftOutcomeUnknown
	}
	return data.Result.Product.ID, nil
}

// podDraftEvidence identifies the one READY media record. It does not assert
// hosted byte equality, which this GraphQL response cannot prove.
type podDraftEvidence struct{ productID, mediaID string }

func (p podDraftProtocol) readOriginal(ctx context.Context, b podDraftBinding, token, expectedACK string) (podDraftEvidence, error) {
	if expectedACK != "" && !validGID(expectedACK, "Product") {
		return podDraftEvidence{}, ErrInvalidRequest
	}
	if err := p.checkBinding(ctx, b, token, false); err != nil {
		return podDraftEvidence{}, err
	}
	vars := map[string]any{
		"identifier": map[string]any{"customId": map[string]string{"namespace": b.namespace(), "key": podDraftIdentityKey, "value": b.sourceKey}},
		"namespace":  b.namespace(), "key": podDraftIdentityKey,
	}
	var data struct {
		Product json.RawMessage `json:"productByIdentifier"`
	}
	if err := p.client.query(ctx, b.installation.Domain, token, podDraftReadQuery, vars, &data); err != nil || len(data.Product) == 0 {
		return podDraftEvidence{}, ErrDraftUnverified
	}
	if string(data.Product) == "null" {
		return podDraftEvidence{}, nil
	}
	var product struct {
		ID        string `json:"id"`
		Status    string `json:"status"`
		Metafield *struct {
			Namespace string `json:"namespace"`
			Key       string `json:"key"`
			Type      string `json:"type"`
			Value     string `json:"value"`
		} `json:"metafield"`
		Media *struct {
			PageInfo *struct {
				HasNextPage *bool `json:"hasNextPage"`
			} `json:"pageInfo"`
			Nodes []struct {
				ID               string `json:"id"`
				Status           string `json:"status"`
				MediaContentType string `json:"mediaContentType"`
			} `json:"nodes"`
		} `json:"media"`
	}
	if !decodeAdminJSON(data.Product, &product) || !validGID(product.ID, "Product") ||
		expectedACK != "" && product.ID != expectedACK || product.Status != "DRAFT" || product.Metafield == nil ||
		product.Metafield.Namespace != b.namespace() || product.Metafield.Key != podDraftIdentityKey ||
		product.Metafield.Type != "id" || product.Metafield.Value != b.sourceKey ||
		product.Media == nil || product.Media.PageInfo == nil || product.Media.PageInfo.HasNextPage == nil ||
		*product.Media.PageInfo.HasNextPage || len(product.Media.Nodes) != 1 {
		return podDraftEvidence{}, ErrDraftUnverified
	}
	m := product.Media.Nodes[0]
	if !validGID(m.ID, "MediaImage") || m.Status != "READY" || m.MediaContentType != "IMAGE" {
		return podDraftEvidence{}, ErrDraftUnverified
	}
	return podDraftEvidence{product.ID, m.ID}, nil
}
