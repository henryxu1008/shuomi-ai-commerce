# 对话加工商品并发布到 Shopify Online Store

适用设计为 Independent Architecture。固定设计、实施准入、代码核验和受控试用状态见 [#1842](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1842)。

## 用户结果与范围

运营在硕米 Chat 选一件已保存的自有商品及一个已授权的 Shopify 开发店。可以请硕米生成英文标题，采用后在同一段对话看到更新的刊登预览，也可以直接使用已有商品资料。用户确认 Shopify 草稿，再核对 Shopify Online Store 和原商品后确认发布。再次打开对话仍能查到同一商品和渠道的最新结果。沿用原商品刊登入口、业务规则及权限。

首版只使用一个开发店、一件商品和一个 Online Store 渠道。现有变体、价格和已采用的图片随完整商品交接。新增文案类型、批量商品、第二平台、其他渠道、库存改写、覆盖已有在售商品、正式客户开放及订单不在本批。失去足够资料时允许保留草稿，请运营在原商品或目标资料入口补充，再核对原计划。开发店真实发布、模型付费和实例更新分别使用原授权流程。当前候选与下列草稿合同并存，#1613 及原 Writer 继续负责店主授权、草稿上传与公开开通问题。

产品依据是 2026-12-08 用户确认的首条对话刊登路径、[路线图 #137](https://github.com/henryxu1008/shuomi-ai-commerce/issues/137) 中 Shopify 优先的排序及 [#1613](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1613) 已有草稿范围。复用 [现行 UI 权威](../../../product/final-ui-ia-authority.md) 中的硕米 Chat、原刊登详情和任务入口，使用商品、店铺、待确认、待核实、已发布等业务用语。原型 [对话路由源码](https://github.com/henryxu1008/shuomi/blob/deea23de1c0009a9bb9553dbf0fef77c43babdb2/src/app/workbench/ai/chat/%5BconversationId%5D/page.tsx) 已定位；线上交互与本增量适配待实际 UI 交付时核对。

## 已有能力与接线

| Owner | 调用及新增接线 |
| --- | --- |
| Workbench | [会话与任务](../workbench/ai-workbench-chat-business-task.md) → 原 Chat handler / 会话和任务投影 → 增加受控的刊登目标选择及结果引用 → 同一会话读回。商品和店铺选项由服务端在当前企业解析和复核；店铺、商品或发布渠道不明确时展示授权范围内的可选项。首版可用会话内显式的刊登入口确定意图。没有开通渠道资格时提供已有草稿行为和原因，避免把草稿标为已发布。 |
| Catalog、Review、Asset | [商品模型及 Review](../../product-agent-runtime-contract.md) → 现有标题任务及 Review.Apply → [EffectiveProductReader](../../../../internal/app/listing/effective_product.go) → Listing。采用回执及商品版本必须对上原来源、商品和企业。标题仅取当前用途所需的来源资料；价格、SKU、图片由现有商品与资产合同供刊登使用。未采用的候选只显示在审核中。来源事实或价格缺失由用户处理。 |
| Listing Preparation / Target | [刊登及继续原任务](supply-four-step-continuation.md) → [目标规则、保存入口](../../../../internal/app/listing/httpapi/http_routes.go) 和 [UploadPlanService](../../../../internal/listing/preparation/upload_plan_service.go) → 原目标草稿、预览与 Continue → Chat 投影。Chat 选择的商品 ID 是 Collection item，刊登的 SourceID 由 Listing 产生。首版先通过原 SourceSelector 读取已有来源，校验 CollectionItemID、原商品、版本和出版身份，再以 SourceID、PreparationID 及 StoreID 调用原 UploadPlan。缺来源时以原单件 Transfer 服务转入原刊登流程并持原回执继续；失败时保留会话并引导到原入口补齐。Shopify 仍需店铺目标草稿；会话调用同一 Target 服务保存用户核对的目标资料。预览绑定商品、当前采用版本、目标版本、完整规格和图片。提交使用原 plan revision 与 preview hash。内容变化需重新预览确认。 |
| Store Center | [Shopify 草稿及 Store Purpose](../marketplace/shopify-product-draft.md) → 原企业、Store、安装及凭据服务 → 本候选新增隔离开发店发布目的和相应权限校验 → Listing 获得绑定原店的一次性服务端发送能力。Shopify Admin API 2026-10 沿固定版本。 |
| Listing Submission / Shopify integration | [草稿提交合同](../marketplace/shopify-product-draft.md) → 原草稿许可、尝试及回执 → 对该已确认商品增加渠道发布意图及分步证据 → 原服务端 GraphQL 适配层 → 原业务结果投影。发给 Chat 的只有用户可读的阶段和有权查看的结果。 |

Eino v0.9.21（仓库固定版本，[上游 Apache-2.0 许可](https://github.com/cloudwego/eino/blob/v0.9.21/LICENSE)）继续复用已批准的文本运行。刊登准备与渠道发布直接调用现有领域服务，遵守 [Commerce Tool 读、计算、提案上限](../../commerce-tool-foundation.md)。现有提交持久化能力及其一次性 SendPermit 支持单步外部发送。当前 [Shopify 发送入口](../../../../internal/listing/submission/tiktok_no_send.go)、[数据库约束](../../../../internal/integration/persistence/listing/submission/schema.go) 与 [草稿专用持久化 guard](../../../../internal/integration/persistence/listing/submission/shopify_effects_policy.go) 都只接受建草稿。发布需在原 Listing owner 内加入两项显式动作，分别绑定同一原草稿回执、固定发布确认和各自阶段的稳定意图键。已有媒体同步提供分步证据的先例。必须逐一更新动作白名单、专用发送校验、Shopify dispatch guard、约束检查及 schema 版本，避免部署时将草稿限定的旧约束误报为支持发布。Official intent/receipt 的 kind 检查和 schema verifier 同步扩展。首版验证使用隔离开发 schema 的新初始化，验证原建草稿行为；旧 schema 不开放新动作。保留实例的数据库演进需按当前初始化/演进规则和受影响实例走单独核对，当前范围不执行。原草稿动作、权限、唯一键和旧回执合同保持原样。媒体专用存储继续服务图片同步，发布复用原提交内核，不引入新框架。Legacy decision 为 N/A，现有活跃草稿合同继续服务原有路径。

## 三个业务起点与续接

| 现有状态 | 从哪里继续 |
| --- | --- |
| 已有商品，需要补英文标题 | Workbench 组织目标，沿原标题任务生成带来源候选。用户采用后，把该回执绑定的商品版本交给原 Target 和 UploadPlan。 |
| 已有合格资料，或标题已采用 | 通过原 Catalog、Review、Asset 和 Listing 校验目标店的价格、规格、商品内容和图片，按该来源版本直接进入刊登核对。此路径模型调用为零。 |
| 有可核实的硕米 Shopify 草稿 | 以有权的 SourceID 与 StoreID 调用 [Publication](../../../../internal/app/listing/publication.go)，沿原 Shopify 草稿回执与 [ShopifyStatusService](../../../../internal/app/listing/shopify_status.go) 读回同一个 Product GID。上述展示读回只用于发现和查回。渠道预览与确认必须由 Listing owner 从受权的原 OfficialReceipt 读取原意图及原目标记录，精确核对同一企业、操作者和成员、原 SourceID/来源版本及采用回执、稳定店铺、原 Product GID 和当前有效连接。任一项错配只保留现有查询权限，停在草稿阶段。这条路径不再次执行 productSet。回执待核实时沿草稿原尝试核实。只有 Shopify 后台的商品 ID 时不取得刊登或发布资格。 |

入口使用平台中立的商品加工、刊登准备、提交、发布和回查语义。Shopify 渠道、安装、API 字段与限流在原适配层和领域边界处理。对话保存原来源、采用、计划、确认及结果引用，重开时逐一重验当前权限、版本和安装，从原 owner 回查。模型提案或聊天消息不能驱动已确认阶段的状态迁移。沿现有运行、许可和恢复入口组织后续动作。

## 公开副作用和原操作身份

首版的明确未发送终态继续保留。[已激活且渠道确定未发送的恢复增量](chat-shopify-channel-no-send-recovery.md)定义了同一条 Chat 消息经当前窗口再次明确确认后，唯一一次渠道后继的例外。

- 新发布权限独立于现有草稿。Store Center 只给已核实开发店的显式店主授权代次开通，平台 scope 要求为现有 `write_products` 和发布目的所需的 `read_publications`、`write_publications`。同时核对当前应用、canonical Shop、安装身份和 Shopify 用户适用权限。列表及结果也沿当前企业和店铺访问控制。每次实际 mutation 前重验当前授权、同一安装和目的，并使用平台校验过的同一有界服务端令牌。重装或重新授权需新确认，旧操作仍能在有权时按原商品只读核对。参见 [渠道列表](https://shopify.dev/docs/api/admin-graphql/2026-10/queries/publications)、[发布](https://shopify.dev/docs/api/admin-graphql/2026-10/mutations/publishablePublish) 和 [激活用的商品更新](https://shopify.dev/docs/api/admin-graphql/2026-10/mutations/productUpdate)。
- 发布预览锁定当前企业、稳定店铺、Shop GID、应用与安装代次、原草稿回执及 Product GID、批准的有效商品和目标版本、Online Store 的准确 Publication GID。服务端根据可信渠道身份解析发布目标，取不到唯一身份就停在草稿。发布确认前只读验证 Shopify 商品的关键内容仍匹配确认版本、状态可发布，并检查其他渠道关联和店铺自动发布设置。对其他渠道已有或计划中的关联、无法明确核实的渠道覆盖或自动发布影响，保留草稿并显示原因。Store owner 记录受控开发店身份、独占操作人、明确期限、具有商品或渠道写权限的应用和员工清单，核实当前只有 Online Store 可以对该商品生效，且窗口内其他操作者和应用均不会并行写该商品或渠道配置。授权、清单或窗口变化及时撤销发布资格。两次实际发送前都用同一经核实连接重读所有相关渠道页、商品全部当前及计划关联（`resourcePublicationsV2(onlyPublished:false)` 默认只查 APP，需覆盖实际适用的 APP、MARKET、COMPANY_LOCATION 及无 catalog 的关联。权限或响应不足以证明覆盖就停止）和自动发布配置。任一分页不完整、其他渠道可能随激活生效、远端状态变化或无法证明上述开发店隔离时，保留草稿或停下后续阶段。Shopify 当前 API 未提供把渠道核对和激活作为条件更新的保证，本设计仅按已控制的开发店窗口验收。发布时只允许 `ACTIVE` 状态更新及指定 Publication GID；原草稿的价格、SKU、图片和其他渠道设置不进入 mutation。上线前以允许的开发店证明激活和自动发布的组合；[Shopify Publication 对象](https://shopify.dev/docs/api/admin-graphql/2026-10/objects/Publication)只解释自动发布配置，无法替代这条运行证据。
- Listing 将同一企业、稳定店铺、原 Product GID 与确认渠道作为唯一发布目标。由现有 Listing OfficialIntent 表持主确认（新增发布确认 kind，绑定原草稿回执 ID 与摘要、目标记录及确认期限）。参照 [SHEIN 上架意图对原回执的绑定](../../../../internal/listing/submission/shein_shelf.go)。两次发送各有一条独立的子 OfficialIntent 及 ExecutionAttempt，子意图持有主确认键和摘要，同一事务重验主确认、子阶段及前置证据。持主确认和子记录沿原 Official 表 owner，不另建工作流表。主确认的稳定键由企业、稳定店铺、原 Shopify Product GID 和 Publication GID 派生；不同会话传来的按钮键不得生成不同主确认。来源入口在其原 Workbench 或 Listing 确认命令回执中，先以原 HTTP 请求键绑定该预览摘要和 Listing 稳定主确认键，同请求键换摘要或目标直接冲突。归并主确认时凭稳定键读取既有结果并重验读权限，已有主确认的不同预览不改写冻结事实。每个阶段的意图键只从主确认和阶段派生。首版任一阶段明确未发送也只读结束，保留草稿与失败原因，由商家按现有流程处理。现有 fence 不包含 action，激活和发布必须使用不同且满足原 ID 约束的 subject。分别对稳定店铺及 Product GID 生成激活 subject，对稳定店铺、Product GID 和 Publication GID 生成发布 subject，采用不同前缀及限定长度的摘要。Official Receipt 永久副作用索引也使用各自阶段 subject，保留该索引。领取许可前就拒绝同一阶段目标已成功的再次尝试，避免只在结果写入时才触发永久索引。两项都关联原确认和同一商品；发布许可要求已保存的同商品激活证据。现有尝试记录在事务内校验确认、写入阶段与 fence；同键同载荷读原记录，同键异载荷拒绝。重复按钮、刷新和另一会话继续读同一条提交。发布许可要有原草稿已确认回执，草稿结果待核实时继续沿草稿原键查证；其他商品来源、重新创建草稿、后台复用旧确认均无法取得新的发布许可。
- 先拿到同一商品已激活的读回，再开始指定渠道的发布。两步分别先持久化尝试，再按原许可规则送出，每阶段在专用 guard 下原子登记送出许可，由原 SendPermit 约束唯一发送和有界 Shopify 调用时限。同一数据库事务只承载许可、证据或状态转换，外部发送发生在事务之外。网络超时、进程重启、响应丢失和证据落库失败都沿原 Product GID 与 Publication GID 读回相应阶段。渠道已存在时按真实读回收敛，未观察到结果对应待核实；刚读到未发布不能证明原请求未发送。若激活已被核实且发布阶段尚未创建，用户在原确认仍有效并重验授权后可继续唯一尚未开始的阶段。已创建阶段的结果不明时只查原操作。已录为确定未发送的阶段保持终态，首版不重新申请该阶段的发送许可。取消仅撤回尚未发送的步骤，已发步骤保持原证据并继续核对。已激活而渠道未证实的商品显示“已激活，渠道结果待核实”或相应失败原因，禁止自动反向修改、创建新商品或另起一次发布。
- 只在读回同一商品为 ACTIVE，且对所选 Publication 的 `publishedOnPublication` 为真后显示“已发布到 Online Store”。读回和证据时间随原回执保存；后续读到商家下架时展示平台最新状态并保留此前回执。该证据只说明渠道发布，库存可售、店铺面向公众可访问及成交分别有自己的条件。参考 [Shopify Product 状态与渠道字段](https://shopify.dev/docs/api/admin-graphql/2026-10/objects/Product)。
- 保留现有标题模型资格、预算、冻结请求、用量账本与原结果恢复。一次会话只引用采用回执、计划/确认及业务结果标识，刊登和商品事实由原 owner 持有。对话提交范围只允许一个商品和一个店铺；完整变体沿原 Target 及平台限制验证。连接丢失时用原记录恢复，重返工作台前按当前企业、成员和店铺授权重验。

## 受控的店主渠道授权

- 原 Shopify 测试应用采用原店主 OAuth 流程。只有当前受控窗口指定企业、操作者、成员、店铺、应用和 canonical 店域时，由 Workbench 发起的配对才同时请求商品和渠道写权限。将原随机 state、配对身份及窗口内容绑定到原配对的 state 摘要，不增加表或独立授权记录。其他配对与 Shopify 发起的安装沿原草稿权限执行。
- Shopify 签名回调、原浏览器凭据、原 state、确切店域和当前窗口都须匹配，才可领取原配对。核对店主身份和在线令牌的应用与用户权限；首次确认前再核对同一窗口、店铺、安装及 Shopify 当前权限。窗口取消、替换或失效后，未确认的渠道配对不能继续。暂存的渠道凭据把渠道 state 摘要绑定进加密上下文，回退到只识别草稿的后端时也无法确认这类配对。普通草稿确认继续使用原请求。已确认的配对沿原记录回查。
- Shopify 的写权限包含同用途的读权限，渠道写权限有效时可读取渠道。两次 mutation 始终照常核对同一店铺、安装代次、在线渠道证明和实际执行令牌。先完成该店主授权，再用新代次确认执行窗口和准备本轮唯一草稿。 [Shopify 授权合同](https://shopify.dev/docs/apps/build/authentication-authorization/authenticate-standalone-apps#confirm-the-granted-scopes)

## 受控运行

- 复用当前工作台、商品、店铺、资产和刊登服务。由原 Product owner 通过 `product-acquisition-init` 对空的独立 Product 数据库启用 `collections`、`supplyChain` 和 `shopifyChannelTrial`，再按实际需要启用已有能力。旧草稿实例继续使用原数据库和原配置。
- 在该独立后端的 `supplyChain.shopifyChannelWindowFile` 指定受保护的绝对路径。由 Store owner 记录获准企业、操作者和成员，绑定唯一开发店、安装代次、Online Store 的渠道和 Publication GID，并填写写权限清单的证明、开始和截止时间。沿原 Workbench schema 初始化入口使用空的独立 Workbench 数据库，持久保存对话对应的刊登引用。标准镜像从后端会话权限和试用配置读取入口资格。销售渠道尚未授权时，用户仍可在已有刊登入口核对草稿。
- 确认既有安装有 `write_products`、`read_publications`、`write_publications`。有图片的商品须能把 Shopify 原图读回与已批准的图片内容对应；找不到完整原图证据时停在原草稿。
- 工作台进入「硕米 Chat」并打开一段对话。选择「在对话中准备刊登」，选择自有商品和已授权店铺。标题不足时在原对话发起英文标题任务，确认并采用结果。资料齐全时直接核对草稿资料；从已有刊登开始则选「继续已有刊登或草稿」。最终核对商品与 Online Store，再明确确认发布。重开对话后可回查渠道状态，已送出的步骤沿用原操作。

## 开工与验收

- 设计评审集中核对两件事。第一，平台能否证明只对确认渠道产生该副作用，包括激活、已有渠道绑定及自动发布。第二，现有 Listing 提交存储是否能按两次外部动作持久化证据并在重启后安全关联；给出可复用的现有接口及唯一索引落点后才能冻结实现。公开商家开通仍走 #1613，已有的授权、图片和草稿证据可复用。
- 复用一件已准备的多变体开发店商品资料。离线先验证标题采用改变预览和提交 payload，变体及资产保持原集合，旧预览、跨企业、不足权限及超出渠道范围均拒绝。用已有 Shopify fixture transport 覆盖激活后回执丢失及渠道发布后回执丢失，再从原记录查回并证明重复确认不会再次送出已发阶段。
- 在同一隔离持久层和 Shopify 替身上分开验证三个起点。已有合格资料的路径新增模型调用为零，已有草稿路径新增 productSet 为零。再次打开对话读回相同业务引用，跨企业或已撤权时拒绝。
- 产品验证沿真实 Chat 完成“生成 → 采用 → 核对草稿 → 创建草稿 → 确认发布 → 重新打开对话读回”。按原应用权限、已授权开发店和真实写入许可执行。核对同一 Shopify Product GID、实际标题与变体、目标渠道读回。若仍缺真实权限或开发店隔离证明，标注实际停在草稿或指定阶段；模型付费、开发店发布、部署、合并及公开开通的状态分开记录。

[执行 Issue #1842](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1842) 关联 #137 与 #1613。阶段执行证据与批准记录写入该 Issue 或主 PR。


## 2026-12-08 增量候选 · 采用的人工图片进入开发店草稿

Design Basis · Independent Architecture / IMPLEMENTATION_READY。执行范围延续 #1842 的单商品、单开发店和 Online Store。候选以 `2fc14d67fe4230c69df173fdc1ac8c70bb208509` 为基线。目标是运营为同一件已保存多变体商品采用人工图片后，能从原 Chat 核对、建立带图草稿，在同一回执上继续确认发布。沿用上文产品决定和[人工图片上传合同](../catalog/own-product-source-media-trial.md)。商品标题任务可并行准备。

### 证据和复用决定

- 在 `2db6045c` 用原刊登测试替身验证三组输入。已采用普通外链可进入草稿写入，随后渠道预检因缺少内容摘要停下。已采用本机人工图带文件摘要，草稿执行返回尚未发送，测试 Shopify 写入为零。已采用公网人工图带同一类摘要，可读回原草稿并取得发布核对所需的摘要。公网源图以正常 TLS 从试用容器直连可读，修改 DNS 无法补齐本机图的上传分支。
- 复用 Asset 的人工文件采用记录、SourceMedia 的有界对象读取和 Listing 已使用的 Shopify 暂存上传及 Admin API 2026-10 适配。现有生成图的专用字节读取要求生成凭证，无法验证人工文件。SourceMedia 接受 JPEG 和 PNG，现有暂存适配只接收 PNG。[Shopify 暂存上传](https://shopify.dev/docs/api/admin-graphql/2026-10/mutations/stagedUploadsCreate)已提供 JPEG IMAGE 示例。在原草稿暂存适配器从文件字节识别 JPEG 或 PNG，将对应扩展名和 MIME 同步用于 GraphQL 请求、签发表单检查和 multipart 文件标头。保留原字节和 Asset 摘要。所有当前主机、资源地址、表单参数、大小和数量限制沿用。无需新 SDK、模型、对象存储接口或通用 URL 下载能力。

### 所有权和调用

- Asset 持采用结果、原来源标识、操作者、文件 SHA-256 和字节数。Catalog 持原商品版本。SourceMedia 持对象。Listing Submission 持原目标、实际请求许可和草稿回执。Store Center 持店铺、安装及授权。
- 原工作台「人工文件替换」通过既有对象上传和人工采用产生证据。Listing 继续先核对已保存目标、原内容版、Asset 库存范围和摘要。对现有公网引用沿原路径发送。对需要暂存的图片，使用当前生成图读取器或新增注入的受限人工对象读取分支。人工分支只接受本次清单内已采用的 `ManualMedia`，核对来源版、记录的采用者、对象引用、字节数上限和 SHA-256；复用 SourceMedia 的只读接口。限制到配置的对象命名空间，来自请求体的 URL 不能作为读取凭据。原临时资源地址只进入本次 Shopify 草稿发送，目标清单及资产引用保持原值。
- Temporal 刊登 Activity 使用原已授权操作保存的企业、操作者和成员，没有浏览器会话身份。由 Listing 在 `shopifyDraftFacts` 核实当前执行权限、不可变来源和采用库存后，将该操作的企业及采用回执的来源操作者、成员、对象 URL、摘要和字节数交给 SourceMedia 的内部只读接缝。SourceMedia 从这个已授权的企业和采用者重建配置存储中的对象键，核对数据库引用与规范 URL 全等，并按现有不可变对象读取校验字节。读取接缝只注入草稿服务，无 HTTP 路由、泛用网络读取或上传权限。现有 HTTP 图片读取继续从真实会话解析租户，Activity 不构造会话身份。
- 保留二次核对以及短效 Store 写入资格。重新核对原内容、采用结果、店铺安装和权限后才可暂存或发送；沿用原草稿发送许可、原目标幂等、防重和渠道阶段。暂存失败返回尚未发送，沿用既有临时资源生命周期。草稿结果不确定时仍从原请求和回执查回；渠道激活及发布继续使用独立许可和原远端商品。沿用现有超时和图片体积限制，所有失败停在已有业务状态。
- 不新增表、批准记录类型、整组图片规则、平台渠道或权限。历史草稿结果、生成图和现有可用公开图不迁移。公开 URL 缺文件摘要时，保持原有渠道核对限制。试用环境仍需按已批准范围准备专用 SourceMedia 与人工采用入口。真实上传、草稿创建、渠道发布和模型发送使用原授权流程。

### 独立复核

第二轮复核确认 JPEG 暂存和 Temporal 读取身份两项阻塞关闭。复核依据为候选 Git blob `ef62b5f556231f56b0b92313c0169472ff68fbdc`，结论适用于从已采用人工文件开始的开发店草稿接线。原有草稿图片同步沿用固定 PNG，模型生成范围与付费授权不变。若试用使用「人工文件替换」，须用已有可审核任务或已采用资料，不能为取得试用素材额外触发模型。真实运行单独验收。
### 验证

- 使用原刊登替身先固定本机人工图的失败，再验证可暂存匹配的图、保持原顺序及变体选图，触发一次草稿创建并可在渠道预检读回同一摘要。使用没有浏览器会话身份的正常 Temporal Activity 输入覆盖本机 JPEG 和 PNG、签发表单与 multipart MIME、不支持的文件在请求前拒绝，以及原生成 PNG 调用语义。
- 复用当前授权、冻结和回执测试，补本机图的对象越界、长度/摘要不符及暂存失败三个边界。相同键、安装变更、原草稿恢复沿既有回归取证。
- 试用先用已采用、无需模型加工的素材核对本机图和规格。经授权再用新测试商品走同一对话，保留原已发布样品，读回准确的 Shopify 商品、图片和唯一 Online Store 状态。

## 2026-12-08 增量候选 · 在刊登前直接采用已上传原图

Design Basis · Independent Architecture / IMPLEMENTATION_READY。用户确认可在原刊登准备区把已保存的自有商品原图人工采用为正式刊登素材。覆盖同一企业、同一自有商品来源及本次精确有效商品版本的首组原图。沿用本 Issue 的非 AI 起点、现行 UI/IA、[来源素材合同](../sourcing/source-business-flow.md)及[人工图片上传合同](../catalog/own-product-source-media-trial.md)。已有图片组的替换沿现有入口；本增量不新增生图任务、商品、对象、Store 操作、平台调用或数据库表。继续使用仓库已有 Next.js 组件、原 Listing 客户端、Asset owner 和对象读取者，无新增第三方依赖。

- **入口与身份**。在原 Shopify 草稿编辑器的图片区，从后端已核对的自有商品来源中展示当前上传者实际拥有的受管原图。用户明确勾选后点击「确认采用所选图片」，走已存在的 `images/approve` 及 `workbench.supply.manage`，请求只提交原选择范围、图片 ID、用途及匹配原请求键的 first-adoption 模式。候选标记只为展示；实际采用重新由 Catalog/Listing 解析来源、原 publication/version、有效版本及采用回执，核对当前租户/操作者/成员。只适用于正常、已配置 SourceMedia 的 Listing 装配。普通审批请求语义继续原合同。BFF 在完整 Listing 的库存读取及本模式的确认请求允许同一来源带精确标题采用回执的有效版；原先窄 SOURCE MATERIALS 仍只接原版，完整 Listing 后端重新核对版本与回执。
- **对象与证据**。仅使用来源快照内原图 ID 导出的 URL。SourceMedia 用已有已授权读取、固定 key、精确规范 URL、当前企业及实际上传者、大小、JPEG/PNG 解码与 SHA-256 校验。上传者必须与当前可操作来源的操作者相符。客户端不给 URL、字节数、摘要、目标平台的私有信息或使用生成凭据。Asset 发出的受管原图身份由现有 content hash 与精确 URL 构成，按现有 `ManualMedia` 证据和版次范围保存完整选择，刊登沿上文已批准的原字节暂存和回读合同。照片读取失败时 Asset 不写批准结果。
- **首组、并发与恢复**。本模式只初始化本次有效版的图库。Asset 从现有 ImageSetInventory 读全局 head 与该有效版的既有回执，已有本版回执时拒绝新确认。历史版 head 可以作为现有 ImageSetSelection 的 CAS 基线，版本化图库和旧回执保留。对首次新确认，复用现有 Asset 写入 guard，在读完对象后贴近提交再次由 Listing 读取 Catalog 当前 head 与已采用标题回执，拒绝已过期的页面版本。源数据与 Asset 使用各自原事务；若版本恰在最后核验后改变，旧回执只对自己的精确版本有效，新版仍可独立初始化，刊登继续核对当前标题和有效版。CAS 与素材/批准记录落库同一 Asset 事务。原键重复请求先重新校验来源和权限，再读此前精确身份及请求摘要对应的批准回执；相同键不同范围、模式、图片或用途返回冲突。照用工作台原待核实请求记录，刷新或超时后只能查询/重放同一键，通用核对和图片入口取得成功回执后都重新读取精确商品版本的库存。若已经存在另一条同版批准且重读原键没有回执，或在 Asset 原事务的同键唯一写入保护下确认 Catalog 已推进并回滚，结束本次待核实并提示重开刊登资料。权限、依赖和一般冲突结果仍待核实。后端按服务端已确认图的顺序与用途写回，工作台继续由用户核对图库和 SKU 对应关系。整个操作不产生外部平台副作用。
- **验收**。使用当前隔离样品等价的两张受管 JPEG/PNG，验证用户从同一刊登准备入口勾选、人工采用、同版本库存重读、选择图库及 SKU 配图。覆盖本版本已有图库、旧版本有图库时新版初始化、重复同键、同键改选、跨租户/上传者、非受管对象、原商品版本变动和对象内容验证失败。保持现有未采用图片无法加入目标、草稿冻结、Shopify 写入闸门和原 UNKNOWN 恢复。真实端到端试用仍按既有授权区分。

独立复核绑定修订设计 blob "ed1d4b04eacb4cbf02122f9918ddcdc59f670a55"，确认版本、作用域、原请求和并发 CAS 边界。按增量范围实施。
