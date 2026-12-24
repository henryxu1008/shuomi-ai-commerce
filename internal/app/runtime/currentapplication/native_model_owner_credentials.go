package currentapplication

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
)

// The native installer writes to a private volume mounted only by itself and
// current-application. A manifest can request this exact bundle, never a path.
const nativeModelOwnerCredentialsPath = "/private/model-owners/credentials.json"

func (cfg *Config) loadNativeModelOwnerCredentials(path string) error {
	if !cfg.NativeModelOwnerCredentials {
		return nil // Original independently configured manifests remain unchanged.
	}
	denied := errors.New("native model owner credentials unavailable or invalid")
	m, c := cfg.ModelRoutePricing, cfg.ChannelCredentials
	if m == nil || m.Writer == nil || c == nil || c.ManagementWriter == nil ||
		m.Writer.User != "model_route_config_writer" || c.ManagementWriter.User != "title_credential_writer" ||
		m.Writer.Password != "" || c.ManagementWriter.Password != "" || c.ProtectionKey != "" || c.ProtectionKeyID != "local-channel-v1" {
		return denied
	}
	// V2 remains management-only. V3 adds the existing bounded reader only
	// for the independently admitted enterprise test owner. A separately
	// admitted native dynamic commerce-only consumer may reuse this reader.
	// Do not let a V2 bundle or inline secret enable execution.
	ownedTests := cfg.hasOwnedCommerceActionTests()
	if cfg.AIWorkbench != nil && cfg.AIWorkbench.DynamicCommerceGoal && !cfg.nativeDynamicCommerceGoalShape() {
		return denied
	}
	reader := c.Reader
	if ownedTests {
		if cfg.ProductAgent == nil || cfg.needsChannelSecrets() && !cfg.nativeDynamicCommerceGoalShape() || reader.User != "ai_channel_secret_reader" ||
			reader.Password != "" || reader.MaxConnections != 2 || !sameDatabaseTarget(reader, cfg.ProductAgent.Database) ||
			!sameDatabaseTarget(reader, *m.Writer) || !sameDatabaseTarget(reader, *c.ManagementWriter) {
			return denied
		}
	} else if reader != (DatabaseConfig{}) {
		return denied
	}
	// The fixed mount and its contents must not redirect to another private
	// application's files. The normal private file verification checks modes/ACLs.
	if actual, err := filepath.EvalSymlinks(path); err != nil || actual != path {
		return denied
	}
	data, err := readOfficialPrivateFileBounded(context.Background(), path, 1024)
	if err != nil || validateJSONShape(data) != nil {
		return denied
	}
	var values map[string]string
	expected := 3
	if ownedTests {
		expected++
	}
	if json.Unmarshal(data, &values) != nil || len(values) != expected {
		return denied
	}
	validPassword := func(s string) bool {
		b, err := hex.DecodeString(s)
		return err == nil && len(b) == 24 && s == hex.EncodeToString(b)
	}
	for _, name := range []string{"routeWriterPassword", "credentialWriterPassword"} {
		if !validPassword(values[name]) {
			return denied
		}
	}
	if ownedTests {
		if !validPassword(values["secretReaderPassword"]) {
			return denied
		}
		reader.Password = values["secretReaderPassword"]
		if reader.validate("channel secret reader") != nil {
			return denied
		}
	}
	key, err := base64.StdEncoding.Strict().DecodeString(values["protectionKey"])
	if err != nil || len(key) != 32 || values["protectionKey"] != base64.StdEncoding.EncodeToString(key) {
		return denied
	}
	m.Writer.Password = values["routeWriterPassword"]
	c.ManagementWriter.Password = values["credentialWriterPassword"]
	c.Reader = reader
	c.ProtectionKey = values["protectionKey"]
	return nil
}
