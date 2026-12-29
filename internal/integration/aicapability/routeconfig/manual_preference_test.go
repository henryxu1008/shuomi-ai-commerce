package routeconfiguration

import (
	"context"
	"encoding/json"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
	"testing"
)

type manualStore struct {
	*titleCatalogStore
	locks  int
	rotate bool
}

func (s *manualStore) Publish(_ context.Context, cmd d.Command, build func(d.CredentialReader, string) (d.Payload, error)) (d.Revision, error) {
	p, err := build(s, "test")
	if err != nil {
		return d.Revision{}, err
	}
	return s.put(cmd.Scope, p), nil
}
func (s *manualStore) LockRegisteredChatCredential(_ context.Context, org, id string) (cred.Registration, cred.Metadata, error) {
	s.locks++
	a := s.accounts[org]
	if a.reg.ConnectionID != id {
		return cred.Registration{}, cred.Metadata{}, d.ErrInvalid
	}
	m := a.meta
	if s.rotate {
		m.Revision++
		m = m.WithIdentity()
	}
	return a.reg, m, nil
}
func (s *manualStore) ManagedBindings(context.Context, string) ([]d.ManagedBinding, error) {
	return nil, nil
}
func TestManualPreferenceBoundToLockedApproval(t *testing.T) {
	const org = "org-a"
	const p = "product.image.manual"
	ctx := t.Context()
	id := ai.ScopedCommandID("uc-", "manual", org, "actor", "test")
	meta := (cred.Metadata{OrganizationID: org, ConnectionID: id, Provider: "openai", Channel: cred.OfficialOpenAIChannel, BaseURL: cred.OfficialOpenAIBaseURL, Region: "global", Account: "fixture", Enabled: true, KeyPresent: true, Revision: 1}).WithIdentity()
	store := &manualStore{titleCatalogStore: &titleCatalogStore{bailianVerificationFixture: &bailianVerificationFixture{heads: map[d.Scope]d.Revision{}}, accounts: scopedDirectoryStore{org: &scopedDirectoryAccount{reg: cred.Registration{OrganizationID: org, ConnectionID: id, Template: cred.OfficialMiniTemplate, Name: "image"}, meta: meta}}}}
	proof := OwnedImageEvidence{Purpose: ai.OwnedFlarePurpose, OrganizationID: org, ConnectionID: id, CredentialReference: meta.Reference, EndpointDigest: meta.EndpointDigest, Model: ai.FlareImageModel, Version: "a1", MaximumReferences: 3}
	catalog := &SharedCatalog{Managed: &ManagedDefinitions{Metadata: store.accounts, Registrations: store, OwnedImageEvidence: []OwnedImageEvidence{proof}}}
	s := &d.SharedModelService{Repository: store, Catalog: catalog}
	require.NotContains(t, s.EnabledPurposes(org), p)
	catalog.ManualImageOrganization = org
	require.NotContains(t, s.EnabledPurposes("other"), p)
	v, e := s.ModelPurposes(ctx, org, p)
	require.NoError(t, e)
	require.Len(t, v.Options, 1)
	require.Nil(t, v.Rows[0].Current)
	raw, e := json.Marshal(v)
	require.NoError(t, e)
	for _, confidential := range []string{id, meta.Reference, meta.EndpointDigest, meta.BaseURL} {
		require.NotContains(t, string(raw), confidential)
	}
	choose := func(in d.ModelPurposeInput) error {
		_, e := s.ChooseModelPurpose(ctx, org, "actor", "edit", in, func(context.Context) error { return nil })
		return e
	}
	o := v.Options[0]
	in := d.ModelPurposeInput{ExpectedRevision: v.Revision, Purpose: p, Reference: &o.Reference, Quote: o.Quote}
	store.rotate = true
	require.Error(t, choose(in))
	require.Equal(t, 1, store.locks)
	store.rotate = false
	bad := in
	bad.Quote = "wrong"
	require.Error(t, choose(bad))
	require.NoError(t, choose(in))
	r, e := s.ManualProductImagePreference(ctx, org)
	require.NoError(t, e)
	require.Equal(t, o.Reference, r)
	catalog.Managed.OwnedImageEvidence[0].Version = "a2"
	v, e = s.ModelPurposes(ctx, org, p)
	require.NoError(t, e)
	require.True(t, v.Rows[0].Specified)
	require.False(t, v.Rows[0].Current.Ready)
	require.NotEqual(t, o.Reference.Version, v.Options[0].Reference.Version)
	r, e = s.ManualProductImagePreference(ctx, org)
	require.ErrorIs(t, e, d.ErrNeedsConfiguration)
	require.Zero(t, r)
	require.NoError(t, choose(d.ModelPurposeInput{ExpectedRevision: v.Revision, Purpose: p, Clear: true}))
}
