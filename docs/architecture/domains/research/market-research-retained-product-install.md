# 37544 保留 Product 数据的研究基础增量安装

> Design Basis：**Independent Architecture**。架构开工裁定：**IMPLEMENTATION_READY — CODE_AND_ISOLATED_VALIDATION_ONLY**。
> 本文由 Henry 在顾问会话明确授权的产品／架构顾问撰写，固化已核定方案和独立 R1 的五项 IMPLEMENTATION_TEST。仅准入代码与合成隔离验证，不批准 37544 安装、配置切换、部署、合并、真实来源／模型／平台调用或用户验收。

## 1. 产品决定、适用基线与评审来源

Henry 已确认：为正在使用的 37544 准备适用于现有数据与服务的市场调研、智能选品增量安装，保留现有 Product／Shopify／Chat／文案／图片能力、账号、权限、数据和会话；不重跑空库初始化，不迁移或复制事实。用户随后明确授权指定顾问将方案、R1 澄清和准入写入仓库独立文档与执行 Issue，实施者不代写设计或自行宣布准入。

- 仓库核查基线：`44398b3b655cfe480a168543ac40189295d566a5`。37544 运行及独立 R1 对照基线由 Henry 提供为本地 `bbda848b98cc8a5485e763da05cebe692721a9dd`；顾问未访问该实例，也未把尚未公开的本地提交视为已核验的远端提交。
- 现场摘要时点：2026-12-14。Product 为非空 `product_acquisition`，`productCollections=true`；缺 Project Center／Market Research／Data Services 装配、独立 `ai_projects`、三个运行角色及 Research 基础表。摘要报告 PUBLIC CONNECT、schema USAGE／CREATE 为 false。这些是本轮设计输入，实际执行前必须重核，不能当实时事实。
- Henry 提供的独立 R1 结论：Reviewer 与实施者独立，对照 `bbda848b` 和现有合同，无设计级 BLOCKER，五项归类为 IMPLEMENTATION_TEST；建议仅代码与隔离验证 IMPLEMENTATION_READY。指定顾问已确认五项均为原设计实施义务，没有新增设计门禁。
- R1 原始评审链接未随本次摘要提供。执行 Issue 应准确保留此来源说明、五项 findings 和本顾问裁定，不虚构评审 URL，不声称 R1 审过当时尚未生成的文档提交。本文是已裁定方案的仓库固化，不要求为相同边界另起一轮架构评审。真实边界改变仍沿原准入处理。

业务目标沿 [市场调研 Epic #1070](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1070)、[竞品调研 #1072](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1072)、[选品决策 #1073](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1073)。本专项只交付其保留数据的基础安装准备；不把上述父范围整体标为完成或可真实使用。Design Basis 与作者职责沿 [AGENTS.md](../../../../AGENTS.md)、[Issue 驱动开发 §3.1](../../../engineering/issue-driven-development.md#31-派工前设计准入)。

## 2. Product Outcome / Scope / Out of Scope

### Product Outcome

在保留当前商品和业务能力的前提下，提供原 owner 可准确定位、原子执行、重复核验、失败不破坏既有数据的研究基础安装入口。原 Project／Research／Data Services 组合在合成隔离环境成立，采集执行关闭，来源、独立事实比较与 AI 的实际就绪分别披露。此结果为后续获准启用准备，不是空页面即可代表市场调研业务可用。

### Scope

1. 原 Product 显式 installer 的互斥保留库增量模式：只安装缺失的 Data Services 八表、Research 三基础表及原索引／约束，增加原白名单所需的固定运行角色授权。
2. 原 Project Center 在独立新数据库初始化，补足完整安装路径实际连接、同事务、DDL 前的准确目标／owner／空库／角色守卫。
3. 原配置与 composition 的隔离组合验证，Data Services `executionEnabled=false`，新增研究／选品 AI 不启用。
4. 当前 Product／SRC／Catalog／Collection／Shopify 能力与权限保全、失败／并发／提交不明、原角色回读及五项 R1 验证。

### Out of Scope

不重建或清空业务库／卷，不升级既有业务表，不搬迁／复制商品或账本事实，不创建通用安装平台、迁移器、来源框架、兼容层或第二恢复 owner。不增加供货核对、经营评估、SHEIN 试用台账、真实采集、模型配置／用途、免费额度、权益或收费政策。不改变 Shopify 草稿／发布、库存、确认、服务期、撤权或 UNKNOWN 合同。不开启项目自动执行，不要求用户提供真实商品充当安装样本。

## 3. 原合同与本次替代范围

复用 [项目目标架构](../../project-target-architecture.md)、[事实边界](../../project-boundaries.md)、[Data Services](../../data-services.md)、[Research 基础](market-research-selection.md)、[Project Center](../workbench/ai-workbench-project-center.md) 和 [独立商品对比](product-selection-comparison-agent.md)。

本专项仅为本批准确目标新增“保留 Product 数据、增加完整缺失基础模块”的显式准入，限定替代 [Data Services §14](../../data-services.md#14-运行交接和验收层级) 与 [运行交接的安装段落](../../../engineering/integration/data-services-runtime-handoff.md#安装与数据库) 中对这一新模式的 fresh-only 限制。原 fresh initializer 的空库守卫、其他实例范围及禁止修复／迁移规则全部保留，不得把新模式推广为任意旧库升级或宽权限修复入口。

[PR #1075](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1075) 另一实例的 Research 安装以其已有 Data Services 前提为基础，不证明 37544 可以直接复用现场命令、许可或验收。原 `market-research-schema-init` 只装 Research，不能补本次缺失 DS 基础；原完整 Product 初始化要求空库；[assessment 增量](research-commercial-assessment-persistence-v1.md) 要求原 Research 基础及供货核对表，不能充当 bootstrap。

首片保持 `supplierReview=false`。如后续目标需要保存经营评估或供货核对，沿各自 owner 合同明确纳入后续范围，不由实施者临时追加。

## 4. Domain / Fact Owner 与最小对象

| 对象／责任 | 原 owner 与本次边界 |
| --- | --- |
| 来源 publication／receipt、Catalog 版本、Collection item／operation | 原 Sourcing／Catalog／Collection；不搬迁、不复制、不改既有内容和身份 |
| DS 任务、保存来源依据、额度与命令 | 原 Data Services／Product Data Acquisition，同一 Product 物理数据库与原事务；不初始化赠送额度或余额 |
| Research 证据引用、候选与人工决定 | 原 `internal/product/research`，独立受限池，同 Product 物理库；不保存第二份商品快照 |
| Project 及业务引用 | 原 Project Center 独立数据库；引用不授予被引用资源权限，不建立跨库商品副本 |
| 模型运行、资源／费用、身份和权限 | 原 Agent／agentconfig、Resource／商业 owner 与 IAM；本批不另建、不替换、不扩用途 |
| Shopify 及现有商品业务 | 原 Product／Asset／Listing／Store／Marketplace；安装保全消费者，不改变业务合同 |

Data Services 八表由原 installer 定义：`data_service_credentials`、`data_service_commands`、`data_service_quota`、`data_acquisition_jobs`、`data_acquisition_items`、`data_service_custom_requests`、`data_service_custom_events`、`data_service_custom_commands`。Research 三表为 `research_opportunities`、`research_evidence_links`、`research_commands`。原索引、PK／FK／check、列形状与 owner 同样是准确安装对象，不能只核表名。

新 `data_acquisition_jobs` 使用原当前 DDL，包含 `price_snapshot` 及其约束。若已有 jobs 表不符，停止；不调用历史价目对齐、不回填或重新解释任务。

运行角色保持 `data_services_runtime`、`product_research_runtime`、`ai_projects_runtime`，各自原受限连接池上限 4。前两者是独立 pool、同一 Product 物理数据库；Project Center 可以共用 PostgreSQL 服务，但必须与所有已配置业务 owner 使用不同数据库。实际数据库身份不能仅由客户端声明或别名推断。

## 5. Contract → Implementation → Injection → Consumer

1. **合同／命令**：在原 `cmd/product-acquisition-init` 增加互斥 feature 模式，消费原私密 owner manifest 和准确目标确认，不调用完整初始化，不弱化原空库检查；具体 flag 名不改变本文语义。
2. **应用 owner**：原 `internal/app/productsourcing` 组织同 Product 事务，复用原 `source-acquisition-init` advisory transaction lock、原 schema installer、精确权限白名单与验证器。原 schema 包仍是唯一 DDL 定义。
3. **Project**：原 `cmd/project-center-schema-init` 的完整新库路径补实际连接的前置守卫；不重跑整套 `native-modules-init.sh`。原完整 schema 包含项目执行结构不等于开启执行能力。
4. **注入**：原 `currentapplication` 的 Product／Data Services／Research／Project 配置，原 HTTP composition、Resource、准确 IAM 及权限策略。普通启动只验证 schema／权限，不执行 DDL。所有依赖均成立后才有未来获准配置切换。
5. **消费者**：正常 Project／Research 页面与 API、原 DS 读取路径和已有独立 Selection inspect；不创建新工作台、Agent、队列或恢复接口。既有 Product／Shopify／Chat 继续作为必须保全的消费者。

## 6. 保留库安装事务、状态与恢复

### 6.1 准确前置与对象分类

预检提供有界差异，事务内持锁后重新核验真实服务／数据库／schema／owner、原 Product／SRC／Catalog／Collection 及已安装能力、固定角色与有效 ACL。不能依赖另一次连接的预检解决 TOCTOU。

各目标基础模块只接受“全部缺失，按本次明确计划增加”或“完整且精确，验证后 no-op”。37544 的本次预期为两组均缺失。存在部分对象、错误 owner、同名非表对象、列／约束／索引／默认 ACL 漂移或未声明授权时停止，不顺手修复。表名存在、`IF NOT EXISTS` 成功或旧测试通过均不能替代准确验证。

### 6.2 Product 单事务

顺序为：原安装事务锁 → 前置重核 → 调原 DDL → 仅精确增加本次必要权限 → 同事务验证未提交结构与固定角色权限 → 核既有对象／角色保全边界 → commit。任何步骤失败回滚本次 Product 事务。不执行既有业务行 DML，不改变既有表结构、owner、旧角色／PUBLIC 授权；只有本次新运行角色可按原白名单取得必要访问。

锁等待与 statement／总执行时间有界，超时退出。原 advisory lock 只仲裁遵守它的 installer，不冻结业务写入。不得杀业务请求、清 UNKNOWN 或清队列来完成安装。

### 6.3 精确权限

原 DS fresh grant 包含数据库／schema／全表级 REVOKE，不能无条件用于保留库。当前三个 PUBLIC false 不足以证明数据库其他权限、default ACL、成员继承、表／列权限等均安全。新模式沿原 owner 增加或抽出精确 grant，共用原白名单；不修改 PUBLIC、其他角色、其他模块或 default ACL，发现异常则拒绝。

DS 的原必要权限并非只限新八表：SRC publication／receipt 和 Catalog versions 的 SELECT／INSERT，Catalog heads 的 SELECT／INSERT／UPDATE，以及 Collection operations 的 SELECT／INSERT、batches／items 的 SELECT／INSERT／UPDATE，均保持原准确合同。不得多授，也不得为了宣称“只碰新表”删去原同库原子保存所需权限。

Research 只取得原三表 SELECT／INSERT、原指定列 UPDATE 及准确 CONNECT／schema USAGE；不因同库而直接读取 SRC／Catalog／Collection。固定运行角色不得获得 owner、superuser、CREATEDB／CREATEROLE、replication、BYPASSRLS、危险继承或其他 owner 访问。预置角色沿原管理入口，不给 Product 安装 owner 新增 CREATEROLE。

同事务 DS owner verifier 可复用。Research 原 runtime verifier 强制 `current_user=product_research_runtime`，不能从 owner 连接直接调用后放松守卫：须以固定该角色 subject 做等价 owner 验证，共用原权限规则，不能验证 owner 自身权限或接受任意调用方角色。提交后使用真实受限运行角色复核。

### 6.4 重复、并发、提交不明

准确完整时只验证并 no-op，不重复重置 ACL。并发执行通过同一锁仲裁，一次安装后另一次验证。commit 响应丢失时恢复连接、取得同一锁并核验：完整精确可确认已安装；仍全部缺失说明该事务没有留下安装结果；部分或不符则停止调查。错误响应不能直接推断未提交，不能删除重装或换一个目标尝试。

### 6.5 Project 与跨库阶段

集群级数据库／角色准备、Project 本地事务、Product 本地事务、manifest／应用切换是分阶段操作，没有一个跨库原子事务。角色重名时核属性、归属和成员关系，不擅自重建、改密码或扩权。

Project 完整安装在实际连接的同一事务中、任何 DDL 前核准确目标、原 owner、空库和预置受限角色。full 分支当前没有可直接套用的 `--expected-*` 能力，不能把 execution-only 参数当完整路径已具备的守卫。失败可以留下准确识别的未启用新库／角色或已经成功提交的加法结构，不自动删除。全部依赖验证通过后才可进入未来获准的应用装配。

## 7. 权限、来源与执行关闭的实际范围

数据库角色授权不替代 IAM／Casbin 的当前企业、actor／member、项目及 Collection 权限。安装不创建用户、不自动授予新业务权限、不把项目链接变成资源授权。当前原权限及撤权检查始终有效。

**`executionEnabled=false` 只关闭采集执行依赖，不把 Data Services 整体变成只读。** Provider／Starter／Worker 等按现行关闭组合不装配；keys／custom 等原受权限保护路由仍注册，原权限与副作用合同保持，不删除路由、不新建全模块只读政策、不顺带扩大授权。隔离验证区分采集关闭与其他原路由的既有行为。

安装、资料来源、人工业务、独立比较与 AI 分别判断：

- Project CRUD 可在无模型情况下验证；缺资源 reader 显示 unavailable，不伪装为空成功。
- Research 仍要求原 producer／provenance、准确原件／版本／摘要与当前权限。当前 own 不自动成为 Research 来源；普通 Amazon 插件 publication 也不代替 Data Services 真实 job、SAVED item 与原发布证明。不得伪造 job、改 producer 或启用互斥 fixture 来证明现场可用。
- 独立 Selection 已有 Collection／Catalog 2–5 件商品的无模型 inspect 路径，不依赖新增 Research schema。37544 实际入口和权限尚未核；可后续按原入口验证，不是本次安装代码的前置门禁。
- `read_only` 模式不等于零模型或免费。研究／选品各自准确 activation、operation、route／profile、预算、计量与 UNKNOWN 合同不得借文案／图片用途替代。固定基线 contentOnly 限制与本地组合差异需按准确实现核对，本批不为人工研究放松它。
- 不配置新研究／选品模型、不发真实采集／推理、不初始化费用或余额；现有获准 Chat／文案／图片能力继续保留。缺来源或 AI 阻止对应业务验收，不阻止本次安装代码与合成隔离验证。

## 8. 既有写入、备份、切换与外部副作用

本次代码及隔离验证不连接 37544。未来现场窗口必须与并行 Shopify 工作协调，重新核实际代码／镜像／manifest、数据库身份、角色／ACL、对象状态及在途业务，保留当前本地试用改动，不能拿旧摘要或远端 main 直接覆盖运行组合。

备份与恢复沿原 owner／运维流程：一致性 Product 备份及必要 owner／ACL／配置材料，隔离验证恢复步骤；只读清单不是备份，不能自行把活动卷文件复制当一致性恢复点。Project 新库建立后纳入原备份流程，不建新备份平台。

安装不得修改既有业务行。隔离测试需覆盖正常 Product／Shopify 本地业务写入与安装并发的预期结果，不能仅凭静止时行数相同宣称保全。不能同时执行冲突的 schema、角色、manifest 或部署变更；锁超时、基线漂移或无法协调时停止现场步骤。

应用切换失败优先恢复原镜像及配套 manifest，保留新增结构与业务事实。安装后 Shopify 仍可能产生新商品、版本及回执，不能用旧整库备份覆盖它们。真正数据恢复由原 owner 依据恢复点与期间写入单独处理。不清原意图、UNKNOWN、预留、回执或队列，不因安装授权执行外部平台动作。

## 9. R1 五项 IMPLEMENTATION_TEST

五项均为已核定设计的实施义务，不是新增设计级 BLOCKER，不要求先实现测试或先安装现场才能编码；若 Must 未满足，仍阻止对应实现交付／合并。

| Finding | 必须落实的证据 |
| --- | --- |
| IT1 Research 同事务权限 | 保持原 current_user 守卫；owner 未提交事务使用固定 product_research_runtime subject 的等价验证，复用原规则；不检查 owner 自身或任意输入角色；提交后真实运行角色复核 |
| IT2 Project 新库前置 | 实际连接、同一事务、DDL 前核准确目标／owner／空库／预置角色；错误目标、角色或 owner 拒绝且无 DDL |
| IT3 对象漂移 | 覆盖准确索引、约束、owner、default ACL、同名非表对象及相关有效权限；拒绝而不修复，失败回滚 |
| IT4 执行关闭语义 | 关闭采集执行依赖；keys／custom 原受权限路由仍注册并沿原行为；不得引入整体只读或扩大授权 |
| IT5 原能力与 SRC 保全 | 使用37544完整 Product／Shopify 能力组合的合成 fixture、准确 SRC 结构和授权，验证新角色及受影响原角色／业务；不得只造简化源表验证新角色 |

## 10. 最小隔离验收与独立复核

复用原 PostgreSQL／HTTP／权限 fixture，不创建验收框架，不使用真实商品、店铺、平台或模型。

1. 非空完整能力 fixture 中保留原 Product／SRC／Catalog／Collection 数据、版本、摘要、请求键及已有权限；增加原八加三表，原正常保存和回查仍成立。
2. 精确重复为 no-op，并发一次有效安装；DDL／grant／verifier 故障回滚，无旧数据或授权变化；commit 响应丢失后准确读回。
3. 错库／owner／角色／成员关系、同名非表对象、半安装、列／索引／约束／owner／ACL 漂移拒绝；原 fresh 非空拒绝继续成立。
4. DS 原必要 SRC／Catalog／Collection 权限正例；Research 越权、runtime DDL、其他 owner 访问及隐含 PUBLIC／default ACL 扩权负例；覆盖 IT1–IT5。
5. Project 真正独立新库、原事务与角色核验；任一阶段失败不自动删库、删角色或恢复旧整库；应用切换保持独立步骤。
6. 正常 HTTP 组合验证原 IAM／企业／成员／项目权限、撤权与 unavailable；采集关闭不派发，未启用研究／选品 AI 不发模型调用或新增费用；原 keys／custom 语义不变。
7. Research 拒绝无合法来源的 own／插件记录；独立 Selection 原 inspect 的合成验证可复用，不冒称37544实际入口已验证。
8. 合成恢复演练及正常 Product／Shopify 本地写入并发，验证数据保全；复用未变化的有效历史证据，不重做无关全系统或真实 Shopify 验收。

原 `DataServicesFreshInstallerKeepsProductRolesNarrow` 证明 fresh 安装和非空拒绝，不证明本次保留库安装。实现、适用 CI、独立代码／完整切片评审绑定准确候选 SHA；旧 PASS 不冒充新 SHA 执行。本次 R1 不新增第二轮架构门禁，后续只对真实 findings 按原分类处理。

## 11. Legacy decision、停止条件与准入状态

Legacy decision：**KEEP** 原 owner、schema 定义、权限／资金／版本／回执及恢复合同；**ADD** 原 installer 的窄保留库模式与必要验证；不迁移、不兼容、不双写、不复制事实、不退休现有能力。

实现遇到必须改变本文明确边界的证据时，只暂停受影响部分，交指定设计者处理。准确候选未验证、现场基线／owner／对象／ACL 不符、必须破坏旧数据或放宽守卫才能继续、Project 共库、Resource／IAM 缺失、无恢复方案或不能协调 Shopify 窗口，均阻止对应安装／启用，不得掩盖。

| 层级 | 当前状态与后续责任 |
| --- | --- |
| 原设计及独立 R1 | Henry 已提供独立 R1，无设计级 BLOCKER；本文固化指定顾问裁定及五项实施义务 |
| 正式代码与合成隔离验证 | **IMPLEMENTATION_READY**；原 Writer 按本文实施，不代写上层合同或自行更改准入 |
| 实现／CI／独立代码与切片验收 | 本文不宣称完成；执行 Issue／PR 记录准确版本和实际结果 |
| 37544 安装／配置切换／部署 | **NOT_RUN，未获本次操作授权**；后续原流程协调窗口、重核和批准 |
| 来源／AI／独立 Selection 现场入口与权限／用户验收 | **未验证**，分别沿原合同验证；不因 schema 或页面就绪推导通过 |

执行 Issue 正文必须准确引用本文固定提交，保留 R1 来源、五项 IMPLEMENTATION_TEST、指定顾问准入范围和剩余未验证项。实现、合并、上线分别取证；不要求先操作现场来证明可以动笔。
