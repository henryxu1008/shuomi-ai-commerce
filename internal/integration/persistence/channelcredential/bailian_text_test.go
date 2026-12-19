package channelcredentialstore

import (
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestPlatformBailianTextIsolatedSecret(t *testing.T) {
	conn, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer conn.Close()
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: conn}), &gorm.Config{})
	require.NoError(t, err)
	protection, err := NewProtection("fixture", []byte(strings.Repeat("x", 32)))
	require.NoError(t, err)
	s, err := New(db, protection)
	require.NoError(t, err)
	row := ConnectionRow{OrganizationID: credential.PlatformOwner, ConnectionID: ai.ScopedCommandID("uc-", "owner", "test", "account", "fixture"), Provider: "bailian", Channel: providerpreset.PlatformBailianTextSetup, Account: "test", Region: "cn-beijing", BaseURL: "https://trial.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", Revision: 1, Enabled: true, ProtectionKeyID: "fixture"}
	read := func(r ConnectionRow) credential.Metadata {
		ciphertext, e := protection.cipher.Seal([]byte("test-only"), associatedData(metadata(r)))
		require.NoError(t, e)
		r.SecretCiphertext = ciphertext
		mock.ExpectQuery("SELECT .*ai_channel_connections").WillReturnRows(sqlmock.NewRows([]string{"organization_id", "connection_id", "provider", "channel", "account", "region", "base_url", "revision", "enabled", "protection_key_id", "secret_ciphertext"}).AddRow(r.OrganizationID, r.ConnectionID, r.Provider, r.Channel, r.Account, r.Region, r.BaseURL, r.Revision, r.Enabled, r.ProtectionKeyID, ciphertext))
		return metadata(r)
	}
	orig := read(row)
	_, err = s.Resolve(t.Context(), row.OrganizationID, row.ConnectionID, orig.Reference)
	require.ErrorIs(t, err, credential.ErrChanged)
	read(row)
	secret, err := s.ResolvePlatformBailianText(t.Context(), row.ConnectionID, orig.Reference)
	require.NoError(t, err)
	require.True(t, secret.Metadata == orig && secret.APIKey == "test-only")
	for _, change := range []func(*ConnectionRow){
		func(x *ConnectionRow) { x.Channel = credential.BailianResponsesChannel }, func(x *ConnectionRow) { x.OrganizationID = "other" },
		func(x *ConnectionRow) { x.Region = "other" }, func(x *ConnectionRow) { x.Enabled = false },
		func(x *ConnectionRow) { x.BaseURL = "https://example.invalid/compatible-mode/v1" }, func(x *ConnectionRow) { x.Provider = "openai" },
	} {
		x := row
		change(&x)
		m := read(x)
		_, err = s.ResolvePlatformBailianText(t.Context(), row.ConnectionID, m.Reference)
		require.Error(t, err)
	}
	row.Revision++
	read(row)
	_, err = s.ResolvePlatformBailianText(t.Context(), row.ConnectionID, orig.Reference)
	require.ErrorIs(t, err, credential.ErrChanged)
	require.NoError(t, mock.ExpectationsWereMet())
}
