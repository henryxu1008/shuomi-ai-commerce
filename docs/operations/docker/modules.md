# Unified native local program (#619)

This profile combines the completed native capabilities in one normal application,
using their existing installers, contracts and independent restricted pools.
It is for an authorized **new, empty local project**. Retained instances and all
their named volumes remain untouched. It does not migrate data or install during
serving. Keep the original options, project, environment and pinned release on every restart.

## Build and start

Host prerequisites for the daily entry: Docker Compose with `config --no-env-resolution`, a POSIX shell (Git Bash on Windows), and Node.js 18+ for the offline image check. No npm packages are needed by the launcher. See [image selection](storage-capacity.md) for the per-role release map.

In `deployments/docker/account-compose`, use [`.env.example`](../../../deployments/docker/account-compose/.env.example) as the starting point for the new project's private `.env` (never overwrite an existing one). Set `COMPOSE_PROJECT_NAME`, three unused loopback ports (`ACCOUNT_IDENTITY_PORT`, `ACCOUNT_APPLICATION_PORT`, `ACCOUNT_MAIL_PORT`), and `ACCOUNT_TOOL_RELEASE_DIRECTORY` (the absolute path to this installation's capture plugin release). Do not put credentials in `.env`.
`ACCOUNT_COMMERCIAL_DATABASE` defaults to `commercial`; custom names must use
at most 63 lowercase letters, digits or underscores and begin with a letter.
The existing owner names and the native names `notification_center`,
`agent_customization`, `ai_projects`, `reports` and `tool_market` are reserved.
Bootstrap and PostgreSQL initialization share this check; invalid names are
rejected before credentials or business database facts are provisioned.
From the repository root, build the existing capture plugin against this program's exact HTTPS origin:

```powershell
./scripts/build-tool-market-plugin.ps1 -CaptureAppUrl 'https://localhost:YOUR_APP_PORT/capture/1688' -OutputDirectory 'ABSOLUTE_PRIVATE_RELEASE_DIRECTORY'
```

Use the usual Node dependencies documented by the extension. This is the existing
non-fixture plugin builder; the record includes its exact receiver and SHA. An
old instance's package is not reused under a different receiver origin.

Prepare the selected-Git images and the private `docker-compose.images.yml` first, following the [capacity guide](storage-capacity.md). Then, from the repository root, start the new full business environment (including non-payment Ecoservices and enterprise storage capacity):

```sh
cd deployments/docker/account-compose
sh ./compose-modules.sh start
```

The [capacity deployment guide](storage-capacity.md) explains automatic trusted
identity/policy installation and final manifest selection, including optional
Chat, acquisition plans and Store preparation. Use the same options to stop and
restart. Public trials append `--public` as in [public-trial.md](public-trial.md).

Use `sh ./compose-modules.sh check` to validate the complete configuration without starting anything.
An explicitly authorized developer may verify the separate fixture using
`sh ./compose-modules.sh -- -f docker-compose.images.yml --profile acceptance run --rm acceptance-fixture` in the isolated project.
An old partial installation remains pinned to its original source and files; never run the new full entry as its upgrade.

The [account guide](account-compose.md) covers normal local TLS and private login handoff. No certificate
validation bypass, paid provider call or real business data is part of startup.
Local IAM identities/roles are separate from business acceptance.

## Optional integrations

A normal `start` does not attach the integrations below, even if matching variables are present in the private `.env`. For an authorized **full installation**, add only the options it needs before `check`, then use the same options with `start`, `status` and `stop`. For example: `sh ./compose-modules.sh --sms-volume --personal-verification check`.

| Option | What it attaches |
| --- | --- |
| `--sms-file` **or** `--sms-volume` | One private file or the project's prepared external volume, read-only to the SMS adapter. Choose one. [SMS preparation](sms.md) |
| `--personal-verification` / `--enterprise-verification` | The corresponding approved [Aliyun or Tencent credentials](account-compose.md) to the backend only. The two opt-ins are independent and may coexist. |
| `--chatwoot` | Joins the existing [support network](../../../deployments/docker/chatwoot/README.md) and mounts the BFF token. Does not start Chatwoot. |
| `--local-tls-crl` | Mounts only the approved public CRL directory into the UI. Follow the separate [router/trust instructions](local-tls.md); no CA key is mounted. |
| `--public` | Uses the explicitly prepared [public origins and ingress](public-trial.md). Does not expose Mailpit or start a host proxy. |

These options change the existing application, UI, or shared network; a Compose profile can select services but cannot toggle a mount on an already selected service. This is why these independent permissions remain separate from the native Chat/acquisition/Store service profiles. A successful offline `check` does not call or activate a provider. Do not apply a fresh full installation to a retained or base-only project.

## Installation order and boundaries

1. Existing base identity, membership, Commercial/Money/Resource and Store owners.
2. Existing `product-acquisition-init` once, with Collections, Supply Market and
   Data Services flags: one empty physical Product database and existing shared
   publication transaction. No second initializer retries that Product install.
   Source and Data Services keep separate bounded roles and pools; Data Services
   does not gain Supply Market/Store/Source execution privileges.
3. `native-modules-init` invokes current Notification, Agent Configuration,
   Customization, Project, Report and Cockpit installers, and the current Tool
   schema under its owner. Each dedicated database/pool remains separate.
   This installer requires a new module state; an interrupted installation is
   retained for inspection and refuses automatic replay. A completed restart
   preserves facts/configuration and does not grant or install again.
4. Private Knowledge/Tika and qualification object storage, the matched Chromium
   driver, the original Data Services Temporal worker, and the exact-origin tool
   package. Only installer containers mount administrative/schema credentials;
   serving receives its current private manifest and bounded runtime roles.
   Qualification object storage mounts only its dedicated root-password volume,
   never the SQL/module installation state containing other owner credentials.
5. Native descriptors/current IAM and truthful UI capability flags. The admitted
   optional local suspension policy in Data Services is unchanged; exact original
   grants, active users, native permissions and deadlines remain mandatory.

The bootstrap records the chosen profile and refuses to add it to a retained
base/Data-only installation or to restart its state without the original overlays.
No new domain schema, IAM, state machine, retry owner or recovery platform is added.

## Entries and missing configuration

After normal login and enterprise selection, this combination provides:

| Completed capability | Entry |
| --- | --- |
| Cockpit goals, store matrix, manual financial facts, alerts/advice | `/workbench/overview/goals`, `/workbench/overview/stores`, `/workbench/overview/alerts`, `/workbench/overview/advice` |
| Cockpit entry | `/workbench` opens the first existing Cockpit page granted to the current user when its native capability is mounted; absence of read permissions is shown separately |
| Accounts, members, roles, resources, audit and store management | `/workbench/account`, `/workbench/stores` |
| Knowledge overview and current-enterprise documents | `/workbench/ai/knowledge` shows the Figma two-entry overview; `/workbench/ai/knowledge/mine` uses the existing enterprise Knowledge owner |
| Official Knowledge entry | `/workbench/ai/knowledge/official` explicitly shows that official content is not yet available; no sample catalog or counts are presented |
| Personal projects and reports | `/workbench/ai/projects`, `/workbench/ai/reports` |
| AI Workbench entry | `/workbench/ai` opens the first connected AI child; this profile opens Project Center while Chat and business-task execution remain unconfigured |
| 1688 acquisition and Product Collection | `/workbench/supply/acquisition`, `/workbench/data/mine` |
| Supply Market | `/workbench/supply/official`, `/workbench/supply/selected`, `/workbench/supply/catalogs` |
| Supply entry | `/workbench/supply` opens the first mounted child in the current navigation: acquisition, market, then Supply Chain |
| Official/my/custom tools and capture plugin package | `/workbench/tools/official`, `/workbench/tools/mine`, `/workbench/tools/custom` |
| Tool Market entry | `/workbench/tools` opens Official Tools when the current Tool Market module is mounted; unconfigured installations keep the unavailable page |
| Agent configuration/templates and custom requests | `/workbench/agents/mine`, `/workbench/agents/custom` |
| Agent and Store entries | `/workbench/agents` opens the existing Agent catalog; `/workbench/store-center` opens My Stores |
| Notifications | `/workbench/notifications` |
| Data Market and API Management | `/workbench/data/market`, `/workbench/data/api` |
| Data entry | `/workbench/data` opens Data Market when mounted, otherwise My Data when Collections is mounted |

API/private/platform permissions still apply. Configuration and empty lists are
real owner reads; the installer creates no sample requests, products, orders,
profits, successful jobs or balances.

The aggregate GMV/trend/AI dashboard is still unimplemented. The `/workbench`
entry opens an existing authorized Cockpit child when mounted; an unmounted
installation retains the honest unavailable overview. No aggregate facts are added.
Report reads are mounted, but saving a title report still requires the current
Product Review source below. Project/report linking and automated AI advice are
not completed capabilities and are not introduced by this composition.

The user selected on 2026-10-10: finish the unified program first and list every
missing configuration. These completed code paths remain unavailable here:

| Capability | Required current configuration |
| --- | --- |
| Ecoservices/online payments and third-party settlement | Qualified WeChat platform merchant profile/keys, fixed HTTPS notify ingress, platform-fee product and private immutable storage |
| Enterprise wallet online top-up | Qualified Alipay Page Pay or WeChat APIv3 Native merchant keys/certificates and fixed HTTPS notification ingress; separate from Ecoservices merchant admission |
| Real SMS delivery | Applicable Tencent Cloud SMS application, approved sign/template, provider credentials and the existing ZITADEL SMS callback configuration in `sms.md` |
| AI Chat/title execution | Admitted organization model credentials, title and separate planning policies, explicit prices/budgets, Review/Asset and permitted organization scope |
| Complete image Agent | Admitted model/organization credentials, confirmed point price/limits, canonical Asset/storage, same current Product review owner and worker configuration |
| Store product/order/logistics sync | Actual official Store application and authorized channel configuration |
| Supply-chain publication | Official Store application plus current Asset/Temporal configuration and permissions |
| POD execution | Qualified SDS merchant credential, OSS hosts and current canonical Asset/Temporal configuration |
| Private platform-draft inspection | Authoritative current draft facts; the separate isolated offline trial cannot replace them in this combination |
| Saving a new title review report | Same-instance current Product Review reader; existing saved report reads do not require enabling model execution |

No fake merchant, invented price, old-organization credential, legacy trial or
always-allow policy is used to open these paths. Amazon/1688/model/payment/store
requests, credentials created via UI, business mutation and user acceptance need
their actual applicable authorization/evidence and are not proved by startup.

## Retain and restart

For the authorized model-free Chat stage (#619), select `--chat` before the daily
command and set the private `CHAT_ALLOWED_ORGANIZATION_IDS` JSON list. Keep that
selection on stop/start too. It installs only the existing
Conversation schema and bounded role, admits real create/rename/favorite/archive
operations, and keeps model/task execution closed. See
[`ai-workbench-chat-trial.md`](../runbooks/ai-workbench-chat-trial.md).
Preserve the two Chat state/runtime volumes alongside every original volume.

For the new capacity-enabled installation described above, use the same fixed
entrypoint and **exact original options**. For example, when Chat was selected:

```sh
sh ./compose-modules.sh --chat stop
sh ./compose-modules.sh --chat start
```

Keep `--public`, `--acquisition-plans` or `--store-observations` if originally
selected; omit `--chat` only when it was not selected. For an older installation
created without capacity, retain its original Compose command/files instead;
do not add the new entrypoint to a retained project as an upgrade.

Keep project/env/source/images/plugin origin and all overlays consistent. Stop
retains all database, identity, object, private manifest and Temporal volumes.
Do not use `down -v` or reinitialize a retained database. Record actual normal
login/read-only entry checks, restart, exact candidate CI/review and unrun
business/provider acceptance separately in #619 / the primary PR.
