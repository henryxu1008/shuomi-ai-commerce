# Shopify 草稿上传已采用商品图片

> **现行新建草稿图片交付合同。** 原 #1634 三图/六规格及 #1644 十二图扩展已交付；#1648 已合并，[36522 新建草稿 12 图、6 规格实际读回与用户验收](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1644#issuecomment-7302635250)。原 #1634 准入见 [原固定合同与证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/domains/marketplace/shopify-draft-approved-image-transfer.md#L3-L3)。创建只用原一次性创建目标；更新已有稿沿 [#1639 同步合同](shopify-draft-image-sync.md)，不互借许可，不表示正式环境开放。

## 已知运行证据

原冷令牌探测 5.708 / 5.539 秒及限定 10 秒客户端的依据见 [原固定合同与证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/domains/marketplace/shopify-draft-approved-image-transfer.md#L7-L7)；保留原上游 deadline、禁止跳转、一次申请失败的原反馈和安装权限检查。

## 业务、事实和授权

- 编辑者从当前商品的已批准图库选图，可为每个变体显式选择同一图库的一张图。沿现有 Shopify 售价表单、保存目标、准确核对和明确确认。绑定和图片顺序进入同一目标及摘要。没有显式变体配图时保持旧行为。拒绝空缺以外未选入图库的引用、不同版本和跨租户的库存。变体与图片不会从自由文本或颜色推断。
- Asset owner 持有商品、来源版本、采用清单及生成工件证据。Listing 继续读取当前库存、核对原目标和对应商品。选中的生成图通过当前 Image Agent 的 GeneratedMaterialReader 读取已有发布工件，核对准确对象键、租户、原任务、槽位、SHA-256。直接公开 URL 的既有产品媒体路径复用。生成图无法取得批准字节时停止，禁止把本机地址交给 Shopify。
- Listing → 既有 Store Center 实时核实同一企业、店铺、安装、代次、币种和权限 → Shopify adapter 暂存已批准字节 → 重核原业务资料与当前 Store 权限和 Shopify 安装 → Listing 原事务取一次性 SendPermit → 原 productSet 创建 DRAFT，并带同一图库对应的变体文件。最终令牌、回执、状态及幂等责任沿原合同。跨境数据只向该安装返回且限定为 Shopify 官方暂存端点，应用令牌仅发往已验证的 Shopify Admin 域名。
- 正式保存仍固定源图片身份及其内容摘要。供应商临时地址、签名、返回表单、字节及读取凭据不写持久状态或日志，不进入稳定创建意图。关闭业务模型与数据的旧路径保持旧 payload 形状。无需库迁移、新表、新权限、新后台任务或通用对象代理。
- 短期字节暂存只在 API 和 Worker 同时启用既有隔离生成地址、生成地址一致且经 Shopify 检查为开发店的组合注入。刊登和图片智能体使用同一有权的 Asset owner 和相同商品版本。合成隐私排空和真实清除组合均不接入暂存，这轮不将既有商品创建排空证据扩展成图片传输排空。复用现有生成工件 reader、应用配置和隔离店铺。禁止公共中转站、对 Shop 凭据放宽验证及其他试用的商品写入。

## 暂存与重试

- 只使用 Shopify 的 stagedUploadsCreate 和照片 multipart，与现有 Shopify productSet.files / variants.file。暂存仅使用实测的固定 Shopify 存储端点 https://shopify-staged-uploads.storage.googleapis.com。2026-11-25 已从原店官方接口验证根路径 POST、相同 host 的暂存引用及 Google V4 签名表单。要求精确文件名、签名表单 key 和返回引用路径一致。POST 目标和引用均做 HTTPS、准确 host、路径、返回表单及大小核对。拒绝非公网拨号、跳转、身份混淆、额外请求头和注册自定义 URL。临时传输使用独立无 Shopify token 的受限客户端。
- 提交一次暂存申请，对最多十张选中的生成图片使用受限并行，单张最多 3 MiB，整组最多 30 MiB。暂存必须在原一分钟发送租期内完成，暂存本身最多 22 秒，每张上传受 deadline 限制。取得最终写许可前重新核对原资料及授权。
- 暂存不创建商品、媒体文件条目或可售对象。失败或响应丢失不得进入 productSet，按原协议记录未发送。短期对象交由 Shopify 到期；下一次人工确认可创建新的短期暂存。已有退场和撤权语义不变。若进入 productSet 后结果不确定，继续使用原 Shopify 自定义 ID 查原草稿，禁止重发变体或草稿。已存在外套不作为本轮请求源。

## 验证

定向测试令牌上限、暂存响应安全、已批准生成图片来源与冻结索引、全组失败前置拒绝、已有公开图片、确切一次 productSet 以及已有查回合同。真实试用用新源商品与通用 Skill v3，通过正常工作台生成、采用、保存、送达，依 Shopify 后台刷新核对 DRAFT、六个规格、图库、变体图和工作台回执。未执行的检查标明状态。前后端用标准镜像构建，在现有隔离实例更新，不进入生产。

参考 [Shopify 暂存上传](https://shopify.dev/docs/api/admin-graphql/2026-10/mutations/stagedUploadsCreate) 与 [productSet](https://shopify.dev/docs/api/admin-graphql/2026-10/mutations/productSet)。

## #1644 新建草稿完整图组设计候选

原 #1644 Independent Architecture 与独立准入见 [原固定合同与证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/domains/marketplace/shopify-draft-approved-image-transfer.md#L31-L31)；已由 #1648 合入，下列适用于新建 12 图路径，三图原合同保持。

### 用户结果与证据

商品运营从「商品刊登 → 待上传」选择一件商品和已连接的 Shopify 开发店。选中当前商品已采用的三色 12 张图，核对图库顺序和六个颜色／尺码规格各自的主图，保存资料后从原上传计划确认。一个原操作最多创建一件 Shopify 草稿。媒体处理完成后，从同一稿核实实际图片、顺序和六项关系。生成、采用与交付各有独立事实。此切片消费现有已采用图，范围限于新建草稿，既有草稿图库更新归 #1639。模型、计费、规格数量、商品发布、订单、正式部署、真实清除和历史迁移均在范围外。

三图新建、分色图组、已有稿只读及开发店同步原证据见 [原固定合同与证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/domains/marketplace/shopify-draft-approved-image-transfer.md#L37-L41)；#1644 已通过另一新建草稿的 12 图顺位与 6 项配图核对，新增生成 0 次。

### Shopify 2026-10 合同与代码边界

沿冻结 Shopify 2026-10 API 及原协议边界；原公开资料、旧 10 张本地限制及四层接缝调查见 [原固定合同与证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/domains/marketplace/shopify-draft-approved-image-transfer.md#L45-L58)。不把平台公开数组上限当作应用已准入上限。新建限定 12 张；UI/schema、域、暂存与结果核对一致，拒绝截断、缺项及不合法图位。暂存签名校验及一次 `productSet` 创建 DRAFT，原 custom ID / GID 查回、`POSITION` 图序及实际变体关系为证据；不借创建接口更新或重排已有稿。原 `productReorderMedia` 等候选不自动准入。

### 选择、发送与预算

- Product Asset 的同一企业、源商品和版本的正式采用清单是可选范围。Listing Target 保留用户选中的稳定资产 ID 和顺位，复用已有 `imageIds`／`variantImageIds` 与版本摘要。按采用记录提供的结构化颜色和图位展示整组，并让运营确认主图。当前 Supply 浏览器库存 schema 未保留 `presentation`；复用现有图片组库存的展示字段合同，从同一批准记录向选图页投影 `color`、`group` 和 `order`，不复制工件或靠文件名识别颜色。颜色、SKU 与图片关系以已有结构化事实及显式选择为据。黑、灰、白各四张的验收样本可按该顺序选择，三色主图若分别为图库第 1、5、9 位，则黑 S/M 都选 1，灰 S/M 都选 5，白 S/M 都选 9。具体顺位取自实际冻结预览。拒绝无权素材、重复项、超限或不在图库的配图，禁止截断。现有少图、无图、未单设配图仍按原规则工作。
- 工作台由原 Upload Plan 展示有序图片，规格显示 SKU、结构化选项、价格和对应主图。确认绑定原计划、来源、目标、采用库存与店铺版本。确认后 `UploadService` 读取已核对的 Target 与 Asset 库存，复用 `GeneratedMaterialReader` 检查原对象、字节和正式 SHA-256，再由 Store Center 验证成员、店铺、安装、代次、币种及权限。暂存引用只替换原冻结位置的传输 URL。完成暂存后重核原事实和 Store 绑定，再由 Listing Submission 在原事务取一次 `BeginShopifySend`，调用一次 `DraftWrite.Create`。
- 候选预算限制每张暂存 PNG 为 3 MiB，整组 12 张最多 36 MiB 原始字节。申请一个暂存批次、最多 12 次 POST。11–12 张暂存采用最多 4 个在途 POST，仍复用单次 10 秒网络上限及整批最多 22 秒（含申请和上传），实际以更早的父 deadline 为准。4 并发最多持有 4 份 multipart 图片正文，另有最多 36 MiB 已核验原字节，两者之外还有有界表单和运行开销。原 1–10 张维持 3 并发的预算。22 秒内无法完成四图一组的正常样本时须用实测调整候选预算，不能把多批或重试作为隐式降级。
- 11–12 图的有效发送截止 `D` 取原 60 秒租期与请求 deadline 的较早者。准备截止 `P = D−5 秒`，5 秒来自现有 Admin 创建请求的超时上限。租期内的事实核验、顺序读图、第一次 Store 核验、暂存和末次复核共享 `P`。暂存截止为 `min(暂存开始+22 秒, P)`。复用原有逐次超时，经过的时间直接从可用窗口扣减。令牌、安装、来源字段查询和本地复核按实际耗时占用准备窗口。准备超时应显式反馈。容量评估记录各阶段实际耗时并覆盖冷令牌，原租期或各调用超时的调整需要实测支持。
- 末次 Store 核验返回已验证 writer 及其发送起始窗口的截止时间 `W`。应用只获得截止时间，令牌和 writer 内部身份仍由现有 Store/协议 owner 持有。许可核验使用截止为 `min(P, W)` 的子上下文。发送护栏在验证返回后、批准许可前核对同一时钟下的截止时间、上下文和租期。取得许可后，一次性 writer 继续检查有效时间，`productSet` 调用使用原发送上下文 `D` 和 5 秒超时。许可前截止或取消走原 `StopShopifyBeforeSend`，仅在原 owner 持久确认后返回 `NOT_SENT`。许可已发放之后发生超时、取消或本地响应无法证明未发出时，沿原 `UNKNOWN` 查回。已返回有效响应时，保存回执仍沿现有有界的结果写入路径。
- 暂存申请与临时 POST 沿当前隔离开发店装配；端点固定、拒绝跳转、无 Shopify 应用令牌随文件发送、临时 URL／表单／签名只留内存。短期对象由 Shopify 到期处理。读取失败、内容或权限漂移、某张上传失败及其响应丢失均阻止商品发送。只有原 Listing owner 持久确认 `NOT_SENT` 后，才允许用户重新核对确认；重复原确认按原结果重放。该判断针对商品创建，不能充作暂存请求已经退场的证据。沿 #1634 将图片暂存留在隔离开发店，隐私排空、清除和保留实例接线不继承本候选。

### 原操作与结果核对

`ShopifyDraftTarget`、`ShopifyDraftPayload` 和来源字段继续使用原企业、稳定店铺与源商品身份；保存的记录摘要和有序载荷指纹绑定原确认。签名引用不入原意图和结果摘要。相同确认、并发提交、成功后换本地资料版本或重新连接仍走原执行目标与已保存回执。发放创建许可后，HTTP 超时、断线、不完整 GraphQL 响应或本地未写成回执都由 Listing Submission 保留原尝试待核实。按同一安装可见性和原 custom ID 查回，正证据由原 `ResolveOfficial` 记录。查空、身份不符或访问失效只保留待核实。仅找到该商品不代表原 HTTP 请求已经退场，不据此解除既有排空约束。[原提交合同](shopify-product-draft.md) · [原结果核对](../../../../internal/app/listing/shopify_status.go)

创稿身份与图组交付各显示实际观察。取得有效 GID 后，沿当前有权刷新以该 GID 只读查询，无需另选远端商品或另发写入。对于 12 张生成图，以下为完整交付的最小证据：

1. Listing 从原创建回执或恢复后的回执获取同一个 Product GID，将冻结的顺序和变体映射用于核对。Store Center 沿原新建安装和当前授权读取，并在返回前再次核对同一绑定和权限。原图取证复用 #1640 底层协议。Shopify adapter 为新建草稿使用 `media(first: 12, sortKey: POSITION)`，变体上界沿现有 30，每变体读足以区分 0、1、多个媒体关系的有界连接。检查同一 `DRAFT`、所有分页信息和标识唯一性。图库仍有下页或缺少分页标记时，返回待核对并停止原图下载。新建 12 图样本须有且仅有 12 个不同目标媒体和六个对应变体。变体按结构化选项组合匹配，原规格有 SKU 时同时核对 SKU。
2. 由原 Target 的有序资产引用和冻结库存摘要取得正式 `GenerationEvidence.ArtifactHash`。查回时若原采用证据可用且摘要一致，复用已合入的受限原图读取方式，按原始字节 SHA-256 建立每张资产与唯一远端 MediaImage GID 的对应。沿原状态读取的一分钟截止，分页及图库数量核验通过后最多读 12 个 READY 原图，单文件最多 3 MiB、整体最多 36 MiB，使用原固定 Shopify 主机、HTTPS、无跳转、无令牌及有限并发。原采用证据不可核对、原图域不符、重复字节无法唯一对应、媒体仍处理中或缺页，都保留需要核对。逐位比较图库 GID 的顺序，六个规格的配图也逐一比较同一图库里的 GID。签名地址、图片字节及凭据留在服务端，显示可来自当前已批准图及有权远端观察。无生成指纹的旧公开素材可继续使用原创建回执，只有得到等效的明确图像证据才可认定完整媒体匹配。
3. 结果页可显示「已创建 Shopify 草稿，图片处理中」或「草稿已创建，图片或配图需要核对」，媒体、顺序和全部映射均相符时再展示「12 张图片和 6 个规格配图已核对」。读取失败、媒体处理失败或图库顺序不符，可再查原稿，由原商品 ID 保持去重。媒体对照是受访问权限控制的当前读取结果，不重写创建回执，也不新增持久化状态、第二事实源、后台轮询或自动重发。退出或撤权后沿原 Store 可见性撤回当前观察。

### 与 #1639 共用位置及验证

#1640 的既有草稿流程已合入，实际试用按原记录。新建草稿通过当前 Store 商品授权接线复用其[底层图库读取、页校验和原图摘要能力](https://github.com/henryxu1008/shuomi-ai-commerce/blob/68a6d00707614889c2c52c8e3a6be9d7b7cd1288/internal/integration/shopify/draft_media.go)，新建读取固定按 POSITION 和 12 项上界，保留既有稿的 60 项观察边界。共享暂存的签名和资源校验沿原 adapter，现有草稿的专用试用配置、确认、发送许可及追加步骤仍沿 #1639。新建创建身份、响应回查和配图对照各沿现有 Listing 和 Store owner。Legacy decision 为 N/A，无旧入口、迁移或第二事实源。

原验证矩阵与 2026-12-01 离线素材、预算及错序等证据见 [原固定合同与证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/domains/marketplace/shopify-draft-approved-image-transfer.md#L83-L92)。#1644 已关闭：第13张拒绝、原许可、时限、重复确认、媒体回读和真实开发店草稿的图序/六规格关联均有对应记录；[真实试用及用户验收](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1644#issuecomment-7302635250)。不扩大至正式店、发布、其他目标或自动补排序。
