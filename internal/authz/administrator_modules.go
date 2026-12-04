package authz

import "strings"

const administratorRoleKey = "listingkit_admin"

// AdministratorModules is display metadata from the fixed built-in policy.
// It must not authorize business requests or inherit actor/enterprise privileges.
func AdministratorModules() []string {
	return DefaultListingKitAuthorizer().fixedRoleModules(administratorRoleKey, MenuModules())
}

// AdministratorPermissions projects the built-in role alone for display.
func AdministratorPermissions() []string {
	authorizer := DefaultListingKitAuthorizer()
	roles := []string{administratorRoleKey}
	permissions := []string{}
	for _, permission := range WorkbenchPermissions() {
		if authorizer.Authorize("", roles, permission) {
			permissions = append(permissions, permission)
		}
	}
	return permissions
}

func (a *ListingKitAuthorizer) fixedRoleModules(role string, catalog []MenuModule) []string {
	modules := []string{}
	for _, module := range catalog {
		if !module.Available {
			continue
		}
		complete, hasPermission := true, false
		for _, permission := range module.Permissions {
			if strings.TrimSpace(permission) == "" {
				continue
			}
			hasPermission = true
			if !a.Authorize("", []string{role}, permission) {
				complete = false
				break
			}
		}
		if complete && hasPermission {
			modules = append(modules, module.ID)
		}
	}
	return modules
}
