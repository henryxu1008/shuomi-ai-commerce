package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
)

func main() {
	manifest := flag.String("config", "", "absolute private initialization manifest path")
	podCatalog := flag.Bool("enable-pod-catalog", false, "explicitly add the POD supplier binding table and exact grants to existing Product database")
	confirmed := flag.String("confirm-empty-database", "", "exact pre-created empty database name")
	feature := flag.Bool("enable-acquisition-plans", false, "explicitly add current acquisition-plan and preparation tables; preserve existing Product facts")
	walmartDrafts := flag.Bool("enable-walmart-reuse-drafts", false, "explicitly install Walmart text reuse draft storage on the confirmed Product database")
	adoptedDrafts := flag.Bool("enable-adopted-shein-local-drafts", false, "explicitly install adopted SHEIN local draft storage in the confirmed Product database")
	completion := flag.Bool("enable-completion-drafts", false, "explicitly add unbound completion drafts and minimum grants; preserve existing Product facts")
	supply := flag.Bool("enable-supply-chain", false, "explicitly add current supply tables and exact grants to a confirmed nonempty Product database")
	delivery := flag.Bool("enable-shopify-delivery-trial", false, "extend installed Shopify channel protection for delivery checks")
	shopifyChannel := flag.Bool("enable-shopify-channel-trial", false, "prepare the Shopify channel protection in a confirmed existing Product database")
	sheinTrial := flag.Bool("enable-shein-us-trial", false, "explicitly add only the SHEIN trial ledger and exact grants to the confirmed current Product database")
	assessment := flag.Bool("enable-research-assessments", false, "explicitly add only the approved Research assessment table; preserve existing Product facts")
	priceAlignment := flag.Bool("align-acquisition-price-snapshot", false, "explicit native owner price column alignment; preserve existing tasks and reject execution without frozen prices")
	featureDatabase := flag.String("confirm-database", "", "exact existing dedicated Product database name for feature initialization")
	retained := flag.Bool("enable-retained-research", false, "install Data Services and Research on the confirmed retained Product target")
	inspect := flag.Bool("check-retained-research", false, "only verify retained installation state under the same lock")
	address := flag.String("expected-server-address", "", "approved PostgreSQL server IP for retained research")
	port := flag.Int("expected-server-port", 0, "approved PostgreSQL server port for retained research")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var err error
	var shopifyInstalled bool
	features := 0
	for _, enabled := range []bool{*feature, *walmartDrafts, *adoptedDrafts, *completion, *supply, *delivery, *shopifyChannel, *sheinTrial, *assessment, *priceAlignment, *retained, *inspect, *podCatalog} {
		if enabled {
			features++
		}
	}
	if flag.NArg() != 0 {
		err = fmt.Errorf("unexpected positional arguments")
	} else if !*retained && !*inspect && (*address != "" || *port != 0) {
		err = fmt.Errorf("server confirmation requires retained research mode")
	} else if features > 1 {
		err = fmt.Errorf("feature initialization switches are mutually exclusive")
	} else if features == 1 {
		if *confirmed != "" {
			err = fmt.Errorf("empty-database confirmation cannot be combined with feature initialization")
		} else if *retained || *inspect {
			var state string
			state, err = productsourcing.EnableRetainedResearch(ctx, *manifest, *featureDatabase, *address, *port, *inspect)
			if err == nil {
				fmt.Println("Retained research schema:", state)
				return
			}
		} else if *podCatalog {
			err = productsourcing.EnablePODCatalog(ctx, *manifest, *featureDatabase)
		} else if *priceAlignment {
			err = productsourcing.AlignAcquisitionPriceSnapshot(ctx, *manifest, *featureDatabase)
		} else if *assessment {
			err = productsourcing.EnableResearchAssessments(ctx, *manifest, *featureDatabase)
		} else if *sheinTrial {
			err = productsourcing.EnableSHEINUSTrialLedger(ctx, *manifest, *featureDatabase)
		} else if *delivery || *shopifyChannel {
			shopifyInstalled, err = productsourcing.PrepareShopifyChannelTrial(ctx, *manifest, *featureDatabase, *delivery)
		} else if *supply || *walmartDrafts || *adoptedDrafts {
			err = productsourcing.EnableListing(ctx, *manifest, *featureDatabase, *adoptedDrafts, *walmartDrafts)
		} else if *completion {
			err = productsourcing.EnableCompletionDrafts(ctx, *manifest, *featureDatabase)
		} else {
			err = productsourcing.EnableAcquisitionPlans(ctx, *manifest, *featureDatabase)
		}
	} else {
		if *featureDatabase != "" {
			err = fmt.Errorf("feature confirmation requires a feature initialization switch")
		} else {
			err = productsourcing.InitializeAcquisitionDatabase(ctx, *manifest, *confirmed)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		if *priceAlignment {
			fmt.Fprintln(os.Stderr, "retain original backup/configuration; verify the original maintenance entry before retrying an unknown outcome")
		}
		os.Exit(1)
	}
	if *priceAlignment {
		fmt.Println("Product acquisition price contract aligned; missing-price terminal tasks remain read only")
		return
	}
	if *delivery {
		fmt.Println("Shopify delivery protection verified")
		return
	}
	if *shopifyChannel {
		if shopifyInstalled {
			fmt.Println("Shopify channel protection prepared")
		} else {
			fmt.Println("Existing Shopify channel protection verified")
		}
		return
	}
	fmt.Println("Product acquisition schema and runtime grants initialized")
}
