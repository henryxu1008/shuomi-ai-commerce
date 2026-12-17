package podapp

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/httpimage"
	submissionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/submission"
	assetstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/asset"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	podstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/pod"
	reviewstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/review"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/sds"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
	"net/http"

	"gorm.io/gorm"
)

type Dependencies struct {
	GeneratedArtworkBytes func(context.Context, collection.Scope, pod.ArtworkReference, asset.ApprovedAsset, int64) ([]byte, bool, error)
	ArtworkOriginGuard    ArtworkOriginAuthorizer
	SourceApprovalGuard   asset.SourceApprovalCommitGuard
	ProductDB, AssetDB    *gorm.DB
	Authorization         collection.Authorizer
	OriginalAuthorization collection.ExecutionAuthorizer
	DesignAuthorization   DesignExecutionAuthorizer
	Collections           *collection.Service
	Credentials           sds.CredentialSource
	HTTP                  *http.Client
	OSSHosts              []string
	Starter               Starter
	ReceiveProduct        ProductReceiver
	// Loopback/isolated composition may explicitly install the preparation
	// owner. Existing serving construction leaves this nil; no send API exists.
	ShopifyPreparationFactory func(*Service) (ShopifyPreparation, error)
	SupplierPreview           *SupplierPreviewDependencies
}
type Application struct {
	Service        *Service
	Processor      *Processor
	SupplierSwitch *SupplierSwitchPreview
}

// The serving root owns start/stop; constructing a worker never starts it.
type Worker interface {
	Start() error
	Stop()
}
type WorkerFactory func(*Processor) (Worker, error)

func NewApplication(ctx context.Context, d Dependencies) (*Application, error) {
	if ctx == nil || d.ProductDB == nil || d.AssetDB == nil || d.Authorization == nil || d.OriginalAuthorization == nil || d.DesignAuthorization == nil || d.Collections == nil || d.Credentials == nil || d.HTTP == nil || d.Starter == nil || d.ReceiveProduct == nil || collectionstore.VerifyReceiverSchema(ctx, d.ProductDB) != nil {
		return nil, pod.ErrUnavailable
	}
	repo, e := podstore.NewRepository(ctx, d.ProductDB)
	if e != nil {
		return nil, e
	}
	attempts, e := submissionstore.NewRepository(d.ProductDB)
	if e != nil {
		return nil, e
	}
	kernel, e := submission.NewExecutionKernel(attempts)
	if e != nil {
		return nil, e
	}
	approvals, e := assetstore.NewBoundedApprovalCommitReader(d.AssetDB, 2<<20)
	if e != nil {
		return nil, e
	}
	assets, e := assetstore.NewRepository(d.AssetDB)
	if e != nil {
		return nil, e
	}
	snapshots, e := catalogstore.NewBoundedSnapshotReader(d.ProductDB, 2<<20)
	if e != nil {
		return nil, e
	}
	applied, e := reviewstore.NewAppliedPublicationReader(d.ProductDB)
	if e != nil {
		return nil, e
	}
	inputs := OriginalInputs{RequestAuthorization: d.Authorization, Collections: d.Collections, Authorization: d.OriginalAuthorization, DesignAuthorization: d.DesignAuthorization, Approvals: approvals, Snapshots: snapshots, Applied: applied, ImageHTTP: httpimage.NewPublicImageHTTPClient()}
	inputs.ArtworkOriginGuard = d.ArtworkOriginGuard
	inputs.GeneratedArtworkBytes = d.GeneratedArtworkBytes
	approvalService, e := asset.NewSourceApprovalService(inputs, assets, approvals)
	if e != nil {
		return nil, e
	}
	approvalService.WithSourceApprovalCommitGuard(d.SourceApprovalGuard)
	templates, e := sds.NewTemplateClient(d.HTTP, d.Credentials)
	if e != nil {
		return nil, e
	}
	mutations, e := sds.NewMutationClient(d.HTTP, d.Credentials, d.OSSHosts)
	if e != nil {
		return nil, e
	}
	observer, e := sds.NewReadbackClient(d.HTTP, d.Credentials)
	if e != nil {
		return nil, e
	}
	processor := &Processor{Repository: repo, Inputs: inputs, Templates: templates, Credentials: d.Credentials, Kernel: kernel, Mutations: mutations, Observer: observer}
	service := &Service{Authorization: d.Authorization, Repository: repo, Inputs: inputs, Templates: templates, Credentials: d.Credentials, Approvals: approvalService, Processor: processor, Starter: d.Starter, Intents: kernel, ReceiveProduct: d.ReceiveProduct}
	if d.ShopifyPreparationFactory != nil {
		preparation, err := d.ShopifyPreparationFactory(service)
		if err != nil {
			return nil, err
		}
		if preparation == nil {
			return nil, pod.ErrUnavailable
		}
		service.ShopifyPreparation = preparation
	}

	var supplier *SupplierSwitchPreview
	if d.SupplierPreview != nil {
		supplier, e = NewSupplierSwitchPreview(service, *d.SupplierPreview)
		if e != nil {
			return nil, e
		}
	}
	return &Application{Service: service, Processor: processor, SupplierSwitch: supplier}, nil
}
