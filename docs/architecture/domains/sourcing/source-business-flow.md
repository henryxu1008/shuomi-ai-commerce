# #30 / #307 完整来源业务闭环设计

> **现行来源闭环与冻结合同。** [#859](https://github.com/henryxu1008/shuomi-ai-commerce/pull/859) 已合并；[#30](https://github.com/henryxu1008/shuomi-ai-commerce/issues/30) 仅按工程范围关闭，[#307](https://github.com/henryxu1008/shuomi-ai-commerce/issues/307) 仍开放（完整新环境、真实资源隔离及业务运行验收待证据）。#859 使用任务自有数据库及合成身份/来源/基础模块替身，不证明当前保留环境物理状态。#301 已关闭，旧独立 SHEIN 登录 worker 经 #985 退休；#849 已合并，不代表真实公开采集验收。原独立设计与用户批准 §1–§7（含 §4.3.1）见 [原固定合同与历史证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/domains/sourcing/source-business-flow.md#L3-L7)。不得恢复已退休路径或把工程关闭当现场验收。商品事实归属以 [Product Domain Contracts](../catalog/product-domain-contracts.md) 为准；本页保留具体来源、转入、人工批准及资料诊断接线与事务义务。

## 1. 用户结果、产品依据与范围

使用者是具有当前企业采集、我的数据及待适配相应权限的用户。一个 Delivery Batch 完成以下已有业务路径的实际接通和如实反馈，不按采集、保存、图片、测试机械拆 PR：

`新来源输入 → acquisition evidence → SourceEnvelope → SRC/Catalog/Collection 保存 → 我的数据刷新/读取来源与版本 → 用户显式转入待适配 → 人工确认来源图片 → 精确版本的 Product inputs readiness`。

公开 1688 获取 **不要求 SourceAccount、Connection、1688 登录或 SHEIN worker**。源账号登记 `pending_connection` 不是采集准入。用户可以沿已有指定商品、按页、关键词或 Browser Capture 入口；本批不增加来源/采集模式。规则开关原语义不变：成功商品都保存，只有用户已开启且匹配的来源才按原计划转入待适配；手动转入仍须确认。

产品依据：[Greenfield](../../../product/greenfield-no-legacy-migration.md)、[项目边界](../../project-boundaries.md)、[1688 采集决定](../../../product/decisions/1688-acquisition-scope.md)、[采集与规则/转入合同](1688-acquisition-figma.md)、[公开浏览器采集](../../1688-server-public-browser-acquisition.md)、[计费](1688-acquisition-channel-pricing.md)、[现行在线原型与用户决定](../../../product/final-ui-ia-authority.md)、[人工来源图批准](../../my-supply-chain-shein.md)。匿名公开获取不依赖账号；仅实际消费账号/店铺的路径要求对应授权。原 Figma 节点、历史产品依据及设计授权见 [原固定合同与历史证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/domains/sourcing/source-business-flow.md#L17-L22)，仅作历史追溯。

Must：准确持久化及 lineage、当前 verified Effective Organization/actor/member、原幂等/UNKNOWN、真实警告、来源图默认未批准、明确人工批准与精确 Asset inventory、刷新后仍可读取及诊断。readiness 仅表示 `product.inputs`，不代表平台规则通过、图片远端字节已验证、可上传或已发布。

Out of Scope：1688 登录/账号池、其它来源或采集模式、AI/图片生成、标题优化或自动清除来源警告、官方店铺连接/平台规则/上传、支付赠额、全仓重构、runner/验收平台、历史迁移/ID 映射/兼容、真实环境操作。保留既有内部试用；本批不是新增试用前置。没有新增 Accepted Risk；匿名来源挑战/频率/出口风险沿原已批准范围。

## 2. Design Basis 与准入

业务实施分类为 **Independent Architecture**，范围只限“现有 Product/Preparation → Asset 人工批准 → 无 Agent 的资料诊断”新增装配和用户消费接缝：新增普通用户可达的组合路径、显式 Asset DB 注入及受权读写入口，跨 Product/Asset 持久化边界。不能把整条新用户路径写成纯文档 N/A，也不重复设计已经冻结的 SRC/Catalog/Resource 状态机。

继续复用原 SourceEnvelope/SRC-1、Catalog、Collection、Preparation、SourceApprovalService、Asset repository/inventory 和 `listing/readiness.ProductInputs`。**不新增事实 owner、表、批准身份、状态机、跨库大事务、Saga、IAM 或后台恢复器**。GORM/PostgreSQL 事务、现有 HTTP/Next BFF/Console 组件和 collector/Playwright 继续使用仓库当前实现，不另造底层组件。

原新增窄装配 Independent Architecture 准入已随 #859 完成，原设计期 NOT_READY 不再是已实施能力的开工前置。真实来源、环境、外部操作及 #307 验收仍分别取证。原准入记录见 [原固定合同与历史证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/domains/sourcing/source-business-flow.md#L34-L34)。

## 3. 当前入口、owner、调用链与实际缺口

原基线七步调用链、源码入口和缺口调查见 [原固定合同与历史证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/domains/sourcing/source-business-flow.md#L38-L52)；不再作为现行缺口列表。当前沿已有 Sourcing publication/UoW、Catalog 固定版本、Collection 授权读取、Preparation 转入、Asset source approval、Product inputs 只读诊断；实际源码由 [Sourcing 导航](README.md) 与 §4 定位。不要求完整平台执行装配，不凭历史 collector 修复推断真实来源可用。

## 4. 已确认合同的复用与拟议接线

### 4.1 输入、保存、lineage 与刷新

当前采集/BFF 原路径保持；调用方不能提交可信 Organization、Catalog version、receipt 或 evidence authority。collector 仍是无凭据、无 DB 能力的独立 leaf；网页证据是不可信输入，由 sourcing 校验。

同 Product UoW 原子保存 normalized envelope、SRC receipt、Catalog publication/version/head 和默认 Collection 成员。页面展示 CollectionItem、ProductKey、原 publication/version、source type/platform/id/URL、已有 warning/missing 信息。展示从现有 DTO/owner 精确读取，不用 URL/名称反推身份，不把前端存储当 publication。只补齐所需的安全字段投影，不公开原始凭据或任意 metadata。

当前前端 sources schema 只保留 type/platform/source_id/URL/reference_type；若展示 checksum、captured_at、snapshot/reference identity，须从当前 Catalog SourceRecord 中显式投影并有界校验，不靠浏览器重算或补默认值。SRC envelope/receipt 与 Catalog source lineage 的持久一致性由原 owner 验证；UI 展示摘要不成为第二份 evidence。

读取/刷新先授权 Collection item，再读其固定版本；来源详情/diagnostic 始终携带相同版本绑定。UI 切换 org/actor 后清当前展示并取消请求；迟到响应不能覆盖新 scope。GET 不执行采集、核实收费、转入或批准；原有需 live-write 的读取策略保持，不改成缓存授权。

### 4.2 来源素材窄能力（拟议 `sourceMaterials`）

为普通 current-application 增加默认关闭的显式能力配置，注入 **原 Asset DB 的 `supply_asset_runtime` 角色**；沿 `cmd/supply-asset-init` 的既有 schema owner 初始化，serving 只验证当前 schema/精确权限。Product/Asset DB 身份与角色保持原隔离；不从 URL、相同字符串或同一 `*gorm.DB` 推断 owner。

该能力只在已有 ProductCollections 与 Preparation 装配上启用（本闭环沿现有 AcquisitionPlans）；消费同一个 Preparation core 及其既有 schema/最小表权限，不通过开启完整 SupplyChain 获得无关 upload/operation/official 表写权限。缺少该 core 时明确拒绝，不新装第二套 Product 表或伪装计划能力。

- 复用 `composePreparationCore`、授权 source selector 和 `EffectiveProductReader` 的原始版本分支；窄模式只允许 `EffectiveCatalogVersion == OriginalSnapshotVersion`、空 ApplyReceiptID、target=`product`。不构造 Review producer/Record/official receipt/Store/Temporal/AI。其它当前完整执行模式保持其已批准的更广合同。
- 将原 SourceApprovalService/Asset reader 构造提取为当前 app owner 的窄接线 helper；完整 SupplyChain 与窄模式复用同一业务 owner。沿 `SourceImageReader` 核对 org/actor/member、Preparation source、原 publication/version/图片 reference hash；不包装 legacy service。
- 窄能力复用原 `/api/v1/workbench/supply-preparations/images/approve`、`images/inventory`，继续原 `preparation.PermissionManage`、verified identity、live-write 组织授权和请求 binder；另要求原 Collection owner 当前访问资格。客户端不提供图片 URL、org/actor、可信批准状态或 Asset ID 替身。
- 完整 SupplyChain 存在时复用其 app/Asset pool；没有时组合 Preparation + source-material app。与 acquisition plans/completion 的 Preparation routes 由同一组合点选择，**每条 route 只注册一次**；不能构造两个 Preparation service 来各自成为事实 owner。配置指向不同 Asset owner、缺权限/schema 或重复能力时明确拒绝启动，不 fallback 到内存/旧库。
- 来源批准只接受已保存来源图片的 ID/用途和原 action key，保留原 40 项上限、严格 JSON/大小/deadline/取消。第一版窄消费不接受 generated artwork/manual media/他版本资产转借；它们原完整能力保留，不能因新模式绕过原额外 guard。

### 4.3 资料诊断与页面消费

拟增加同一 supply-preparations source 上的只读 **GET `/sources/:source_id/product-inputs`**。窄模式 target 固定 `product`，版本由服务端授权 source 的原始 ProductSnapshot 得到；拒绝客户端 Catalog key/version、target、org/actor 和任何请求 body/未知 query。沿原 Preparation 及 Collection read/live owner 授权；只查询 Product/Asset，不开放写 port。

直接复用 `readiness.ProductInputs` 与已有 `readinessinspect.Project` 的 bounded exact DTO，不调用 Agent invoker/模型、Tool execution audit/预算或 provider。返回原 publication/version、inventory scope/count/digest、warnings/review reasons、`ready|blocked|not_evaluated`；依赖失败不得伪造成空 inventory 或 ready。`marketplace.status` 固定 `not_evaluated`。

“我的数据 → 查看商品”只补来源信息展示，继续只读，原下载/明确转入动作不变。新增写入口仅放在“我的供应链 → 待适配 → 来源条目”的 **来源素材** 操作，打开独立“来源素材与资料检查”面板。该面板复用原图片选择集/角色与明确确认交互，不挪用原只读详情为写入口，也不进入平台 TargetEditor 的店铺/规则/保存上传路径。

批准前显示候选及缺失，批准后重新读取精确 inventory/diagnostic。ProductInputs 有 source_review_required 时仍 blocked，不自动做标题 Review/Apply、不清除 warning。无权限/未配置/依赖故障如实表达，不能用开关或隐藏按钮代替后端授权。新面板与原平台图片交互复用组件；不新增顶层导航、账号页或平台 Workbench，现有深浅主题保留。

### 4.3.1 Product/Figma 增量提案（待用户确认，不是已批准 Authority）

原 Figma 提案及节点、样式和状态矩阵见 [原固定合同与历史证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/domains/sourcing/source-business-flow.md#L90-L100)；§4.3.1 已获用户批准，现行在线原型为 UI/IA 权威，保留已确认业务语义：固定来源版本/候选/用途、完整选择与明确确认、原回执后重读 inventory 与诊断、UNKNOWN 保留原 action 与选择、依赖失败/无权限区分、切企业清除旧 scope。来源详情仍只读，新增批准入口在待适配来源素材；关闭面板不取消原已提交 action，不清理未确认意图。当前显示不得把批准写成资料或平台已就绪。

## 5. 权限、事务、幂等与失败边界

Threat Model 沿当前 verified identity/Effective Organization、actor-private Collection/Preparation、Asset source approval 与 collector 的边界。保护跨 org/actor 访问、伪造来源/批准/版本、重复收费/批准、UNKNOWN 换键重投；不扩大到隐藏账号存在性、通用 IAM、瞬时全局撤权或通用反爬规避。

| 边界 | 原 owner 与不变量 | 失败/响应丢失/重启/并发处置 |
| --- | --- | --- |
| acquisition/plan 与 Resource | 原 operation/plan 的冻结 command、claim/fence、资源 reservation/proof；服务端每成功 publication 原规则消费 1 DATA_ROW，本地/插件沿原定价 | 原 key/command Verify/Read；UNKNOWN 保留 reservation，不重采、不换 key、不通过新 flag 免计费；读回不再次消费 |
| SRC/Catalog/Collection | 同一 Product PostgreSQL UoW，当前合法 source identity，immutable publication/receipt | 失败原子回滚；未知 COMMIT 由原 upstream 持有原 command 核实，Collection/下游不能自己补写 Catalog 或重建 publication |
| Preparation transfer | 原 source/member/revision/批次、live 权限与同 DB transfer receipt | 同 key 同输入重放、异载荷冲突；已转入来源不随批次改名/移动改写，沿原 source selector 当前 owner 检查 |
| Asset source approval | 原 Asset transaction 保存 action payload hash、assets、receipt/inventory head；human_source 的 Agent 字段保持空/零 | UI 保留原 scope/action/完整选择集；按原 Approve 同 key 同载荷重放取得回执，异载荷冲突。未核实保留 UNKNOWN；不能用当前 inventory 冒充原 action 回执。旧 action 重放不得把后来的 inventory head 改回旧集合 |
| Product ↔ Asset | 先由原 source selector 刷新授权并核对不可变 Product 版本，再由 Asset 原 transaction 提交该 scope 的批准 | 不把两库包成一个新事务；批准失败不删除已保存 Product。original/effective version 与平台绑定不同不得借用批准；后续 Product 新版本不自动继承旧 inventory |
| readiness/页面 | exact Product + matching Asset inventory 只读推导，不持久化第二份 ready 状态 | 无批准是明确 blocked；依赖失败是 unavailable/not_evaluated；损坏/跨 scope/错版本拒绝。刷新、重启、迟到响应不能改事实、开始采集或批准 |

撤权、组织/成员不可用、授权依赖故障遵守各现有 owner 的拒绝策略；窄装配不得用旧 operator/viewer 静态角色恢复授权。没有新的 bearer retention、后台 writer、清理器或跨组织缓存。来源 URL/图片只作为原 owner 的安全引用展示，不为了本批放宽 SSRF、URL/重定向、TLS、容量或平台图片读取策略。

## 6. 完整实施、保留/删除矩阵与证据计划

原实施、保留/删除矩阵、测试用例及现场证据计划见 [原固定合同与历史证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/domains/sourcing/source-business-flow.md#L119-L140)。#859 已完成原限定工程接线，不重启旧任务、旧独立 SHEIN 登录 worker 或恢复历史 Writer；当前来源 owner 和 §4–5 不变量保持。实际变更复用原 PG、权限、原键、HTTP/BFF、图片批准和诊断测试；无 Store/Agent/Temporal 的窄装配与 full execution 仍须隔离，不重复注册 route 或写入另一事实。真实公开来源与 DATA_ROW 消费、新环境/身份/素材另行授权，#307 仍需全新环境与隔离的实际证据；不复用清理旧固定资源的历史脚本。

## 7. 交付、准入与停止点

原设计评审 blocker、实施授权和停止点见 [原固定合同与历史证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/domains/sourcing/source-business-flow.md#L144-L150)。#859 已合并、#30 工程关闭，不重复派工或重开已批准设计。现行 #307 保持开放，实际交付按其当前要求核对新环境、原权限/隔离、真实来源和用户路径；未获授权不部署、不停旧服务、不删除数据、不操作既有凭据。只读诊断与人工批准不等于平台可发布。
