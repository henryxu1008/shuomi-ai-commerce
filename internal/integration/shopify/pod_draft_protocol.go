package shopify

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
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
      nodes { id status mediaContentType ... on MediaImage { originalSource { url fileSize } } }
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

// PODOpaqueID is independent of every Shuomi product, store and member key.
// Its wire value is deliberately unavailable to callers of this package.
type PODOpaqueID struct{ value string }

func ParsePODOpaqueID(raw string) (PODOpaqueID, error) {
	if !sourceKeyPattern.MatchString(raw) {
		return PODOpaqueID{}, ErrInvalidRequest
	}
	return PODOpaqueID{value: raw}, nil
}

func (PODOpaqueID) String() string   { return "POD opaque ID [redacted]" }
func (PODOpaqueID) GoString() string { return "POD opaque ID [redacted]" }

type podDraftBinding struct {
	installation Installation
	definitionID string
	opaqueID     PODOpaqueID
}

func (b podDraftBinding) namespace() string {
	return "app--" + strings.TrimPrefix(b.installation.AppID, "gid://shopify/App/")
}

func (p podDraftProtocol) checkBinding(ctx context.Context, b podDraftBinding, token string, write bool) error {
	if p.client == nil || !validGID(b.definitionID, "MetafieldDefinition") {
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
		d.Access.Admin != "MERCHANT_READ" || d.Access.Storefront != "NONE" || d.Access.CustomerAccount != "NONE" {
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
	if approved.SourceKey != "" || b.opaqueID == (PODOpaqueID{}) || approved.Currency != b.installation.Currency ||
		len(approved.Images) != 1 || !ValidStagedDraftImageResource(approved.Images[0].URL) ||
		approved.InventoryLocation != "" || len(approved.InventoryIDs) != 0 {
		return "", ErrInvalidRequest
	}
	approved.SourceKey = b.opaqueID.value
	input, err := approved.input()
	if err != nil {
		return "", err
	}
	if err := p.checkBinding(ctx, b, token, true); err != nil {
		return "", err
	}
	variables := map[string]podDraftCreateInput{"input": {
		draftInput: input,
		Metafields: []podDraftIDInput{{b.namespace(), podDraftIdentityKey, "id", b.opaqueID.value}},
	}}
	var data struct {
		Result *struct {
			Product *struct {
				ID string `json:"id"`
			} `json:"product"`
			UserErrors *[]json.RawMessage `json:"userErrors"`
		} `json:"productSet"`
	}
	if err := p.sendOneMutation(ctx, b.installation.Domain, token, podDraftCreateQuery, variables, &data); err != nil ||
		data.Result == nil || data.Result.UserErrors == nil || len(*data.Result.UserErrors) != 0 ||
		data.Result.Product == nil || !validGID(data.Result.Product.ID, "Product") {
		return "", ErrDraftOutcomeUnknown
	}
	return data.Result.Product.ID, nil
}

// sendOneMutation has no repeatable body, redirect, retry loop or idempotency
// header. The offline injected RoundTripper is the boundary of this proof;
// this does not claim every future intermediary can never replay a request.
func (p podDraftProtocol) sendOneMutation(ctx context.Context, domain, token, document string, variables any, output any) error {
	wire, err := json.Marshal(struct {
		Query     string `json:"query"`
		Variables any    `json:"variables"`
	}{document, variables})
	if err != nil {
		return ErrDraftOutcomeUnknown
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://"+domain+adminPath, bytes.NewReader(wire))
	if err != nil {
		return ErrDraftOutcomeUnknown
	}
	req.GetBody = nil
	req.Header.Set("X-Shopify-Access-Token", token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := p.client.http.Do(req)
	if err != nil {
		return ErrDraftOutcomeUnknown
	}
	defer resp.Body.Close()
	versions := resp.Header.Values("X-Shopify-API-Version")
	if resp.StatusCode != http.StatusOK || len(versions) != 1 || versions[0] != podDraftAPIVersion {
		return ErrDraftOutcomeUnknown
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAdminResponse+1))
	var reply struct {
		Data   json.RawMessage   `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	if err != nil || len(raw) > maxAdminResponse || !decodeAdminJSON(raw, &reply) ||
		len(reply.Errors) != 0 || len(reply.Data) == 0 || string(reply.Data) == "null" || !decodeAdminJSON(reply.Data, output) {
		return ErrDraftOutcomeUnknown
	}
	return nil
}

// podDraftEvidence identifies the one READY media record. It does not assert
// hosted byte equality, which this GraphQL response cannot prove.
type podDraftEvidence struct {
	productID, mediaID string
	media              draftGalleryMedia
}

func (p podDraftProtocol) readOriginal(ctx context.Context, b podDraftBinding, token, expectedACK string) (podDraftEvidence, error) {
	if b.opaqueID == (PODOpaqueID{}) || expectedACK != "" && !validGID(expectedACK, "Product") {
		return podDraftEvidence{}, ErrInvalidRequest
	}
	if err := p.checkBinding(ctx, b, token, false); err != nil {
		return podDraftEvidence{}, err
	}
	vars := map[string]any{
		"identifier": map[string]any{"customId": map[string]string{"namespace": b.namespace(), "key": podDraftIdentityKey, "value": b.opaqueID.value}},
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
			Nodes []draftGalleryMedia `json:"nodes"`
		} `json:"media"`
	}
	if !decodeAdminJSON(data.Product, &product) || !validGID(product.ID, "Product") ||
		expectedACK != "" && product.ID != expectedACK || product.Status != "DRAFT" || product.Metafield == nil ||
		product.Metafield.Namespace != b.namespace() || product.Metafield.Key != podDraftIdentityKey ||
		product.Metafield.Type != "id" || product.Metafield.Value != b.opaqueID.value ||
		product.Media == nil || product.Media.PageInfo == nil || product.Media.PageInfo.HasNextPage == nil ||
		*product.Media.PageInfo.HasNextPage || len(product.Media.Nodes) != 1 {
		return podDraftEvidence{}, ErrDraftUnverified
	}
	m := product.Media.Nodes[0]
	if !validGID(m.ID, "MediaImage") || m.Status != "READY" || m.MediaContentType != "IMAGE" {
		return podDraftEvidence{}, ErrDraftUnverified
	}
	return podDraftEvidence{product.ID, m.ID, m}, nil
}

// verifyOriginalMedia is distinct from metadata observation. Missing or
// re-encoded originals hold; READY alone is not evidence of approved bytes.
func (e podDraftEvidence) verifyOriginalMedia(ctx context.Context, offlineImages *http.Client, expected DraftMediaFingerprint) error {
	if e.productID == "" || e.media.ID == "" || offlineImages == nil || expected.Size <= 0 || expected.Hash == ([32]byte{}) {
		return ErrDraftUnverified
	}
	matched := matchDraftOriginal(expected, downloadDraftOriginals(ctx, boundedClient(offlineImages), []draftGalleryMedia{e.media}))
	if matched.State != DraftMediaPresent || matched.MediaID != e.media.ID {
		return ErrDraftUnverified
	}
	return nil
}
