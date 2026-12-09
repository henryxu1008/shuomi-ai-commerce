package routeconfiguration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

const MaximumExtraOwnedImageModelsPerOrganization = 16

// OwnedImageEvidence is supplied by the trusted model configuration.
type OwnedImageEvidence struct {
	OrganizationID      string `json:"organizationId"`
	ConnectionID        string `json:"connectionId"`
	CredentialReference string `json:"credentialReference"`
	EndpointDigest      string `json:"endpointDigest"`
	Model               string `json:"model"`
	Version             string `json:"version"`
	MaximumReferences   int    `json:"maximumReferences"`
}

func ValidateOwnedImageEvidence(rows []OwnedImageEvidence) error {
	if len(rows) > 128 {
		return d.ErrInvalid
	}
	counts := make(map[string]int)
	seen := make(map[[3]string]bool)
	for _, row := range rows {
		endpoint, err := hex.DecodeString(row.EndpointDigest)
		key := [3]string{row.OrganizationID, row.ConnectionID, row.Model}
		if !credential.ValidID(row.OrganizationID) || row.OrganizationID == credential.PlatformOwner ||
			!credential.IsRegisteredConnection(row.ConnectionID) || !credential.ValidID(row.CredentialReference) ||
			err != nil || len(endpoint) != sha256.Size || strings.ToLower(row.EndpointDigest) != row.EndpointDigest ||
			!d.ValidFact(row.Model, 128) || aicapability.GRSaiProductImageReferenceLimit(row.Model) != 0 ||
			!d.ValidFact(row.Version, 64) || row.MaximumReferences < 1 || row.MaximumReferences > aicapability.GRSaiProductImageProtocolMaximumReferences ||
			seen[key] || counts[row.OrganizationID] >= MaximumExtraOwnedImageModelsPerOrganization {
			return d.ErrInvalid
		}
		counts[row.OrganizationID]++
		seen[key] = true
	}
	return nil
}

func (c *SharedCatalog) ReadOwnedProductImages(ctx context.Context, org string) ([]d.OwnedProductImageOption, error) {
	if c == nil || c.Managed == nil || c.Managed.Registrations == nil || c.Managed.Metadata == nil {
		return nil, nil
	}
	if !credential.ValidID(org) || org == credential.PlatformOwner {
		return nil, d.ErrInvalid
	}
	registrations, err := c.Managed.Registrations.Registrations(ctx, org)
	if err != nil {
		return nil, err
	}
	options := make([]d.OwnedProductImageOption, 0)
	for _, row := range registrations {
		var option d.OwnedProductImageOption
		switch row.Template {
		case credential.GRSaiImageTemplate:
			option = d.OwnedProductImageOption{Provider: "grsai", Model: aicapability.GRSaiProductImageModel,
				Protocol: aicapability.GRSaiProductImageProtocol, Channel: credential.GRSaiImageChannel}
		case credential.ToAPIsImageTemplate:
			option = d.OwnedProductImageOption{Provider: aicapability.ToAPIsProductImageProvider, Model: aicapability.ToAPIsProductImageModel,
				Protocol: aicapability.ToAPIsProductImageProtocol, BaseURL: aicapability.ToAPIsProductImageBaseURL, Channel: credential.ToAPIsImageChannel, Region: "global"}
		default:
			continue
		}
		if row.OrganizationID != org || !credential.IsRegisteredConnection(row.ConnectionID) {
			return nil, d.ErrUnavailable
		}
		metadata, err := c.Managed.Metadata.Metadata(ctx, org, row.ConnectionID)
		if errors.Is(err, credential.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !metadata.Enabled || !metadata.KeyPresent {
			continue
		}
		if option.Provider == "grsai" {
			option.BaseURL = metadata.BaseURL
			option.Region = aicapability.GRSaiProductImageRegion(metadata.BaseURL)
		}
		if option.Region == "" || metadata.OrganizationID != org || metadata.ConnectionID != row.ConnectionID ||
			metadata.Channel != option.Channel || metadata.Provider != option.Provider ||
			metadata.Region != option.Region || metadata.BaseURL != option.BaseURL ||
			!credential.ValidID(metadata.Reference) || !d.ValidFact(metadata.EndpointDigest, 64) {
			return nil, d.ErrUnavailable
		}
		option.BindingID = ownedProductImageDigest(option.Protocol, org, row.ConnectionID)
		option.RevisionID = ownedProductImageDigest(option.BindingID, metadata.Reference, metadata.EndpointDigest)
		option.ConnectionID, option.ChannelName = row.ConnectionID, row.Name
		option.CredentialVersion, option.EndpointDigest = metadata.Reference, metadata.EndpointDigest
		options = append(options, option)
		if option.Channel == credential.GRSaiImageChannel {
			flare := option
			flare.Model = aicapability.GRSaiFlareProductImageModel
			flare.BindingID = ownedProductImageDigest(flare.Protocol, org, row.ConnectionID, flare.Model)
			flare.RevisionID = ownedProductImageDigest(flare.BindingID, metadata.Reference, metadata.EndpointDigest)
			options = append(options, flare)
			for _, evidence := range c.Managed.OwnedImageEvidence {
				if evidence.OrganizationID != org || evidence.ConnectionID != row.ConnectionID ||
					evidence.CredentialReference != metadata.Reference || evidence.EndpointDigest != metadata.EndpointDigest {
					continue
				}
				configured := option
				configured.Model, configured.ConfiguredMaximumReferences = evidence.Model, evidence.MaximumReferences
				configured.BindingID = ownedProductImageDigest(option.Protocol, org, row.ConnectionID, evidence.Model)
				configured.RevisionID = ownedProductImageDigest(configured.BindingID, metadata.Reference, metadata.EndpointDigest,
					evidence.Version, strconv.Itoa(evidence.MaximumReferences))
				options = append(options, configured)
			}
		}
	}
	return options, nil
}

func ownedProductImageDigest(values ...string) string {
	encoded, _ := json.Marshal(values)
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:])
}
