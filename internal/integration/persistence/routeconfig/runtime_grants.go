package routeconfigstore

import configstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/agentconfig"

// RuntimeReadTableGrants is the original route reader's authority, shared by
// explicit installation and read-only qualification. It grants no new rights.
func RuntimeReadTableGrants() []configstore.RuntimeTableGrant {
	return []configstore.RuntimeTableGrant{
		{Relation: "public.ai_route_config_revisions", Select: true},
		{Relation: "public.ai_route_config_current", Select: true},
		{Relation: "public.ai_route_config_options", Select: true},
		{Relation: "public.ai_channel_credential_bindings", Select: true},
	}
}

// RuntimeWriteTableGrants describes the route writer's original rights before
// managed channel tables are installed.
func RuntimeWriteTableGrants() []configstore.RuntimeTableGrant {
	grants := RuntimeReadTableGrants()
	for i := range grants {
		switch grants[i].Relation {
		case "public.ai_route_config_revisions":
			grants[i].Insert = true
		case "public.ai_route_config_current", "public.ai_route_config_options":
			grants[i].Insert, grants[i].Update = true, true
		}
	}
	return grants
}

// ManagedWriterTableGrants are the remaining rights for published bindings.
// The metadata projection remains the writer's only credential access.
func ManagedWriterTableGrants() []configstore.RuntimeTableGrant {
	return []configstore.RuntimeTableGrant{
		{Relation: "public.ai_channel_registrations", Select: true},
		{Relation: "public.ai_enterprise_model_bindings", Select: true, Insert: true, UpdateColumns: []string{"enabled"}},
		{Relation: "public.ai_enterprise_model_binding_receipts", Select: true, Insert: true},
	}
}
