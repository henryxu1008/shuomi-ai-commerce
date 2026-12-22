# Shuomi AI Commerce / 硕米智能引擎 — Local account center Compose

This is the local account environment for **Shuomi AI Commerce** (AI Commerce
Agent Platform). The engineering name `task-processor` remains in project names,
paths and commands. Keep the original project name when operating an existing
environment; changing it selects different Compose resources. See the
[branding and repository rename inventory](../../development/repository-structure.md).

<a id="daily-start"></a>

## 日常启动：一份清单，一个命令

在**全新的空项目**按[统一启动手册](modules.md#build-and-start)准备私有 `.env`、与访问地址匹配的插件和同一版本的 `docker-compose.images.yml`。从仓库根目录进入启动目录：

```sh
cd deployments/docker/account-compose
sh ./compose-modules.sh start
```

在同一目录把 `start` 换成 `status`、`stop` 或 `check`（只检查配置）。已有服务重启沿用最初的项目名、选项、镜像与卷。
日常清单是 `docker-compose.full.yml`：本地知识库、数据服务、已接通的业务模块、非支付生态服务和容量一起启动，不需要手拼文件。
经授权的会话、采集计划、店铺准备分别用 `--chat`、`--acquisition-plans`、`--store-observations`，放在 `start` 之前；公网入口要另加 `--public`。启动不授权模型、支付、店铺或采集执行。
`docker-compose.yml` 是共用的最小账户基础，只供原部署和专项试验直接使用。不要拿新清单升级旧项目或重建数据卷。

### 按需查找专题

- 业务模块：[知识库](knowledge.md)、[数据服务](data-services.md)、[生态服务（非支付）](ecosystem-services.md)、[店铺观察准备](store-observations.md)、[存储容量](storage-capacity.md)。
- 专项配置：[短信](sms.md)、[本地 TLS 维护](local-tls.md)、[授权的公网试用](public-trial.md)。新装和旧实例不可互换；已有实例见[保留与回退](../../../deployments/docker/retained/README.md)。

For local image updates, use the [source-based image build entry](../application-image-build.md).
It builds the backend/UI from the selected Git commit and clean runtime bases;
do not inherit a previous application release image. Building does not deploy or
change this environment, its configuration, or its data.

Optional ZITADEL/Tencent SMS delivery configuration and the remaining local
provider connection prerequisite are documented in [sms.md](sms.md).

## 我的供应链可选装配

Account Compose 默认不启用供应链，也不会在启动或重启时初始化 Asset 数据库。需要启用时，由目标专用 Asset 库的维护者预建 `supply_asset_runtime` 角色，再从仓库根目录手动运行 [`cmd/supply-asset-init`](../../../cmd/supply-asset-init/main.go)。

`-dsn-file` 使用私有绝对路径，指向该库的本机连接配置；`-confirm-database` 必须与实际库名一致。只有首次安装全新空库才加 `-install-empty-schema`；已有合格 schema 仅补运行权限时省略。

[PowerShell 命令示例及完整启停步骤](../my-supply-chain-shein.md#初始化与正常启动)（含 Product、Asset、Store 的准备顺序）。

## Local Login HTTP header budget (#539)

This local Compose starts ZITADEL Login with a **32 KiB** HTTP header limit.
Retained cookies from multiple localhost ports can exceed Node's default 16 KiB
limit and cause HTTP 431. The setting stays in the rendered Login entrypoint when
the container is recreated from this Compose. It preserves the image's original
entrypoint wrapper and inherited CA/preload `NODE_OPTIONS`.

This setting is local to Account Compose. The shared images, production defaults,
private configuration, named volumes and browser sessions are not changed.
Applying a checkout to an existing instance still requires its own runtime
authorization; editing this file does not restart or recreate containers.

From the repository root, check the effective startup configuration without
starting services or sending SMS:

```powershell
pwsh -NoProfile -File scripts/tests/account-compose-login-header-test.ps1
```

Data Market / API Management is part of the full business configuration, with its original [Data Services authorization](data-services.md). The unified new-empty
program combining the completed native modules is documented in
[modules.md](modules.md), including exact-origin plugin packaging, retained
restart commands and the remaining external configuration requirements.
The recommended new unified entrypoint includes [enterprise storage capacity](storage-capacity.md),
with automatic original-MinIO identity and narrow-policy installation.

## Enterprise custom roles and members (#598)

The entry is `/workbench/account/organization/members`. **角色权限** shows the
system administrator and the current enterprise's custom roles; **成员管理**
shows native members, real totals, filtering, invitations and the member drawer.
Create a role, select available modules and save. Assign that role from a member's
drawer. The administrator role is read-only; protected subjects and native roles
cannot be changed or removed through this page.

The module catalog binds existing permissions. Unopened modules are disabled.
The read-only catalog and system administrator projection accept up to 64 modules;
this is separate from the 32-module limit on each custom role and its create/save
inputs. The database limit and authorization rules are unchanged. When a backend
adds a catalog module, pair it with a UI that supports the full catalog rather
than truncating the response or granting the module to existing custom roles.
Enterprise membership management, finance writes, Agent configuration, platform
administration, Store deletion and optional SHEIN diagnostics are not granted
by custom roles. Module availability does not imply that provider credentials,
pricing, SMTP or real Store connections are configured. The invitation button
uses the live service's management and mail availability.

Use a **new isolated Compose project** with the startup commands below. The native
initializer serially registers 64 organization-specific slots and writes a verified
`enterprise-role-slots.json`. The schema owner installs this exact inventory using
`organization-membership-schema-init -role-slots-file <private-manifest>`.
Serving never registers native roles, replaces project grants or performs DDL.
Existing projects are not upgraded or migrated by these commands.

ZITADEL remains the sole owner of identities and member role assignments. The
Membership database stores role names, module selections, revisions and local
mutation receipts. Definitions and receipts are committed in one transaction.
A lost response retains its original operation key; **核实原保存** retries that same
payload. Saving permissions uses the displayed revision and refuses stale edits.
Permission checks reread the definitions; native assignment revocation still
follows the existing native authorization freshness contract.

The explicit Image worker can configure `listingkit.rolePolicyDatabase` with the
`organization_role_policy_reader` login, SELECT access to only role slots and
role definitions, and its own bounded connection pool. Broader credentials are
rejected. The worker closes that pool and rereads policy before execution/recovery.
Without this explicit reader, enterprise custom roles fail closed.

Role definitions and receipts persist in the Membership named volume; native
assignments persist in the identity database. Use the existing **Operate and retain**
commands to stop/restart without deleting those volumes. Developer checks are not
user acceptance; normal login and user trial remain the delivery handoff.

## Current base plan and resources (#564)

### Store Center Figma delivery (#641)

`/workbench/stores` now provides scoped full-directory search, platform/site/type,
status and group filters, four factual overviews, horizontal Store cards, group
management and atomic batch assignment. **管理** opens overview, official API
authorization, synchronization and settings tabs; **进入店铺** opens that Store's
saved products. Existing orders, logistics and exceptions remain read-only.

Open **店铺设置 → 修改归属与预警设置** (or the card's more menu) to choose a
business responsible member and set a per-Store low-stock threshold. No default
is installed: an empty value disables warnings. Each known SKU/warehouse stock
quantity at or below the threshold contributes one warning; missing stock remains
unknown. Business responsibility never grants Store access. Enterprise
administrators manage shared groups; all Store actions retain current permissions.

Use the **Start** commands below with a new isolated project and empty databases.
The existing schema owner installs Store groups, profiles and append-only command
receipts before serving; runtime roles perform no DDL. This delivery does not
upgrade retained projects or change their data. Stop/restart preserves named
volumes. Official application credentials and optional observations still require
their existing configuration; absent/unsupported observations show unavailable
or unknown facts. Creating a record does not complete official authorization.

If a creation or settings response is lost, reopen in the same browser tab and
confirm/retry the retained original request. Do not clear that tab's storage while
the result is unconfirmed. A version conflict requires reading current facts and
confirming the draft again. Real SHEIN operations and user acceptance are separate
from local development checks. See the [admitted design](../../architecture/store-center-figma.md).

The current entries are `/workbench/account`, `/workbench/plans/options`,
`/workbench/plans/entitlements`, `/workbench/plans/usage`, and `/workbench/stores`.
All organizations use the base plan without buying a subscription. Store records
have no subscription capacity quota. New records start pending activation and do
not acquire a connection or a paid service period. Activation requires a real
connected Store and allocated service periods; one period is 30 days.

Administrators buy Store periods, AI points and data rows from the enterprise
wallet against configured `commercial_offers`. AI/data also accept a money budget:
the server floors the purchasable quantity and leaves the remainder uncharged.
Missing prices disable purchases. On a new installation, the Commercial schema
owner atomically installs approved Store periods at CNY 168 per 30 days, AI
points at CNY 0.01 per point (CNY 1 = 100 points), and DATA_ROW at CNY 0.05 per
row for server-side 1688 acquisitions; browser-extension and local captures do
not consume rows. It preserves owner-adjusted and disabled offers and refuses
competing active prices, including scheduled or expired sale windows. It does
not update a retained catalog. `ACCOUNT_ISOLATED_TRIAL_CATALOG` and
the former free subscription seed are retired and rejected.
Enterprise resource balances do not expire monthly. Members retain concrete Store
grants, allocated periods/data and a UTC calendar-month AI spending limit.

Start a **new isolated project** using the normal commands below. A manifest with
`commercialDatabase` or `storeCenter.quotaDatabase`, or an old Store schema, is
rejected. Keep existing projects on their original checkout: this cutover does not
migrate or delete their data. The native Store initializer now accepts only
`store-center-schema-init -config <absolute-private-store-owner-json>`.
The current commercial/money initializer installs their current owners, explicit
grants and the approved create-only retail offers. Serving verifies schemas and
permissions without altering them.

The homepage reads `GET /api/v1/commercial/resource-offers` server-side through
the existing `COMMERCIAL_API_ORIGIN`. This anonymous route only returns current
sellable prices; enterprise wallet, resources, quotes and orders remain private.
Missing catalog/configuration shows unavailable prices with no static fallback.
Purchase from `/workbench/plans/options`, allocate periods in Account resources,
then explicitly activate or renew a connected Store in `/workbench/stores`.
View original purchases in `/workbench/plans/orders`. Buying periods does not
connect or activate a Store. The 15-day trial and CNY 5 AI coupon remain planned;
registration grants no resource or money balance. Model tariffs, official Store
connections and real payment opening still require their own existing settings.
Use the new-project startup command below to initialize these prices; stopping
and restarting a retained project preserves its catalog and volumes. Do not use
`down -v`, reset a retained catalog, or rerun owner initialization to force a price
change. Real business data/catalog changes are a separately authorized action.

Product Agent remains explicitly opt-in. Its `productAgent.textPolicy.pointPricing`
requires a reviewed `priceVersion` and positive integer
`inputPointsPerMillionTokens` / `outputPointsPerMillionTokens`. No rates are defaulted.
The native invocation freezes rates and governed Token bounds; Resource reserves
AI points and settles observed input/output usage using the frozen rates. Unknown
calls retain their original hold and are never redispatched by recovery. Actual
Tokens remain visible as usage audit, separate from point consumption.

Account Compose does not start image generation. For the supported workflow, see
[Product Image Agent setup](../product-image-agent.md), including
model pricing, the enterprise's permissions and private worker configuration.
Real SHEIN connection remains unavailable until an approved application is configured. Real
provider calls and payment acceptance are not implied by local tests.


## Account operation summary (#478)

The entry is `/workbench/account/organization/audit`. Sign in through the normal
OIDC flow, select an authorized organization, and open **企业空间 → 操作记录**.
The existing **刷新记录** action rereads both the list and its four summary cards.
Each card covers the same rolling 30 days, using the original operation time
in `[asOf - 30 days, asOf)`. Paging and actor/operation filters affect only the list.

Counts come from the existing committed SourceAccount, profile, membership and
Resource owners; no summary table, cache, seeding or additional schema setup is
needed. Members include invitations, removals and role changes; permissions are
the role-change subset. Resource coverage is member period/data transfers, AI
monthly limits and committed image point debits. Separate Store renewal and
payment histories are not included; observed model usage is not counted as a
successful operation. The page states this coverage explicitly.

An empty, fully read history displays `0`. Missing owner configuration displays
**未配置**; failures and timeouts clear counts. Dependency failures preserve each
read's own result. An explicit identity, organization or authorization rejection
clears both reads and cancels pending requests. Data remains in each original owner.
Backend/BFF requests use fresh authorization and `private, no-store` responses.

For a full business installation, use [Daily start](#daily-start) from this checkout; use unique project names, ports, volumes and identities. This
change does not update an existing retained instance or authorize deployment.

## Account operation history sources (#587)

For a **new empty** Account Compose project, the bootstrap and schema installer
create separate `image_agent` and `product_agent` invocation ledgers using the
existing ledger schema, with one SELECT-only Account Audit role per database.
The current application opens both roles in read-only sessions. This lets the
operation list's default 30-day, 7-day and all-time queries read complete
sources even when neither Agent is enabled. An empty ledger means no invocation
has occurred in this project; it is not a synthesized usage event. Agent routes,
provider calls and Temporal workers remain disabled.

Use the new-project start and synthetic fixture commands below. An existing
project without these ledgers or read roles must stay on its original checkout;
this initializer refuses to backfill or label its past usage history complete.
The original owner databases hold the facts, and a missing table or unreadable
source fails the list request or startup rather than returning an empty page.

## Enterprise wallet top-up (optional, #481)

The normal entry is `/workbench/plans/top-up`. A current organization administrator
chooses a configured amount and **Alipay Page Pay** or **WeChat APIv3 Native**.
The resulting order has one fixed channel and payment deadline. Open its payment
action, pay in the provider, and use **查询原订单** until the wallet posting completes.
The browser return is not proof of payment. A lost creation response is recovered
with **恢复原订单**, using the same intent. Wallet entries and balances remain under
the original organization; changing organizations does not redirect money.

Principal is credited equally, repaying existing debt first. The platform bears
channel fees; no bonus, discount or referral commission is generated by top-up.
Buying prepaid resources remains a separate action. The first version supports
desktop Alipay checkout and scanning a QR code with WeChat; mobile web direct
launch, automatic top-up and a self-service refund workbench are not available.

Payments are **disabled by default**. Missing amounts or channel configuration
must not be represented as a usable payment method. No real provider calls are
authorized by these instructions. For an approved fresh, empty installation:

1. Use the existing account Compose initialization. It creates a distinct
   `money_owner_runtime` role and private password, and the existing
   `commercial-owner-schema-migrate` command installs billing and money tables.
   The serving roles do not run DDL. Money receives append-only settlement/receipt
   access and bounded wallet/claim/hold updates. Referral runtime retains read
   access to canonical settlement facts, without gaining top-up mutation rights.
   Retained older manifests/volumes are not migrated or reset by this feature.
2. The private `current-application` JSON manifest must contain
   `moneyOwnerDatabase` with `user: "money_owner_runtime"` and the same canonical
   money database read by referrals, a separate connection pool, the existing
   `commercialOwnerDatabase`, and the current directory authorization token.
   Start normally with `go run ./cmd/current-application -config <absolute-private-manifest>`.
   Keep the existing UI's API binding and login configuration.
3. Configure the manifest's `walletTopUp` object. No monetary defaults exist:

   | Field | Meaning |
   | --- | --- |
   | `minMinor`, `maxMinor` | Positive integer CNY cents; minimum cannot exceed maximum |
   | `quickAmounts` | 1–12 unique positive **decimal strings of cents**, within that range |
   | `paymentWindowSeconds` | Explicit 120–7200 second deadline, frozen on creation |
   | `payloadKeyFile` | Absolute private file containing a separate random 32-byte key in standard Base64 |
   | `alipay`, `wechat` | Independent channel objects described below |

4. Each channel object uses `enabled`, `newPayments`, `environment`,
   `profileVersion`, `merchantID`, `appID`, `privateKeyFile`, `publicKeyFile`, and
   `notifyURL`. Alipay additionally requires `returnURL`; WeChat requires
   `apiV3KeyFile`, `serialNumber`, and `publicKeyID` (the pinned `PUB_KEY_ID_…`).
   Keys are file references, not inline secrets. Use private files outside the
   checkout, restrict their OS permissions, and back up the payload key with the
   database. Payload keys, merchant private keys and APIv3 keys must be absolute,
   regular files with private Unix permissions or Windows ACLs; startup rejects
   symlinks and shared secret files without modifying permissions. Public
   verification keys do not require confidential-file permissions.
   Alipay supports `PRODUCTION` or an explicitly authorized `SANDBOX`;
   WeChat uses `PRODUCTION` and does not invent a sandbox.
5. Authorized HTTPS ingress must route the fixed API callback paths directly:
   `/api/v1/payments/alipay/notify` and `/api/v1/payments/wechat/notify`.
   They are signature-authenticated provider endpoints, not browser BFF routes.
   Point Alipay's return URL to the application's orders page. This Compose
   change does not provision public ingress, merchant products or credentials.
6. To stop new payments while retaining recovery, keep `enabled: true` and the
   original merchant profile/keys, but set `newPayments: false`. Do not replace
   a merchant profile that still owns unresolved attempts. Native checkout too
   near its original deadline is refused instead of extending that deadline.

`profileVersion` identifies the logical merchant binding, not a credential
rotation epoch. Rotate credential files while retaining that version and the
original merchant/app/environment/product. Preserve the query and verification
capability required by unresolved transactions; do not replace a logical profile
while it owns unresolved attempts. Concurrent logical-profile switching is not
part of this single-profile-per-channel configuration.

Billing persists the order, attempt, encrypted checkout material and normalized
verified inbox before callback acknowledgement. Money atomically persists the
accepted fact, wallet/debt effect and immutable receipt. The existing application
recovery loop queries original identities after restart; payment and refund work
for each channel run independently. An unknown result never creates a second
payment or refund identity. A refund already admitted by money may replay its
original request and amount after a verified channel query permits that retry;
recovery never creates or admits a hold. Unresolved or unsigned evidence retains
the hold and stays pending for reconciliation.

If checkout material is lost before it is saved, the order remains under
reconciliation using its original identity. This version does not reconstruct
a lost Alipay URL or recover a lost Native QR code. It continues checking for
payment and safely closes the original order when cancellation or the original
deadline permits; it does not issue a replacement payment or extend the deadline.

Original-route refunds use the global platform-admin API
`POST /api/v1/admin/commercial/top-up-orders/{order_id}/refunds`, with a stable
`Idempotency-Key` and JSON fields `expected_version`, `amount_minor` (both decimal
strings) and `reason`. The route uses organization-neutral verified identity,
then derives the beneficiary from the original order; a selected organization
or tenant-admin permission does not approve refunds. Only still-refundable
principal backed by available wallet funds can be reserved. Unknown provider
results retain the dedicated refund hold. Excess external reversals create a
reconciliation difference without extra wallet debt or automatic compensation.
If an approval response is lost, retry the exact original request, including its
idempotency key and original `expected_version`. The stored approval fingerprint
permits result recovery even after channel evidence advances the order version;
changing the original actor, amount, reason or approval version conflicts.

GoPay is pinned to `github.com/go-pay/gopay v1.5.123`; QR rendering reuses
`qrcode.react 4.2.0`. Development evidence uses synthetic signed messages,
SQLite behavior tests and isolated PostgreSQL with restricted runtime roles.
Merchant eligibility, authorized real payment/refund, reachable callbacks and
user acceptance remain **NOT_RUN** until D1/D6 are supplied and authorized.
See the [approved design](../../architecture/alipay-wallet-topup-design.md).

## Personal verification (optional, #510)

At `/workbench/account/profile/verification`, a signed-in account can use the
personal tab to verify its current verified `+86` phone against its name/ID and
then complete Aliyun ID_PRO face verification. Refreshing the result queries
the application's saved scene/CertifyId. Browser redirects never confirm identity.

Default limits are **5 attempts total per account, 3 per Beijing calendar day,
60 seconds between starts, and one active application**. Phone verification and
face initialization together consume one attempt. Failure, timeout, and an
unknown outcome retain that attempt; duplicate idempotency keys do not consume
another. Days, organization changes, service restarts, and provider configuration
changes do not reset the lifetime count. Existing applications can still be
continued/queried after exhaustion. There is no reset or rebind endpoint.

This capability is **disabled by default**; no real Aliyun calls or product
acceptance are implied by local tests. Preparing an authorized trial requires:

1. Enable both Aliyun financial-grade ID_PRO PC/H5 and Mobile3MetaSimpleVerify in
   the intended account. Use a scene with material retention and OSS access off.
   Do not enable SDK `DEBUG` logging; the adapter rejects that configuration.
2. Run the existing account Compose schema-init using `source_account_owner`.
   Its appended migration creates `personal_verification_applications` in
   `source_accounts`. `init.sh` grants SELECT/INSERT/UPDATE to the existing runtime;
   it cannot delete attempts. Runtime startup only verifies schema.
3. Outside the checkout, create an absolute-path private JSON file containing
   string fields `Scope`, `AccessKeyID`, `AccessKeySecret`, `ReturnURL`,
   `DataEncryptionKey`, and positive integer `SceneID`. Scope identifies the
   provider account/environment; do not repurpose it. DataEncryptionKey is an
   independent random 32-byte key in standard Base64, retained across restarts.
   ReturnURL must be the public HTTPS URL of the above account verification page,
   without query or fragment. Optional integers `TotalLimit`, `DailyLimit`,
   `MinIntervalSeconds` default to 5/3/60; zero is invalid. Maximum total/daily
   limits are 100 and daily cannot exceed total. Changes never reset usage.
4. Direct API launch: set `ALIYUN_PERSONAL_VERIFICATION_CONFIG_FILE` to that file.
   Compose: set `ALIYUN_PERSONAL_VERIFICATION_CONFIG_HOST_FILE` to the host's
   private file. On a full installation add `--personal-verification` before `check` or `start`. A separately authorized base-only trial keeps its approved file list and adds `-f ../integrations/docker-compose.personal-verification.yml` instead. Preserve the existing env file, project name and volumes. Tencent is independent. No public callback route is needed.
5. Log in, verify the account's own mainland mobile in account settings, open the
   personal tab, enter name/18-character ID, read consent and submit. The page
   loads Aliyun's official device SDK only after consent/submission. Continue at
   Aliyun, return, and click **刷新认证结果**. Phone mismatch stops before face
   initialization. A pending link lasts up to 30 minutes; an unknown start is
   held for 35 minutes without resending. Rejected/expired applications can be
   explicitly retried within both limits. Opening/refreshing does not charge
   an additional platform attempt; refresh queries have a 10-second cooldown.

The database saves HMACs, masked phone, minimal result/binding timestamps and
CertifyId. It does not save full name, ID, phone, device metadata, face photos or
raw provider responses. Pending URLs are encrypted and removed on a terminal
result. The UI clears name/ID after submission. Account authentication and other
business permissions are unchanged; withdrawal integration belongs to #519.
Real paid testing and user acceptance require separate authorization and remain
NOT_RUN. See [design §14](../../architecture/platform/identity/subject-verification-tencent-esign-design.md#14-阿里云个人首次认证与次数限制).

## Enterprise verification (optional, #510)

The account page `/workbench/account/profile/verification` supports the first
enterprise authentication request through Tencent eSign's enterprise self-built
application. Only a current organization administrator can create an application
or read its result; the hosted link is returned only to its original applicant.
The applicant must have a verified `+86` phone in ZITADEL. Personal verification
uses the separate Aliyun option above. Repeat enterprise applications and
changing the applicant remain unavailable.
Authentication never grants platform permissions.

This feature is **disabled by default**. To prepare an authorized isolated trial:

1. Run the existing schema-init step with the `source_account_owner` role. It
   installs `subject_verification_applications` and `subject_verification_messages`
   in `source_accounts`; `init.sh` grants only SELECT/INSERT/UPDATE to the existing
   runtime role. Runtime startup does no DDL. Existing business data must not be
   deleted to enable this feature.
2. Create a private, absolute-path JSON file outside the checkout with string
   fields `Scope`, `SecretID`, `SecretKey`, `OperatorID`, `CallbackSigningKey`,
   `CallbackEncryptionKey`, `DataEncryptionKey`. `Scope` is an immutable bounded
   identifier for this Tencent account/application/environment. `OperatorID` is
   the configured Tencent operator, never the logged-in platform user. Signing
   key is at least 16 bytes; callback encryption key is Tencent's raw 32-byte AES
   key; data key is a separate random 32-byte key encoded in standard Base64.
   Use distinct keys, private file permissions (0600 on Linux; restricted ACL
   on Windows), and back up the data key with the database. Never commit or log
   the file. Changing scope or data key requires explicit operational review;
   this version does not rotate, recover or rebind existing applications.
3. For a directly launched API, set `TENCENT_ESIGN_VERIFICATION_CONFIG_FILE` to
   that file, then use the normal `go run ./cmd/current-application -config
   <private-runtime-manifest>` command. For Compose, set
   `TENCENT_ESIGN_VERIFICATION_CONFIG_HOST_FILE` and add `--enterprise-verification` to the full launcher's `check` or `start`. A separately authorized base-only trial keeps its original file list and adds `-f ../integrations/docker-compose.verification.yml` instead.
   No credentials belong in the UI or its environment.
4. Configure Tencent's encrypted, signed callback to the API's HTTPS endpoint
   `/api/v1/callbacks/tencent-esign/verification`. The current local Compose
   stack's UI proxy does not publish this API endpoint: the authorized trial
   must separately provide a reachable HTTPS callback ingress. Do not point it
   at Next.js `/api/account/verification`, which requires a browser session.
5. Log in as the current enterprise administrator, open the page above, enter
   the registered name and 18-character credit code, review consent, and submit.
   Continue in Tencent, then return and use **刷新认证状态**. Refresh only reads
   the platform's saved result; a browser return never marks authentication as
   successful. After completion, check the result after restarting the API.

State and message receipts are stored together in PostgreSQL. Links are encrypted
and removed on verification; raw callback bodies, full phone numbers, identity
documents, authorization letters and face images are not retained locally. The
minimal company and provider reference facts remain stored. Expired links are
hidden. A create timeout or lost response remains **申请结果待核实** and never
automatically creates another vendor request; an authentic late callback can
still complete the original request. This first version has no manual-success
override or resubmission/recovery button.

Development tests use synthetic callbacks and an isolated PostgreSQL container.
Real Tencent authorization, callback reachability, supplier sample validation
and user acceptance are **NOT_RUN**; these are trial/opening conditions, not
claims established by local tests. Keep the optional configuration unset until
the authorized trial is ready. Design and frozen boundary:
[subject-verification design §13](../../architecture/platform/identity/subject-verification-tencent-esign-design.md#13-本轮企业首次引导认证合同).

## PostgreSQL layout (new local projects)

The standard local stack has **one application PostgreSQL instance**
(`business-db`, private `127.0.0.1:5433`) and **one independent ZITADEL instance**
(`identity-db`, private `127.0.0.1:5432`). The application databases remain
separate databases, not schemas in one database. Creating the Product acquisition
and ImageAgent databases and roles does not initialize their workflows or enable
them in the application.

| Module / fact owner | Tables (all in `public`) | Logical database | Runtime role | Separate application pool / maximum connections | Instance |
| --- | --- | --- | --- | --- | --- |
| Source Account Registry; Account business profile | `source_account_resources`, `source_account_operations`; `account_business_profiles`, `account_business_profile_audit_events` | `source_accounts` | `source_account_runtime` | `sourceAccountDatabase` / 4 | `business-db:5433` |
| Current catalog owner; commercial orders; organization resources | `commercial_offers`, `commercial_quotes`, `commercial_orders`, `commercial_order_items`; `saas_organization_resource_buckets`, `saas_organization_resource_operations`, `saas_organization_resource_source_claims`, `saas_organization_resource_events`, `saas_organization_resource_reservations`, `saas_organization_resource_debts`, `saas_organization_resource_audit_logs` | same commercial database | `commercial_owner_runtime` (separate password) | `commercialOwnerDatabase` / 2 | `business-db:5433` |
| Referral registration/economics; canonical Money owner | `referral_codes`, `registration_intents`, `referral_relations`, `referral_receipts`, `registration_admission_buckets`, `referral_earning_claims`, `referral_earnings_ledger`, `referral_refund_operations`, `referral_chargeback_operations`, `referral_earnings_projection`, `referral_withdrawals`, `referral_withdrawal_operations`, `referral_earnings_audit_events`; `ledger_payment_settlements`, `ledger_refund_settlements`, `ledger_chargeback_settlements`, `ledger_payout_methods`, `ledger_payout_method_operations`, `ledger_organization_wallets`, `ledger_organization_wallet_entries`, `ledger_organization_wallet_reservations`, `ledger_organization_wallet_reserve_decisions`, `ledger_organization_topup_settlements`, `ledger_organization_wallet_reversals` | `referrals` | `referral_runtime` | `referrals.referralDatabase` / 4 | `business-db:5433` |
| Organization membership invitation/operation receipts and audit (identity remains ZITADEL-owned) | `organization_member_invitations`, `organization_member_operations`, `organization_member_audit_events` | `membership` | `organization_membership_runtime` | `membership.database` / 4 | `business-db:5433` |
| Acquisition; SRC publication and Product Catalog | `product_acquisition_operations`, `product_source_publications`, `product_source_publication_receipts`, `product_snapshot_versions`, `product_snapshot_heads` | `product_acquisition` | `source_acquisition_runtime` | `productAcquisitionDatabase` / 4 | `business-db:5433` |
| Organization ImageAgent; approved Product assets; AI invocation records | `image_agent_v2_runs`, `image_agent_v2_plans`, `image_agent_v2_slots`, `image_agent_v2_attempts`, `image_agent_v2_events`, `image_agent_v2_asset_catalog`, `image_agent_v2_asset_catalog_manifests`, `image_agent_v2_projection_snapshots`, `image_agent_v2_projection_commits`, `image_agent_v2_slot_external_effects`, `image_agent_v3_slot_external_effects`; `product_approved_assets`, `product_approval_receipts`, `product_approved_inventory_heads`, `product_approved_inventory_version_heads`; `ai_client_credentials`, `ai_invocations` | `image_agent` | `image_agent_runtime` (API), `image_agent_worker_runtime` (worker) | `imageAgent.database` / 4; worker `database` / 4 | `business-db:5433` |
| ZITADEL / official Login V2 | ZITADEL-managed identity schema | `zitadel` | existing ZITADEL provisioning configuration, unchanged | ZITADEL-managed pools, separate from application | `identity-db:5432` |

The table lists describe ownership, **not blanket table permissions**. The
commercial read role cannot write plans/entitlements or read owner-only money
and order tables; the ImageAgent API and worker keep their different exact
allowlists, and the old v2 slot-effect table is not granted to either current
role. Existing startup permission checks remain authoritative. Installed metadata
tables are `goose_source_account_registry_version` and
`goose_account_profile_version` in source_accounts. These are schema-owner-only.
The new commercial initializer does not install subscription, Token allocation
or Store quota tables. The ImageAgent row describes historical table ownership,
not a list of features enabled by this Compose project.

Pool sizes are bounded by each explicit runtime manifest. The server retains PostgreSQL's existing 100-connection limit. No shared pool,
cross-database transaction, FDW, or dblink is introduced. In particular, Money
remains in `referrals` and orders/resources in commercial: existing owner calls,
idempotency receipts and recovery retain their original transaction boundaries.

`business-db-init.sh` uses the official PostgreSQL empty-PGDATA initialization
hook to create the application databases and roles and revoke PUBLIC CONNECT/TEMP.
Both PostgreSQL instances explicitly use SCRAM on TCP, including loopback;
the shared network namespace must never turn `127.0.0.1` into passwordless trust.
Only this cluster bootstrap uses `business_cluster_admin`; its credential is
not mounted into schema installers, application or worker. Schema installers
connect as `source_account_owner`, `commercial_schema_owner`, `referral_owner`,
`membership_owner`, `acquisition_owner`, and `image_agent_owner`, respectively.
These logins have no superuser, CREATEDB, CREATEROLE, replication, BYPASSRLS or
role-membership privileges; each owns only its database. Runtime roles receive
CONNECT only to their own initialized database and retain existing table grants.
An incomplete cluster init never passes its health check; incomplete schema
initialization retains its existing fail-closed marker behavior.
Application database credential files remain mode 0600, owned by UID/GID 70
used by the pinned `postgres:17.2-alpine` image's initialization hook. The
root schema-install containers can read them, but serving containers receive
only their existing private runtime manifests. An unreadable or malformed
credential aborts initialization before a passwordless role can be created.

The OpenTofu initializer prepares packages and the first root provider install
before recording `.terraform-started`. If that preparation fails, restore
connectivity and rerun the same Compose command with the same project, options
and volumes. Once the started marker exists, an apply or output may already
have changed native identity facts: the existing refusal to retry still applies.
Do not remove markers to force a retry. Existing failed projects with a started
marker are not repaired by this change. See the
[preflight boundary](../../architecture/platform/runtime/compose-tofu-preflight.md).

Use a **new project name and empty volumes** for this layout. It is not an
upgrade/migration command for retained multi-instance projects. Their containers,
volumes and original checkout remain in place; operate them with that checkout.
The new bootstrap refuses their old state instead of rewriting connections.

The application databases persist in `${COMPOSE_PROJECT_NAME}-business-db`;
ZITADEL persists in `${COMPOSE_PROJECT_NAME}-identity-db`. Stop/restart commands
below retain both plus all project-specific credentials. The application
databases now share PostgreSQL restart, resource, WAL and physical backup/recovery
scope; logical database separation does not provide independent instance failure
domains. Keep the entire project volume set for local retention; no automatic
backup/migration platform or recovery of an old project's data is added.
See PostgreSQL's [database hierarchy](https://www.postgresql.org/docs/17/manage-ag-overview.html)
and [database privileges](https://www.postgresql.org/docs/17/ddl-priv.html).

On a new, isolated project with the schemas, roles and credentials required by
[the PostgreSQL permission check](../../../scripts/tests/account-compose-postgres-permissions.sh),
first load the [isolated fixture environment](#isolated-fixture-setup) from `deployments/docker/account-compose`. The check uses actual TCP connections and
rolled-back DDL to test wrong passwords, cross-database CONNECT, role escalation
and commercial owner separation:

```powershell
if ($fixtureKind -ne 'minimal') { throw 'Select the intended minimal fixture first' }
docker @fixtureCompose cp ../../../scripts/tests/account-compose-postgres-permissions.sh business-db:/tmp/permissions.sh
if ($LASTEXITCODE -ne 0) { throw 'Could not stage the permission check' }
docker @fixtureCompose exec -T business-db sh /tmp/permissions.sh
```

This checks database permissions, not external identity, payment or image generation.

## Local account endpoints

This is a fresh, isolated local instance for the confirmed “我的账户” scope.
It reuses the existing current-application, ZITADEL Login V2, Auth.js/BFF,
source-account, commercial, referral and membership modules. It does not reuse
any other Compose project's database or identity data.

The instance provides:

- `https://localhost:25444` — normal ListingKit login and account center.
- `https://localhost:25443` — ZITADEL issuer and official Login V2.
- `http://localhost:25425` — this instance's Mailpit inbox for controlled local email.

These are the example ports for the minimal fixture; its own saved env file pins the project and its three ports. Choose
values not used by either retained trial. The application and identity services
remain private to the Compose network except for those loopback endpoints.

## Isolated fixture setup

The following two procedures are developer fixtures, **not** the [daily business launcher](#daily-start). Use a fresh PowerShell session in `deployments/docker/account-compose` and the authorized local Docker context. Each fixture gets a unique project name and its own env file under the current user's local application data. This procedure never copies or writes the daily `.env`.

For a **new** fixture only, choose the kind and verify its three ports are free. For a restart, skip creation and use the exact saved path instead.

```powershell
# Run this once from deployments/docker/account-compose in PowerShell.
$fixtureKind = $null; $fixtureCompose = $null
$newKind = 'issue36'  # choose 'issue36' or 'minimal' before running
switch -CaseSensitive ($newKind) {
    'issue36' { $ports = @(24443, 24444, 24425) }
    'minimal' { $ports = @(25443, 25444, 25425) }
    default { throw 'Unknown fixture' }
}
# If a port is occupied, choose three distinct unused loopback ports for this fixture.
$internal = @(1025, 3000, 3001, 5432, 5433, 7233, 8025, 8080, 8085, 9000, 18080)
if (@($ports | Sort-Object -Unique).Count -ne 3 -or @($ports | Where-Object { $_ -lt 1024 -or $_ -gt 65535 }).Count -or @($ports[0..1] | Where-Object { $internal -contains $_ }).Count) { throw 'Invalid fixture ports' }
$used = @(Get-NetTCPConnection -State Listen -ErrorAction Stop | Select-Object -ExpandProperty LocalPort)
if (@($ports | Where-Object { $used -contains $_ }).Count) { throw 'Fixture port in use; nothing started' }
$project = "shuomi-$newKind-$([guid]::NewGuid().ToString('N'))"
$fixtureDir = Join-Path $env:LOCALAPPDATA "ListingKit/account-fixtures/$project"
$fixtureEnv = Join-Path $fixtureDir 'compose.env'
New-Item -ItemType Directory -Path $fixtureDir -ErrorAction Stop | Out-Null
$values = "COMPOSE_PROJECT_NAME=$project`nACCOUNT_IDENTITY_PORT=$($ports[0])`nACCOUNT_APPLICATION_PORT=$($ports[1])`nACCOUNT_MAIL_PORT=$($ports[2])`n"
New-Item -ItemType File -Path $fixtureEnv -Value $values -ErrorAction Stop | Out-Null
Write-Output "Keep this private fixture path for restart: $fixtureEnv"
```

For the first start **and every new shell**, select the saved file and its matching Compose files once, from the same checkout and Compose directory. The following command only validates configuration. Stop on errors. Do not use bare `docker compose` or the daily launcher for these projects.

```powershell
# In a new PowerShell session set $fixtureEnv to the exact saved path first.
$fixtureKind = $null; $fixtureCompose = $null
if (@(Get-ChildItem Env:ACCOUNT_*,Env:COMPOSE_* -ErrorAction SilentlyContinue).Count) { throw 'Use a clean shell without ACCOUNT_* or COMPOSE_* overrides' }
$record = Get-Item -LiteralPath $fixtureEnv -ErrorAction Stop
$project = $record.Directory.Name
$fixtureRoot = Join-Path $env:LOCALAPPDATA 'ListingKit/account-fixtures'
if ($record.Name -ne 'compose.env' -or $record.Directory.Parent.FullName -ne [IO.Path]::GetFullPath($fixtureRoot) -or $project -cnotmatch '^shuomi-(issue36|minimal)-[0-9a-f]{32}$') { throw 'Not an isolated account fixture file' }
$selectedKind = $project.Split('-')[1]
if (-not ([IO.File]::ReadAllLines($record.FullName) -ccontains "COMPOSE_PROJECT_NAME=$project")) { throw 'Project and fixture file do not match' }
$selection = @('compose', '-p', $project, '--env-file', $record.FullName, '-f', 'docker-compose.yml')
if ($selectedKind -eq 'issue36') { $selection += @('-f', '../../../tools/dev/account-trials/docker-compose.issue36-trial.yml') }
docker @selection config --quiet
if ($LASTEXITCODE -ne 0) { throw 'Fixture configuration did not validate' }
$fixtureKind = $selectedKind; $fixtureCompose = $selection
```

## Issue #36 retained local trial

Use this opt-in path only for a **new, empty, isolated loopback project**. It
starts the normal local ZITADEL/Auth.js application with synthetic Product
Review and completed Listing records. Do not add the overlay to an existing
account-compose project. Complete the [isolated fixture setup](#isolated-fixture-setup) with `issue36`. Its saved configuration selects **both** Compose files. Only the trial overlay builds the
`issue36-trial-init` target for `schema-init`; the normal target neither
compiles nor contains the #36 initializer, seed script, or listing SQL.
An existing isolated project must keep its original overlay. When moving an
already retained trial to this layout, rebuild its dedicated image once with
`--build`; later restarts can keep using `--no-build`. No trial volume or sample
needs to be recreated.

```powershell
if ($fixtureKind -ne 'issue36') { throw 'Select the Issue #36 fixture first' }
docker @fixtureCompose up -d --build --wait
```

Keep that private fixture env file, project name, checkout and both Compose files for every
restart. Extract credentials and synthetic sample IDs into a private local
handoff directory without printing their contents:

```powershell
if ($fixtureKind -ne 'issue36') { throw 'Select the Issue #36 fixture first' }
$handoff = Join-Path $env:LOCALAPPDATA "ListingKit\issue36-trial\$project\handoff"
New-Item -ItemType Directory -Force -Path $handoff | Out-Null
docker run --rm -v "${project}-trusted-ca:/source:ro" -v "${handoff}:/out" alpine:3.22 sh -c 'cp /source/root-ca.pem /out/root-ca.pem'
docker run --rm --mount "type=volume,src=${project}-tofu-inputs,dst=/source,readonly" --mount "type=bind,src=$handoff,dst=/out" alpine:3.22 sh -ec 'cp /source/operator-password /out/operator-password.txt; cp /source/viewer-password /out/viewer-password.txt; cp /source/insufficient-password /out/insufficient-password.txt'
docker run --rm --mount "type=volume,src=${project}-runtime-secrets,dst=/source,readonly" --mount "type=bind,src=$handoff,dst=/out" alpine:3.22 sh -ec 'cp /source/issue36-sample.json /out/issue36-sample.json'
icacls $handoff /inheritance:r /grant:r "$($env:USERNAME):(OI)(CI)(F)" "SYSTEM:(OI)(CI)(F)" "Administrators:(OI)(CI)(F)" | Out-Null
Write-Output "Private handoff directory: $handoff"
```

Open `https://localhost:<applicationPort>` and sign in as
`local-bootstrap-operator@localhost` with `operator-password.txt`. In the
current enterprise, use `/workbench/ai/tasks/pending/other` for the seeded
Review proposal: decide or edit it, then invoke Apply separately. Use
`/workbench/ai/tasks/completed/history` for the seeded local Listing record,
historical Store ID, local action and diagnostic. `issue36-sample.json` contains
the synthetic IDs. `publish` describes a local preparation action, not a
platform publish. The viewer and insufficient-role password files are for
permission checks. Trusting `root-ca.pem` for the current Windows user is a
user decision; do not bypass browser certificate warnings.

Retain the project and named volumes by stopping and restarting with the same
overlay. The base-only commands in **Operate and retain** below are for the
ordinary account-center instance and must not be used for an Issue #36 trial:

```powershell
if ($fixtureKind -ne 'issue36') { throw 'Select the Issue #36 fixture first' }
docker @fixtureCompose stop
docker @fixtureCompose up -d --no-build --wait
docker @fixtureCompose ps
```

Do not run `down -v`: it deletes the retained identity and business data.
This isolated path does not connect real providers or platform publication.

## Minimal account-only fixture

This section is only for a newly authorized, isolated test of the minimal account installation. For the ordinary business environment, use [Daily start](#daily-start) instead. Do not overwrite another project's `.env`.

Complete the [isolated fixture setup](#isolated-fixture-setup) with `minimal`. It uses a different project and file from the daily installation and the #36 trial. The bootstrap
container keeps the operator/viewer/insufficient-role passwords and public CA
in project-named volumes; the extraction commands below create the private
handoff files for that exact project without printing any value:

```powershell
if ($fixtureKind -ne 'minimal') { throw 'Select the minimal fixture first' }
docker @fixtureCompose up --build --wait
if ($LASTEXITCODE -ne 0) { throw 'Minimal fixture did not start' }
docker @fixtureCompose --profile acceptance run --rm acceptance-fixture
if ($LASTEXITCODE -ne 0) { throw 'Minimal fixture acceptance did not finish' }
$handoff = Join-Path $env:LOCALAPPDATA "ListingKit\account-center\$project"
New-Item -ItemType Directory -Force -Path $handoff | Out-Null
docker run --rm -v "${project}-trusted-ca:/source:ro" -v "${handoff}:/out" alpine:3.22 sh -c 'cp /source/root-ca.pem /out/root-ca.pem'
docker run --rm --mount "type=volume,src=${project}-tofu-inputs,dst=/source,readonly" --mount "type=volume,src=${project}-acceptance-state,dst=/state,readonly" --mount "type=bind,src=$handoff,dst=/out" alpine:3.22 sh -ec 'cp /source/operator-password /out/operator-password.txt; cp /source/viewer-password /out/viewer-password.txt; cp /source/insufficient-password /out/insufficient-password.txt; cp /state/manifest.json /out/manifest.json'
icacls $handoff /inheritance:r /grant:r "$($env:USERNAME):(OI)(CI)(F)" "SYSTEM:(OI)(CI)(F)" "Administrators:(OI)(CI)(F)" | Out-Null
Write-Output "Private handoff directory: $handoff"
```

If a retained trial already uses one of the example ports, select another
three-port set before creating a new fixture file. Never repurpose another project’s saved port settings. Do not remove or reuse an
existing project's volumes.

For a newly created instance, the private handoff files are at
`%LOCALAPPDATA%\ListingKit\account-center\<project-name>\`:
`operator-password.txt`, `viewer-password.txt`, and
`insufficient-password.txt` are the three local login passwords;
`manifest.json` contains only sanitized fixture IDs, organization names, role
keys, and URLs; `root-ca.pem` is the public CA. Existing instances created
before this fixture was added do not contain these files; create a new
isolated project instead of reusing their volumes. Do not put credentials in
the repository, `.env`, terminal history, issue, PR or logs. Henry must decide
whether to trust this CA for the current Windows user; the application never
disables TLS verification.

Sign in at the application URL as `local-bootstrap-operator@localhost`,
`local-acceptance-viewer@localhost`, or
`local-acceptance-insufficient@localhost` using the matching private password
file. The first user receives `listingkit_admin` in Organization A and
the custom **查看成员** role in Organization B; the other two receive **查看成员**
and **未开放业务** (no enabled modules) in Organization A. The fixture obtains native
organization IDs before deriving their exact role keys; it does not substitute
fixed viewer/operator roles. Use
only local addresses such as
`member@example.test` for invitations. New referral registrations use the
official Login V2 verification email delivered to this instance's Mailpit;
the Mailpit UI is not a substitute for the normal login or verification flow.

## Operate and retain

These commands apply only to the minimal account-only setup above. Use the same launcher options for a full installation; an older instance retains its own original release and files.

```powershell
if ($fixtureKind -ne 'minimal') { throw 'Select the minimal fixture first' }
docker @fixtureCompose stop
docker @fixtureCompose up --no-build --wait
docker @fixtureCompose ps
docker @fixtureCompose logs --tail=100 current-application listingkit-ui
```

Stopping is separate from destruction. Keep the project, named volumes and
controlled mailbox after handoff. No shared or production IAM, database or
funding service is used. Destruction is intentionally not part of delivery.

The account profile, membership and referral schemas are initialized once by
`schema-init` with dedicated runtime roles. `current-application` then verifies
the existing source-account boundary, provider credentials and independent
database pools before serving; a
misconfigured module fails startup instead of appearing as an unavailable page.

### Account facts and email invitations

Fresh initialization also creates user region preferences in the AccountProfile
database and formal invitation receipts in the membership database. The current
runtime roles receive only SELECT/INSERT/UPDATE on those tables. Account dates
come from the signed-in user's ZITADEL self profile; member counts come from
provider totals, and an absent login record is shown separately from a read error.

`membership.invitationMail` in the private current-application manifest configures
automatic SMTP notification. Fresh local initialization sets the loopback Mailpit
transport (127.0.0.1:1025), `invitations@localhost` sender and this Compose project's
HTTPS application origin. In the members page, create an email invitation, open
its message in this project's Mailpit inbox, then sign in through the official
login page with the matching verified email and explicitly accept or decline.
Creation and email delivery do not create an identity or grant enterprise access.

External SMTP requires `host`, `port`, `from`, and a fixed HTTPS `publicOrigin`;
`username` and `password` must be configured together if authentication is used.
External connections require TLS. `localPlaintext: true` is restricted to
explicit loopback development SMTP without credentials. Keep this configuration
in the private manifest; do not commit or print credentials. Missing SMTP disables
new email invitations with a visible configuration message. Phone/SMS invitations
are not opened in this batch.

The notification status means the SMTP server acknowledged the message, not that
it reached an inbox. An administrator can resend the same pending, unexpired
invitation link. A lost authorization result stays pending verification and can
only be queried; it is never sent to the identity provider again. These changes
do not update or migrate a retained instance automatically; a candidate runtime
update requires its own authorization.

The separate membership directory PAT has the read-only ZITADEL instance role
`IAM_OWNER_VIEWER`: the directory contains role assignments from multiple
organizations, which an organization-scoped viewer cannot read. The application
still authorizes each signed-in caller against the live grant for the selected
organization and filters the provider query to that organization.
Schema initialization also places this existing read-only PAT in the private
current-application identity manifest as `tenantDirectoryToken`, including on
retained-state starts, so subscription purchase recovery can check the exact
actor grant before admitting each new effect.

The one-shot `acceptance-fixture` service is part of this isolated Compose
project only. Run it explicitly with the `acceptance` profile after the normal
stack is healthy. It uses the existing ZITADEL provisioning owner to
create/read back Organization A/B and the three user authorizations. It also
grants the existing `local-membership-write` service account exactly
`ORG_USER_MANAGER` in **Organization A only**, then reads that role back before
writing the sanitized manifest to the project-owned `acceptance-state` volume.
The service account ID comes from the private OpenTofu output
`membership-write-user-id`; its active machine identity and home organization
must match. An unexpected identity or existing role fails closed without
overwriting it. Repeated fixture runs read the existing exact role rather than
adding privileges. Organization B and instance-level write privileges are not
granted. User-facing membership authorization still checks the signed-in actor's
current organization and manage permission.

This setup is for fresh isolated projects. A retained project without the new
private output fails explicitly; it is not automatically migrated or destroyed.
Keep its data and obtain a separate configuration decision before changing it.
It does not add a production route or insert business facts into PostgreSQL.

## Referral completion evidence for a separately authorized acceptance

Issue #475's original completion remains `UNKNOWN / NOT_CLASSIFIED`: its
Auth.js subject and HTTP status/error were not retained. The candidate user ID
from the official verification URL, a `CREATED` Intent and no receipt do not
bind that candidate to the original POST. Do not replay it or start dependent
payment/refund/withdrawal checks to fill this gap. This section grants no new
runtime or identity operations.

For a **future, separately authorized** attempt, reuse the passive observer in
`web/listingkit-ui/scripts/referral-completion-evidence.mjs` on the existing
Playwright page, before the operator's approved action. It sends no requests,
does not log in, and does not retry completion. Do not start another runner or
enable HAR, tracing, raw headers, session dumps or provider payload logging.

```javascript
// From the existing UI acceptance script/session. Use a new private file.
const { captureReferralCompletion } = await import("./scripts/referral-completion-evidence.mjs");
const finishEvidence = await captureReferralCompletion(page, {
  origin: "https://localhost:<authorized-application-port>",
  file: "<absolute-private-output-directory>/completion.jsonl",
});
// Existing authorized browser steps run here; this helper performs none.
// In the existing session's finally block, before closing the browser:
await finishEvidence();
```

The existing `account-browser-verification.mjs` installs the same observer for
its account pages and lists the files in `report.json`. Its default scenarios
do not click complete; each file has an `attemptCount` and independent
`NOT_RUN` / `OBSERVED` / `CAPTURE_FAILED` status. The report's overall `PASS`
still refers only to the account checks. `OBSERVED` means a request was captured,
not that completion passed; empty files mean no completion observed, **NOT_RUN**.
The script finishes capture before closing each context.
Use a fresh output directory; existing evidence files are never overwritten.
Keep the output under the private handoff directory and its Windows ACL above.
Retain the existing report's source/runtime SHA and exact origin with the file;
a control fixture is not real Auth.js/provider acceptance.

Each matching POST gets a flushed `REQUEST` row before its result and a row
with the same attempt number when the response/failure is observed. Only the
exact loopback origin/path is observed; query-bearing URLs are ignored. Output
contains HTTP status, allowlisted error code, opaque expected/authenticated
subject and Intent when available, nullable verification/receipt facts and
their source. It excludes bodies, email, cookies, credentials and proof.

- `expectedSubject` is only the public `X-Expected-User-ID` assertion.
  `authenticatedSubject` is populated **by contract inference** only when a
  recognized owner reply proves the BFF passed its Auth.js equality check;
  its source is `BFF_VALIDATED_EXPECTATION`, not a directly read session.
  BFF rejection, timeout, malformed response or missing assertion cannot
  establish that binding.
- `referral_verification_pending` / 409 gives `verifiedReadback=false` with
  source `OWNER_PENDING_CONTRACT`. A valid completion receipt gives
  `receiptPresent=true` and its opaque Intent. Receipt replay does **not**
  imply a fresh provider read or `verifiedReadback=true`.
- All other unobserved verification/receipt/Intent fields stay `null` /
  `NOT_OBSERVED`, never false or a candidate ID. An UNKNOWN response, failed
  transport or missing response is not safe failure and never authorizes a
  retry. This helper does not classify missing/conflict/expired errors.

If independent provider verified/match booleans or receipt absence are still
required, obtain them only through the already authorized current owner /
repository diagnostic boundary for that exact bound subject. Record source
and observation time separately; do not dump SQL, decrypt payloads, invoke
Complete/Resume as a read, or add a production debug route. Missing evidence
remains a limitation. This future capture cannot reconstruct the old POST.

## Scope limits

Provider-owned identity fields remain read-only; the account-center-owned
business profile is persisted through the account profile API.
Resource balances without an authoritative source remain unavailable. Audit
history covers committed source-account receipts and member Token allocation
changes. Referral earnings and withdrawals use the immutable ledger projection
and manual-review state machine; commission entries are created only from
trusted settled-payment inputs from the commercial/payment owner. Product
acquisition remains in its retained existing instance; this account-center
instance does not make source-account login or acquisition a prerequisite.
