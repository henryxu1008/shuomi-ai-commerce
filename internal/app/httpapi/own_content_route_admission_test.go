package httpapi

import (
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	collectionhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/httpapi"
	"github.com/stretchr/testify/require"
)

func TestOwnContentAgentGlobalAdmissionPreservesTrustedProfiles(t *testing.T) {
	for _, titleOnly := range []bool{false, true} {
		name := "full"
		if titleOnly {
			name = "title-only"
		}
		t.Run(name, func(t *testing.T) {
			routes := append(agentAndPointRoutes(false, false), collectionhttp.Routes(nil, nil)...)
			routes = append(routes, productAgentProfileRoutes(nil, titleOnly)...)
			routes = append(routes, ownContentAgentRoutes(nil)...)
			routes = append(routes, productAgentReviewRoutes(nil, nil)...)
			validate := func(bundle []httproute.Descriptor, profile bool) error {
				return validateCurrentApplicationRoutesInternal(bundle, false, false, false, false, false, false, false, currentApplicationOptionalRoutes{ProductAgent: true, ContentTitleOnly: profile, Collections: true})
			}
			require.NoError(t, validate(routes, titleOnly))
			require.Error(t, validate(routes, !titleOnly), "own routes cannot blur the trusted execution profile")
			for i, route := range routes {
				if !strings.HasPrefix(route.Path, ownContentAgentBase) {
					continue
				}
				missing := append([]httproute.Descriptor(nil), routes[:i]...)
				missing = append(missing, routes[i+1:]...)
				require.Error(t, validate(missing, titleOnly), route.Method+" "+route.Path)
				changed := append([]httproute.Descriptor(nil), routes...)
				changed[i].AuthPolicy = httproute.AuthPolicyPublic
				require.Error(t, validate(changed, titleOnly), "own route must retain verified identity: "+route.Path)
				changed[i] = route
				changed[i].OrganizationAccessPolicy = httproute.OrganizationAccessPolicyCachedRead
				require.Error(t, validate(changed, titleOnly), "own route must retain live organization authorization: "+route.Path)
			}
		})
	}
}
