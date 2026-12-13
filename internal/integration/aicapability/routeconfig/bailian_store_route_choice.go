package routeconfiguration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

func bailianStoreRouteChoiceApproval(b StoreRouteChoiceBinding) (d.BailianStoreRouteChoiceApproval, bool) {
	if b.SystemOne == nil || len(b.Organizations) != 1 || !b.Valid() {
		return d.BailianStoreRouteChoiceApproval{}, false
	}
	a := d.BailianStoreRouteChoiceApproval{
		Enabled: true, OrganizationID: b.Organizations[0],
		Operation: aicapability.OperationAIWorkbenchStoreRoute, Capability: aicapability.CapabilityDecision,
		Model: b.Model, Region: credential.BailianResponsesRegion,
		Adapter: aicapability.BailianSystemOneChoiceAdapter, UsageVersion: aicapability.BailianSystemOneChoiceUsageV1,
		ConnectionID: b.ConnectionID, CredentialVersion: b.CredentialVersion, EndpointDigest: b.SystemOne.EndpointDigest,
		Account: b.Policy.Account, PriceID: b.PriceID, PriceVersion: b.SystemOne.PriceVersion, ValidUntil: b.ValidUntil.UTC(),
	}
	return a, a.Valid()
}

func (s *PlatformChannels) AuthorizeBailianStoreRouteChoice(ctx context.Context, org string, b StoreRouteChoiceBinding) error {
	expected, ok := bailianStoreRouteChoiceApproval(b)
	if !ok || org != expected.OrganizationID || s == nil || s.Catalog == nil || !s.Catalog.now().Before(expected.ValidUntil) {
		return d.ErrNeedsConfiguration
	}
	r, err := s.CurrentBailianStoreRouteChoiceApproval(ctx)
	if err != nil {
		return err
	}
	actual := *r.Payload.BailianStoreRouteChoiceApproval
	actual.ValidUntil = actual.ValidUntil.UTC()
	if r.ID != b.Qualification || actual != expected {
		return d.ErrNeedsConfiguration
	}
	return nil
}

func (s *PlatformChannels) CurrentBailianStoreRouteChoiceApproval(ctx context.Context) (d.Revision, error) {
	if s == nil || s.Reader == nil {
		return d.Revision{}, d.ErrUnavailable
	}
	r, err := s.Reader.Current(ctx, d.BailianStoreRouteChoiceApprovalScope())
	if err != nil {
		return d.Revision{}, err
	}
	if !validBailianStoreRouteChoiceRevision(r) {
		return d.Revision{}, d.ErrUnavailable
	}
	return r, nil
}

func (s *PlatformChannels) PublishBailianStoreRouteChoiceApproval(ctx context.Context, actor, key, expectedRevision string,
	enabled bool, expectedTargetVersion string, authorize func(context.Context) error,
) (d.Revision, error) {
	if !d.ValidFact(actor, 128) || !d.ValidFact(key, 128) || !d.ValidFact(expectedRevision, 128) || authorize == nil {
		return d.Revision{}, d.ErrInvalid
	}
	if s == nil {
		return d.Revision{}, d.ErrUnavailable
	}
	var approval d.BailianStoreRouteChoiceApproval
	if enabled {
		target := s.StoreRouteChoiceApprovalTarget
		if target == nil {
			return d.Revision{}, d.ErrUnavailable
		}
		approval = *target
		if !approval.Enabled || !approval.Valid() {
			return d.Revision{}, d.ErrNeedsConfiguration
		}
		approval.ValidUntil = approval.ValidUntil.UTC()
	}
	if expectedTargetVersion != "" && (!enabled || d.StoreRouteChoiceApprovalVersion(approval) != expectedTargetVersion) {
		return d.Revision{}, d.ErrConflict
	}
	if s.Writer == nil {
		return d.Revision{}, d.ErrUnavailable
	}
	if !enabled && expectedRevision == d.NoRevision {
		return d.Revision{}, d.ErrConflict
	}
	raw, err := json.Marshal(struct {
		Actor, ExpectedRevision string
		Approval                d.BailianStoreRouteChoiceApproval
	}{actor, expectedRevision, approval})
	if err != nil {
		return d.Revision{}, d.ErrInvalid
	}
	digest := sha256.Sum256(raw)
	cmd := d.Command{
		Scope: d.BailianStoreRouteChoiceApprovalScope(), ActorID: actor, Key: key,
		Input: d.Input{ExpectedRevision: expectedRevision}, Fingerprint: hex.EncodeToString(digest[:]), AuthorizeWrite: authorize,
	}
	if enabled {
		cmd.NotAfter = approval.ValidUntil
	}
	return s.Writer.Publish(ctx, cmd, func(tx d.CredentialReader, _ string) (d.Payload, error) {
		if enabled {
			locker, ok := tx.(interface {
				LockPlatformSelection(context.Context, string) error
			})
			if !ok {
				return d.Payload{}, d.ErrUnavailable
			}
			if err := locker.LockPlatformSelection(ctx, approval.ConnectionID); err != nil {
				return d.Payload{}, err
			}
			if err := s.verifyStoreRouteChoiceApproval(ctx, approval); err != nil {
				return d.Payload{}, err
			}
		}
		return d.Payload{BailianStoreRouteChoiceApproval: &approval}, nil
	})
}

func (s *PlatformChannels) verifyStoreRouteChoiceApproval(ctx context.Context, approval d.BailianStoreRouteChoiceApproval) error {
	if s.Catalog == nil || s.Catalog.Managed == nil || s.Catalog.Managed.Metadata == nil ||
		s.Catalog.Prices == nil || s.Management == nil || s.Reader == nil {
		return d.ErrUnavailable
	}
	payer := storeRouteChoicePayer{
		connection: approval.ConnectionID, account: approval.Account,
		provider: credential.BailianResponsesProvider, channel: credential.BailianResponsesChannel,
	}
	if err := s.verifyStoreRouteChoicePayer(ctx, payer); err != nil {
		return err
	}
	meta, err := s.Catalog.Managed.Metadata.Metadata(ctx, credential.PlatformOwner, approval.ConnectionID)
	if err != nil || !matchesSystemOneChoiceCredential(meta, payer, approval.CredentialVersion, approval.EndpointDigest) {
		return d.ErrNeedsConfiguration
	}
	_, err = s.publishedPlatformTariff(ctx, d.PublishedModelPrice{
		ID: approval.PriceID, Version: approval.PriceVersion, PlatformConnectionID: approval.ConnectionID,
		Provider: payer.provider, Channel: approval.Adapter, Model: approval.Model, Region: approval.Region, UsageVersion: approval.UsageVersion,
	})
	return err
}

func (s *PlatformChannels) BailianStoreRouteChoiceApprovalReceipt(ctx context.Context, actor, key string) (d.Revision, error) {
	if s == nil || s.Writer == nil {
		return d.Revision{}, d.ErrUnavailable
	}
	r, err := s.Writer.Receipt(ctx, d.BailianStoreRouteChoiceApprovalScope(), key)
	if err != nil {
		return d.Revision{}, err
	}
	if r.ActorID != actor || r.Key != key || !validBailianStoreRouteChoiceRevision(r) {
		return d.Revision{}, d.ErrNotFound
	}
	return r, nil
}

func validBailianStoreRouteChoiceRevision(r d.Revision) bool {
	a := r.Payload.BailianStoreRouteChoiceApproval
	return r.Scope == d.BailianStoreRouteChoiceApprovalScope() && r.SchemaVersion == 1 &&
		d.ValidFact(r.ID, 128) && d.ValidFact(r.ActorID, 128) && a != nil && a.Valid()
}
