package httpapi

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	noticehttp "github.com/henryxu1008/shuomi-ai-commerce/internal/notificationcenter/httpapi"
	reporthttp "github.com/henryxu1008/shuomi-ai-commerce/internal/reportcenter/httpapi"
	"github.com/stretchr/testify/require"
)

func TestCurrentApplicationShopTitleReceiptRouteContract(t *testing.T) {
	validate := func(routes []httproute.Descriptor, options currentApplicationOptionalRoutes) error {
		return validateCurrentApplicationRoutesInternal(routes, false, false, false, false, false, false, false, options)
	}
	for _, modules := range []bool{false, true} {
		base := make([]httproute.Descriptor, 0, len(currentWorkbenchApplicationRoutes))
		for _, route := range currentWorkbenchApplicationRoutes {
			base = append(base, httproute.Descriptor{Method: route.Method, Path: route.Path, AuthPolicy: httproute.AuthPolicyPublic,
				Handler: func(*gin.Context) {}})
		}
		if modules {
			base = append(base, reporthttp.Routes(nil)...)
			base = append(base, noticehttp.Routes(nil)...)
		}
		flags := currentApplicationOptionalRoutes{AIWorkbench: true, ReportCenter: modules, NotificationCenter: modules}
		off := append(append([]httproute.Descriptor(nil), base...), aiWorkbenchRoutes(&aiWorkbenchApplication{})...)
		on := append(append([]httproute.Descriptor(nil), base...), aiWorkbenchRoutes(&aiWorkbenchApplication{shopTitleReceipts: true})...)
		require.NoError(t, validate(off, flags))
		require.Len(t, on, len(off)+2)
		require.Error(t, validate(on, flags), "the legacy/default contract rejects unrequested receipts")
		flags.ShopTitleReceipts = true
		require.NoError(t, validate(on, flags))
		require.Error(t, validate(off, flags), "the enabled contract must require both promised routes")

		want := map[string]bool{workbenchChatBase + "/:conversation_id/title-receipts": true, workbenchChatBase + "/:conversation_id/title-receipts/:task_id": true}
		for i, route := range on {
			if !strings.Contains(route.Path, "/title-receipts") {
				continue
			}
			require.True(t, want[route.Path])
			delete(want, route.Path)
			require.Equal(t, http.MethodGet, route.Method)
			require.Equal(t, authz.PermissionWorkbenchTaskRead, route.Permission)
			require.Equal(t, httproute.AuthPolicyVerifiedIdentity, route.AuthPolicy)
			require.Equal(t, httproute.OrganizationAccessPolicyLiveWrite, route.OrganizationAccessPolicy)
			require.Equal(t, 8*time.Second, route.RequestTimeout)
			tampered := append([]httproute.Descriptor(nil), on...)
			tampered[i].Permission = authz.PermissionWorkbenchChatRead
			require.ErrorContains(t, validate(tampered, flags), "changes permission or deadline")
		}
		require.Empty(t, want)
		t.Logf("full route admission, report/notice=%t, off=%d, on=%d", modules, len(off), len(on))
	}
}
