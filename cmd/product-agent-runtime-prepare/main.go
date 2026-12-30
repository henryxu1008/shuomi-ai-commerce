// product-agent-runtime-prepare qualifies and prepares fixed native targets and
// explicit schema capabilities. It never serves or reads provider credentials.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/schema/productagentruntime"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func main() {
	target := flag.String("target", "", "fixed target: run, review, review-drafts, review-drafts-check, project-stops, invocation-provider-rejection, invocation-billing-mode, invocation-direct-settlement, invocation-shared-dispatch, invocation-platform-verification, platform-verification-price-fence, managed-model-channels, owned-grsai-product-image, owned-toapis-product-image, platform-grsai-product-image, platform-grsai-text, platform-openai-text, platform-bailian-text, provider-preset-registration, platform-text-setup-registration, enterprise-bailian-catalog-registration, retained-content-workbench, or retained-content-review")
	anchorFile := flag.String("retained-anchor", "", "private fixed-target maintenance anchor for retained content only")
	flag.Parse()
	retained := *target == productagentruntime.RetainedContentWorkbench || *target == productagentruntime.RetainedContentReview
	drafts := *target == productagentruntime.ReviewDraftsTarget || *target == productagentruntime.ReviewDraftsCheckTarget
	env := "PRODUCT_AGENT_SCHEMA_DSN"
	if flag.NArg() != 0 || (*target != "run" && *target != "review" && !drafts && *target != "project-stops" && *target != "invocation-provider-rejection" && *target != "invocation-billing-mode" && *target != productagentruntime.InvocationDirectSettlementTarget && *target != productagentruntime.InvocationSharedDispatchTarget && *target != productagentruntime.InvocationPlatformVerificationTarget && *target != productagentruntime.PlatformVerificationPriceFenceTarget && *target != "managed-model-channels" && *target != "owned-grsai-product-image" && *target != "owned-toapis-product-image" && *target != "platform-grsai-product-image" && *target != "platform-grsai-text" && *target != "platform-openai-text" && *target != "platform-bailian-text" && *target != productagentruntime.ProviderPresetRegistrationTarget && *target != productagentruntime.PlatformTextSetupRegistrationTarget && *target != productagentruntime.EnterpriseBailianCatalogRegistrationTarget && !retained) || retained != (*anchorFile != "") {
		fmt.Fprintln(os.Stderr, "requires a supported --target, see --help")
		os.Exit(2)
	}
	if drafts || *target == "review" || *target == productagentruntime.RetainedContentReview {
		env = "PRODUCT_REVIEW_SCHEMA_DSN"
	}
	dsn := os.Getenv(env)
	if dsn == "" {
		fmt.Fprintln(os.Stderr, env+" required through private environment")
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	var anchor productagentruntime.RetainedContentAnchor
	var reviewProbe func(context.Context) error
	if retained {
		var err error
		anchor, err = retainedAnchor(ctx, *anchorFile)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		socket, err := retainedSocketConfig(dsn, anchor)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		if *target == productagentruntime.RetainedContentReview {
			reviewProbe = reviewNetworkDenied(socket)
		}
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent), DisableAutomaticPing: true})
	if err != nil {
		fmt.Fprintln(os.Stderr, "schema database unavailable")
		os.Exit(1)
	}
	pool, err := db.DB()
	if err != nil {
		fmt.Fprintln(os.Stderr, "schema database unavailable")
		os.Exit(1)
	}
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	pool.SetMaxIdleConns(1)
	if err = pool.PingContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "schema database unavailable")
		os.Exit(1)
	}
	var result productagentruntime.Result
	if retained {
		result, err = productagentruntime.PrepareRetainedContent(ctx, db, *target, anchor, reviewProbe)
	} else if drafts {
		result, err = productagentruntime.PrepareReviewDrafts(ctx, db, *target == productagentruntime.ReviewDraftsCheckTarget)
	} else if *target == "run" {
		result, err = productagentruntime.PrepareRun(ctx, db)
	} else if *target == "project-stops" {
		result, err = productagentruntime.PrepareProjectStops(ctx, db)
	} else if *target == "managed-model-channels" {
		result, err = productagentruntime.PrepareManagedModelChannels(ctx, db)
	} else if *target == "owned-grsai-product-image" {
		result, err = productagentruntime.PrepareOwnedGRSaiProductImage(ctx, db)
	} else if *target == "owned-toapis-product-image" {
		result, err = productagentruntime.PrepareOwnedToAPIsProductImage(ctx, db)
	} else if *target == productagentruntime.PlatformTextSetupRegistrationTarget {
		result, err = productagentruntime.PreparePlatformTextSetupRegistration(ctx, db)
	} else if *target == productagentruntime.ProviderPresetRegistrationTarget {
		result, err = productagentruntime.PrepareProviderPresetRegistration(ctx, db)
	} else if *target == productagentruntime.EnterpriseBailianCatalogRegistrationTarget {
		result, err = productagentruntime.PrepareEnterpriseBailianCatalogRegistration(ctx, db)
	} else if *target == "platform-bailian-text" {
		result, err = productagentruntime.PreparePlatformBailianText(ctx, db)
	} else if *target == "platform-openai-text" {
		result, err = productagentruntime.PreparePlatformOpenAIText(ctx, db)
	} else if *target == "platform-grsai-product-image" {
		result, err = productagentruntime.PreparePlatformGRSaiProductImage(ctx, db)
	} else if *target == "platform-grsai-text" {
		result, err = productagentruntime.PreparePlatformGRSaiText(ctx, db)
	} else if *target == "invocation-provider-rejection" {
		result, err = productagentruntime.PrepareProviderRejectionProof(ctx, db)
	} else if *target == "invocation-billing-mode" {
		result, err = productagentruntime.PrepareInvocationBillingMode(ctx, db)
	} else if *target == productagentruntime.InvocationDirectSettlementTarget {
		result, err = productagentruntime.PrepareInvocationDirectSettlement(ctx, db)
	} else if *target == productagentruntime.InvocationSharedDispatchTarget {
		result, err = productagentruntime.PrepareInvocationSharedDispatch(ctx, db)
	} else if *target == productagentruntime.InvocationPlatformVerificationTarget {
		result, err = productagentruntime.PrepareInvocationPlatformVerification(ctx, db)
	} else if *target == productagentruntime.PlatformVerificationPriceFenceTarget {
		result, err = productagentruntime.PreparePlatformVerificationPriceFence(ctx, db)
	} else {
		result, err = productagentruntime.PrepareReview(ctx, db)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "native preparation failed:", err)
		fmt.Fprintln(os.Stderr, "retain current configuration; verify transaction outcome before any retry")
		os.Exit(1)
	}
	if json.NewEncoder(os.Stdout).Encode(result) != nil {
		os.Exit(1)
	}
}
