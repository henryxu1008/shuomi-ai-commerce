package providerpreset

// This independent schema group stores provider credentials without enabling
// the older Responses features. Configuration cannot change these identities.
const (
	PlatformGRSaiTextSetup   = "platform-grsai-text-setup-v1"
	PlatformBailianTextSetup = "platform-bailian-text-setup-v1"
)

func PlatformTextSetupTemplates() []string {
	return []string{PlatformBailianTextSetup, PlatformGRSaiTextSetup}
}
func IsPlatformTextSetup(id string) bool {
	return id == PlatformBailianTextSetup || id == PlatformGRSaiTextSetup
}
func IsCredentialSetup(id string) bool {
	_, fixed := Lookup(id)
	return fixed || IsPlatformTextSetup(id)
}
