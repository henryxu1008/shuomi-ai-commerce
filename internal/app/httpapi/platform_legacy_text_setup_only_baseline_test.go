//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

type setupOnlyLegacySpySecrets struct{ reads int }

func (s *setupOnlyLegacySpySecrets) Resolve(context.Context, string, string, string) (credential.Secret, error) {
	s.reads++
	return credential.Secret{}, credential.ErrUnavailable
}

// This proves why enabling the existing legacy installer is not the same as
// installing a credential-only platform UI. Only local fixture rows are saved;
// the only execution secret reader always refuses and counts any reads.
func TestPlatformLegacyTextInstallerIsNotRegistrationOnly(t *testing.T) {
	ctx := context.Background()
	f := newResponsesFixture(t)
	blockedSecrets := &setupOnlyLegacySpySecrets{}
	f.platform.VerificationSecrets = blockedSecrets
	f.platform.GRSaiResponsesRegistration = false
	require.False(t, f.platform.CanVerifyBailian())

	for _, tc := range []struct {
		provider, template, base, canonical, channel, model string
		toggle                                              func()
	}{
		{"GRSai", credential.GRSaiResponsesTemplate, "", credential.GRSaiResponsesBaseURL, credential.GRSaiResponsesChannel, "gpt-6.2-sol", func() { f.platform.GRSaiResponsesRegistration = true }},
		{"Bailian", credential.BailianResponsesTemplate, "https://fixture.cn-beijing.maas.aliyuncs.com", "https://fixture.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", credential.BailianResponsesChannel, credential.BailianResponsesModel, func() { f.platform.BailianResponsesRegistration = true }},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			const synthetic = "fixture-only-never-provider-key"
			create := map[string]string{"template": tc.template, "expectedMemberId": f.actor.EffectiveMemberID, "name": "fixture " + tc.provider, "apiKey": synthetic}
			if tc.base != "" {
				create["baseUrl"] = tc.base
			}
			key := uuid.NewString()
			status, before := f.request("create", "", key, create)
			require.Equal(t, http.StatusConflict, status, string(before))
			tc.toggle()
			status, initial := f.request("create", "", key, create)
			require.Equal(t, http.StatusOK, status, string(initial))
			require.NotContains(t, string(initial), synthetic)
			var parsed struct{ Result credential.RegistrationResult }
			require.NoError(t, json.Unmarshal(initial, &parsed))
			id := parsed.Result.Registration.ConnectionID
			require.True(t, credential.IsRegisteredConnection(id))
			require.Equal(t, tc.canonical, parsed.Result.Connection.BaseURL)
			require.Equal(t, tc.channel, parsed.Result.Connection.Channel)
			require.True(t, parsed.Result.Connection.KeyPresent)
			status, replay := f.request("create", "", key, create)
			require.Equal(t, http.StatusOK, status, string(replay))
			require.JSONEq(t, string(initial), string(replay))
			status, receipt := f.request("create-receipt", "", key, nil)
			require.Equal(t, http.StatusOK, status, string(receipt))
			require.JSONEq(t, string(initial), string(receipt))

			view, err := f.platform.List(ctx)
			require.NoError(t, err)
			found := false
			for _, row := range view {
				if row.Connection.ConnectionID != id {
					continue
				}
				found = true
				require.Nil(t, row.Publication, "only storing an account does not publish a model")
			}
			require.True(t, found)
			options, err := f.service.TextChoices(ctx, "org-a")
			require.NoError(t, err)
			require.Empty(t, options.Options)
			require.Zero(t, blockedSecrets.reads, "saving and refreshing did not obtain execution credentials")

			// The enabled original template *does* allow registering a model
			// before there is any qualification/price/enterprise publication.
			// This is why a new persistent setup-only template is required.
			revision := f.prepareModel(t, id, d.NoRevision, tc.model, "register")
			require.NotEmpty(t, revision)
			options, err = f.service.TextChoices(ctx, "org-a")
			require.NoError(t, err)
			require.Empty(t, options.Options)
			if tc.provider == "Bailian" {
				require.True(t, f.platform.CanVerifyBailian(),
					"the legacy registration flag also projects capability to start verification when prerequisites are later met")
			}
			require.Zero(t, blockedSecrets.reads, "no probe, no model call, and no usage")
		})
	}
}
