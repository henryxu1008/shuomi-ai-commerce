package httpapi

import (
	"errors"
	module "github.com/henryxu1008/shuomi-ai-commerce/internal/app/httpapi/fulfillment"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
)

func WithFulfillment(d module.Dependencies) CurrentApplicationOption {
	return func(o *currentApplicationOptions) { o.fulfillments++; o.fulfillment = &d }
}
func currentFulfillmentRoutes(optional currentApplicationOptionalRoutes) []httproute.Descriptor {
	if !optional.StoreCenter {
		return nil
	}
	var fulfillment module.Module
	routes := []httproute.Descriptor{fulfillment.CapabilitiesRoute()}
	if optional.Fulfillment {
		routes = append(routes, fulfillment.CommandsRoute())
	}
	return routes
}

func validateFulfillmentDescriptor(d httproute.Descriptor, routes []httproute.Descriptor) error {
	for _, expected := range routes {
		if d.Path == expected.Path && d.Method == expected.Method && d.Module == expected.Module && d.Permission == expected.Permission && d.AuthPolicy == expected.AuthPolicy && d.OrganizationAccessPolicy == expected.OrganizationAccessPolicy && d.OrganizationTargetResolver == nil && d.RequestTimeout == expected.RequestTimeout && d.RejectUnreadRequestBody == expected.RejectUnreadRequestBody && d.Handler != nil {
			return nil
		}
	}
	return errors.New("fulfillment route loses current scoped authority")
}
