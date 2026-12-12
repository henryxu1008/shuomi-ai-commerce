package temporal

import (
	"context"
	"errors"
	"time"

	"go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"
	sdkclient "go.temporal.io/sdk/client"
	sdktemporal "go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
)

const productImagePlanningWorkflow = "ProductImagePlanningWorkflowV1"
const productImagePlanningActivity = "imageagent.plan_product_images.v1"

// ProductImagePlanningJob contains only lookup keys. The activity reads and
// verifies the original authorization before it can access any model or image.
type ProductImagePlanningJob struct {
	OrganizationID string
	ActorID        string
	TaskID         string
	IntentDigest   string
	ExpiresUnix    int64
}

func (job ProductImagePlanningJob) valid() bool {
	return agent.ValidID(job.OrganizationID) && agent.ValidID(job.ActorID) && agentconfig.UUID(job.TaskID) &&
		agentconfig.ImageDigest(job.IntentDigest) && job.ExpiresUnix > 0
}

func (job ProductImagePlanningJob) workflowID() string {
	identity := imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, TenantID: job.OrganizationID, UserID: job.ActorID}
	return "product-image-planning:" + scopedWorkflowID(identity, job.TaskID)
}

type ProductImagePlanningState string

const (
	ProductImagePlanningPending   ProductImagePlanningState = "pending"
	ProductImagePlanningHandedOff ProductImagePlanningState = "handed_off"
	ProductImagePlanningBlocked   ProductImagePlanningState = "blocked"
	ProductImagePlanningNoPoints  ProductImagePlanningState = "insufficient_points"
)

type ProductImagePlanningActivity func(context.Context, ProductImagePlanningJob) (ProductImagePlanningState, error)

type ProductImagePlanningClient struct{ client sdkclient.Client }

func NewProductImagePlanningClient(client sdkclient.Client) (*ProductImagePlanningClient, error) {
	if client == nil {
		return nil, imageagent.ErrCommandBlocked
	}
	return &ProductImagePlanningClient{client: client}, nil
}

func (c *ProductImagePlanningClient) Start(ctx context.Context, job ProductImagePlanningJob) error {
	timeout := time.Until(time.Unix(job.ExpiresUnix, 0))
	if !job.valid() || timeout <= 0 {
		return imageagent.ErrCommandBlocked
	}
	_, err := c.client.ExecuteWorkflow(ctx, sdkclient.StartWorkflowOptions{
		ID: job.workflowID(), TaskQueue: OrganizationTaskQueue, WorkflowExecutionTimeout: timeout,
		WorkflowIDConflictPolicy: enums.WORKFLOW_ID_CONFLICT_POLICY_USE_EXISTING,
		WorkflowIDReusePolicy:    enums.WORKFLOW_ID_REUSE_POLICY_REJECT_DUPLICATE,
	}, productImagePlanningWorkflow, job)
	var exists *serviceerror.WorkflowExecutionAlreadyStarted
	if errors.As(err, &exists) {
		return nil
	}
	return err
}

func (c *ProductImagePlanningClient) Read(ctx context.Context, job ProductImagePlanningJob) (ProductImagePlanningState, error) {
	if !job.valid() {
		return "", imageagent.ErrValidation
	}
	description, err := c.client.DescribeWorkflowExecution(ctx, job.workflowID(), "")
	var missing *serviceerror.NotFound
	if errors.As(err, &missing) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	switch description.GetWorkflowExecutionInfo().GetStatus() {
	case enums.WORKFLOW_EXECUTION_STATUS_RUNNING:
		return ProductImagePlanningPending, nil
	case enums.WORKFLOW_EXECUTION_STATUS_COMPLETED:
		var state ProductImagePlanningState
		err = c.client.GetWorkflow(ctx, job.workflowID(), "").Get(ctx, &state)
		return state, err
	default:
		return ProductImagePlanningBlocked, nil
	}
}

func runProductImagePlanningWorkflow(ctx workflow.Context, job ProductImagePlanningJob) (ProductImagePlanningState, error) {
	deadline := time.Unix(job.ExpiresUnix, 0).Sub(workflow.Now(ctx))
	if !job.valid() || deadline <= 0 {
		return ProductImagePlanningBlocked, nil
	}
	ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout: min(2*time.Minute, deadline), ScheduleToCloseTimeout: deadline,
		RetryPolicy: &sdktemporal.RetryPolicy{InitialInterval: time.Second, MaximumInterval: 15 * time.Second},
	})
	var state ProductImagePlanningState
	err := workflow.ExecuteActivity(ctx, productImagePlanningActivity, job).Get(ctx, &state)
	return state, err
}
