package routeconfiguration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

// AcquisitionTitleApprovalTarget returns a copy of the server-owned target and
// a confirmation version binding every field of that target.
func (s *PlatformChannels) AcquisitionTitleApprovalTarget() (d.BailianAcquisitionTitleApproval, string) {
	if s == nil || s.BailianAcquisitionTitleApprovalTarget == nil {
		return d.BailianAcquisitionTitleApproval{}, ""
	}
	a := *s.BailianAcquisitionTitleApprovalTarget
	if !validAcquisitionTitleTarget(a) {
		return d.BailianAcquisitionTitleApproval{}, ""
	}
	a.ValidUntil = a.ValidUntil.UTC()
	return a, BailianAcquisitionTitleApprovalVersion(a)
}

// BailianAcquisitionTitleApprovalVersion binds the complete approved target to
// its receipt, independently of the currently staged target.
func BailianAcquisitionTitleApprovalVersion(a d.BailianAcquisitionTitleApproval) string {
	a.ValidUntil = a.ValidUntil.UTC()
	raw, err := json.Marshal(a)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(raw)
	return hex.EncodeToString(digest[:])
}

func validAcquisitionTitleTarget(a d.BailianAcquisitionTitleApproval) bool {
	return validAcquisitionTitleEnterprise(a.OrganizationID) &&
		matchesBailianAcquisitionTitleApproval(&a, a.OrganizationID, a.Profile) &&
		credential.IsRegisteredConnection(a.Profile.ConnectionID) &&
		agentconfig.BailianNativeTitleProfile(a.Profile) && a.Profile.Validate() == nil && !a.ValidUntil.IsZero()
}

func validAcquisitionTitleEnterprise(org string) bool {
	return d.ValidFact(org, 128) && org != credential.PlatformOwner
}

func validAcquisitionTitleRevision(r d.Revision) bool {
	a := r.Payload.BailianAcquisitionTitleApproval
	if r.Scope != d.BailianAcquisitionTitleScope() || r.SchemaVersion != 1 || !d.ValidFact(r.ID, 128) ||
		!d.ValidFact(r.ActorID, 128) || a == nil || !validAcquisitionTitleEnterprise(a.OrganizationID) {
		return false
	}
	// A disabled revision preserves which enterprise this single scope belongs to.
	return a.Enabled || *a == (d.BailianAcquisitionTitleApproval{OrganizationID: a.OrganizationID})
}

func (s *PlatformChannels) CurrentBailianAcquisitionTitleApproval(ctx context.Context) (d.Revision, error) {
	if s == nil || s.Reader == nil {
		return d.Revision{}, d.ErrUnavailable
	}
	return currentAcquisitionTitleApproval(ctx, s.Reader)
}

func currentAcquisitionTitleApproval(ctx context.Context, reader d.CurrentReader) (d.Revision, error) {
	revision, err := reader.Current(ctx, d.BailianAcquisitionTitleScope())
	if err != nil {
		return d.Revision{}, err
	}
	if !validAcquisitionTitleRevision(revision) {
		return d.Revision{}, d.ErrUnavailable
	}
	return revision, nil
}

func (s *PlatformChannels) BailianAcquisitionTitleApprovalReceipt(ctx context.Context, actor, key string) (d.Revision, error) {
	if !d.ValidFact(actor, 128) || !d.ValidFact(key, 128) {
		return d.Revision{}, d.ErrInvalid
	}
	if s == nil || s.Writer == nil {
		return d.Revision{}, d.ErrUnavailable
	}
	r, err := s.Writer.Receipt(ctx, d.BailianAcquisitionTitleScope(), key)
	if err != nil {
		return d.Revision{}, err
	}
	if r.ActorID != actor || r.Key != key {
		return d.Revision{}, d.ErrNotFound
	}
	if !validAcquisitionTitleRevision(r) {
		return d.Revision{}, d.ErrUnavailable
	}
	return r, nil
}

func (s *PlatformChannels) PublishBailianAcquisitionTitleApproval(ctx context.Context, actor, member, key, expectedRevision string,
	enabled bool, expectedTargetVersion string, authorize func(context.Context) error,
) (d.Revision, error) {
	if !d.ValidFact(actor, 128) || !d.ValidFact(member, 128) || !d.ValidFact(key, 128) ||
		!d.ValidFact(expectedRevision, 128) || authorize == nil {
		return d.Revision{}, d.ErrInvalid
	}
	if enabled {
		digest, err := hex.DecodeString(expectedTargetVersion)
		if err != nil || len(digest) != sha256.Size || hex.EncodeToString(digest) != expectedTargetVersion {
			return d.Revision{}, d.ErrInvalid
		}
	} else if expectedTargetVersion != "" || expectedRevision == d.NoRevision {
		return d.Revision{}, d.ErrConflict
	}
	if s == nil || s.Writer == nil {
		return d.Revision{}, d.ErrUnavailable
	}

	// The original request remains verifiable after the staged target has changed or disappeared.
	raw, err := json.Marshal(struct {
		Actor, Member, ExpectedRevision, ExpectedTargetVersion string
		Enabled                                                bool
	}{actor, member, expectedRevision, expectedTargetVersion, enabled})
	if err != nil {
		return d.Revision{}, d.ErrInvalid
	}
	digest := sha256.Sum256(raw)
	cmd := d.Command{
		Scope: d.BailianAcquisitionTitleScope(), ActorID: actor, Key: key,
		Input: d.Input{ExpectedRevision: expectedRevision}, Fingerprint: hex.EncodeToString(digest[:]), AuthorizeWrite: authorize,
	}
	target, version := s.AcquisitionTitleApprovalTarget()
	if enabled && version == expectedTargetVersion {
		cmd.NotAfter = target.ValidUntil
	}
	return s.Writer.Publish(ctx, cmd, func(tx d.CredentialReader, _ string) (d.Payload, error) {
		reader, ok := tx.(d.CurrentReader)
		if !ok {
			return d.Payload{}, d.ErrUnavailable
		}
		current, err := currentAcquisitionTitleApproval(ctx, reader)
		if err != nil && !errors.Is(err, d.ErrNotFound) {
			return d.Payload{}, err
		}
		previous := current.Payload.BailianAcquisitionTitleApproval
		if !enabled {
			if previous == nil || current.ID != expectedRevision || !previous.Enabled {
				return d.Payload{}, d.ErrConflict
			}
			withdrawn := d.BailianAcquisitionTitleApproval{OrganizationID: previous.OrganizationID}
			return d.Payload{BailianAcquisitionTitleApproval: &withdrawn}, nil
		}
		if version == "" {
			return d.Payload{}, d.ErrNeedsConfiguration
		}
		if version != expectedTargetVersion || previous != nil && previous.OrganizationID != target.OrganizationID {
			return d.Payload{}, d.ErrConflict
		}
		if err := s.checkAcquisitionTitlePublication(ctx, tx, target); err != nil {
			return d.Payload{}, err
		}
		return d.Payload{BailianAcquisitionTitleApproval: &target}, nil
	})
}

func (s *PlatformChannels) checkAcquisitionTitlePublication(ctx context.Context, tx d.CredentialReader,
	target d.BailianAcquisitionTitleApproval,
) error {
	if s.Catalog == nil || s.Catalog.Prices == nil || s.Management == nil {
		return d.ErrUnavailable
	}
	if !s.Catalog.now().Before(target.ValidUntil) {
		return d.ErrNeedsConfiguration
	}
	locker, ok := tx.(interface {
		LockPlatformSelection(context.Context, string) error
	})
	if !ok {
		return d.ErrUnavailable
	}
	p := target.Profile
	if err := locker.LockPlatformSelection(ctx, p.ConnectionID); err != nil {
		return err
	}
	meta, err := tx.Credential(ctx, credential.PlatformOwner, p.ConnectionID)
	if err != nil {
		return err
	}
	if meta.OrganizationID != credential.PlatformOwner || meta.ConnectionID != p.ConnectionID ||
		meta.Provider != p.ProviderID || meta.Channel != credential.BailianResponsesChannel ||
		meta.Region != credential.BailianResponsesRegion || meta.Reference != p.CredentialVersion ||
		meta.EndpointDigest != p.EndpointIdentityDigest || !meta.Enabled || !meta.KeyPresent {
		return d.ErrNeedsConfiguration
	}
	connections, err := s.Management.RegisteredConnections(ctx, credential.PlatformOwner)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(connections, func(c credential.ManagedConnection) bool {
		return c.OrganizationID == credential.PlatformOwner && c.ConnectionID == p.ConnectionID &&
			c.Provider == p.ProviderID && c.Channel == meta.Channel && c.Region == meta.Region &&
			c.Enabled && c.KeyPresent && c.Account == target.Policy.Account &&
			c.BaseURL != "" && credential.BailianResponsesBaseURL(c.BaseURL) == c.BaseURL &&
			governed.EndpointIdentityDigest(c.BaseURL) == meta.EndpointDigest
	}) {
		return d.ErrNeedsConfiguration
	}
	tariff, err := s.bailianAcquisitionTitleTariff(ctx, target.PriceID, p)
	if err != nil {
		return err
	}
	if tariff != p.OfficialTariff {
		return d.ErrNeedsConfiguration
	}
	return nil
}
