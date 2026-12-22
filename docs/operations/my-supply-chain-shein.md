# 商品刊登 / SHEIN 美国站操作与启动

当前四步与继续合同见[供应链四步依据](../architecture/domains/listing/supply-four-step-continuation.md)及[PR #1080](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1080)。从一级导航「商品刊登」进入，默认打开「待上传」。页内四个页签为待上传（waiting，合并ready投影）、待补全（missing）、待审核（review）、已上传（uploaded）。正式运行仍采用 cmd/current-application 与当前 Console，使用原 Target / Operation / Temporal / Review / Submission。此交付为源码与设计候选，不更新保留实例，不代表部署或用户验收。

## 用户操作

1. 正常 ZITADEL 登录并选择当前企业。在“我的数据”添加自有商品、实际 JPEG/PNG 图片或 Excel 商品。Excel 模板从页面下载，先预览再确认保存；有 SKU 时须填写实际 currency、price、stock。
2. 将选定的完整批次转入“待上传”。该操作固定全部 membership，不受显示页限制；之后原批次移动不会改写已建立的供应链批次。
3. 从 `/workbench/listing/waiting` 按四步配置：选择商品 → 选择目标店铺 → 配置标准规则与可选已准入标题智能体 → 确认提交。核对店铺平台/站点，店铺官方应用决定经营模式。预览按钮保存不可变计划配置，首次配置展示模板与预算上限；继续确认核对当前准确资料版本、原生提交方式/时间与完整数量，并沿原报价/模板资格重新核对。只有明确确认后才绑定后续原操作。
4. “待补全”读取实际官方字段，补齐类目、属性、价格、库存、尺寸及图片，并明确批准当前商品版本的图片。要求库存证明时，每个 SKC 最多一个公开 HTTPS JPEG/PNG/PDF 文件，类型匹配实际内容，最多3MiB。服务器在保存和发送前重新核实。
5. 补全保存后，点击原计划“检查进度并继续”，重新确认再推进；保存不会自动上传。原计划固定商品、店铺、规则、模板版本和提交方式，列表及导航保留 plan 编号。未配置或未授权的能力显示不可用原因；平台草稿只在 TikTok 真实 AS_DRAFT 路径开放，原生预约时间在对应商品资料中保存。系统到点发送未开放。完整图片智能体见[图片运行说明](product-image-agent.md)。
6. “待审核”展示原文、建议、证据和未解决问题。有 `listingkit.admin.write` 的当前企业管理员可接受、编辑或拒绝。本页所选最多20件可先预览后批量批准，失败或 UNKNOWN 即停止。批准与 Apply 保持两个明确动作；之后分别确认应用，使用已应用标题补全并保存新目标资料，重新核对当前版本图片批准。
7. Apply完成并保存对应新目标资料后，再检查原计划并显式继续；原模板不重跑。待上传的原操作进度可 Ensure 原执行；“停止后续步骤”只阻止未绑定步骤，已创建操作保持原进度。已上传入口只读展示原资料、回执和状态，首次上架进入“店铺商品”原对象详情；无需先同步出观察行。
8. 上传结果待核实时保留原 record/attempt，通过“查看待核实结果”输入实际 SPU，只读核实原上传。核实成功后，操作进度保留原 UNKNOWN 历史并另行显示“原执行 UNKNOWN，已核实成功”和原 SPU；刷新后从原回执读取，不再次发送。未找到、未审核、缺字段或不匹配均保留 UNKNOWN，不重新发送。图片 UNKNOWN 没有官方正向查询合同，不开放人工改成功或自动重试。

阶段数量、来源筛选与标题/SKU/批次搜索来自完整批次/原计划固定成员查询。阶段导航保留批次、店铺、计划和原操作，所有 API 仍重新授权当前 actor/member/企业。平台执行范围仍由对应已接通的当前原生合同和实际运行配置决定。

新增、导入及批次修改在发送前保留原身份、企业、操作键和输入，重开页面后先核实原操作；未找到时只允许原键重试。浏览器无法保存原请求时不发送。后台确认撤权后停止本次批次：未开始项记为拒绝，执行中项保留为待核实，已有成功或 UNKNOWN 回执不改写；恢复权限不自动重跑。授权服务暂时故障不视为撤权。

## 运行配置

### 已上传商品的平台状态

部署获准后，正常登录、选择原企业和 SHEIN 美国站店铺，在“已上传 → 查看商品 → 平台状态”显式点击“查询平台结果”。商品详情只读原上传 record；本地后来保存的新草稿不会替换该对象。界面分别显示原 SPU/version/SKC 审核、当前美国站 shelf、SKU mallState 和适用库存，各分项保留查询时间。SKU 超过100件时按“查询下一组 SKU”继续，只读分页不构成整件库存已核实。

首次上架在“已上传 → 查看商品 → 到店铺商品管理首次上架”的准确原对象深链接中进行，复用原 source/record/receipt、权限、模式及 UNKNOWN 门禁。原已上传详情的状态面板仅提供查询。

- 自运营：原版本审核通过、当前下架且权限、原请求保护和冷却均允许时，可“上架到美国站”。确认页核对企业、店铺、原 SPU/version/SKC/计划；确认5分钟有效。
- 半托管：原 shelf_way=1 自动计划或已到期的 shelf_way=2 计划，符合前述条件才可确认；未来预约不能提前覆盖。时间按北京时间解释，平台仍可能拒绝。
- 全托管：只读原计划并等待平台，不提供手动上架。
- 成功响应必须有完整且一致的逐项计数，成功回执与 attempt 原子保存后自动回读一次。code=0、平台当前在架或有库存均不能独自证明原请求成功。
- 超时、取消、重启、矛盾计数和未获资格认定的错误都保留原 UNKNOWN/fence。刷新后“核实原操作”只查原结果；没有人工解除、强制重试或自动轮询。即使当前已上架，原请求仍可能待核实。新键、新连接或超过20分钟均不能解除 UNKNOWN。
- 平台失败原因随本次响应作有界展示；它不是无效果证明，不写成功回执。刷新后读取持久 attempt 状态；本期不新增失败档案或人工恢复作业。
- 库存汇总缺少美国仓归属、缺 SKU、类型不匹配或部分查询失败时显示未知；适用类型及仓库范围均已核实的显式0才显示零库存。当前原资料不能证明全托管商品适用 PI 还是 JI，因此 PI 只展示为参考库存；即使返回美国仓零值或正数，可用库存和完整性仍保持未知，并提示“履约库存类型未核实”。不根据到货条件或样品现货标记猜测类型，不新增 JIT 流程，PI 与 JI 不相加。状态组合不保证消费者结账。

新首次上传必须保存准确 version 和完整 SKU 关联；缺失时不能签发完整成功回执。已有回执若缺 version，显示无法按原版本核实，不读取“最新版本”补齐。状态查询仍需原来源、当前企业成员、店铺读取权限；上架另需当前资料管理、提交和店铺写入准入，发送前重新核实。

接口沿现有 `/api/v1/workbench/supply-preparations/shein-publication/`：`status`、`prepare`、`confirm`、`result` 均 POST；prepare/confirm 使用原 Idempotency-Key，result 为只读原键查询。调用只能通过当前身份和 BFF，不开放任意平台 URL 或凭据。

本轮仅执行受控官方 HTTP fixture、现有隔离 PostgreSQL 事务测试和 Console/BFF 测试。真实官方 scope、模式/品类/库存映射和店铺实际流程均为 **NOT_RUN**。当前数据库、权限和保留实例未作安装或升级；复用下方原初始化/启动工具，只允许另行获准的空数据库，不自动迁移现有数据。

使用已获准的本地空业务环境，提供当前身份、各独立 DB owner、Temporal、正式 SHEIN 应用和存储配置。缺少配置时不能宣称可完成真实上传。本文不授权共享或生产数据操作，不自动创建环境，不包含密钥。

供应链不是默认 Account Compose 自动启用的模块。页面开关不能替代下面的依赖、安装和授权步骤。

完整私有 JSON manifest 使用 `internal/app/runtime/currentapplication/config.go` 的既有格式，至少满足：

- `schemaVersion:1`、loopback `listen`、真实 `identity`（含当前成员授权的 `tenantDirectoryToken`）、`sourceAccountDatabase` 和当前 `commercialOwnerDatabase`。
- `productCollections:true`，`productAcquisitionDatabase` 使用 `source_acquisition_runtime` 的独立 Product DB。
- `supplyChain.assetDatabase` 使用独立 Asset DB 的 `supply_asset_runtime`，`temporalAddress` 为 literal loopback 地址，设置实际 `temporalNamespace`。同一 owner 的 Agent/Review/Asset 配置必须指向同一事实源；每个 runtime pool 最多8连接。
- 启用 `storeCenter`，使用独立 Store DB 的 `store_center_runtime`，在 `officialApplications` 配置 `self_operated`、`semi_managed`、`fully_managed` 三种实际注册应用。每项包含真实 appId、版本、API origin、正式 callback、独立私有 `appSecretFile`、`credentialKeyFile` 和 key ID。应用类型来自注册配置，不能通过站点 `store_type` 推断。
- 实际图片文件上传可选 `sourceMedia`：`enabled:true, provider:"s3", publicBase:"实际公开HTTPS地址"`，完整 `s3` 包含 bucket、region、私有 accessKeyID/secretAccessKey 和实际 endpoint（如适用）。AWS 使用 `artifactMode:"aws"`；COS 使用 `artifactMode:"cos"`、明确 endpoint 与 `cosImmutableNonVersionedBucketPolicy:true`，并实际配置不可覆盖策略。固定 key 的不可变写入与实际内容读回必须可用。

`sourceMedia` 独立消费，没有 ImageAgent fallback。未配置时文件上传保持不可用，已有 HTTPS 图片来源、商品和 Excel 入口可以使用。上传会生成公开商品图片链接，界面先提示用户；凭据和私有 owner 留在服务器。所有私有文件遵循当前 ACL 校验，不提交仓库。

可选标题智能体复用 `productAgent`、Organization credential/template owner、真实 model tariff 和账户计量。需要 enabled、独立 Agent DB、同一个 Product DB 的 Review pool、同一个 Asset DB、企业 allowlist、合法 `textPolicies`/调用上限、已激活模板和有效资源/积分。配置准入与实际付费调用分开，默认不开付费调用。未配置时基础适配和上传仍可使用。

## 初始化与正常启动

仅对已获准、明确命名的全新空 Product DB，预置 runtime role 后使用现有工具。私有初始化 JSON 包含 `schemaVersion:1, collections:true, supplyChain:true` 和维护 owner 的 loopback database 配置。维护凭据只用于显式初始化，不供服务使用。

```powershell
# 目录：当前供应链 worktree 根目录。替换成已准备的私有文件。
go run ./cmd/product-acquisition-init -config C:\private\product-init.json -confirm-empty-database product_supply
# 独立 Asset DB，预置 supply_asset_runtime；该开关仅首次空库安装使用。
go run ./cmd/supply-asset-init -dsn-file C:\private\asset-owner-dsn.txt -confirm-database product_assets -install-empty-schema
# Store 使用当前维护 owner 的私有配置。
go run ./cmd/store-center-schema-init -config C:\private\store-owner.json
```

当前显式 installer 包含 listing_preparation_upload_plans / listing_preparation_upload_plan_items 两张计划表及最小运行权限。缺表或权限不全时启动fail closed；本次未运行任何保留环境安装。

Asset installer 只接受准确库名、私有绝对路径 DSN 和本机数据库。已有合格 Asset schema 仅补来源授权时，省略 `-install-empty-schema`；不得对非空库重复执行空库初始化。

Source Account、Commercial 和可选 Agent 按各自当前 owner 的既有初始化路径准备。服务启动只验证已有 schema/grant，不迁移旧数据；不要将上述命令用于未授权环境或非空旧数据。

```powershell
# 独立终端保持后端运行，manifest 包含全部实际配置。
go run ./cmd/current-application -config C:\private\supply-current-application.json
```

Console 配置正常 Auth.js/ZITADEL 登录（包括私有 AUTH_SECRET 和既有 client/callback 设置），为实际后端端口设置：

```powershell
Set-Location web/listingkit-ui
$env:LISTINGKIT_PRODUCT_COLLECTIONS_ENABLED='true'
$env:LISTINGKIT_SUPPLY_CHAIN_ENABLED='true'
$env:LISTINGKIT_SERVICE_API_BASE='http://127.0.0.1:8085/api/v1'
$env:LISTINGKIT_PUBLIC_BASE_URL='http://127.0.0.1:3000'
npm.cmd run build
npm.cmd run start -- --hostname 127.0.0.1 --port 3000
```

启动后正常登录，访问 `http://127.0.0.1:3000/workbench/data/mine` 和 `http://127.0.0.1:3000/workbench/listing`。地址以启动成功、配置一致为前提；本次未启动包含正式 SHEIN、存储和付费 provider 配置的长期实例。

停止 Go/Next 使用 Ctrl+C 或 current-application 既有私有 `-shutdown-file`。重启复用同一 manifest、DB、存储和 Temporal namespace，不再次初始化。来源、批次、目标、Review 和执行回执保存在 Product DB，批准图片在 Asset DB，店铺与加密连接在 Store DB，运行进度使用同一 Product owner 和 Temporal。停止进程与销毁数据分开；使用 Compose 的实例不要用 `down -v` 代替停止。

## 证据与限制

开发验证涵盖真实 PostgreSQL 完整 membership、目标 pin、回滚和 UNKNOWN 原操作恢复，实际 SDK 签名/不可覆盖对象读回，三类应用的官方 DTO 校验，现有 Agent owner 的受控 provider 执行与 Review.Apply，以及 BFF/前端交互。布局检查使用隔离合成只读数据，没有实际发布或付费请求，检查状态已清理。

真实 SHEIN 上传、真实存储配置、付费 Agent 和用户试用均为 NOT_RUN。自检、CI 与代码评审不等于产品验收。当前四步候选、CI、独立检查及本批次授权记录在 PR #1080；合并、部署、Issue 关闭和真实外部操作分别按用户授权执行。
