package podapp

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/supplymarket"
)

// ReadShopifyDraftFinished obtains the original persisted POD evidence. It
// cannot resume an operation, read credentials, or send another supplier call.
func (s *Service) ReadShopifyDraftFinished(ctx context.Context, expected collection.Scope, id string) (pod.Operation, pod.QualifiedFinished, error) {
	if s == nil || s.Repository == nil || s.Intents == nil {
		return pod.Operation{}, pod.QualifiedFinished{}, pod.ErrUnavailable
	}
	scope, err := s.scope(ctx, supplymarket.PermissionSelect)
	if err != nil || scope != expected || s.guard(ctx, scope, collection.PermissionManage) != nil {
		return pod.Operation{}, pod.QualifiedFinished{}, pod.ErrForbidden
	}
	o, err := s.Repository.Read(ctx, scope, id)
	if err != nil {
		return pod.Operation{}, pod.QualifiedFinished{}, err
	}
	a, err := s.Intents.ReadIntent(ctx, submission.ExecutionScope{OrganizationID: scope.OrganizationID}, pod.StepIntent(id, pod.StepSync))
	if err != nil {
		return pod.Operation{}, pod.QualifiedFinished{}, pod.ErrConflict
	}
	q, err := pod.ConfirmStoredFinished(scope, o, a)
	if err != nil {
		return pod.Operation{}, pod.QualifiedFinished{}, err
	}
	if s.guard(ctx, scope, supplymarket.PermissionSelect) != nil || s.guard(ctx, scope, collection.PermissionManage) != nil {
		return pod.Operation{}, pod.QualifiedFinished{}, pod.ErrForbidden
	}
	return o, q, nil
}
