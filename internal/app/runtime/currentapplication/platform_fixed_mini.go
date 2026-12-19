package currentapplication

import (
	"errors"
	"unicode/utf8"

	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	strict "sigs.k8s.io/json"
)

const fixedMiniEnvironment = "SHUOMI_PLATFORM_FIXED_MINI"

func (c *Config) hasFixedMini() bool {
	return c != nil && c.ModelRoutePricing != nil && c.ModelRoutePricing.fixedMini != nil
}

// No credential, target address, wire content or fee can be supplied here.
// Platform ownership and current permissions are also checked at each use.
func (c *Config) applyFixedMiniEnvironment(raw string) error {
	if raw == "" {
		return nil
	}
	invalid := errors.New("invalid fixed Mini platform test approval")
	if len(raw) > 2048 || !utf8.ValidString(raw) || c == nil || c.ModelRoutePricing == nil {
		return invalid
	}
	var a qualified.FixedMiniActivation
	violations, err := strict.UnmarshalStrict([]byte(raw), &a, strict.DisallowDuplicateFields, strict.DisallowUnknownFields)
	if err != nil || len(violations) > 0 || !a.Valid() || a.Operator.Organization != c.ModelRoutePricing.PlatformMaintainerOrganization || a.Operator.Project != c.Identity.ProjectID {
		return invalid
	}
	c.ModelRoutePricing.fixedMini = &a
	return nil
}
