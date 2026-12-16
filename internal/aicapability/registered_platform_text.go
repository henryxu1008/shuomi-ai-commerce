package aicapability

import "regexp"

var registeredPlatformTextID = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$")

// ValidRegisteredPlatformTextModel checks syntax only. The platform record, facts,
// provider endpoint, and currently authorized credential are distinct gates.
func ValidRegisteredPlatformTextModel(model string) bool {
	return registeredPlatformTextID.MatchString(model)
}
