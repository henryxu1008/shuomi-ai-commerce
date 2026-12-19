//go:build integration

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	c "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	q "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	channelstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestPlatformSettingsOriginsDoNotChangeModelRegistrations(t *testing.T) {
	ctx := t.Context()
	f := newResponsesFixture(t)
	f.platform.MaintainerOrganization = "maint-org"
	f.platform.ProjectID = "maintenance"
	op := q.PlatformOpenAITextProbeOperator{Organization: "maint-org", Project: "maintenance", Actor: "actor", Member: "member"}
	allow := func(context.Context) bool { return true }
	save := func(conn string, tgt d.SettingsTarget, opts d.PlatformModelSettings, epoch q.SettingsEpoch) q.PlatformSettingsView {
		v, e := f.platform.SettingsDraft(ctx, op, conn, tgt, epoch, allow)
		require.NoError(t, e)
		v.Settings = opts
		out, e := f.platform.SaveSettingsDraft(ctx, op, conn, uuid.NewString(), q.PlatformSettingsInput{PlatformSettingsEntry: v.PlatformSettingsEntry, ExpectedRevision: v.Revision}, allow)
		require.NoError(t, e)
		r, e := f.platform.SettingsDraft(ctx, op, conn, tgt, epoch, allow)
		require.NoError(t, e)
		require.Equal(t, out, r)
		return r
	}
	o, e := f.management.CreateRegistration(ctx, c.PlatformOwner, "actor", uuid.NewString(), c.RegistrationInput{Template: c.OfficialMiniTemplate, Name: "same name", APIKey: "synthetic-for-unit-tests"})
	require.NoError(t, e)
	conn := o.Connection.ConnectionID
	pub, e := f.platform.Publish(ctx, "actor", uuid.NewString(), q.PlatformPublishInput{ExpectedRevision: d.NoRevision, Channel: d.PlatformChannel{ConnectionID: conn, Organizations: []string{}}})
	require.NoError(t, e)
	add := q.PlatformPublishInput{RegisteredText: true, Channel: d.PlatformChannel{ConnectionID: conn, Organizations: []string{}}, ModelAction: "register", CapabilityProfile: c.OpenAIResponsesTemplate, ExpectedConnectionRevision: o.Connection.Revision, ExpectedRevision: d.NoRevision, TextModel: &d.PlatformTextModelInput{Model: "fixture-model"}}
	first, e := f.platform.PublishModel(ctx, "actor", uuid.NewString(), add, allow)
	require.NoError(t, e)
	chosen := d.SettingsTarget{Source: "registered-text", Model: "fixture-model"}
	epoch := q.SettingsEpoch{RegistrationRevision: "1", CredentialRevision: "1", Generation: first.Payload.PlatformChannel.TextModels[0].Version}
	saved := save(conn, chosen, d.PlatformModelSettings{Tools: "deny", Reason: "allow"}, epoch)
	head, e := f.platform.Reader.Current(ctx, d.PlatformRegisteredTextScope(conn))
	require.NoError(t, e)
	require.Equal(t, first.ID, head.ID)
	require.Equal(t, first.Digest, head.Digest)
	mini, e := f.platform.Reader.Current(ctx, d.PlatformChannelScope(conn))
	require.NoError(t, e)
	require.Equal(t, pub.Digest, mini.Digest)
	add.ExpectedRevision = first.ID
	add.TextModel.Model = "other-model"
	second, e := f.platform.PublishModel(ctx, "actor", uuid.NewString(), add, allow)
	require.NoError(t, e)
	var secondEpoch q.SettingsEpoch
	for _, row := range second.Payload.PlatformChannel.TextModels {
		if row.Model == "other-model" {
			secondEpoch = q.SettingsEpoch{RegistrationRevision: "1", CredentialRevision: "1", Generation: row.Version}
		}
	}
	otherTarget := d.SettingsTarget{Source: "registered-text", Model: "other-model"}
	other, e := f.platform.SettingsDraft(ctx, op, conn, otherTarget, secondEpoch, allow)
	require.NoError(t, e)
	require.Empty(t, other.Settings)
	require.NotEqual(t, saved.OriginVersion, other.OriginVersion)
	_, e = f.platform.SettingsDraft(ctx, op, conn, otherTarget, epoch, allow)
	require.ErrorIs(t, e, d.ErrConflict)
	again, e := f.platform.SettingsDraft(ctx, op, conn, chosen, epoch, allow)
	require.NoError(t, e)
	require.Equal(t, saved, again, "another model registration must not invalidate this origin")
	require.NoError(t, f.db.Transaction(func(tx *gorm.DB) error {
		if e := tx.Exec("SET LOCAL ROLE product_agent_owner").Error; e != nil {
			return e
		}
		_, e := channelstore.EnablePlatformTextSetupRegistration(ctx, tx)
		return e
	}))
	active, e := f.management.WithPlatformTextSetupScopes(true, providerpreset.PlatformTextSetupTemplates())
	require.NoError(t, e)
	f.platform.Management = active
	b, e := active.CreateRegistration(ctx, c.PlatformOwner, "actor", uuid.NewString(), c.RegistrationInput{Template: providerpreset.PlatformBailianTextSetup, Name: "same name", BaseURL: "https://workspace-example.cn-beijing.maas.aliyuncs.com/", APIKey: "synthetic-for-unit-tests"})
	require.NoError(t, e)
	add = q.PlatformPublishInput{Channel: d.PlatformChannel{ConnectionID: b.Connection.ConnectionID, Organizations: []string{}}, ModelAction: "register", CapabilityProfile: q.BailianPlainChatDraftProfile, ExpectedConnectionRevision: b.Connection.Revision, ExpectedRevision: d.NoRevision, TextModel: &d.PlatformTextModelInput{Model: "fixture-model"}}
	k := uuid.NewString()
	b1, e := f.platform.PublishModel(ctx, "actor", k, add, allow)
	require.NoError(t, e)
	bSave := save(b.Connection.ConnectionID, d.SettingsTarget{Source: "bailian-draft", Model: "fixture-model"}, d.PlatformModelSettings{JSON: "allow"}, q.SettingsEpoch{RegistrationRevision: "1", CredentialRevision: "1", Generation: b1.Payload.PlatformBailianChatDrafts.Models[0].Version})
	require.NotEqual(t, saved.OriginVersion, bSave.OriginVersion)
	bh, e := f.platform.Reader.Current(ctx, d.PlatformBailianChatDraftScope(b.Connection.ConnectionID))
	require.NoError(t, e)
	require.Equal(t, b1.Digest, bh.Digest)
	old, e := f.platform.BailianChatDraftReceipt(ctx, b.Connection.ConnectionID, "actor", k)
	require.NoError(t, e)
	require.Equal(t, b1.ID, old.ID)
	_, e = f.platform.Reader.Current(ctx, d.PlatformChannelScope(b.Connection.ConnectionID))
	require.ErrorIs(t, e, d.ErrNotFound)
}

type settingsRevokedAfterCommit struct {
	d.Repository
	revoke func()
}

func (r settingsRevokedAfterCommit) Publish(ctx context.Context, cmd d.Command, build func(d.CredentialReader, string) (d.Payload, error)) (d.Revision, error) {
	v, e := r.Repository.Publish(ctx, cmd, build)
	if e == nil {
		r.revoke()
	}
	return v, e
}
func TestPlatformModelSettingsDraftIsolation(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	f := newResponsesFixture(t)
	f.platform.MaintainerOrganization = "maint-org"
	f.platform.ProjectID = "maintenance"
	op := q.PlatformOpenAITextProbeOperator{Organization: "maint-org", Project: "maintenance", Actor: "actor", Member: "member"}
	live := true
	auth := func(context.Context) bool { return live }
	create := func() string {
		r, e := f.management.CreateRegistration(ctx, c.PlatformOwner, op.Actor, uuid.NewString(), c.RegistrationInput{Template: c.OfficialMiniTemplate, Name: "Same account name", APIKey: "isolated-non-credential"})
		require.NoError(t, e)
		return r.Connection.ConnectionID
	}
	a, b := create(), create()
	src := d.SettingsTarget{Source: "fixed-mini", Model: aicapability.OpenAIFixedMiniDiagnosticModel}
	epoch := q.SettingsEpoch{RegistrationRevision: "1", CredentialRevision: "1", Generation: "fixed-mini-v1"}
	get := func(conn string) q.PlatformSettingsView {
		v, e := f.platform.SettingsDraft(ctx, op, conn, src, epoch, auth)
		require.NoError(t, e)
		return v
	}
	pool, e := f.db.DB()
	require.NoError(t, e)
	pool.SetMaxOpenConns(1) // the writer must not borrow a second metadata connection under lock.
	first := get(a)
	other := get(b)
	require.NotEqual(t, first.OriginVersion, other.OriginVersion)
	require.Equal(t, d.NoRevision, first.Revision)
	in := q.PlatformSettingsInput{PlatformSettingsEntry: first.PlatformSettingsEntry, ExpectedRevision: first.Revision}
	contextLen := int64(9000)
	in.Settings = d.PlatformModelSettings{Tools: "deny", JSON: "allow", ContextWindow: &contextLen, Effort: "low"}
	key := uuid.NewString()
	saved, e := f.platform.SaveSettingsDraft(ctx, op, a, key, in, auth)
	require.NoError(t, e)
	require.Equal(t, saved, get(a))
	require.Equal(t, other, get(b))
	require.NotEqual(t, d.NoRevision, saved.Revision)
	require.Equal(t, first.OriginVersion, saved.OriginVersion)
	dup, e := f.platform.SaveSettingsDraft(ctx, op, a, key, in, auth)
	require.NoError(t, e)
	require.Equal(t, saved, dup)
	_, e = f.platform.SaveSettingsDraft(ctx, op, a, uuid.NewString(), in, auth)
	require.ErrorIs(t, e, d.ErrConflict)
	_, e = f.platform.SaveSettingsDraft(ctx, op, b, uuid.NewString(), in, auth)
	require.ErrorIs(t, e, d.ErrConflict)
	x := in
	x.ExpectedRevision = saved.Revision
	x.Settings = d.PlatformModelSettings{}
	_, e = f.platform.SaveSettingsDraft(ctx, op, a, key, x, auth)
	require.ErrorIs(t, e, d.ErrConflict)
	reset, e := f.platform.SaveSettingsDraft(ctx, op, a, uuid.NewString(), x, auth)
	require.NoError(t, e)
	require.Equal(t, reset, get(a))
	require.NotEqual(t, saved.Revision, reset.Revision)
	original, e := f.platform.SettingsDraftReceipt(ctx, op, a, key, auth)
	require.NoError(t, e)
	require.Equal(t, saved, original)
	wrong := op
	wrong.Member = "another-member"
	_, e = f.platform.SettingsDraftReceipt(ctx, wrong, a, key, auth)
	require.ErrorIs(t, e, d.ErrNotFound)
	_, e = f.platform.SettingsDraftReceipt(ctx, op, b, key, auth)
	require.ErrorIs(t, e, d.ErrNotFound)
	live = false
	_, e = f.platform.SaveSettingsDraft(ctx, op, a, key, in, auth)
	require.ErrorIs(t, e, q.ErrModelQueryForbidden)
	_, e = f.platform.SettingsDraftReceipt(ctx, op, a, key, auth)
	require.ErrorIs(t, e, q.ErrModelQueryForbidden)
	_, e = f.platform.Reader.Current(ctx, d.PlatformChannelScope(a))
	require.ErrorIs(t, e, d.ErrNotFound)
	_, e = f.platform.Reader.Current(ctx, d.PlatformRegisteredTextScope(a))
	require.ErrorIs(t, e, d.ErrNotFound)
	live = true
	after := uuid.NewString()
	in.ExpectedRevision = get(a).Revision
	writer := f.platform.Writer
	f.platform.Writer = settingsRevokedAfterCommit{writer, func() { live = false }}
	missing, e := f.platform.SaveSettingsDraft(ctx, op, a, after, in, auth)
	require.ErrorIs(t, e, d.ErrOutcomeUnknown)
	require.Empty(t, missing.Revision)
	_, e = f.platform.SettingsDraftReceipt(ctx, op, a, after, auth)
	require.ErrorIs(t, e, q.ErrModelQueryForbidden)
	live = true
	recovered, e := f.platform.SettingsDraftReceipt(ctx, op, a, after, auth)
	require.NoError(t, e)
	require.Equal(t, in.Settings, recovered.Settings)
	f.platform.Writer = writer
	_, e = f.platform.SettingsDraft(ctx, op, a, d.SettingsTarget{Source: "registered-text", Model: src.Model}, epoch, auth)
	require.ErrorIs(t, e, d.ErrNotFound)
}

// Use the ordinary mounted platform route handlers with a real ephemeral
// PostgreSQL store and live grant resolver. No provider/test/price/grant is installed.
func TestPlatformModelSettingsHTTPFreshEpochAndReceipt(t *testing.T) {
	ctx := t.Context()
	f := newResponsesFixture(t)
	const org, project, member = "draft-org", "draft-project", "draft-member"
	f.platform.MaintainerOrganization, f.platform.ProjectID = org, project
	grant := authidentity.OrganizationGrant{AuthorizationID: member, OrganizationID: org, ProjectID: project, Roles: []string{"platform_admin"}}
	loader := &mountedGrantLoader{grants: []authidentity.OrganizationGrant{grant}}
	auth, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	module := modelRoutePricingModule{authorizer: auth, organizationResolver: workbenchcontext.NewResolver(loader, project, "v1", nil), services: ModelRoutePricingDependencies{PlatformChannels: &PlatformModelChannels{Service: f.platform, MaintainerOrganization: org, ProjectID: project}}}
	router := gin.New()
	for _, route := range module.selectionRoutes() {
		router.Handle(route.Method, route.Path, route.Handler)
	}
	viewer := authidentity.AuthenticatedIdentity{UserID: "draft-actor", TenantID: org, HomeOrganizationID: org, EffectiveOrganizationID: org, EffectiveMemberID: member, Roles: grant.Roles, OrganizationGrants: []authidentity.OrganizationGrant{grant}, TokenExpiresAt: time.Now().Add(time.Hour)}
	created, err := f.management.CreateRegistration(ctx, c.PlatformOwner, viewer.UserID, uuid.NewString(), c.RegistrationInput{Template: c.OfficialMiniTemplate, Name: "draft-fixture", APIKey: "isolated-first-fixture"})
	require.NoError(t, err)
	conn := created.Connection.ConnectionID
	path := modelRouteBase + "/platform-channels/" + conn + "/model-settings-draft"
	req := func(method, suffix, expectedMember, key string, body any) *httptest.ResponseRecorder {
		var data []byte
		if body != nil {
			data, err = json.Marshal(body)
			require.NoError(t, err)
		}
		r := httptest.NewRequest(method, path+suffix, bytes.NewReader(data))
		r = r.WithContext(authidentity.WithAuthenticatedIdentity(r.Context(), viewer))
		r.Header.Set("Authorization", "Bearer fixture-only")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Expected-Member-ID", expectedMember)
		if key != "" {
			r.Header.Set("Idempotency-Key", key)
		}
		rr := httptest.NewRecorder()
		router.ServeHTTP(rr, r)
		return rr
	}
	v := url.Values{"source": {"fixed-mini"}, "model": {aicapability.OpenAIFixedMiniDiagnosticModel}, "generation": {"fixed-mini-v1"}, "registrationRevision": {"1"}, "credentialRevision": {"1"}}
	get := func() *httptest.ResponseRecorder { return req("GET", "?"+v.Encode(), member, "", nil) }
	read := func(rr *httptest.ResponseRecorder) q.PlatformSettingsView {
		require.Equal(t, 200, rr.Code, rr.Body.String())
		var out struct{ Result q.PlatformSettingsView }
		require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &out))
		return out.Result
	}
	old := read(get())
	require.Empty(t, old.Settings)
	require.Equal(t, d.NoRevision, old.Revision)
	require.Equal(t, 403, req("GET", "?"+v.Encode(), "other", "", nil).Code)
	require.Equal(t, 400, req("GET", "?"+v.Encode()+"&generation=wrong", member, "", nil).Code)
	in := map[string]any{"source": old.Source, "model": old.Model, "originVersion": old.OriginVersion, "expectedRevision": old.Revision, "expectedMemberId": member, "settings": map[string]any{"json": "allow", "reason": "deny"}}
	key := uuid.NewString()
	saved := read(req("POST", "/save", member, key, in))
	require.Equal(t, saved, read(get()))
	require.Equal(t, saved, read(req("GET", "/receipts/"+key, member, "", nil)))
	// Rotation does not touch the original receipt, but old preferences cannot
	// become defaults of the current key, even for the same displayed model.
	_, err = f.management.Publish(ctx, c.PlatformOwner, viewer.UserID, conn, uuid.NewString(), c.ManagementInput{Action: "set-key", ExpectedRevision: created.Connection.Revision, APIKey: "isolated-second-fixture"})
	require.NoError(t, err)
	require.Equal(t, 409, get().Code)
	v.Set("credentialRevision", "2")
	current := read(get())
	require.NotEqual(t, old.OriginVersion, current.OriginVersion)
	require.Empty(t, current.Settings)
	in["expectedRevision"] = current.Revision
	require.Equal(t, 409, req("POST", "/save", member, uuid.NewString(), in).Code)
	v.Set("generation", "stale")
	require.Equal(t, 409, get().Code)
	v.Set("generation", "fixed-mini-v1")
	v.Set("registrationRevision", "3")
	require.Equal(t, 409, get().Code)
	require.Equal(t, saved, read(req("GET", "/receipts/"+key, member, "", nil)))
	loader.grants = nil
	require.Equal(t, 403, req("GET", "/receipts/"+key, member, "", nil).Code)
}
