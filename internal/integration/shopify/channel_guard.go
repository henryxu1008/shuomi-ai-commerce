package shopify

import (
	"context"
	"errors"
)

var ErrChannelScopeUnverified = errors.New("Shopify could not verify the selected publication scope")

const channelPublicationListQuery = `query ChannelPublicationList($catalog:CatalogType!, $after:String) {
	publications(first:50, after:$after, catalogType:$catalog) {
		pageInfo { hasNextPage endCursor }
		nodes { id autoPublish channels(first:2) { pageInfo { hasNextPage } nodes { id handle } } }
	}
}`

const channelPublicationAssociationsQuery = `query ChannelPublicationAssociations($id:ID!, $catalog:CatalogType!, $after:String) {
	product(id:$id) {
		id
		resourcePublicationsV2(first:50, after:$after, catalogType:$catalog, onlyPublished:false) {
			pageInfo { hasNextPage endCursor }
			nodes { isPublished publication { id } }
		}
	}
}`

// OnlineStorePublication is the channel and publication pair certified by
// Store Center for the approved development installation.
type OnlineStorePublication struct {
	PublicationID string
	ChannelID     string
}

type channelPageInfo struct {
	HasNextPage *bool   `json:"hasNextPage"`
	EndCursor   *string `json:"endCursor"`
}

type channelConnection[T any] struct {
	PageInfo channelPageInfo `json:"pageInfo"`
	Nodes    []T             `json:"nodes"`
}

type channelID struct {
	ID string `json:"id"`
}

type publicationChannel struct {
	ID     string `json:"id"`
	Handle string `json:"handle"`
}

type channelPublicationNode struct {
	ID          string                                 `json:"id"`
	AutoPublish *bool                                  `json:"autoPublish"`
	Channels    *channelConnection[publicationChannel] `json:"channels"`
}

type channelAssociationNode struct {
	Publication channelID `json:"publication"`
	IsPublished *bool     `json:"isPublished"`
}

func (c *AdminClient) VerifyChannelScope(ctx context.Context, expected Installation, token, productID string, channel OnlineStorePublication) (ChannelPublicationObservation, error) {
	if !validGID(productID, "Product") || !validGID(channel.PublicationID, "Publication") || !validGID(channel.ChannelID, "Channel") {
		return ChannelPublicationObservation{}, ErrInvalidRequest
	}
	if err := c.channelInstallation(ctx, expected, token, true); err != nil {
		return ChannelPublicationObservation{}, err
	}
	return c.verifyChannelScope(ctx, expected.Domain, token, productID, channel, false)
}

func (c *AdminClient) ReadGuardedChannelResult(ctx context.Context, expected Installation, token, productID string, channel OnlineStorePublication) (ChannelPublicationObservation, error) {
	if !validGID(productID, "Product") || !validGID(channel.PublicationID, "Publication") || !validGID(channel.ChannelID, "Channel") {
		return ChannelPublicationObservation{}, ErrInvalidRequest
	}
	if err := c.channelInstallation(ctx, expected, token, false); err != nil {
		return ChannelPublicationObservation{}, err
	}
	return c.verifyChannelScope(ctx, expected.Domain, token, productID, channel, true)
}

func (c *AdminClient) verifyChannelScope(ctx context.Context, domain, token, productID string, channel OnlineStorePublication, allowPublished bool) (ChannelPublicationObservation, error) {
	seen := make(map[string]struct{})
	found := false
	for _, catalog := range []string{"APP", "MARKET", "COMPANY_LOCATION", "NONE"} {
		err := visitChannelPages(func(after *string) (channelConnection[channelPublicationNode], error) {
			var data struct {
				Publications channelConnection[channelPublicationNode] `json:"publications"`
			}
			err := c.query(ctx, domain, token, channelPublicationListQuery, map[string]any{"catalog": catalog, "after": after}, &data)
			return data.Publications, err
		}, func(node channelPublicationNode) bool {
			if _, exists := seen[node.ID]; exists || !validGID(node.ID, "Publication") || node.AutoPublish == nil {
				return false
			}
			seen[node.ID] = struct{}{}
			if node.ID != channel.PublicationID {
				return !*node.AutoPublish
			}
			if *node.AutoPublish || catalog != "APP" || node.Channels == nil || node.Channels.PageInfo.HasNextPage == nil ||
				*node.Channels.PageInfo.HasNextPage || len(node.Channels.Nodes) != 1 || node.Channels.Nodes[0].ID != channel.ChannelID || node.Channels.Nodes[0].Handle != "online_store" {
				return false
			}
			found = true
			return true
		})
		if err != nil {
			return ChannelPublicationObservation{}, err
		}
		err = visitChannelPages(func(after *string) (channelConnection[channelAssociationNode], error) {
			var data struct {
				Product *struct {
					ID           string                                    `json:"id"`
					Associations channelConnection[channelAssociationNode] `json:"resourcePublicationsV2"`
				} `json:"product"`
			}
			input := map[string]any{"id": productID, "catalog": catalog, "after": after}
			err := c.query(ctx, domain, token, channelPublicationAssociationsQuery, input, &data)
			if err != nil || data.Product == nil || data.Product.ID != productID {
				return channelConnection[channelAssociationNode]{}, ErrChannelScopeUnverified
			}
			return data.Product.Associations, nil
		}, func(node channelAssociationNode) bool {
			return allowPublished && catalog == "APP" && node.Publication.ID == channel.PublicationID && node.IsPublished != nil && *node.IsPublished
		})
		if err != nil {
			return ChannelPublicationObservation{}, err
		}
	}
	if !found {
		return ChannelPublicationObservation{}, ErrChannelScopeUnverified
	}
	return c.findChannelPublication(ctx, domain, token, productID, channel.PublicationID)
}

func visitChannelPages[T any](read func(*string) (channelConnection[T], error), visit func(T) bool) error {
	var after *string
	seen := make(map[string]struct{})
	for range 8 {
		value, err := read(after)
		if err != nil || value.Nodes == nil || len(value.Nodes) > 50 || value.PageInfo.HasNextPage == nil {
			return ErrChannelScopeUnverified
		}
		for _, node := range value.Nodes {
			if !visit(node) {
				return ErrChannelScopeUnverified
			}
		}
		if !*value.PageInfo.HasNextPage {
			return nil
		}
		cursor := value.PageInfo.EndCursor
		if cursor == nil || len(*cursor) == 0 || len(*cursor) > 2048 {
			return ErrChannelScopeUnverified
		}
		if _, repeated := seen[*cursor]; repeated {
			return ErrChannelScopeUnverified
		}
		seen[*cursor] = struct{}{}
		after = cursor
	}
	return ErrChannelScopeUnverified
}
