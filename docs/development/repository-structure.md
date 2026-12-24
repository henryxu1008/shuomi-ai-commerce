# Repository Structure

本页按当前源码组织开发入口。领域规则见[系统边界](../architecture/project-boundaries.md)和[架构索引](../architecture/README.md)；产品位置见[UI / IA Authority](../product/final-ui-ia-authority.md)。

<a id="current-entrypoint-map"></a>

## 当前入口与职责

| 路径 | 职责 |
| --- | --- |
| `cmd/current-application` | 当前后端应用命令 |
| `cmd/listingkit-setup` | 宿主显式启动的本机安装与模块管理；[构建和使用](../operations/runbooks/local-installation-management.md)，不注入业务服务 |
| `internal/config` | 进程级启动配置合同、YAML/环境加载、默认值和启动前验证；实际模块装配在 `internal/app`，各领域自有配置、业务规则及提供商合同仍归原 owner |
| `internal/app` | composition root、配置装配、HTTP、worker 与运行注入 |
| `internal/product` | sourcing / catalog / asset / review / proposal，来源与商品事实 |
| `internal/listing` | materials / completiondraft / preparation / record / submission |
| `internal/marketplace` | 平台合同、确定性校验、平台接入与提交边界 |
| `internal/storecenter` | 当前企业店铺与可见性 owner |
| `internal/storecenter/racetest` | 店铺持久化、并发回执和企业隔离专用测试入口，保持与其他店铺测试的执行范围隔离；无生产实现 |
| `internal/authruntime`、`internal/authz`、`internal/workbenchcontext` | 官方身份适配、当前授权和企业上下文 |
| `internal/authidentity/aiidentity` | AI 执行关联上下文（组织、用户、任务、运行及追踪标识），中立值载体，不认证、不授权；实际身份与组织权限仍由原 owner 核验 |
| `internal/commercial`、`internal/ledger` | 商业订单、Money / Resource 事实与结算 |
| `internal/aicapability`、`internal/commercetool`、`internal/imageagent` | 能力、工具和图片执行合同 |
| `internal/imageagent/artifactretry` | 图片任务恢复包持久化的有限重试和退避；不得用来重发模型调用、发布或其他外部操作 |
| `internal/imagecontract` | 不依赖提供商的图片生成、编辑、响应与图片用量合同；不持有模型路由、工作流或 SDK |
| `internal/integration` | Provider SDK、Marketplace Client、存储和浏览器等外部适配 |
| `internal/runtimeinfra` | 后端运行基础设施：database、logging、privatefile、Temporal 客户端；不是电商平台或平台管理 |
| `internal/modulecontract` | 启动期模块注册合同：按进程配置启用模块、收集 HTTP 路由；实际应用装配仍在 `internal/app`，不负责 Tool Runtime 或 ADK 执行 |
| `web/listingkit-ui` | Console / BFF，入口见其 README |
| `extensions/product-capture` | 浏览器采集插件，入口见其 README |
| [`deployments/docker`](../../deployments/docker/README.md) | Docker 启动、保留实例与可选环境的入口索引 |
| [`scripts/`](../../scripts/README.md) | 常用开发命令、构建与需授权的专项运维；开发工具和验收脚本另按职责放入 `tools/`、`tests/` |
| `tests`、`.golangci.yml` | 当前包依赖、权限与源码结构检查 |

Framework、Transport、Workflow、Persistence、Provider SDK、Marketplace Client 不能反向进入中立 domain implementation packages。`internal/commercetool` 只持有工具合同、注册、准入和窄端口，受 `depguard: commercetool_boundaries` 约束；正式业务仍由领域 owner 执行。

## Chat 经营任务：一个入口、一个执行器

- 新的商品、调研、刊登能力放在原业务包，让工具通过既有 `commercetool` 注册；业务包持有事实、权限及重读校验。仅新增工具定义不会把它授权给经营助手。
- `internal/agent` 是通用执行合同，不引入新业务包。原商品提案回放仍用根包既有的 `product/review/proposal`；这个例外不延伸到子包。新业务输入优先用 Tool/Skill 参数，不给通用 `Binding` 增字段。确需一种新的持久化执行主体时，在评审说明原因并提供旧记录回放测试。
- `internal/aiworkbench` 管原会话、消息和任务。`internal/app/httpapi` 从原消息入口注入权限、用途、数据披露及账本依赖；`internal/app/commercegoal` 选择获准工具并启动既有 Eino ADK。适配器在 `internal/integration`，不在 HTTP 另起同用途 Runner。刷新只按原消息、身份和业务权限回读，不重新执行。
- 例：新增一个只读调研工具，先在 `internal/product/research` 定义和验证，再由应用层明确加入合格工具菜单。通常不需要新建 Agent、HTTP 端点或第二份 Registry。原 HTTP 装配的少量旧执行入口可减少，不给新业务照搬。
- 普通 Chat 的 message-only 任务不能直接接入 `product/catalog/tools/canonicalinspect`：后者按已核定的商品键及精确目录版本读快照，原商品应用还核验来源、归属和发布版本。复用 ADK 不等于扩大权限；接入新领域仍须先由业主验证从已授权的原消息或前序观察解析出的真实对象，并补回读校验，不在 `Binding` 增商品字段。
- 前端 `web/listingkit-ui/src/components/workbench/ai-workbench/chat-commerce-goal.tsx` 只显示已核定任务上限、选择和原消息用量；`chat-page.tsx` 继续持有权限、新鲜度、确认和发送，不新增请求入口或计费解释。
- 本地运行 `go test ./tests -run TestCommerceGoal` 和 `go test ./internal/app/commercegoal ./internal/product/research/goalread`。CI 沿用现有架构测试和 depguard，检查依赖方向及是否重复装配，不限制目录或文件个数。

## 命令与配置

- 当前应用启动从[根 README](../../README.md)及 [Account Compose](../operations/docker/account-compose.md)选择已说明的模块组合。
- 本机 1688 批量导入：`cmd/1688-batch-import`，本地队列在 `internal/batchcapture`；服务器采集为 `cmd/1688-public-browser-collector`。使用条件见[批量采集合同](../architecture/domains/sourcing/1688-batch-import.md)。
- 图片异步执行：`cmd/image-agent-temporal-worker`，运行与恢复见[图片操作说明](../operations/product-image-agent.md)。
- `cmd/*-schema-init`、`commercial-owner-schema-migrate`、`product-acquisition-init`、`supply-asset-init` 等是显式安装命令。只在对应合同和目标环境授权内使用，serving runtime 不执行 DDL。
- 试用数据、凭据 provision 和 runtime prepare 命令遵守其对应操作合同；命令存在不表示可向保留实例执行。
- 私有配置使用当前显式 JSON manifest 与 secret file 路径，具体值不提交仓库；见[凭据管理](guides/secret-management.md)。
- 镜像构建使用[显式 Git 版本入口](../operations/application-image-build.md)，构建和部署分别授权。

## 工作树与本地产物

正式源码放在当前责任目录。选脚本先看[脚本入口](../../scripts/README.md)；验收工具随用例放，开发检查随工具放。`.local/`、`.tmp/` 和 `tmp/` 用于已忽略的本地产物，不作为领域实现或新文档归档；依赖报告入口见[开发说明](README.md#dependency-and-package-checks)。

新增文件先判断所属 owner。跨域通过窄 Service / Query port 和应用显式注入，不因测试、旧包名或工程标识建立第二套业务入口。

## Canonical inspection

`product.canonical.inspect` reads an authorized exact ProductSnapshot and the current `internal/listing/record` contract. It does not own a Task lifecycle, update Catalog facts or grant publication permission. The original permission and canonical-inspection import guards continue to apply.

## 维护中的命令索引

- `cmd/`
  - 产品运行入口为：
    - `1688-public-browser-collector`
    - `current-application`
    - `image-agent-temporal-worker`
  - 运维入口为：
    - `1688-batch-import`
    - `account-acceptance-fixture`
    - `account-audit-ledger-schema-init`
    - `agent-configuration-schema-init`
    - `agent-customization-schema-init`
    - `ai-workbench-schema-init`
    - `ai-workbench-retained-prepare`
    - `browser-kernel-schema-init`
    - `commercial-owner-schema-migrate`
    - `ecoservices-schema-init`
    - `image-agent-schema-init`
    - `issue36-local-trial-init`
    - `knowledge-schema-init`
    - `local-ai-trial-grant`
    - `listingkit-setup`
    - `model-invocation-recovery`
    - `notification-center-schema-init`
    - `organization-membership-schema-init`
    - `product-acquisition-init`
    - `product-agent-credential-provision`
    - `product-agent-runtime-prepare`
    - `market-research-schema-init`
    - `project-center-schema-init`
    - `referral-schema-init`
    - `report-center-schema-init`
    - `source-account-registry-schema-init`
    - `store-center-schema-init`
    - `supply-asset-init`
