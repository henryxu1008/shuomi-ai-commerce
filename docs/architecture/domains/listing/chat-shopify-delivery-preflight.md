# Chat Shopify 发布前配送检查与受限系列修复

> Design Basis: **Independent Architecture**  
> 合同标识：**CHAT-SHOPIFY-DELIVERY-PREFLIGHT-v1.0**  
> 产品依据：Henry 于 2026-12-14 在指定顾问会话批准先设计、独立评审，再本地开发；本轮仅登记本设计草稿、评审结论和一个专项执行 Issue。  
> 源码核对基线：`b6b8fc313d671851a4efca08c03cf92719977bd0`。  
> 本文是增量设计，不是已实现或已部署声明。准确文档提交的独立评审及正式开工结论由关联执行 Issue / 设计 PR 记录；允许的实施上限为本地代码与合成隔离验证，应用代码不得推送。真实权限、店铺读取/写入、环境变更、合并、部署均未授权。

## 1. Product Outcome、范围与原依据

在同一 Chat 的**本次新 Shopify DRAFT**上，用户明确目标市场/目的地区域，系统在发布前按每个 SKU 核对原库存地点与现行配送配置。发现有证据的问题时解释原因及可行下一步；只有用户明确确认的那一个修复才可执行。修复后重新读取并核对，最后仍需**独立确认 Online Store 发布**。

本片交付的是有边界的**配送配置检查**，不是结账报价、履约承诺或“保证能买”。历史用户报告的“库存有量、已发布却加购不可用；加入既有系列后可加购”说明必须补此检查，但不能证明 API、权限或本设计已在该店验收。既有已发布商品只能按另行授权只读观察；不得撤销发布、撤销系列成员关系、重写库存或另起购物车/试单。

适用原合同：

- [首次单地点库存](../marketplace/shopify-initial-inventory.md)、[#2063](https://github.com/henryxu1008/shuomi-ai-commerce/issues/2063)：原 SKU/变体/库存项映射、首刊数量、不覆盖既有变化、草稿及库存免费边界。
- [Chat Shopify 发布](chat-shopify-channel-publication-candidate.md)、[消息来源](chat-listing-message-origin.md)、[明确未发送的发布恢复](chat-shopify-channel-no-send-recovery.md)：原消息、原草稿、独占窗口、服务期、确认、原键及 UNKNOWN。
- [#1842](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1842)、[#2064](https://github.com/henryxu1008/shuomi-ai-commerce/issues/2064)仅作为现有消费入口和相邻交付，不扩写其范围。
- [项目事实边界](../../project-boundaries.md)、[目标架构](../../project-target-architecture.md)、[当前 UI 权威](../../../product/final-ui-ia-authority.md)、[Issue 驱动开发 §3.1](../../../engineering/issue-driven-development.md#31-派工前设计准入)。沿原 Chat 结果卡/预览，不新增菜单或通用配送中心；实现交接时记录实际使用的原型版本。

### Must

1. 真实读取来源、准确 API 版本、当前授权和完整性可核；库存、旧 profile、已发布状态、fixture 均不能替代配送配置证据。
2. SKU 逐项结论可解释；必要信息不可判定时阻止本片发布入口，不设“忽略后继续”。
3. 修复仅对一个原新草稿，向一个已验证的既有纯手选系列源增量加入该商品；先确认、最多一次发送、按原身份恢复。
4. 修复与发布双向持久互斥；保持原独占、撤权、服务期、版本、原键和 UNKNOWN 规则。
5. 重开只读；修复完成不自动发布；不改变原文案、图片、人工录入、研究/选品及其他平台能力。

### Out of Scope

不新增模型或 Agent 推理，不创建/更改市场、配送区域、运费、承运人、地点、库存或系列规则；不创建系列、不批量加商品、不移除成员、不回滚已发布商品。不做订单、购物车/结账写入、订阅商品、B2B、多仓路由、持续同步、全部 app 配送规则解释或通用运费引擎。不自动获取 OAuth scopes，不改变价格/免费政策，不改 #2074 或其他业务。

## 2. 已核代码与实际缺口

以下是固定基线的源码事实，不是现场可用性：

| 原接缝 | 已有行为 | 本片增量 |
| --- | --- | --- |
| `internal/app/listing/shopify_channel_publication.go` | Preview / Confirm、原库存检查与确认窗口 | 增加配置检查及冻结其上下文；发布前重验 |
| `internal/app/storecenter/shopify_channel_publication.go` | 当前安装、成员、绑定及写入窗口验证 | 原 Store 边界内的配送读取/系列修复用途与窄授权 |
| `internal/app/listing/shopify_channel_draft.go` | 原 Receipt → Intent → Target、写入时精确 Merchant 比较 | 复用；不为新 scopes 弱化旧冻结比较 |
| `internal/app/listing/shopify_channel_execution.go` | 原意图/尝试/发送许可/回执，许可后失败 UNKNOWN | 新修复动作消费同一 owner，不冒充 activate/publish |
| `internal/storecenter/product_execution.go` | 免费用途仅 listing target/planned upload/Shopify draft；渠道仍验服务期 | 配送检查/修复按渠道准备目的，不能借免费草稿用途 |
| `internal/integration/persistence/listing/official/official_schema.go` 与原 submission/guard | kind、action 与 dispatch 约束只覆盖既有动作 | 窄增量允许新修复动作；不能声称现有 schema 已支持 |
| `internal/aiworkbench/message_listing.go` | transfer/target/plan/draft/publish 冻结阶段 | 增加准确的修复阶段引用，不复用 publish key |
| `web/listingkit-ui/src/components/workbench/ai-workbench/chat-shopify-result.tsx` | 发布后提示检查市场/购物车/配送 | 发布前展示检查、单项修复确认及原结果回读 |

当前 Shopify adapter 未提供此次 Markets 配送读取和系列更新。当前发布 guard 中的 MARKET 渠道关联是渠道防误发检查，不能当作目的地市场解析，也不得放宽。

## 3. Shopify Admin 2026-10：可读事实与明确限制

固定请求到 `/admin/api/2026-10/graphql.json`，核对实际响应 `X-Shopify-API-Version`；版本被替换、字段不支持或关键 GraphQL 错误均不得静默退回旧语义。[S1]

先读 `shop.features.marketDrivenShipping`。为 true 时，现行商家配送来自 `Market.delivery.shipping`；旧 merchant-owned `deliveryProfiles` 的 zones/rates 在结账不生效。App-owned profiles 仍可能参与，不能遗漏。[S2]

本片支持：**无市场匹配歧义的 B2C 地区市场、一个原库存地点、普通需要配送商品、可完整解释的商家固定费率/金额分段、明确系列条件**。数量/规格数沿原商品上限，不把本次三个 SKU 写成产品限制。

- `Market.conditions.regionsCondition.regions` 确定地区条件；库存出货地点来自 rate group 的 `originLocations`，不是 `Market.conditions.locationsCondition`。
- `shipping == null` 时沿已完整读取的单一路径继承父配置；无父则按官方默认不配送。多父、重叠市场、channel/company 等未支持条件、继承不完整或关系变化返回不可判定。不得把 `marketsResolvedValues` 当成配送/有效市场解析器。
- `shipping.isEnabled=false` 可以报告该已解析市场关闭配送，含 app-managed options；为 true 后读活动选项和 **每一个实际 rate group 内**的地点/系列条件。
- `conditions.collections == null` 按全部商品解释。空 `originLocations` 没有同等官方语义，不能自行解释为全部地点。不得将多个组汇总的地点和系列做笛卡尔积。[S3]
- 固定费率可以作为规则匹配证据。金额分段只在同币种、合法金额、分段并集覆盖非负金额域时用于本片配置 gate；否则只显示实际分段和缺口，不猜购物车金额、汇率或最终运费。满额免邮不等于当前购物车免邮。重量、实时承运人等必要条件未支持时不可判定。
- `Location.isActive`、`fulfillsOnlineOrders` 及原精确 inventory level 是独立证据；`shipsInventory` 已是 legacy，不能单独当配送准入。[S4]

### App-owned 覆盖的窄守卫

本片不实现 app 运费计算。若要给出纯商家配置的可通过结论，须在同一原独占窗口内完整分页读取：

- A：未加 `merchantOwnedOnly` 过滤的全部 profile IDs/versions；
- M：`merchantOwnedOnly:true` 的全部 profile IDs/versions。

两组完整、无错误、前后稳定且 A=M，才可记录“此次枚举未观察到非商家 profile”。这是基于官方过滤语义的**有时间范围的集合推断**，不是 Shopify 原子快照或永久无 app 证明。A−M 非空、缺读权限、分页不全或变化，本片配置 gate 为不可判定；不凭单个 variant.deliveryProfile 或 coversAllItems=false 排除其他 app 的覆盖。不读取旧 merchant 费率作替代。[S5]

读取调用数、分页量、响应字节和 deadline 必须受原 transport/操作预算约束；未完整读取即停止推断，不无限分页/轮询。

## 4. 目标市场、逐 SKU 输出和发布 gate

用户在原 Chat 卡片选择**由服务器按当前店铺读取的目标 Market ID 与目的地国家/必要行政区**。已选上下文可预填，用户在发布预览中核对。不能从 USD、店铺注册地址、浏览器地区或数组第一项默认目标。单选市场不消除 Shopify 实际匹配的歧义；相关地区市场/父链须完整核对。无需收集姓名、街道或客户地址；若必须靠本片不支持的邮编/买家上下文才能判断，则停止并说明。

服务器冻结/回传原企业/成员、消息、草稿回执、Product ID、精确 variant/InventoryItem IDs、原 Location ID、Market ID、地区、规则/系列源 ID、实际版本、观察时间/完整性及规范化摘要。前端不能提交“已通过”或任意 GID 作为可信事实。

每行以原 SKU、选项和稳定 remote IDs 对应，检查：

1. 同一原商品的变体及库存项身份；保留原 tracked / DENY、原初始库存回执和变化不覆盖检查。
2. 原选定地点仍有效，实际可用量可读取且满足至少一件的可售检查；不合并别处库存，不写数量。
3. 目标市场、继承链及配送开启状态。
4. 同一个活动 rate group 的地点、系列成员和金额/条件覆盖。
5. 证据是否完整、新鲜，是否存在本片无法排除的 app 依赖。

| 技术投影（内部） | 用户看到 | 对本片发布的意义 |
| --- | --- | --- |
| 配置 MATCHED | 此时已找到与该 SKU、地点、目的地匹配的配送规则，列规则和观察时间 | 全部 SKU MATCHED 且原发布 guard 均通过，才可取得单独发布预览 |
| 配置 BLOCKED | 已证实的缺项/矛盾，如市场关闭、选定地点无库存、完整规则下未加入必要系列 | 给准确下一步；不发布 |
| 配置 UNDETERMINED | 缺某项权限、市场不明确、来源/分页/规则不完整或变化 | 说明缺什么；不发布，不让用户把未知确认成成功 |
| 结账 NOT_TESTED | 本次只核对配置，未验证实际报价、加购或结账 | 与配置 gate 分开；不假称完整可配送，也不要求创建购物车才算配置通过 |

`merchantRuleEvidence=MATCHED` 而 app 覆盖等必要依据未知时，**配置 gate 仍为 UNDETERMINED**。结账 NOT_TESTED 属本片未作的验证，不等于必要配置证据未知；两者不能混用。

没有匹配规则不总能断言“全店无配送”：若 app 覆盖不可读，只能说“未找到可确认的商家规则，其他规则尚未核实”。替代方案为提示有权人员到受信店铺后台核对/修正后重新读取；本片不以截图、人工勾选或浏览器自动化代签未知。

## 5. 权限、租户及原服务期

读、修复、发布是三个不同用途；能力显示、后端入口、当前成员与发送前必须一致验证。沿原 Store owner 记录/核验本次用途及同一安装代次，不能只因 token 含 scope 就认为用户已同意。

- 商家配送/市场需 `read_markets`；商品/系列需原 `read_products`；真实库存需 `read_inventory`（该 scope 亦可满足所用 Location 字段，不额外强求重复 scope）。App-profile 排除读取还需可验证的 shipping 读取能力，首选 `read_shipping`。实际权限/字段完整性是后续只读预检条件，不是本轮已授予权限。[S3][S4][S5]
- 本片不申请 `write_markets`、`write_shipping`、订单或客户权限。
- 修复需当前 `write_products`、Shopify 操作用户有更新系列的权利、套餐/接口允许，另有本次单商品入系列的明确业务确认；既有“可建草稿”许可不自动涵盖此用途。[S6]
- 保留 Shopify OAuth `associated_user.account_owner=true`、当前企业有权人员确认配对、当前有权成员确认具体动作；核对 app、稳定 shop、企业/成员、安装 generation、撤销/待核生命周期。
- 新用途不得修改或弱化已整值比较的 `ShopifyBinding` / Merchant 冻结语义。重新授权造成安装/连接/StoreVersion 变化时，旧冻结写意图仍受原守卫；不得为它改日期/代次或伪造旧值。未来试用应在新草稿冻结前完成所需准确授权。
- **草稿上传、初始库存与原草稿回查仍免店铺服务期；Online Store 渠道发布及本片的渠道准备检查/修复沿原有效服务期检查。** 不新增费用、扣期、模型调用或点数预留。不能用免费 inventory/draft purpose 绕过渠道服务期。历史回执按原权限回读，撤权后的新平台读取/写入拒绝。

真实 scopes 和用途确认尚未授权；源码/合成验证不需要先去改真实 app 或安装。

## 6. 受限修复：只加入当前商品

仅在以下条件同时成立时展示可确认的自动修复：

- 原确切 DRAFT 未被激活/发布，无已存在的在途或 UNKNOWN 修复/发布；当前商品、版本、店铺及来源仍通过原守卫。
- 服务器从该市场适用 rate group 找到一个既有 Collection ID，其对应地点正确；加入这个系列足以解除**已证实的系列成员缺项**，其他必要条件已可判定。
- 本片只接受一个来源：`CollectionConditionsSource`、`targetType=PRODUCTS`、`shareable=false`、`app==null`、无 inclusion 条件、无 exclusion 条件或手选排除。完整读取，拒未知/共享/app-owned/复合/子系列/变体来源。此为本片限制，不是 Shopify 的通用“手动系列”定义。
- 该系列为原已存在且未向渠道公开的受信对象；来源、公开状态及摘要发送前复核。未公开不代表完全没有其他业务影响；确认页明确“将此商品加入既有系列，相关既有规则将据此适用”，不承诺只有运费受影响。
- 用户看到当前商品、系列、市场、地点、受影响 SKU、既有费率规则、实际缺项和明确的单一动作，再确认。多个候选不擅选；不能用系列名字关键词或前端传来的 URL/GID 认领。
- 若已成员匹配，返回“当前已满足，无需执行”，不发送，也不冒认为本请求曾成功。

2026-10 使用原 adapter 的窄新操作：`collectionUpdate`，唯一允许的变化是：

```graphql
collectionUpdate(collection: {
  id: $collectionId,
  sourcesToUpdate: [{
    condition: {
      id: $sourceId,
      inclusion: {
        selectionsToAdd: [{productId: $currentProductId}]
      }
    }
  }]
}) {
  collection { id updatedAt }
  job { id }
  userErrors { field message }
}
```

不得携带 `variantIds`、创建/删除 source、规则/排除/标题/发布设置或其他商品。不得替换完整成员列表。旧 `collectionAddProducts` 已弃用且并非可盲目重发的幂等接口；`ruleSet==null` 或 `sortOrder=MANUAL` 均不足以判定可修复。[S6][S7]

成员读回使用 2026-10 的 `Product.inCollection` 与 `Product.variantsInCollection`：前者 true 且后者业务性 null 表示整商品成员；后者为 connection 时完整分页逐 variant 核对。字段错误不当作业务 null。不得使用仅 2027-01+ 的成员 API。[S8]

本片不提供修复撤销，也不自动恢复用户后来删除的成员关系。若已成功后又变动，保留历史成功，当前检查显示不再匹配；不换键再次加入。

## 7. Owner、调用路径和最小持久化增量

| 责任 | 唯一 owner / 路径 |
| --- | --- |
| 商品版本、SKU、素材及采用 | 原 Product / Source / Catalog；只读取，不复制成配送商品 |
| Shopify 当前市场/规则/成员/库存 | Shopify；Store 给有权、带身份和时间的观测，不建本地规则主库 |
| 规则解释 | 原 Marketplace Shopify 领域的确定性验证器；无模型 |
| 原草稿、修复意图、发送/UNKNOWN/回执 | 原 Listing official/submission 持久 owner |
| 授权、凭据、当前安装与独占许可 | 原 Store Center；adapter 仅按受信材料调用 |
| 消息及准确业务引用 | 原 Workbench message listing owner；不是另一套修复执行状态 |

调用链：原 Chat 卡/BFF → 原 HTTP 身份和消息绑定 → Listing 配送预览/确认 → Store 当前材料与受限读取/写许可 → Shopify 2026-10 adapter → 原 Listing 回执；当前应用仅装配依赖，前端只投影。

必要窄修改：

1. 原 Listing 新增明确的配送成员修复 kind/action 及对应 payload、validator、serializer、dispatch guard；复用 OfficialIntent/Receipt、ExecutionAttempt、target fence 和原 send permit。修复不伪装成 activate/publish。
2. 原 Workbench 增加单一 `delivery_repair` 阶段，沿原会话锁/CAS 在任何跨 owner 写入前冻结消息、原请求键、规范化输入摘要及精确原草稿引用。既有五阶段语义不重写；published 消息仅观察。
3. 原阶段只持引用；Listing 为动作唯一事实源。Workbench 已冻而 Listing 未见时，只显示原请求尚无回执，GET 不创建、不发送。仅尚有效的原明确确认 POST 可按相同冻结输入进入原 owner 仲裁；换窗口/换消息/换随机键不能重建效果。
4. Listing 的新发布预览/确认在原冻结载荷里携带版本化的目的地区域与配置检查摘要；旧字段缺省保持旧 JSON/摘要和历史读取。旧在途/已发/终态不补写、不重新解释、不套新格式重放。新功能启用后的新发布不得走“缺字段的旧协议”规避检查。
5. 原 Store 配对/用途材料增加本次受限读/修复准入；独占证明增加所依赖的市场/配送/系列写入范围。不能由浏览器提供可信 purpose，也不建另一套店铺身份。
6. 对现有 kind/action/阶段约束和限权确有安装增量。由**原 owner 的显式保留库安装入口**实现，准确目标库/owner/角色、事务、锁、幂等/no-op、漂移拒绝和原数据保护均测试。禁止启动 DDL、重跑空库初始化、凭现有表存在宣称已就绪。不新建通用工作流或第二回执表来绕开约束。

## 8. 身份、并发与首次发送

本片每个原新草稿至多一个已冻结的系列加入动作。服务器以**企业 + 稳定 shop + 原 Product ID + 此修复用途**确定 canonical effect identity，冻结唯一 Collection ID / Source ID；原消息 key 是别名，不能创建第二次效果。同键异载荷、其他系列或其他原草稿上下文冲突。重新绑定/换成员不重置原身份。

在首次可能外发前，原 owner 必须原子持久化：原 intent/action、租户/成员与原消息别名、原草稿/版本/绑定、固定 product/collection/source、目标市场和地区、规范化输入/证据摘要及算法版本、确认期限/独占窗口引用、原 attempt/fence 和发送仲裁所需事实。缺任一步，不释放发送许可。

**修复与发布的双向持久互斥必须补齐：**

- 两者采用不同正确的 action/subject；原 target fence 按 subject 排他，因此不能声称已有锁天然覆盖两者。
- 在原持久 owner 同一产品的既有事务锁边界内，双方都检查并持久认领此商品活跃修复/发布的互斥资格；竞争只能一方获准。锁提交前记录胜者，外部发送期间依靠持久记录，不靠进程内 mutex 或已结束的数据库事务。
- 修复 pending/job/UNKNOWN 阻止新发布；发布主意图、activate/publish 已认领、在途、UNKNOWN 或已成功阻止新修复。预览检查先于发布主意图的冻结，避免已知配送缺项先占住发布再死锁修复。
- 独占窗口到期不清除 UNKNOWN/job 占用；迟到结果按原身份收敛。用户不能“重置”来解除。
- 原 Store 独占窗口需覆盖本次依赖的商品、库存、系列源、市场/配送配置和外部写入者；写前、取得许可及发送前重验。它是原受限试用合同，不是全店永续锁。无法取得有效排他证明则修复不可执行。
- 官方更新没有本操作可用的远端 CAS/idempotency 参数。前后观察摘要不声称远端 CAS；不得仅凭本地锁放任后台/其他 app 并发改源。本片只能在原排他证明成立的短窗口发送一次。

同一商品不同 Chat/浏览器/成员/随机请求键的竞争必须覆盖；不同企业或不同 shop 不串占用。所有权失败、撤权、安装代次或 source/market/config 漂移均在发送前停止。已发后不能用撤权或本地异常解释为“未发送”。

## 9. 部分完成、结果不明与恢复

原持久 owner 继续持有状态，状态名称按现有枚举映射；以下是必须满足的业务语义：

| 情况 | 必须行为 |
| --- | --- |
| 明确在发送许可前拒绝 | 留原未发证据；不计成功、不自动补发；原精确确认仅在原合同允许且仍有效时继续 |
| 持久化/响应丢失，是否认领不明 | 按原 key 查；不存在回执不证明无在途请求；GET 不发送 |
| mutation 返回原 job | 保存该 job/请求关联，只读查询同 job 及成员状态；未完成不发布 |
| HTTP 成功但 userErrors/回读缺失 | 不直接成功；未能证明完全未执行时 UNKNOWN |
| 许可后超时、响应丢失、进程退出或回执落库失败 | UNKNOWN，不换键、不重发、不重建草稿、不解除产品占用 |
| 原准确成功响应已持久，或原准确 job 已完成，且新鲜成员/源核对一致 | 原 owner 才可记录修复完成；不自动发布 |
| 仅观察成员当前为 true，原响应/job 因果证据缺失 | 可报告“当前系列条件已满足，但本次操作结果仍待核实”；不得冒认本次成功或释放 UNKNOWN 发布限制 |
| 当前成员仍不存在 | 不能证明原请求未到达/未执行；UNKNOWN 保持 |
| 来源/权限/成员关系后来变化 | 保留历史，当前拒绝继续；不回滚、不补偿、不再次加入 |

迟到的原响应或可核实的原 job 是恢复依据；无法恢复原因果证据时保持 UNKNOWN，本片不发明新重试/人工清除协议。读取可以观察原结果，不能在名为 GET 的路径领取新发送许可。现有通用 Result/ResolveOfficial 带正证据对账语义，新增纯诊断读取不得未经区分调用其变更分支。

每个修复 intent 最多一次实际 mutation，SDK/BFF/HTTP 通用重试须对该 mutation 禁用。读取可沿原有界回查策略；429/超时不增加写次数。

## 10. 修复后复核与原发布保护

修复完成后，重新读取**所有 SKU**库存、市场/继承、有效商家规则、app-profile 守卫和系列成员。所有必要条件匹配才生成新鲜发布预览；旧预览因修复或任何依赖变化失效。

发布确认独立绑定原商品、Online Store Publication、目标地区、检查摘要和新鲜原 Store 窗口；沿原 Confirm、VerifyWrite、send permit 在两项原发布副作用之前重验。若 activate 后配置漂移/读取失败，停止剩余 publish，保留原部分完成/明确未发或 UNKNOWN；不得回滚激活或重发。原已批准 no-send 恢复仍只消费其准确旧证据，新增协议的后继也要满足本片配置检查，不能借恢复绕过 gate。

配置观察不预留库存、不保证之后库存不会变化；原精确库存冻结与“不覆盖已有变动”继续有效。发布成功后原回查只报告原结果与新观察，后续配置变坏不重写历史成功，也不自动撤销/修复已发布商品。

## 11. UI 与开关

原 Chat 预览增加“目标市场与配送检查”区域：市场/地区、原库存地点、逐 SKU 数量与规则、检查时刻、问题和下一步。技术 UNKNOWN 显示“尚不能确认”及缺项，保留原业务反馈编号；不给业务用户展示 SQL、内部枚举或堆栈。

“检查配置”只读；打开/重开可按有权、有界策略重新查询，不执行修复或发布。“确认加入此系列”准确说明一个副作用；修复中/未知只提供原操作回查；完成后显示“重新核对并确认发布”，不会联动提交。保留用户市场选择；切企业/成员清理展示并重新验证，不串用旧预览或确认。

新能力默认关闭；读取、修复与发布用途分别验证。关闭开关禁止新准备/派发，已有记录仍按原身份/权限可读；不关闭原草稿、库存、Chat 新品或其他功能来启用本片。直接请求、旧客户端、BFF 和 UI 都不能绕开同一服务器 guard。

## 12. 隔离验证与独立工程复核

复用原普通 Chat HTTP/BFF、隔离 PostgreSQL、Shopify transport 替身与原发布/库存测试；不重做已不变的整套工程或真实试单。以下为本片 **IMPLEMENTATION_TEST**：

| 组 | 必要正反例 |
| --- | --- |
| 真实 API 形态 | 固定 2026-10 出站 query/mutation/响应版本；市场配送启用与 legacy 分支；mock 形态与官方字段一致，不能当真实店能力证明 |
| 地点/目的地/系列配对 | 合成三 SKU 34/33/33，L2 库存、L1 全店规则不能满足 L2；L2 仅 C 系列规则，未加入阻断，加入后逐 SKU 匹配；规则组不得交叉拼接；非三个 SKU 亦按原上限工作 |
| 市场与证据完整性 | 国家/必要行政区、单父继承、无父/关闭、重叠/多父/不支持条件；分页截断、未知 enum、读错误、app A−M 非空、列表变化均不可判定；不误用旧费率/shipsInventory |
| 系列范围 | 整商品/变体成员分页；已满足 no-op；混合/共享/app-owned/排除/公开系列/任意 GID 拒绝；准确 delta 只有一个 product，不替换列表 |
| 权限/服务期 | 跨企业/成员/店/shop/generation、撤权、缺 read_markets/read_shipping、只具草稿用途拒绝修复；免费草稿/库存保留，过期服务期阻止渠道准备/修复/发布，无新扣费/模型 |
| 并发 | 两标签同键、异键、不同消息/成员，repair 对 repair / activate / publish 双向竞争；事务后崩溃、窗口到期不释放 UNKNOWN；外部源变化拒绝发送 |
| 部分完成/UNKNOWN | job 延迟，HTTP200+userErrors，许可后断线、落库失败、迟到响应、成员 true 但原因果证据缺失、成员 false、旧 key 缺失与迟到 POST；mutation 至多一次，GET 零 mutation |
| 复核/发布 | 修复只使预览失效，单独发布确认；修复后库存/规则变动阻断；activate 后配送变化不继续 publish，原 no-send/UNKNOWN 规则保留 |
| 持久/安装/保全 | 原 owner 非空保留库准确安装、错库/错 owner/role/漂移拒绝、幂等、事务失败回滚、并发；旧回执字节/摘要、原 Product/Store/账务/其他平台不变 |
| 真实用户界面 | 正常 Chat 路由、刷新/后退/切企业/多窗口、可访问性及窄屏；已发布样例无修改按钮，不以截图替代行为验证 |

独立工程 Reviewer 对准确应用增量复核真实消费路径、出站报文、数据库互斥及故障结果；实现者自检不替代独立验收。Must 未通过仍阻止相应切片交付，分类为 IMPLEMENTATION_TEST 不等于可忽略。

## 13. 实施、真实试用与停止条件

本设计准确版本的独立评审无 BLOCKER 后，指定顾问可在执行 Issue 标记 **IMPLEMENTATION_READY（仅本地代码与合成隔离）**。一个执行 Issue、一个实现 Writer；登记不自动派工。应用修改留本地，本轮只远端交付本设计文档与记录。

以下阻塞**现场/真实试用**，不要求先操作真实环境来证明可以编码：

1. 准确实现版本通过独立工程复核和适用检查；核对当时 37544 的全部保留能力/数据及并行任务，获得明确环境更新窗口。
2. Henry 另行明确实际店铺、读取用途与 scopes、目标市场/地区；由原 Store 授权流程验证。不得把本设计注册当成扩权批准。
3. 真实只读验证 shop feature、API 版本、权限、市场/规则/profile/系列源及当前绑定。若实际店不落在本片支持范围，停止该现场路径并给准确原因；不自动切旧 API、授更多权限或修改店配置。
4. 原已发布商品只读验证，绝不撤回或重放。将来要验真实修复，必须另行授权一个确切未发布新草稿、一个系列、一个动作、原独占窗口；本轮没有这项授权，也没有购物车/结账试单授权。
5. 真实发布仍需有效服务期、当前原权限、全 SKU 配置 gate、新鲜独占证明及**独立用户确认**；不能把修复确认当发布许可。

本片无需 Henry 再作价格/计费/供应商选择。真正的后续选择仅是具体真实读取/修复/环境窗口及目标市场；若要支持 legacy/app 规则、未知时人工放行或更宽修复，则为范围变化另行决定，不能由 Writer 临时补成通用能力。

## 14. Legacy decision 与事实权威

**Legacy decision: EXTEND current owners; RETAIN valid frozen history.** 不新增旧系统兼容层、双写、同步配送主库或模型计划器；现有 Product、Store、Listing 和 Workbench 仍各持原事实。新增观察是带时间和来源的原操作证据，不成为 Shopify 配置的替代权威。旧消息/意图/回执不迁移重算；新格式仅作用于新准入动作，旧已发/UNKNOWN/终态不被改写。

本片局部新增发布前检查和系列加入确认，未替换原草稿、库存、发布、计费、身份及恢复合同。发现准确代码/官方 API 与本文 Must 冲突时，仅停止受影响片段并交原设计者裁定，不推导新权限或扩大范围。

## 15. 官方公开依据（核查日 2026-12-14）

以下支持供应商能力/字段，不证明特定店铺权限或真实运行；部分版本 URL 被官网规范化到 latest，核对时页面标注为 2026-10 latest。实际调用仍必须验响应版本。

- [S1：2026-10 release notes](https://shopify.dev/changelog/release-notes/2026-10)；[API versioning](https://shopify.dev/docs/api/usage/versioning)。
- [S2：market-driven shipping 升级](https://shopify.dev/docs/apps/build/orders-fulfillment/market-driven-shipping/upgrade-your-app)；[Market-driven delivery 公告](https://shopify.dev/changelog/posts/market-driven-delivery-profiles-admin-api)。
- [S3：Market](https://shopify.dev/docs/api/admin-graphql/2026-10/objects/Market)、[MarketDeliveryConfigurations](https://shopify.dev/docs/api/admin-graphql/2026-10/objects/MarketDeliveryConfigurations)、[DeliveryRateGroupConditions](https://shopify.dev/docs/api/admin-graphql/2026-10/objects/DeliveryRateGroupConditions)、[DeliveryValueBasedRate](https://shopify.dev/docs/api/admin-graphql/2026-10/objects/DeliveryValueBasedRate)。
- [S4：Location](https://shopify.dev/docs/api/admin-graphql/2026-10/objects/Location)、[InventoryLevel](https://shopify.dev/docs/api/admin-graphql/2026-10/objects/InventoryLevel)。
- [S5：DeliveryProfile](https://shopify.dev/docs/api/admin-graphql/2026-10/objects/DeliveryProfile)、[deliveryProfiles](https://shopify.dev/docs/api/admin-graphql/2026-10/queries/deliveryProfiles)、[app-owned coversAllItems](https://shopify.dev/changelog/posts/admin-graphql-api-now-supports-app-owned-delivery-profiles-that-cover-all-shippable-items)。
- [S6：collectionUpdate](https://shopify.dev/docs/api/admin-graphql/2026-10/mutations/collectionUpdate)、[CollectionUpdateInput](https://shopify.dev/docs/api/admin-graphql/2026-10/input-objects/CollectionUpdateInput)、[CollectionUpdateSourceTargetInput](https://shopify.dev/docs/api/admin-graphql/2026-10/input-objects/CollectionUpdateSourceTargetInput)、[CollectionUpdateSourceInclusionInput](https://shopify.dev/docs/api/admin-graphql/2026-10/input-objects/CollectionUpdateSourceInclusionInput)。
- [S7：新 collection 模型公告](https://shopify.dev/changelog/posts/new-collection-model-and-apis-now-available)、[官方迁移指南](https://shopify.dev/docs/apps/build/product-merchandising/products-and-collections/migrate-to-flexible-collections)。
- [S8：Product 的 inCollection / variantsInCollection](https://shopify.dev/docs/api/admin-graphql/2026-10/objects/Product)、[2027-01 新成员读取公告](https://shopify.dev/changelog/posts/read-variant-scoped-collection-membership-with-memberships)。
