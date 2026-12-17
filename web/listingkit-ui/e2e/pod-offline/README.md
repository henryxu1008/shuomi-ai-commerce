# POD offline browser acceptance

Run these repository tests from a Windows dev checkout with the usual ListingKit UI dependencies installed, and Windows Edge available. No manual patching is involved.

    node web/listingkit-ui/e2e/pod-offline/run.mjs readiness normal mobile scope_write legacy
    node web/listingkit-ui/e2e/pod-offline/run.mjs draft normal lost before_claim
    node web/listingkit-ui/e2e/pod-offline/run.mjs readiness off
    node web/listingkit-ui/e2e/pod-offline/run.mjs readiness default

Use the same command with only a lane name to run its full matrix, or use all to run both matrices. The draft lane needs the approved private QA PNG (set SHUOMI_POD_APPROVED_PNG to its local path if the existing fixture path isn't present), exact SHA-256 ea4bea8d0641172da9fa8d9bb9dfb8f851e48e277c39622c72550aee9cf28920. It also needs the already local postgres:17.2-alpine image. The fixture never pulls dependencies or images. Readiness needs neither PostgreSQL nor the approved image.

The launcher copies no business implementation. It opens a disposable detached worktree at the command's exact Git HEAD, creates a local UI-dependency junction, and lets the fixture materializer add only the selected Next test route to that temporary checkout. The invoking checkout and the default build are unchanged. The isolated lane uses the existing Workbench Waiting route, shell, Listing stage and real Next BFF with dedicated synthetic sessions/HMAC. Child tools bind to loopback and neither app starts with ordinary dotenv or credentials. The Go process reuses existing Product/Collection/Target owners with a disposable PostgreSQL for draft acceptance; the separate readiness build uses an injected Store Center read port and excludes the browser writer fixture. Shopify-facing calls use a fake RoundTripper for both lanes. No real login, authorization, peer store, secrets, stages, product mutations, or deployment. "Read checks passed" never means ready to publish.

Scope retained by the synced Draft:
- Main's SDS operations still use the existing save-to-my-data/Listing entry; no old POD save card, alternate public save-product API, or legacy shopifytrial handler. The disconnected trial-specific test has been replaced by this real browser + typed broker contract.
- Vendor replacement contracts and SDS/alternate provider composition are preserved, including original finished-product evidence. Same owner, private approval, frozen Catalog publication, retained version history, Preparation and Target provenance are retained. The ordinary POD write denial and main's source-store authorization remain.
- Draft marker is stored before submission, cannot be reset by a refresh or a seemingly fresh prior state after an unknown result, and never substitutes for the PostgreSQL scope/effect claim. Existing product/GID is not adopted. Browser checks cover operator repeats; the runner separately exercises the existing two-client PostgreSQL one-shot assertion.

This repository test harness does not establish a real ZITADEL session, real QA store binding, Shopify App/installation grants, credential scope, or the new private PRODUCT:id definition. It must not be promoted by changing runtime flags, app installation, store permissions, production configuration or the default CI workflow.
