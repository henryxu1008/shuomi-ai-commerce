package automaticfxruntime

import (
	"context"
	"net"
	"net/netip"
	"os"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// Each FX test owns the same schedule and coordinator IDs. A fresh Temporal
// server is required even when tests run sequentially. Keep manual runs opt-in.
func IsolatedTemporalAddress(t *testing.T) string {
	t.Helper()
	if os.Getenv("SHUOMI_CI_OWNED_FX") == "1" {
		return ownedFXTemporal(t)
	}
	addr := os.Getenv("FX_ISOLATED_TEMPORAL")
	if addr == "" {
		t.Skip("requires explicitly isolated Temporal")
	}
	require.Equal(t, "127.0.0.1:7233", addr)
	return addr
}

func preparedTemporalAddress(t *testing.T) string {
	t.Helper()
	if os.Getenv("SHUOMI_CI_OWNED_FX") == "1" {
		return ownedFXTemporal(t)
	}
	if os.Getenv("FX_PREPARED_ISOLATED") != "1" {
		t.Skip("requires dedicated isolated Temporal")
	}
	return "127.0.0.1:7233"
}

func ownedFXTemporal(t *testing.T) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	// Same pinned dev server as the listing workflow testkit and Chain 1.
	const image = "temporalio/temporal@sha256:cf86707827fac99e4d1c4a47dc11b105382d796199c7bd41fb3213fb0471628e"
	const port = "7233/tcp"
	server, err := testcontainers.Run(ctx, image,
		testcontainers.WithCmd("server", "start-dev", "--headless", "--ip", "0.0.0.0"),
		testcontainers.WithExposedPorts(port),
		testcontainers.WithHostConfigModifier(func(c *container.HostConfig) {
			c.PortBindings = network.PortMap{network.MustParsePort(port): {{HostIP: netip.MustParseAddr("127.0.0.1")}}}
		}),
		testcontainers.WithWaitStrategy(wait.ForExec([]string{"temporal", "operator", "cluster", "health"})))
	testcontainers.CleanupContainer(t, server)
	require.NoError(t, err)
	p, err := server.MappedPort(ctx, port)
	require.NoError(t, err)
	return net.JoinHostPort("127.0.0.1", p.Port())
}
