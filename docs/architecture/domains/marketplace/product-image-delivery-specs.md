# 通用商品图片交付文件

> **现行三图交付与基础处理合同（v1）。** #1643 已关闭，#1647 已合并；[M185 工作台三图试用](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1643#issuecomment-7340621812) 与 [撤权及三方恢复](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1643#issuecomment-7344074077) 已完成。1–12 张自选增量见 [v2 多图交付](product-image-delivery-batch.md)，保留 v1 请求、渲染版本、字节及回执。Shopify 送达另走 [新草稿](shopify-draft-approved-image-transfer.md) 或 [已有草稿](shopify-draft-image-sync.md)。开源引擎 #1822 仅评估，不改变原 renderer。原设计准入见 [原固定合同与证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/domains/marketplace/product-image-delivery-specs.md#L3-L9)。

## 用户结果和首版范围

运营从同一已固定商品版本选择主图、使用场景与细节特写，逐图预览、确认并下载三张 1024 × 1024 PNG。已有素材直接使用或加工，缺画面才沿独立生成计划报价并确认。其他尺寸、跨商品批量及自由修图不由本合同准入。

## 工作台流程

沿用[商品图片面板](../../../../web/listingkit-ui/src/components/workbench/acquisition/product-image-set-panel.tsx)的原图读取、生成任务选择、候选查看与确认布局。入口是自有商品已固定来源的「商品图片智能体」。每个图位由操作者选定来源和操作，系统用实际尺寸、格式等结构化条件给出可用选项。

| 操作 | 用户结果及必要条件 |
| --- | --- |
| 直接采用 | 选择可授权读取并满足规格的 1024 × 1024 PNG。预览和交付复用该文件原始字节。可复用当前范围内已通过的已有成图。 |
| 裁切或补边 | 从同一商品来源的 JPEG 或 PNG 选定原图或已有候选。预览可更改裁切矩形，或选择保留完整画面并补浅色边。成品从原有像素缩放、编码。 |
| 生成图片 | 只有勾选生成的图位进入 ImageAgent 正常生成计划，其原图、模板、指令、报价与确认流程沿原合同。生成结束后从同一商品本轮候选中选择；产物可直接采用或进入相同加工预览。复用三张现成素材时可以直接准备文件预览。 |

主操作随任务阶段使用「准备所选图片」「确认交付文件」「下载三张图片」。生成确认继续由原入口单独显示要生成的张数与报价。预览把原图和成品并排，标明图位、实际构图、尺寸、格式和体积。原有预览和选图控件可以继续复用。键盘可完成选择和确认，窄屏可依序查看原图与成品，错误与对应图位关联。返回与取消保留当前页面的未提交选择；更换素材、参数、商品或企业后旧预览失效。提交中锁定重复点击。保存成功显示可下载结果，明确失败保留可修正输入，结果待核实沿原请求查回。

## 文件合同与加工

Product Asset 提供并版本化通用方图规格。服务端与 UI 消费同一份规格。首版规格为精确 1024 × 1024、静态 8 位 sRGB PNG，每张至多 3 MiB。JPEG 与 PNG 按真实字节识别。加工输入暂沿原方案的 8 MiB、单边 4096 和 8,388,608 像素上限，先检查真实文件头、方向和尺寸，再完整解码。仅接受支持的静态、正向图片。JPEG 可携带经核对的标准 sRGB 配置，包括 Windows IEC 61966-2-1 sRGB、ICC sRGB2014 v2 和 Canon sRGB v1.31。每次逐张有界加工，复用已有图片请求超时和执行资源限制。歧义的方向、颜色空间或超过上限的文件显示原因，请操作者选择适用素材。

用现有 Go `image/png`、`image/jpeg`、`image/draw` 与 `golang.org/x/image/draw` 做等比缩放、用户所选裁切和补画布。裁切矩形使用源图像素坐标，必须完整位于可用像素范围内。补边用指定浅色，居中放置，奇数余量给右或下。未达到画布尺寸的原图按原像素居中补边。边缘衔接由实际预览确认。本轮禁止拉伸、插值放大或改变商品内容。若裁切后像素不足、背景构图不可接受或最终 PNG 超限，返回该图位并保留其他选择。首版与鼠标实操的补边实现可以不同，验收以实际预览与用户确认的文件为准。

重新完整解码确认输出 MIME、宽高、比例和字节数。任何已有照片拥有的标识、配件和视觉细节由操作者对照依据确认。程序校验结构、权限、来源、坐标、尺寸和摘要。产品内容不靠关键词做断言。

## 权限、来源与交付回执

| 责任方 | 合同、实现入口与消费者 |
| --- | --- |
| Supply / 商品来源 | 复用 [ImageSetSourceSelectionReader](../../../../internal/app/imageagent/source_selection.go) 和当前已固定自有商品来源。以服务端核实的企业、操作者、成员、商品、发布快照与素材 ID 读取。自存图沿 [SourceMedia](../../../../internal/app/productsourcing/source_media_analysis.go) 的 `ReadAuthorizedPublished`，上限 3 MiB。精确核对已固定发布回执的 `ActorID`、原素材证明和对象 owner 一致后使用该身份。外部授权源沿 8 MiB 上限。识别为受管来源后，权限失败、找不到或读错字节即拒绝。已授权的外部源才沿 [现有受限公开图片读取](../../../../internal/app/httpapi/image_asset_transport.go)。URL、对象键和浏览器提供的摘要均不能授权。 |
| ImageAgent | 保留生图报价、确认、费用与失败恢复。采用已批准成图时，从 [原批准回执](../../../../internal/product/asset/image_set_service.go) 重读准确资产。同轮待采用候选沿 [候选读取与方法使用保护](../../../../internal/imageagent/assetpublication/image_set_candidate.go)，核对同一企业、成员、商品来源及 Run、Plan、Slot、Attempt、结果摘要、资格状态和产物摘要，再从 [GeneratedMaterialReader](../../../../internal/app/imageagent/material_objects.go) 私下读并核字节。不使用候选展示 URL 下载。 |
| Product Asset | 同一 owner 增加一个文件交付事实，包含确认身份、原商品和素材、处理参数、工具及规格版本、三张图和实际压缩包的摘要。回执只能引用原受管私有对象。现正式图片集合、原采用回执和 Shopify 草稿仍走各自入口。 |
| 容量与私有文件 | 复用 [企业存储容量](../../enterprise-storage-capacity.md) 的 `product_media` 分类与 [Writer](../../../../internal/ledger/storagecapacity/contracts.go)，复用 [S3 对象读写](../../../../internal/integration/s3/uploader.go) 的不可覆盖 PUT、受限读回和原命名空间证明。在 runtime 注入 Product Asset 专用私有前缀，受原备份和恢复边界管理，经企业容量计量。无需把图像字节写进 PostgreSQL。 |
| HTTP / 工作台 | 复用现有的已验证身份、实时组织授权和商品来源入口。准备与确认要求 `PermissionImageAgentWrite`，已确认的独立下载要求 `PermissionImageAgentRead`，并重核原商品访问资格。文件交付为工作台显式人工操作。无 Run 时沿当前注册商品图片智能体读取有效模式，以现有策略判断本地手动写入，显式确认才保存。只读模式允许读取已有成果。当前执行已停用时复用 [图片路由关闭保护](../../../../internal/app/httpapi/image_set_module.go)，人工确认和新文件处理入口关闭，历史回执仍按权限读取。若用待采用候选，确认还须重用 [原 Run 选择准入](../../../../internal/app/httpapi/image_agent_execution_mode.go) 的实时执行模式、人审确认和方法使用保护。只有部分文件用生成候选时，检查其准确结果绑定。文件交付本身不推进 Run 或写商品正式图片。 |

### 预览、确认和下载

准备逐图生成并返回供实际查看的 PNG。预览绑定当前身份、固定来源版本、三个图位的顺序、每张输入实际摘要、裁切和画布参数、工具版本、规格及输出摘要。工作台对实际收到的图片核对摘要并显示。更换任一选择后旧整组确认失效。服务端不持久化预览。

现有工作台 JSON 报价、选择和状态入口继续使用原来限额。预览采用同源、认证的逐图二进制响应，沿现有写入路由的请求保护，每次精确验证所选来源、操作和组织，PNG 上限 3 MiB。状态和确认传结构化标识与摘要，避免把图片塞进 JSON 或用通用公开图片代理。下载同源鉴权，返回固定可读文件名的 ZIP。两种二进制端点限制 MIME 和大小，私有内容禁缓存，不提供公开对象链接。

确认提交原确认编号与准确预览摘要。首次保存时重新核对授权和输入，验证实际字节与原预览一致。用 Go `archive/zip` 按固定图位、文件名、时间和无二次压缩生成单个稳定 ZIP，限制为三张 PNG 共 9 MiB 加 64 KiB 封装。服务端先在原 Asset 数据库写入一份有界确认意图，固定企业、原操作者与成员、实际输入/成品摘要、处理版本、对象键、包大小和 SHA-256。以企业和确认编号唯一，冻结指纹。已受理的同键同指纹先查原意图或回执；同键异内容返回冲突。Asset 新表只保存这份意图或已完成回执元数据，沿 [Asset 运行库表与权限准入](../../../../internal/integration/persistence/product/asset/source_runtime.go) 明确增加对应权限和恢复范围。新旧操作不改同一商品的正式图片集合，不因并行而覆盖彼此。

沿现有容量与不可变对象边界完成同一确认操作：

1. 以同一企业、Product Asset owner、确认编号和指纹使用 `ReserveWriteWithLimitReceipt` 做容量准入，按包的真实字节数和 1 个对象预留。超限的已提交拒绝回执永久绑定原编号；明确收到该拒绝后，用户可以释放或扩充现有容量后重新确认，届时才创建新编号。网络或提交结果不明沿原编号查回。沿配置核实的私有 namespace 绑定唯一对象；保存权限通过后才认领 dispatch。PUT 始终使用同一键和同一已确认内容。
2. 按原对象键读回并校验字节数、包及各图位摘要，再由 `ConfirmStored` 提交原容量事实，Asset 才封存可下载回执。Asset 事务不跨对象库或容量库。确认结果丢失、应用重启或容量确认失败时，沿同一确认编号及原对象重读继续。已写入的对象先核对，绝不替换。不确定是否已写入时保持原预留，即便暂时 404。必要重试仅在身份和授权仍满足、重新获得的完整包与原指纹完全匹配时，复用同一不可变键。重新生成的付费结果不会参与恢复。无法重算准确内容时保留原待核实事实。
3. 确认操作的 Asset 意图以本地事务决定是否接受关闭，冻结后拒绝新执行。容量层以同一预约互斥 `AbortUnstarted` 与 `ClaimDispatch`，且认领前必须通过授权和意图检查。没有预约时用 `RejectBeforeWrite` 原子占住原键，已有预约则走 `AbortUnstarted`；晚到执行不能越过原键的关闭终态。仅持久核实容量已关闭且无认领后，Asset 才记录确定未写入。认领先完成时保留原对象与占用或预留，沿原键核查。原候选、权限及方法在预览、首次确认和继续操作时实时核对。权限失效后停止新写入和客户读取；既有对象及容量事实依原可信凭证核实，保持原授权边界。容量到期或超限沿现合同只阻止新增占用，已交付包仍沿原权限访问。首版没有新清理或自动过期机制。
4. 下载只按准确已完成回执的私有对象读取，核对当前企业、成员和原商品的有效访问资格，核对完整包摘要和规格。已确认字节的读回与当前加工版本独立。下载失败可以重试；缺失或摘要不符提示本次文件不可读。工作台沿原确认编号提供结果查回。

### 启用与恢复

运行装配沿 [既有容量接线](../../../../internal/app/runtime/currentapplication/storage_capacity.go)，对现有受管私有 bucket 使用 Product Asset 专用前缀 `product-image-delivery/`，沿现有账号 namespace 证明和 `EnsureNamespace` 注册该前缀。前缀不进入原发布 URL、公开读取策略、自动清理或业务删除。本模块角色只能读与不可变写该前缀。Asset Schema owner 安装一张元数据表，模块运行角色获得该表所需的 SELECT、INSERT 与状态更新权限。容量库角色沿原用途。启用前校验三个依赖及两个工作台二进制路由，任一不齐备时不开放新确认，原生成与原正式素材入口继续按其配置工作。暂停新增时，仅已核准的读取入口和原请求核实可继续。

Asset 数据库由原 Product Asset 运维备份职责覆盖新表。私有对象和商业容量账本分别沿现有对象存储与 Commercial 备份/保留职责。在该模块的恢复窗口暂停新确认。三方恢复完成后按原编号核对 Asset 意图或回执、容量事实和对象摘要。回执读不到对应文件时保留原状态并恢复同一对象，不能回填其他内容。原对象已保存而回执未完成时沿原键核对和封存，不能另外计一次容量。没有准确恢复证据时保留待核实。真实私有访问、权限撤销和受影响三方的恢复验证在后续试用按本路径完成。

运行配置使用 `imageAgent.deliveryStorage` 指向受管私有 bucket，沿现有 S3 账号和不可覆盖对象能力。交付前缀应由专用凭据访问，使用同一 Commercial 容量 owner，且已打开企业容量。Asset owner 通过现有 `supply-asset-init` 入口的 `-install-image-delivery-schema` 安装该模块的表和运行角色授权。模块仅在配置、表和存储命名空间都通过检查后开放。独立验证时用专用数据库、私有前缀和不产生供应商调用的已有素材。

## 验收与状态

原验收清单、评审、离线 M185 及许可归属见 [原固定合同与证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/architecture/domains/marketplace/product-image-delivery-specs.md#L66-L71) 与 [历史离线证据](product-image-delivery-specs-offline.md)。[36522 M185 三图实际预览、保存、刷新和下载](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1643#issuecomment-7340621812)，新增生成 0 次；[真实隔离成员撤权、Asset/容量/私有对象恢复](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1643#issuecomment-7344074077)，同一编号原 ZIP 恢复、容量仅记一次。[#1647 合并与 CI](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1643#issuecomment-7343583285)。整批质量、人工时间及客户交期仍由 #1645 跟踪。
