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
	Purpose             string `json:"purpose,omitempty"`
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
		if row.Purpose != "" && (row.Purpose != aicapability.OwnedFlarePurpose || !aicapability.IsOwnedFlare("openai", row.Model, aicapability.FlareImageProtocol, row.MaximumReferences) || row.EndpointDigest != (credential.Metadata{BaseURL: credential.OfficialOpenAIBaseURL}).WithIdentity().EndpointDigest) {
			return d.ErrInvalid
		}
		key := [3]string{row.OrganizationID, row.ConnectionID, row.Model}
		if !credential.ValidID(row.OrganizationID) || row.OrganizationID == credential.PlatformOwner ||
			!credential.IsRegisteredConnection(row.ConnectionID) || !credential.ValidID(row.CredentialReference) ||
			err != nil || len(endpoint) != sha256.Size || strings.ToLower(row.EndpointDigest) != row.EndpointDigest ||
			!d.ValidFact(row.Model, 128) || aicapability.GRSaiProductImageReferenceLimit(row.Model) != 0 ||
			!d.ValidFact(row.Version, 64) || row.MaximumReferences < 1 || row.Purpose == "" && row.MaximumReferences > aicapability.GRSaiProductImageProtocolMaximumReferences ||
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
		case credential.OfficialMiniTemplate:
			if option, ok := c.approvedManualFlare(ctx, org, row); ok {
				options = append(options, option)
			}
			continue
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
				if evidence.Purpose != "" || evidence.OrganizationID != org || evidence.ConnectionID != row.ConnectionID ||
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

func (c *SharedCatalog) approvedManualFlare(ctx context.Context, org string, row credential.Registration) (d.OwnedProductImageOption, bool) {
	var none d.OwnedProductImageOption
	if row.OrganizationID != org || row.Template != credential.OfficialMiniTemplate {
		return none, false
	}
	m, err := c.Managed.Metadata.Metadata(ctx, org, row.ConnectionID)
	if err != nil {
		return none, false
	}
	return c.VerifiedManualProductImage(org, row, m)
}

func (c *SharedCatalog) ManualProductImagesEnabled(org string) bool {
	return c != nil && org != "" && org == c.ManualImageOrganization && c.Managed != nil && c.Managed.Registrations != nil && c.Managed.Metadata != nil
}

// Only the built-in unbound default may follow deployment admission. Count
// approvals before filtering stale accounts, so revocation never switches payers.
func (c *SharedCatalog) ManualImagePlaceholder(org string, ref d.ModelBindingReference) bool {
	if !c.ManualProductImagesEnabled(org) || c.Catalog == nil || ref.ID != "openai-flare" || ref.Version != "approved-default-v1" {
		return false
	}
	for _, sc := range c.Catalog.sharedScopes(org) {
		if _, ok := c.Catalog.definitions[sc][ref.ID]; ok {
			return false
		}
	}
	return true
}
func (c *SharedCatalog) FollowsManualImage(org string, base d.ModelQualification, o d.OwnedProductImageOption) bool {
	if base.Ready || base.Reason != "PROTOCOL_AND_COST_BOUND_MISSING" || base.OrganizationID != org || base.Category != d.ModelCategoryImage || !c.ManualImagePlaceholder(org, base.Reference) {
		return false
	}
	var match bool
	for _, proof := range c.Managed.OwnedImageEvidence {
		if proof.OrganizationID != org || proof.Purpose != aicapability.OwnedFlarePurpose {
			continue
		}
		if match || proof.ConnectionID != o.ConnectionID || proof.CredentialReference != o.CredentialVersion || proof.EndpointDigest != o.EndpointDigest || proof.Model != o.Model {
			return false
		}
		match = true
	}
	return match
}

// Reuse the same proof for option reads and for metadata locked by the selection transaction.
func (c *SharedCatalog) VerifiedManualProductImage(org string, row credential.Registration, m credential.Metadata) (d.OwnedProductImageOption, bool) {
	var none d.OwnedProductImageOption
	if row.OrganizationID != org || row.Template != credential.OfficialMiniTemplate || !credential.IsRegisteredConnection(row.ConnectionID) || c.Managed == nil {
		return none, false
	}
	for _, approval := range c.Managed.OwnedImageEvidence {
		if approval.Purpose != aicapability.OwnedFlarePurpose || approval.OrganizationID != org || approval.ConnectionID != row.ConnectionID || ValidateOwnedImageEvidence([]OwnedImageEvidence{approval}) != nil {
			continue
		}
		if !m.Enabled || !m.KeyPresent || m.OrganizationID != org || m.ConnectionID != row.ConnectionID ||
			m.Provider != "openai" || m.Channel != credential.OfficialOpenAIChannel || m.Region != "global" || m.BaseURL != credential.OfficialOpenAIBaseURL ||
			m.Reference != approval.CredentialReference || m.Reference != m.WithIdentity().Reference || m.EndpointDigest != approval.EndpointDigest {
			return none, false
		}
		profile := aicapability.ManualFlareProfile(approval.MaximumReferences)
		policy, _ := json.Marshal(profile)
		binding := ownedProductImageDigest(profile.Purpose, org, row.ConnectionID, profile.Model)
		return d.OwnedProductImageOption{Provider: m.Provider, Model: profile.Model, Protocol: profile.Protocol, Channel: m.Channel, Region: m.Region, BaseURL: m.BaseURL,
			BindingID: binding, RevisionID: ownedProductImageDigest(binding, row.Template, m.Reference, m.EndpointDigest, approval.Version, string(policy)),
			ConnectionID: row.ConnectionID, ChannelName: row.Name, CredentialVersion: m.Reference, EndpointDigest: m.EndpointDigest, ConfiguredMaximumReferences: profile.MaximumReferences}, true
	}
	return none, false
}
