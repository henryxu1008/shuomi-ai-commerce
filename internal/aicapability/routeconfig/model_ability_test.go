package routeconfig

import (
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestModelAbilityOnlyGrantsExactBinding(t *testing.T) {
	conn := "uc-11111111-2222-8333-8444-555555555555"
	scope := ModelAbilityScope(conn)
	require.True(t, scope.Valid())
	scope.OrganizationID = "tenant"
	require.False(t, scope.Valid())
	require.False(t, ModelAbilityScope("custom-channel").Valid())
	g := ModelAbilityGrant{Model: "future-model", Ability: "editing", Proof: "proof", Version: "v1", Organization: "acme"}
	p := ModelAbilityPublication{ConnectionID: conn, Grants: []ModelAbilityGrant{g}}
	require.True(t, p.Valid(conn))
	require.True(t, p.Allows("acme", g.Model, g.Ability, g.Proof))
	for _, v := range [][4]string{{"other", g.Model, g.Ability, g.Proof}, {"acme", "future-v2", g.Ability, g.Proof}, {"acme", g.Model, "generation", g.Proof}, {"acme", g.Model, g.Ability, "rotated"}} {
		require.False(t, p.Allows(v[0], v[1], v[2], v[3]))
	}
	p.Grants = append(p.Grants, g)
	require.False(t, p.Valid(conn))
	p.Grants = p.Grants[:1]
	p.Grants[0].Organization = cred.PlatformOwner
	require.False(t, p.Valid(conn))
}
