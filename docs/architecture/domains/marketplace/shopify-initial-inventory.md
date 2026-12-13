# Shopify 首次刊登 · 单地点分规格库存

**[执行 #2063](https://github.com/henryxu1008/shuomi-ai-commerce/issues/2063) · Independent Architecture · DESIGN_REVIEW_PENDING / NOT_READY**

设计基线 [#2062 合入后的 main](https://github.com/henryxu1008/shuomi-ai-commerce/tree/00ec660d78ddca7484d235885cac82e4cb7d29e9) `00ec660d78ddca7484d235885cac82e4cb7d29e9`。本文是原 Shopify 草稿合同的候选增量。开工结论以原 Issue 对准确设计版本的记录为准。本稿不授予平台操作、试用、合并或部署权限。

## 1. Product Outcome 与产品决定

Henry 确认的结果是，在同一个硕米 Chat 中把刚保存的自有商品带到一个已授权 Shopify 店铺，核对一个地点和每个 SKU 的**首次可用数量**。用户一次确认创建带追踪的草稿。草稿创建和逐行核对分别展示，核对通过后仍须单独确认发布到 Online Store。例子中三行应分别为 34、33、33。即使总量仍是 100，调换前两行也必须阻止发布。

**Scope / Must**　仅覆盖一个原商品在该店首次新建的一份 DRAFT。采用 Shopify 已有的同步创建能力，把追踪和数量放进原草稿请求。任何已有商品或可能已经发出的创建都只查证。只核对选定地点的 `available`，不声称核过全店库存、配送能力或实际可售性。

**同一会话的操作（Must）**

1. 沿 [#2059 录入设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/44c2b8b9d14bb8ac7a0db5a526f3a02b3eeae863/docs/architecture/domains/workbench/chat-own-product-intake.md)、[原准入](https://github.com/henryxu1008/shuomi-ai-commerce/issues/2059#issuecomment-7675277880) 和 [#2062 实现](https://github.com/henryxu1008/shuomi-ai-commerce/pull/2062) 恢复原商品。保留保存商品及原图片采用确认。选择店铺后，明确提供「创建草稿并设置首次库存」，在选择前说明所需店主授权。原普通草稿明确不设置库存，库存路径遇阻不得静默降级或复用普通确认。
2. 展示店名、地点名和必要的城市/国家以区别同名地点，哪怕只有一个也由用户选择。列表内按规格、SKU 展示原申报值和本次可编辑数量，标出手填或修改。无声明留空，零明确显示。还要核对原价格、店币、图库和配图。地点或行有变化要重新预览。
3. 原计划按钮写明「确认创建 Shopify 草稿并设置首次库存」，展示将开启每个 SKU 的追踪，只设置所选地点。确认前的保存目标和预览均不改 Shopify。确认后展示原商品号、查看入口、每行预期和实际数量、追踪、核对时间及具体差异。例如「草稿已创建。蓝色 M 预期 33，店铺为 31，已暂停发布。请到原商品核实。」支持刷新后只读复查，不能提供“一键覆盖”。小屏仍能逐行对应，状态可由键盘及读屏识别。
4. 沿 [Chat 刊登](../listing/chat-listing-message-origin.md) 和 [#1842 渠道确认](../listing/chat-shopify-channel-publication-candidate.md) 展示独立发布预览。库存一致仅解除一个阻断条件。渠道无资格时说明已完成的草稿与剩余条件。

**Should**　可在差异行提供定位，优先复用原商品导航。跳转失败不改变原结果。

**Out of Scope**　旧草稿补写、更新在售商品、跨地点分配、激活库存层、持续同步、调拨、超卖设置变更、订单、退货、批量、模型、另一套库存台账、全量商品查询、正式商家开放均排除。[#2064](https://github.com/henryxu1008/shuomi-ai-commerce/issues/2064) 沿 #2059 / #2054 独立改善多图、同币种预填及有界只读回查，不能代替选择、采用、确认、继续执行或发布，也不依赖本方案开放。

**Business Flow Reference / Legacy decision**　沿[产品战略 第 6.1 节](../../../product/ai-commerce-agent-platform-strategy.md)、[当前 UI 权威](../../../product/final-ui-ia-authority.md)、[事实边界](../../project-boundaries.md)和[无历史迁移决定](../../../product/greenfield-no-legacy-migration.md)。获准后仅对上述新建分支替代[商品草稿](shopify-product-draft.md)的库存排除和该用途的授权范围，并在 #1842 的原发布链增加核对。保留[已采用图片交付](shopify-draft-approved-image-transfer.md)、撤权、隐私清除、原键恢复及其他渠道合同。Legacy 为 N/A，现行并行用途保留。历史确认、回执不推断库存意图，不迁移、不回填。

## 2. 为什么只选原创建请求

沿[仓库固定的 Admin GraphQL 2026-10](../../../../internal/integration/shopify/admin.go)核对官方参考（版本链接可能跳转至 latest，实际接线须锁定 2026-10）。[原适配器](../../../../internal/integration/shopify/products.go)已调用 `productSet(input:…, synchronous:true)`。当前[规格序列化](../../../../internal/integration/shopify/draft_input.go)发 SKU、选项、价格及配图，未发追踪和数量，创建选择集也不返回各行身份。Catalog 有库存不能据此推出 Shopify 已设置。

- [productSet](https://shopify.dev/docs/api/admin-graphql/2026-10/mutations/productSet) 支持[新建与更新](https://shopify.dev/docs/apps/build/product-merchandising/products-and-collections/sync-data)。本路径仅发 `status:DRAFT` 的新建形状，**省略 identifier、商品 ID、变体 ID、库存项 ID 及任何更新定位**。原唯一、非店面可读的 `$app.product_upload_source` 只随新建作为 metafield 写入，保持原定义核实。严禁用它做 upsert。提交后只能用它查找原结果。
- [ProductVariantSetInput](https://shopify.dev/docs/api/admin-graphql/2026-10/input-objects/ProductVariantSetInput) 同时接受 [InventoryItemInput](https://shopify.dev/docs/api/admin-graphql/2026-10/input-objects/InventoryItemInput) 和 [ProductSetInventoryInput](https://shopify.dev/docs/api/admin-graphql/2026-10/input-objects/ProductSetInventoryInput)。每行保留原 `sku`，仅增加 `inventoryItem: {tracked: true}` 及恰一条 `inventoryQuantities: [{locationId: L, name: "available", quantity: N}]`。零也必须发出。不另传第二个 SKU，不同时写 `on_hand`，不改策略，核对时要求 `inventoryPolicy=DENY`。单规格无选项重建 `Title / Default Title` 时也必须携带原行。
- **不做建后第二写**。即使 [inventorySetQuantities](https://shopify.dev/docs/api/admin-graphql/2026-10/mutations/inventorySetQuantities) 提供数量比较，第一次读取前别人改过的值也可能被当成基线，且不能同时保护追踪、地点和规格身份。禁止补发、逐项重试、自动开库存层、调整数量、回滚、删除重建。一次请求减少写入间隙，不假设 Shopify 对全部行原子成功。
- 官方文档说明了输入形状和主操作权限。组合写的最小实授范围、非默认地点含零是否产生有效层、与已采用图片组合的成本和结果均须实证。若不能满足，停止此分支并带证据返审，不能换成第二写。

## 3. 事实 owner 与可信输入

| Owner | 原合同、接线和本次增量 |
| --- | --- |
| Collection / Source / Catalog / Review / Asset | 沿[自有商品](../catalog/own-product-entry.md)、[库存声明](../catalog/own-product-ai-intake.md)、[发布校验](../../../../internal/product/sourcing/publication.go)、[快照构造](../../../../internal/product/sourcing/catalog_asset_handoff.go)及[规格](../../../../internal/product/catalog/snapshot.go)和[有效商品](../../../../internal/app/listing/effective_product.go)读精确出版、有效版及采用证据。只有 `own_product/v1` 的真实规格且 `OwnStockDeclared && Stock != nil` 才预填，含 0。其他历史数值不能冒充申报，未声明须手填。本次改值只进刊登目标。 |
| Workbench | [原录入证明](../../../../internal/app/httpapi/ai_workbench_own_intake.go)及[消息刊登](../../../../internal/app/httpapi/ai_workbench_message_listing.go)按原企业、用户、成员、会话、消息核对 item、来源、版本和店铺。复用 transfer / target / plan / draft / publish 以及原计划入口。只保存原阶段与业务引用，不解释自然语言为确认，不新增会话库存状态。 |
| Store Center / Shopify | Store 持店铺、成员授权、稳定 ShopKey、当前安装代次及凭据。Shopify 持实时地点、变体、库存项和数量。由 [Listing 组合根](../../../../internal/app/httpapi/listing_application.go) 沿 OfficialShopifyExecutionStore → OfficialProductAccess → 原 Admin 装配授权读取，保留[开发店限制](../../../../internal/app/runtime/currentapplication/shopify.go)。 |
| Listing Target / Preparation / Submission | 原 Target 持用户核对的期望，原计划和操作持确认，原意图、尝试、许可及回执持创建结果和身份。实时观察单列，不能改写期望或成为下一次写入依据。 |

**当前装配**　原消息入口要求 `supply.ShopifyChannel` 已装配，不能据此认定渠道已获权或把免期草稿改为付费。沿[消息卡](../../../../web/listingkit-ui/src/components/workbench/ai-workbench/chat-message-listing.tsx)和[会话面板](../../../../web/listingkit-ui/src/components/workbench/ai-workbench/chat-listing-panel.tsx)共用[草稿编辑器](../../../../web/listingkit-ui/src/components/workbench/listing/shopify-draft.tsx)和[计划核对](../../../../web/listingkit-ui/src/components/workbench/listing/upload-plan-panel.tsx)。库存分支须在现有开发装配中证明无服务期仍可到达草稿、回查且无法发布。不得为此伪造窗口或放宽旧入口。

**地点与规格**　在[原目标入口](../../../../internal/app/listing/application.go)旁提供限该来源和店铺的授权只读查询。普通 Shopify 空规则查询保持原形状和调用量。按 [locations](https://shopify.dev/docs/api/admin-graphql/2026-10/queries/locations) 有界翻页，排除停用及 legacy，保留明确 `isActive=true`、`isFulfillmentService=false`、`fulfillsOnlineOrders=true` 的[地点](https://shopify.dev/docs/api/admin-graphql/2026-10/objects/Location)。返回可继续游标和区分所需最少信息，拒绝丢页、重复游标或无法辨识的候选。不得用名称、首个或默认地点定位。库存增量由客户端仅回传所选 Location GID、服务端选项摘要与逐行来源规格 ID、数量。保存、预览及实际发送前按该店 [location(id:)](https://shopify.dev/docs/api/admin-graphql/2026-10/queries/location) 重读，校验身份、选项显示事实与资格，变更即停。

按 `Variant.SourceID` 唯一对齐当前商品每一行，绑定大小写精确的非空唯一 SKU 和完整选项名值集。禁止按下标、标题或全店 SKU 搜索配对。重复、空 ID、歧义、漏行、多行、无实际规格的合成占位均拒绝。保留原 3 维、30 规格、12 图和载荷上限。数量须显式给出非负整数，至多 2147483647 并服从平台更窄限制。拒绝缺值、负数、小数、越界、类型转换或静默截断。不得平均分摊、复制总量。

## 4. 店主授权、成员权限和服务期

**权限候选**　库存分支使用 `write_products` 加 `read_locations`、`read_inventory`。官方说明[商品作用域可设置嵌套 InventoryItemInput](https://shopify.dev/changelog/posts/inventoryitem-queryable-and-updatable-with-products-scopes)，[地点名称等需地点读取权限](https://shopify.dev/changelog/posts/location-id-queryable-with-inventory-scopes)，[库存层](https://shopify.dev/docs/api/admin-graphql/2026-10/objects/InventoryLevel)需库存读取权限。仅限用户所选店铺及本商品，不能借此浏览全店库存。文档未单独证明 `inventoryQuantities` 在该组合下的实际授权结果。**不预索取 `write_inventory`**，若真实响应要求额外权限，交 Henry 决定并复核影响，不能自动增权。渠道另需原发布授权和当前受控窗口，库存授权与渠道授权互不推出。

- 原 [Workbench 配对](../../../../internal/app/storecenter/shopify_channel_pairing.go)增加显式库存用途，区分仅库存和同时含原渠道许可。仅后者需要命中 #1842 精确窗口。普通、原渠道及 Shopify 发起的安装保持原范围。沿[原配对行](../../../../internal/storecenter/shopify_pairing.go)的 64 位 `state_digest` 分域，库存用 `iv1:`、组合用 `ic1:` 加 60 位摘要，绑定原随机 state、配对键、用途、请求范围和适用窗口。浏览器会话和成员沿原校验。同步覆盖发起、[OAuth](../../../../internal/integration/shopify/oauth.go)、回调、密封关联数据、BFF 确认及旧处理器拒绝，不能把新用途当普通配对。当前 `web/listingkit-ui/src/app/api/shopify/[action]/route.ts` 仅渠道确认回传原 state，两个新用途都要在服务端验证原 state，不能信客户端布尔值。沿原有效期和一次消费规则。
- 仍须 Shopify 店主 `associated_user.account_owner=true`。验签、店主在线授权的 `scope` 和 `associated_user_scope`、当前安装授权均须覆盖该用途，企业有权人员确认本地店铺。配对确认原事务绑定 ShopKey 和 generation，销毁短期材料。已确认行保留用途摘要，实际安装身份取当前授权行。Store 按企业、StoreID、App、ShopKey、generation 唯一核实 confirmed 配对和授权，旧配对、歧义或缺失均不给库存能力。不得把应用拥有的广泛权限当作该店的明确同意。
- [本地权限](../../../../internal/app/listing/authorization.go)要求当前有效企业、操作者、成员、店铺可访问及 Listing、Store、Collection 读取，目标管理和提交按原路径分别验权，实际执行还须 Manage、Submit。原会话归属、来源和当前资产授权逐次校验，后台沿持久操作身份重验。地点和库存仅投影给对原商品与店铺均有权者。消息、通用结果或另一成员不能代领原确认。
- 通过原 Store 目的发放窄句柄。各次读取和实际写入前核[当前安装](../../../../internal/integration/shopify/installation.go)、App、Shop GID、域名、币种、代次、用途及范围，外联前后重验本地绑定。写前核实和发送用同一短效服务端令牌。已知撤权、卸载、重装、暂停或依赖不可读即停止对应能力，晚到结果仍按原尝试和清除屏障处理。原[通知](../../../../internal/integration/shopify/authorization_notice.go)对丢失商品写权限的处理不能证明新增范围有效，必须现场查验。缺新增范围不取消独立获准的普通草稿查询。不得重新签券重发。
- 保留可信店域、禁止跳转、原超时、响应上限和一次发送。不得向模型、日志、浏览器暴露凭据、完整地址、原始 Shopify 响应或内部发送证明。使用业务化报错，按原清除范围处理新增店铺事实与回执。

**计量已定**　[#1613](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1613) 已批准基础草稿及原结果查询免服务期，[Henry 对 #2063 的明确决定](https://github.com/henryxu1008/shuomi-ai-commerce/issues/2063#issuecomment-7677004099)覆盖随新草稿设置首次库存和回查结果，**均免店铺服务期。发布到 Online Store 仍需有效服务期**。为本次草稿核对地点、随新建初始化以及原草稿逐项核对均走原基础草稿用途，不增加 AI 点数、店铺期数、预留、开通、赠送、流水或权益。仅沿[原用途判断](../../../../internal/storecenter/product_execution.go)的 ListingTarget、PlannedUpload、ShopifyDraftWrite / Read。待激活、正常和自然过期可用，缺状态、显式暂停、记录非 active 或无有效连接拒绝。保留真实到期值，禁止伪造。不扩展到独立库存管理或已有商品改写。

原媒体专用试用、其他平台及 Online Store 预览、发布与渠道结果继续用原服务条件。不能以免期读取绕过渠道检查。[原发布绑定](../../../../internal/app/listing/shopify_channel_draft.go)仍严格比较 StoreVersion、ServiceExpiresAt、ConnectionRevision 等。希望连贯发布时，先提示在冻结目标前备好原渠道授权和有效服务，不能代开通。若事后开通或重授权改变绑定，只在原权限内查看已建结果，不弱化校验、不重建商品。

## 5. 从确认到唯一一次创建

1. **冻结目标。** [Target](../../../../internal/listing/record/target/target.go) 的 Shopify 输入增加可选、版本化 `initialInventory`。服务端以可信地点快照、全部来源行、显式数量及固定追踪语义构造[原 Draft](../../../../internal/marketplace/shopify/draft.go)内的不可变内容。规范序按原规格身份和选项名固定，用 Go 类型计算独立摘要，连同原来源、实际版、采用证据、价格配图、店铺绑定进入原记录摘要。既有 `InventoryHash` 指资产，`RulesHash` 指原规则，均不挪用。浏览器提供的摘要仅作比较。
2. **消息和 Target 分事务。** [原阶段](../../../../internal/app/httpapi/ai_workbench_message_listing_stages.go)先按原范围核实数量和地点，再在跨 owner 写前冻结原键和输入摘要，目标仍由[原仓库](../../../../internal/integration/persistence/listing/record/repository.go)在命令事务校验摘要和 head。确定的冻结前校验失败可纠正。保持 #2056 原键意图和单发边界，不能把一般 400 / 409 当作未接受证明。冻结后断线只查原阶段和原命令，同键异内容冲突，不能把其他窗口的目标当本次成功。无回执保持待核实。已冻结的内容变化沿原新消息和重新预览规则，不解冻旧键。
3. **明确确认。** [计划事实](../../../../internal/app/listing/upload_plan.go) → [ShopifyUploadConfirmation](../../../../internal/listing/preparation/upload_plan.go) 展示完整行及地点并纳入 preview hash。仅一个已选来源。[Continue](../../../../internal/listing/preparation/upload_plan_service.go)在原 revision、preview hash、准确选择之外，要求库存按钮回传该版本的 `initialInventoryHash`。普通路径禁止夹带，库存路径缺失或不符拒绝。两个 Chat 入口、消息草稿阶段、直接计划继续和原确认查询同判。消息只传摘要，不扩大既有载荷。原确认重放先比对原请求，不重取最新商品生成新确认。
4. **执行凭据。** 新确认前在事务外复查地点和授权。[原计划事务](../../../../internal/integration/persistence/listing/preparation/upload_plans.go)锁计划和子项，重验原 TargetApproval / head、选择、版本、预览与请求摘要，使用绑定此次输入的预检结果，不在持锁回调里调 Shopify。同事务把接受的库存摘要随原 OperationInput、原操作项及继续回执提交。[worker](../../../../internal/app/listing/operations.go)当前仅传 owner、ItemCommandID 和 RecordID。库存模式须向[上传服务](../../../../internal/app/listing/upload.go)带入原 OperationAccess，复核原确认来源、操作、项、请求键、记录和摘要完全一致。裸上传、其他操作伪造确认或旧调用缺证明均拒绝。已确认但启动结果不明沿原操作查证，仅在原允许状态显式继续同一执行，不能再建操作。
5. **唯一目标。** [原提交](../../../../internal/listing/submission/shopify.go)继续以企业、稳定 ShopKey、稳定 productKey 防重。地点、数量、目标版本、店铺本地 ID、成员、会话、重装和是否设置库存均不拆槽。原 `RecordHash`、`PayloadFingerprint`、`InputHash` 覆盖库存内容。并发不同请求最多一个得到许可。[原上传](../../../../internal/app/listing/shopify_upload.go)首次查到已存回执、竞争后再查及重放三处都要查原 owner、意图键、记录、尝试与指纹。别的请求占槽即阻止创建，只能按授权引导查看原结果，数量相同也不能冒认。
6. **实际送出。** 原 `shopifyDraftFacts` 在图片暂存前后重建有效版本、已采用图片及完整草稿，复验当前 head、用户权限、安装和地点。[Store 转换](../../../../internal/app/storecenter/shopify_product.go)及 wire 均须无损，确认后不能删行、换地点、丢零或降级。沿[原发送事务](../../../../internal/integration/persistence/listing/submission/shopify_effects_policy.go)重验代次和来源保护、目标、claim、epoch、租期及指纹，与[dispatch](../../../../internal/integration/persistence/listing/shopifyguard/dispatch.go)同事务发一次许可。当前保护未安装可跳过登记，本分支必须检查原保护组及角色完整可用，缺失即停。复用已有渠道 schema 校验和保护启用证据，不授予渠道权。外联在事务之外，给创建预留原时限，禁止按 SKU 循环或网络层重试 mutation。

**持久化与装配**　仅扩展原配对用途和已有 JSON 记录的可选字段，保持无库存编码及摘要，沿原校验和大小上限。无新表、DDL、队列、库存执行器或第二账本。原 schema、读写角色、编码、保护、适配器和调用方须一起验证。旧 worker 不能消费新确认，混跑或回退无法证明拒绝时停用该分支并隔离未完成操作，不能把未知字段丢弃后发送。不得借开发验证修改在用库。

## 6. 部分完成、原键回查与并发

**三种证据各自说明什么**　原提交内核只裁定这次创建。回执锚定创建的对象。当前库存每次从 Shopify 重读。不得因库存异常把已建草稿改判成创建失败，也不得以成功的草稿回执推导库存成功。

**首次身份**　库存路径的原创建选择集同时取原商品 ID、状态、来源标识、媒体及 `variants(first:31)` 的页尾标志、变体 ID、SKU、selectedOptions、inventoryItem.id。按全量规格一一匹配，顺序无关。每个远端变体及库存项 GID 都须唯一、类型正确。原 [OfficialReceipt](../../../../internal/listing/submission/official_receipt.go)增可选的内部库存证据，含版本、期望摘要、证据来源、是否能锚定，以及完整时按来源规格 ID 排列的规格身份摘要、Variant GID、InventoryItem GID。沿原商品号和时间。禁止把原始身份证据挂入通用 `receipt.Shopify` 对外投影。

沿 `NewShopifyDraftCompletion / Resolution`、`validateShopifyReceipt`、意图匹配、原完成/核实事务和后续读回同步核验。库存模式的 `ResponseHash` 覆盖商品观察与此证据，且必须与原记录和载荷模式一致。严禁删掉证据后走普通分支。无库存仍用原摘要。完整无错误的创建证据可证明原 DRAFT，但变体集合不匹配时明确保留“身份未核实”，不保存可用的部分映射。不能拿稍后同名同 SKU 的新变体替换原身份。

| 可观察证据 | 原 owner 的唯一处置 |
| --- | --- |
| 发放前确定失败，或有原合同认可的肯定未发送证据 | 按原未发送规则留证。仅原状态允许且用户重新核对确认时可在同槽继续。HTTP 状态、租约过期、进程退出或空查都不构成证明。 |
| 创建响应可信，原商品、来源、DRAFT 可验证 | 先落原回执，随后只读核对。缺一行、未追踪、数量不符、地点停用、图片处理中或查询失败，各自显示，阻止发布。不能为失败行再发一次创建。 |
| 部分响应、GraphQL 错误、userErrors、超时、提交结果不明、响应后落库中断 | 沿[原状态读取](../../../../internal/app/listing/shopify_status.go)保留原尝试和 UNKNOWN。仅查同一 owner、原键、意图、目标、原 shop 的 `productByIdentifier(customId)`。不得用最近商品、SKU、相近时间或其他操作回执替代。 |
| 已有原回执，刷新、重开、多窗口、换成员 | 从[原草稿引用](../../../../internal/app/listing/shopify_draft_original.go)复核授权后按原 Product GID 查。旧代原结果只按既有同店规则读。有新权限也不继承旧发送资格。商品缺失、改动或已发布照实说明。 |

**丢响应后的身份上限**　原自定义 ID 是稳定创建目标，不能单独证明某次请求或当时的变体。沿[原核实事务](../../../../internal/integration/persistence/listing/official/official_resolution.go)在同一锁内检查目标占有、原尝试、组织和成员、原记录、载荷、epoch、同一授权代次的准确 `HasDispatch` 及无竞争效果。原唯一来源定义、安装、来源值和返回对象须可靠匹配，证据不足保留 UNKNOWN。可信正证仅可收敛原创建，不得凭查询把在途发送标为已消退，`ObserveDispatchEnd` 仍需原同步响应。

若创建响应丢失，**首次回查不天然拥有创建时的变体身份**。仅在原目标已绑定覆盖创建至首次核实的同一受控独占窗口证明、发送前已复验且核实时仍连续有效、原商品及完整行身份可一一确定时，才允许把该次完整读回作为映射，标明来源为原键查回。为此可在目标冻结时把第 7 节已有适用窗口的标识及摘要一并绑定，创建前重核。无窗口仍可做独立草稿，不能因此获得发布权。无连续证明时保留可证的原商品结果、标明原行身份未核实，允许查看当前值，禁止据此发布。不得补签、事后改绑或用当前相等推断从未变化。

**逐行核对**　当前 `ReadSelectedShopifyDraft` 成功时只返回本地回执。[原通用结果](../../../../internal/app/listing/publication.go)也不能替代原操作证明。两处均按需接入同一个受权库存读取，公用商品 DTO 不透出私有证据。按原商品读完整变体、原来源、[InventoryItem](https://shopify.dev/docs/api/admin-graphql/2026-10/objects/InventoryItem) 和所选地点。逐行核对上述双 GID、SKU、完整选项、追踪开启及防超卖策略。用 `inventoryLevel(locationId:L, includeInactive:true)` 取 `isActive`、`location.id` 和 `quantities(names:["available"])`，要求原地点有效、层 active、恰一条同名整数并与该行期望相等。[非活动层也可能有数量](https://shopify.dev/docs/apps/build/inventory-management-apps/manage-quantities-states)。不解析[参数化层 ID](https://shopify.dev/docs/api/usage/gids)，不读商品总量代替。在原单次 5 秒、响应 1 MiB 及原操作总时限内整组查询，校验字段存在性、页尾和数据完整性。拒绝缺字段解码为零、重复、截断、额外变体、错店错层、GraphQL 部分错误及限流。缺证据显示“未核实”，不沿用旧的通过结果。

Chat 重开和自动回查不得发起确认、启动任务、产生写许可或修复 Shopify。仅原 owner 可依原合同在核实接口做本地过期裁定和凭正证收敛原尝试，普通消息 GET 只投影。观察可重读，不建立另一个可写库存源。已知映射下的暂时不可读可原键复查。发生数量变化只展示差异，恢复到原值后也必须重验并遵守原确认状态，禁止采用现值覆盖冻结值。

## 7. 发布闸门与无法消除的竞态

- 从[原草稿证据链](../../../../internal/app/listing/shopify_channel_draft.go)反查 receipt → intent → TargetRecord，服务器决定是否必须核库存。原记录丢失、类型或摘要不一致即拒绝。两个 Chat 入口、直接渠道接口、重放和恢复共用此判断，不能通过新建普通目标、去掉客户端字段或复用旧按钮跳过。
- 在[发布预览、确认检查与推进](../../../../internal/app/listing/shopify_channel_publication.go)和[每次实际发送](../../../../internal/app/listing/shopify_channel_execution.go)的 [Store Preview / VerifyWrite](../../../../internal/app/storecenter/shopify_channel_publication.go)合用同一核对规则。现有 preview hash 已含原回执、目标摘要、窗口和期限，因而覆盖冻结数量和已锚定的身份。哈希匹配不能代替实时查询。当前[渠道商品校验](../../../../internal/integration/shopify/channel_product.go)按下标比较规格，库存模式先按原映射重排远端行，再用同一行校验 SKU、选项、价格、配图及库存，不降低原字段校验。首次确认前、激活前、指定渠道发布前分别重读全组，与冻结值比较。每次写前用同一受验令牌，并保留商品内容、价格、选项、图片、自动发布及全部渠道关联、窗口、版本和权限检查。未通过不能发该步许可。
- 已激活但库存漂移时只显示真实激活和未发布状态，禁止第二步和自动反向修改。未开始阶段仍按原确认期限和权限处理。仅[原明确未发送恢复](../listing/chat-shopify-channel-no-send-recovery.md)允许的原别名、激活回执、未发送原因和无 dispatch 证据，可经[重新预览与明确确认](../../../../internal/app/listing/shopify_channel_recovery.go)取得唯一渠道后继，仍逐行核对。已发送未知只查原阶段，不复发。读到 ACTIVE 且指定 `publishedOnPublication=true` 才报渠道成功，随后库存异常分开报告，不能隐瞒已发生的发布。
- **Threat Model / Accepted Risks**　防止错租户、伪造确认、并发重复、旧行替换、已知漂移和不确定结果下的第二写。[激活](https://shopify.dev/docs/api/admin-graphql/2026-10/mutations/productUpdate)和[渠道发布](https://shopify.dev/docs/api/admin-graphql/2026-10/mutations/publishablePublish)没有可附带的库存比较条件。最后一次读和平台接受之间仍能变化，本地锁也不能检测改后又改回。只允许沿[原受控开发店窗口](../../../../internal/app/runtime/currentapplication/shopify_channel_window.go)核实独占操作。原证明须明确覆盖库存、地点、商品、渠道的人工、应用、自动化和可能改变数量的交易活动。用原 AttestationID / WritersDigest 绑定清单，在原受控窗口数据上加仅新分支要求的版本标志（缺省不编码，旧窗口摘要不变），由 Store owner 见证覆盖范围及持续性。仅有同一文件在两个时点的摘要相等不足以证明期间未中断。普通窗口不能默认为已覆盖。失去控制或无法排除并发就不进入发布，不能宣称任意商家环境强一致。无新增已接受风险。

## 8. 必要验证和准入

以下为后续实施验收，**本次均 NOT_RUN**。沿原测试先 RED，再用正常 Chat / BFF / HTTP、真实隔离 Store 与 Product PostgreSQL、原 worker 和 Shopify transport 替身取证。复用 #2059、#2062、#1842 的已验证后段，仅补增量及同根路径回归。

| 测试 | 必须观察到 |
| --- | --- |
| 完整路径 | 同一会话保存自有商品，选非默认地点，三行 34 / 33 / 33，保留图片和价格。确认前零创建，确认后恰一次同步新建、每行追踪且仅一地点。原键重开同一商品，三行实读一致，另行确认才可依次激活、发布和读回。 |
| 输入和平台形状 | 零、未声明、手工修改、边界整数、无选项单 SKU、30 行和配图。错地点、同名、翻页、转为停用或服务商、换店、币种或来源换版、重复和缺行拒绝。断言无更新标识、独立库存 mutation 和自动纠偏。 |
| 并发与故障注入 | 同键同输入重放、同键换量、双窗口异键异地点、普通与库存计划竞争、worker 重入、裸上传、占槽回执冒领。许可事务不明、发送后断线、回执落库失败、空查后迟到、缺 dispatch、旧代冻结及回查身份不足。断言一个槽至多一次可能生效的创建，不能用新键绕行。 |
| 部分完成与渠道 | 乱序正确匹配，等总量错行、同 SKU 重建、层缺失或 inactive、缺零、追踪关闭、超卖、截页、数据带错误均不放行。预览后、激活后、恢复前分别改库存或撤权，断言各阶段准确发送次数、无补写、无回滚。原渠道结果未知和明确未发送分别取证。 |
| 权限及计量 | 两企业、两成员、跨会话、员工 OAuth、目的混用、授权范围变化、重装、暂停、过期、无有效期、旧保护组缺失、旧 worker。无服务期仍可设置首次库存和查回原结果，验证零账本增量、无自动开通。无有效服务期拒绝渠道发布，有效期内仍校验授权和库存。普通无库存草稿和原键摘要、媒体及其他平台保持原行为。 |

**开工与停止点**

1. Henry 已决定单地点首刊目标和第 4 节的服务期边界，计量无待决项。新增两项只读授权用途仍须明确同意，不据此扩大当前应用授权。原指定顾问按[开工规范](../../../engineering/issue-driven-development.md)和[评审清单](../../architecture-review-checklist.md)在准确设计 HEAD 独立评审后记录结论。重点挑战首次身份、作用域、原确认到 worker、稳定防重和发布竞态。按 BLOCKER / IMPLEMENTATION_TEST / BACKLOG / ACCEPTED_RISK / NOT_APPLICABLE 分类。当前仍为 NOT_READY。新增授权用途确认且设计阻塞关闭后，明确记录 IMPLEMENTATION_READY 才可正式实施和隔离验证。
2. 隔离通过后，另行获准的指定开发店才可实证实际授权、非默认地点和零值、原图及规格组合、回执、逐行数量、独占窗口与单渠道行为。需记录准确应用、版本、用途和脱敏证据。无此授权保持 NOT_RUN，不以先改应用或试写作为设计开工前提。若权限不足、层未启用、身份或成本时限不成立，停止受影响能力并返审。
3. 设计评审、实现 HEAD 独立复核及必需 CI、真实验收、合并、部署与公开开通分别取证。不得沿用前次照片、店铺写入或实例许可。
