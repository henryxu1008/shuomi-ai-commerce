package testkit

import (
	"context"
	"net/netip"
	"testing"
	"time"

	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/listingoperation"
	platformtemporal "github.com/henryxu1008/shuomi-ai-commerce/internal/platform/temporal"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
	"go.temporal.io/sdk/client"
)

// Pin the same dev server as deployments/docker/chain1-acceptance. A private
// instance is essential because the listing worker consumes a fixed task queue.
func Start(t *testing.T) *Server {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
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
	address, err := server.PortEndpoint(ctx, port, "")
	require.NoError(t, err)
	c, closeClient, err := platformtemporal.Dial(ctx, platformtemporal.Config{Address: address})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, closeClient()) })
	return &Server{client: c}
}

type Server struct{ client client.Client }

func (s *Server) Ensure(ctx context.Context, org, id string) error {
	return (listingoperation.TemporalOperationStarter{Client: s.client}).Ensure(ctx, org, id)
}

func (s *Server) RunID(ctx context.Context, workflowID string) (string, error) {
	d, err := s.client.DescribeWorkflowExecution(ctx, workflowID, "")
	if err != nil {
		return "", err
	}
	return d.GetWorkflowExecutionInfo().GetExecution().GetRunId(), nil
}

func (s *Server) Wait(ctx context.Context, workflowID, runID string) error {
	return s.client.GetWorkflow(ctx, workflowID, runID).Get(ctx, nil)
}

func (s *Server) StartWorker(t *testing.T, activities *listingapp.OperationActivities) {
	t.Helper()
	worker, err := listingoperation.NewListingWorker(s.client, activities)
	require.NoError(t, err)
	require.NoError(t, worker.Start())
	t.Cleanup(worker.Stop)
}
