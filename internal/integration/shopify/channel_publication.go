package shopify

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"time"
)

const publicationReadScope = "read_publications"
const publicationWriteScope = "write_publications"

const channelProductStatusQuery = `query ChannelPublicationStatus($id: ID!, $publication: ID!) {
	product(id:$id) { id status publishedOnPublication(publicationId:$publication) }
}`

const activateChannelProductQuery = `mutation ActivateChannelProduct($product: ProductUpdateInput!) {
	productUpdate(product:$product) { product { id status } userErrors { field message } }
}`

const publishChannelProductQuery = `mutation PublishChannelProduct($id: ID!, $input: [PublicationInput!]!) {
	publishablePublish(id:$id,input:$input) { publishable { ... on Product { id } } userErrors { field message } }
}`

var ErrChannelOutcomeUnknown = errors.New("Shopify channel operation outcome could not be verified")

type ChannelPublicationObservation struct {
	ProductID string
	Active    bool
	Published bool
}

// ChannelPublicationWrite is bound to one verified development installation,
// product and publication. Each handle permits only one mutation.
type ChannelPublicationWrite struct {
	client        *AdminClient
	installation  Installation
	token         string
	productID     string
	publicationID string
	expiresAt     time.Time
	used          *atomic.Bool
}

func (*ChannelPublicationWrite) String() string   { return "Shopify channel write [redacted]" }
func (*ChannelPublicationWrite) GoString() string { return "Shopify channel write [redacted]" }

func (w *ChannelPublicationWrite) StartDeadline() time.Time { return w.expiresAt }

func (c *AdminClient) VerifyChannelInstallation(ctx context.Context, expected Installation, token string) error {
	return c.channelInstallation(ctx, expected, token, true)
}

func (c *AdminClient) channelInstallation(ctx context.Context, expected Installation, token string, write bool) error {
	if c == nil || !c.developmentStoresOnly || !validGID(expected.ShopID, "Shop") || !validGID(expected.ID, "AppInstallation") {
		return ErrInstallationUnavailable
	}
	current, scopes, err := c.readInstallationScopes(ctx, expected.Domain, token, expected.AppID)
	canWrite := slices.Contains(scopes, publicationWriteScope)
	canRead := canWrite || slices.Contains(scopes, publicationReadScope)
	if err != nil || current != expected || !slices.Contains(scopes, productWriteScope) || !canRead || write && !canWrite {
		return ErrInstallationUnavailable
	}
	return nil
}

func (c *AdminClient) PrepareGuardedChannelWrite(ctx context.Context, expected Installation, token, productID string, channel OnlineStorePublication) (*ChannelPublicationWrite, ChannelPublicationObservation, error) {
	observation, err := c.VerifyChannelScope(ctx, expected, token, productID, channel)
	if err != nil {
		return nil, ChannelPublicationObservation{}, err
	}
	return &ChannelPublicationWrite{client: c, installation: expected, token: token, productID: productID, publicationID: channel.PublicationID,
		expiresAt: time.Now().Add(adminTimeout), used: new(atomic.Bool)}, observation, nil
}

func (c *AdminClient) FindChannelPublication(ctx context.Context, expected Installation, token, productID, publicationID string) (ChannelPublicationObservation, error) {
	if err := c.channelInstallation(ctx, expected, token, false); err != nil {
		return ChannelPublicationObservation{}, err
	}
	return c.findChannelPublication(ctx, expected.Domain, token, productID, publicationID)
}

func (c *AdminClient) findChannelPublication(ctx context.Context, domain, token, productID, publicationID string) (ChannelPublicationObservation, error) {
	if !validGID(productID, "Product") || !validGID(publicationID, "Publication") {
		return ChannelPublicationObservation{}, ErrInvalidRequest
	}
	var data struct {
		Product *struct {
			ID        string `json:"id"`
			Status    string `json:"status"`
			Published *bool  `json:"publishedOnPublication"`
		} `json:"product"`
	}
	if err := c.query(ctx, domain, token, channelProductStatusQuery, map[string]string{"id": productID, "publication": publicationID}, &data); err != nil ||
		data.Product == nil || data.Product.ID != productID || data.Product.Published == nil ||
		!slices.Contains([]string{"ACTIVE", "ARCHIVED", "DRAFT", "UNLISTED"}, data.Product.Status) {
		return ChannelPublicationObservation{}, ErrChannelOutcomeUnknown
	}
	return ChannelPublicationObservation{ProductID: productID, Active: data.Product.Status == "ACTIVE", Published: *data.Product.Published}, nil
}

func (w *ChannelPublicationWrite) maySend(ctx context.Context) bool {
	return w != nil && ctx != nil && ctx.Err() == nil && w.used != nil && time.Now().Before(w.expiresAt) && w.used.CompareAndSwap(false, true)
}

func (w *ChannelPublicationWrite) Activate(ctx context.Context) error {
	if !w.maySend(ctx) {
		return ErrInvalidRequest
	}
	var data struct {
		Update *struct {
			Product *struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"product"`
			UserErrors []struct {
				Message string `json:"message"`
			} `json:"userErrors"`
		} `json:"productUpdate"`
	}
	input := map[string]any{"product": map[string]string{"id": w.productID, "status": "ACTIVE"}}
	if err := w.client.query(ctx, w.installation.Domain, w.token, activateChannelProductQuery, input, &data); err != nil ||
		data.Update == nil || data.Update.UserErrors == nil || len(data.Update.UserErrors) != 0 || data.Update.Product == nil ||
		data.Update.Product.ID != w.productID || data.Update.Product.Status != "ACTIVE" {
		return ErrChannelOutcomeUnknown
	}
	return nil
}

func (w *ChannelPublicationWrite) Publish(ctx context.Context) error {
	if !w.maySend(ctx) {
		return ErrInvalidRequest
	}
	var data struct {
		Publish *struct {
			Publishable *struct {
				ID string `json:"id"`
			} `json:"publishable"`
			UserErrors []struct {
				Message string `json:"message"`
			} `json:"userErrors"`
		} `json:"publishablePublish"`
	}
	input := map[string]any{"id": w.productID, "input": []map[string]string{{"publicationId": w.publicationID}}}
	if err := w.client.query(ctx, w.installation.Domain, w.token, publishChannelProductQuery, input, &data); err != nil ||
		data.Publish == nil || data.Publish.UserErrors == nil || len(data.Publish.UserErrors) != 0 ||
		data.Publish.Publishable == nil || data.Publish.Publishable.ID != w.productID {
		return ErrChannelOutcomeUnknown
	}
	return nil
}
