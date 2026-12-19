package currentapplication

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"

	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
)

const platformBailianDirectoryEnvironment = "SHUOMI_PLATFORM_BAILIAN_DIRECTORY"
const platformBailianDirectoryEnvironmentLimit = 512

// This deployment-only value carries no secret, addresses, or permissions
// other than the existing one-account, one-credential-version directory grant.
// The original private manifest remains the source for every other setting.
func (c *Config) applyPlatformBailianDirectoryEnvironment(raw string) error {
	if len(raw) > platformBailianDirectoryEnvironmentLimit {
		return errors.New("invalid platform Bailian directory environment configuration")
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if c == nil || c.ChannelCredentials == nil || raw[0] != '{' || validateJSONShape([]byte(raw)) != nil {
		return errors.New("invalid platform Bailian directory environment configuration")
	}
	// encoding/json also accepts case-folded struct keys. This deployment
	// control permits only the exact three documented names.
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &fields) != nil || len(fields) != 3 || fields["organizationId"] == nil || fields["connectionId"] == nil || fields["revision"] == nil {
		return errors.New("invalid platform Bailian directory environment configuration")
	}
	var grant qualified.PlatformBailianDirectoryGrant
	decoder := json.NewDecoder(bytes.NewBufferString(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&grant) != nil || ensureJSONEOF(decoder) != nil || grant.Validate() != nil {
		return errors.New("invalid platform Bailian directory environment configuration")
	}
	if original := c.ChannelCredentials.PlatformBailianDirectory; original != nil {
		if *original != grant {
			return errors.New("platform Bailian directory environment configuration conflicts with the private manifest")
		}
		return nil // The equivalent grant in the private manifest keeps priority.
	}
	c.ChannelCredentials.PlatformBailianDirectory = &grant
	return nil // LoadConfig applies all normal authority and bounded reader checks.
}
