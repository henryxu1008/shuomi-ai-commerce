# Chat 自有商品录入与 Shopify 刊登 (#2059)

Design Basis: **Independent Architecture**. Admission: **IMPLEMENTATION_READY**（独立设计复核及原顾问裁定已完成）；实施：**已合入主线，隔离验证通过**。
原设计基线：`2651dacb79825af60bde5a2e60559bdc7fc55183`。实施：[PR #2062](https://github.com/henryxu1008/shuomi-ai-commerce/pull/2062)，合入 `00ec660d78ddca7484d235885cac82e4cb7d29e9`。
[执行 Issue #2059](https://github.com/henryxu1008/shuomi-ai-commerce/issues/2059)。37544 数据库安装、部署和真实 Shopify 写入不包含在本批实施验收或授权中。

## Product Outcome / Scope
在同一私有 Chat 会话明确选择“添加自有商品”，上传用户提供的几张照片，核对并显式保存一件自有商品；使用该准确商品创建 Shopify DRAFT，再独立确认发布 Online Store，重开会话回查同一商品和渠道。已在独立合成环境验收；37544 实例实测另行进行。支持现有单规格/多规格和 SKU 配图；一件商品一个店铺为本批操作范围。复用原工作台组件及现行 UI/IA；会话内非模态录入区域，原独立录入页不变。自然语言触发非 Must。
Out of Scope: 通用 Chat 私有附件采用、自动识别多商品、强制模型、批量自动化、新商品/媒体/刊登 owner、公开商家开通、生产部署、历史迁移。用户未授予本批真实 Shopify 写入、其他照片或店铺许可。

## 产品决定与复用
选择专用商品录入入口 A：照片直接经原 SourceImageUploader/SourceMedia；不走通用图片问答、不需启用其模型策略。B（从已发送的 Chat 附件采用）涉及用途转换、私有会话授权及对象生命周期，延后，不能通过复制 URL 绕过。
依据 [Chat 图片问答](chat-image-questions.md)、[自有商品录入](../catalog/own-product-entry.md)、[AI 录入及库存声明](../catalog/own-product-ai-intake.md)、[原 Shopify 渠道合同](../listing/chat-shopify-channel-publication-candidate.md)。原页面 web/listingkit-ui/src/components/workbench/collections/own-product-entry-page.tsx 已使用 SourceImageUploader、useCollectionCommand、create_product 和 itemId 回执，成功后导航；本批复用表单/校验/命令逻辑而非复用全局导航和无来源的 pending 认领。
名称/描述可人工填写或明确采用已有可选建议；SKU、币种、售价、库存用户核对。库存未知与显式0保持区别；不改变通用保存必填合同，刊登缺项按原规则阻断。不强制购买或模型调用；可选模型沿原资格、费用、采用，验收主路径零模型。
三次独立确认：保存商品、创建草稿、发布渠道。保存不是图片采用或外发许可；原 Asset 人工采用仍明确确认。

## Owner / 调用
IAM/Authz 持企业、actor、有效成员；Workbench 持私有会话、消息和窄操作关联；SourceMedia 持对象；Sourcing 持用户证据及 publication；Catalog 持不可变版本；Collection 持创建命令、引用和回执；Asset 持精确版本图片采用；Store Center 持店铺/安装/权限；Listing Target/Plan 持预览；Submission 持草稿及渠道确认、尝试、回执。商品 actor-private 不变，Chat 不持第二份商品事实。
Chat 非模态录入 → 原媒体上传 → 人工核对 → Workbench 确认接缝 → 原 Collection create_product / OwnEnvelope → 原 Product UoW 原子保存 Source/Catalog/Collection/回执 → 原键读取 → Workbench 精确关联 itemId/publication/version → 原 Chat 刊登 → 原图人工采用 → Target/Plan/Preview → 独立草稿确认 → 原 DRAFT → 独立渠道确认 → 原激活及发布 → 原对象回查。
无新执行引擎、模型规划、队列、账本或跨库分布式事务。

## 持久化、权限、恢复（唯一新增合同）
1. 专用确定性消息动作在原 ACTIVE general 会话事务内，复用 lookupConversation(...,true)/原消息序号分配，按稳定入口请求键创建 USER 消息（固定录入展示文本，不经模型）；入口请求键作为服务端消息 UUID，重复按准确 scope/message 读取，异用途冲突。不得把任意历史 TEXT 消息认领为入口。新增专用 message_kind OWN_PRODUCT_INTAKE，扩展原消息 presentation CHECK，仅 USER、固定文本、无 store_query_status/turn_key；旧 kind 不变。原消息持久化是入口权威，未确认表单可本地编辑，未保存编辑不承诺跨设备恢复。
2. 新增唯一窄表 ai_workbench.message_own_product_intakes，复用 internal/integration/persistence/aiworkbench/message_listing.go 的会话锁、INSERT ON CONFLICT DO NOTHING 和 scope 检查模式，而非复用现有 listing binding/stage（需已有 item/store，stage 仅五种且 input<=4096）或 listing_reference CAS。表为不可变冻结记录：message_id PK，organization_id/owner_user_id/conversation_id/member_id，request_key UUID，input_hash char(64)，input（原严格解析的 create_product Mutation 可重建输入及媒体身份清单），created_at；复合 FK (organization_id,owner_user_id,conversation_id,message_id) → messages 同列，UNIQUE(org,actor,request_key)，非空有界身份、合法摘要及输入结构/体积约束。输入上限采用原 collection.MaxPayloadBytes 加有界媒体清单（最多原允许图片引用数，单对象身份 hash/bytes/URL，重复引用可去重）；不沿4096限制，不存照片字节或凭据。原 commands 的 planner/operation CHECK 不改。冻结前核对专用消息 kind、当前会话及成员；同事务原子插入，赢家首次提交，重复准确输入读回，异键/摘要/媒体清单冲突。服务端冻结权威，不依赖全局浏览器 pending。入口创建与冻结分别为明确 POST；冻结前无商品写。冻结后只按原键继续。
3. Collection owner 新增内部窄 ReadOwnCreateProof(ctx,key,expectedMutation)（名称为设计建议），不扩大通用 ReadOperation DTO。复用 Service.Mutate 的严格解析、validMutationShape、MaxPayloadBytes、OwnEnvelope/库存声明校验与 Digest(input) 计算接缝，expectedMutation 必须为 create_product；不从 JS 或 JSONB 文本重算。原 operationID=StableID(org,actor,key)。在原 Product owner 只读一致性快照读取 product_collection_operations 的 id/member_id/command_key/input_hash/receipt_json，核对当前 scope、冻结 member/key、计算摘要、operationID 与 receipt.OperationID、非空 itemId、初始 revision=1。action 未独立存列，不能声称从 receipt 直接读出；由预期 create_product 的完整 Mutation digest 与存储 hash 全等证明，另核对原 own source operation lineage。无需新增 Collection 字段。读取准确 itemId 的原 item.source.kind=own、operationId=该 operationID、productKey/publication/version，沿原 VersionedSnapshotReader 核对准确原始版本及来源证据。若 item 已 revise/move/archive，不能把当前 head 当创建版本；若原历史接口不能从 operationID 证明初始 publication/version，保持未能证明，不补猜测；历史回执可按原权限显示，继续刊登必须当前有效版重新核对。本批仅在原创建版仍可证明且为当前可刊登版本时继续，不新增历史索引。当前 item 不匹配时返回已保存回执但关联版本待核实，禁止创建新商品。读 proof 无写、无网络发送、无跨库 SQL。
4. 会话关联采用只读派生：冻结记录 + 上述准确 proof 即为本消息已保存商品引用，不再持久化第二份成功绑定。Collection commit 后响应丢失或投影失败，GET 按原键重新核对即可恢复同一 item；GET 不写绑定、不创建、不采用、不派发。原刊登绑定仍在用户选择店铺后按原 POST 创建，失败不影响商品事实；继续刊登使用该准确 item/version 而非会话最新商品。旧稿“显式恢复关联只写 Workbench”由本条替代。缺回执保持待核实；仅原合同允许、当前授权且完整冻结输入时显式同键继续。空读不证明未接受；普通400/409不证明终局。已冻结键不替换，明确终局可显式新录入，独立卡片不做全局 SKU 去重。
5. 多窗口/刷新/换设备按服务端消息和冻结记录；本地 pending 限 org/actor/member/conversation/message/key，原媒体 pending 不被别卡认领。迟到响应只影响准确键，身份切换不搬运，撤权拒绝；归档禁止写，历史读沿原权限。当前会话、collection.manage/read、supply/manage/submit、店铺及渠道分别重验。
6. 媒体：本批仅接受用户通过专用入口明确选择的受管商品上传图；原独立录入合法外链不变。复用 Collection.Service.ReadMedia → productsourcing.SourceMedia.Read(MediaIdentity{Hash,Bytes})：scope() 当前 manage，mediaKey=product-source/Digest(org,actor)/hash，固定对象存储 ReadObject，检查字节长度、SHA256、JPEG/PNG、元数据，objectURL 规范生成及读后重新授权。专用 create 接缝由 Collection owner 在原 Mutate 前校验所有公共及 SKU 图 URL 与该 Read 返回 URL 精确全等，清单覆盖全部引用、无多余或缺失、不得仅凭 URL 前缀/客户端 hash；同一冻结输入重试同样校验。原通用 Mutate 不增加外链限制。媒体证明为当前 org/actor 所有，不声称物理对象按会话隔离；卡片只认领自己显式选择并冻结的媒体身份，不自动采用其他卡片 pending。无字节/身份证明拒绝，不能走任意 URL 下载。上传沿已批准商品媒体模型：普通配置精确 URL 可公开读取；37544 既有配置仅本机可达、精确 URL 无登录保护；不改 ACL/网络/代理、不扩大公网访问，不把可按地址读取等同于 Shopify 外发或店面发布。用户明确商品用途后上传，不走问答/模型；取消沿原生命周期。原 Asset 采用及草稿确认后才允许 Shopify 暂存发送，发布独立确认。
7. Schema/角色及安装边界：现有 schema.sql 的 messages kind/presentation CHECK 必须窄扩展，保留其他 kind；新表按原消息复合 FK 和唯一键。privileges.go 的 validateWorkbenchPrivilegesForEdit / GrantRuntime 已有 append-only 表模式；将新表加入两处明确清单，runtime 仅 SELECT/INSERT，禁止 UPDATE/DELETE/TRUNCATE/REFERENCES/TRIGGER/DDL，保留 PUBLIC、继承、跨 owner 检查。原 Product schema 不变，Workbench 无 Product DB 权限。隔离新库用原 initializer；37544 非空保留库不能假定已有新 schema，也不授权迁移。原 Workbench owner 已提供 `ai-workbench-schema-init --own-intake-only` 窄安装入口；[隔离 PostgreSQL 回归](https://github.com/henryxu1008/shuomi-ai-commerce/blob/00ec660d78ddca7484d235885cac82e4cb7d29e9/internal/integration/persistence/aiworkbench/own_intake_postgres_test.go) 覆盖既有消息保持、权限及失败回滚。实际运行前须单独核对目标、角色、事务和回滚方案，不可将隔离结果视为 37544 已装配。禁止临时手工 DDL、重建库或放宽权限。新入口默认关闭，schema/角色/owner 依赖不满足时 fail closed，原功能不变。

## 原刊登及发布边界
从准确已保存 item/version 开始，继续原 Chat 刊登绑定，原 Target/Plan/Asset 及 Store 权限不变；旧版本按原重新核对，不静默改用最新商品。复用 #1842/#2054/#2058 的原图采用、SKU 价格配图、草稿与渠道原回查证据。草稿和渠道各独立确认；发布沿原主确认、激活/Publication 子意图、SendPermit、安装 fencing、唯一索引、UNKNOWN 只读及原受控窗口。只有同一 Product GID ACTIVE 且指定 Publication 实际 published 才显示已发布；不等于公众可访问或成交。现有在线渠道付费及资格合同不变；#1613 免费草稿不扩展渠道。原 Shopify 店主 OAuth account_owner=true、本地有权人员确认店铺、逐件确认不变。37544 当前发布窗口已关闭；不得复用旧授权。实际写入前另获本轮准确图片/商品、店铺、安装、操作者、渠道、期限及写入许可，满足原独占窗口、渠道覆盖、自动发布及当前权限核验；缺条件停在实际阶段。不得为验收改 app、公开分发或部署。

## Legacy decision
N/A：现行 Product/Collection/Workbench/Listing；不迁移历史、不双写商品、不增加 fallback，不改原独立录入页或通用问答。原冻结/安全/计费/恢复合同保留。新增关联仅本批入口，原历史记录不推断补绑。

## 设计验收清单
Must: 原命令与关联的真实存储/事务/唯一键落点；原 Collection 原键只读及规范摘要、原回执身份；媒体 pending 隔离及归属；无跨 owner 假原子性；三确认及原渠道资格。缺接口先举证最窄接缝，未评审不改生产路径。
以下为设计验收矩阵；已核实的实施证据和实际环境边界列在下节。隔离采用正常 HTTP、原 PostgreSQL 与 Shopify transport 替身：
T1 用户多图、人工字段、原 SourceMedia、保存一次，准确 item/publication/version、公共及 SKU 图读回；零模型/AI账本。
T2 保存失败原 UoW 回滚；无成功卡片、无刊登；未知库存不变0。
T3 冻结前/后崩溃、Collection commit 后响应丢失、关联投影失败；原键只读恢复同一 item，不写第二份关联；GET 零业务写入。
T4 双窗口同卡片不同键、同键异输入、重复确认、迟到响应、刷新/换设备；最多一次创建；不同卡片不误去重；明确拒绝与未知区分。
T5 两租户、不同 actor/member、权限撤销、归档、跨会话/媒体/商品引用、身份切换；拒绝越权，原独立录入合法外链与问答不变。验证原 operation member/key/hash/receipt/source lineage 各自不符、原版已推进、媒体 hash/bytes/URL 不符均拒绝关联或继续；原 schema/ACL 缺失关闭入口。
T6 原图采用及 SKU 配图、旧版本拒绝、摘要/对象越界拒绝；确认前零 Shopify 写入，未采用不外发。
T7 原草稿一次发送、丢响应原键读回同一 DRAFT/GID；重复不创建；未确认发布零激活/渠道写入。
T8 原渠道两阶段各一次，丢响应原对象核对；撤权/旧安装/窗口关闭/其他渠道风险阻断；只读不重发；原账本与商业准入不扩大。
T9 浏览器同会话录入、刷新、继续刊登、返回、权限/错误/不同屏宽；原商品库准确读回。复用有效后半段证据，仅对新接缝定向回归。
实际37544：先核对固定实现HEAD、CI、独立评审及环境授权；用户自己的照片和人工字段，核对真实商品库和原会话引用。仅在另获准确真实写入许可且原窗口门禁满足时创建 DRAFT，再由用户独立确认发布，读回同一 GID、实际 SKU/价格/图片及 Online Store；缺权限标注停点，不冒充通过。不得继承其他照片/店铺许可。

## 实施状态与验收证据

- **设计已批准：** [设计提交 `44c2b8b` 的独立复核](https://github.com/henryxu1008/shuomi-ai-commerce/pull/2060#issuecomment-7675183027) 和 [顾问最终裁定](https://github.com/henryxu1008/shuomi-ai-commerce/issues/2059#issuecomment-7675277880) 仅批准代码实现及合成隔离验证。原设计中的 `NOT_READY` 不再是当前代码开工状态。
- **实现已合入：** [#2062](https://github.com/henryxu1008/shuomi-ai-commerce/pull/2062) 的 [正式复评](https://github.com/henryxu1008/shuomi-ai-commerce/pull/2062#issuecomment-7675778859) 和 [合并后的主线必需 CI](https://github.com/henryxu1008/shuomi-ai-commerce/actions/runs/49137813368/job/151158836646) 已通过。
- **隔离已核实：** [正常 HTTP、PostgreSQL 及 Shopify 替身](https://github.com/henryxu1008/shuomi-ai-commerce/issues/2059#issuecomment-7675779088) 验证了保存一次、公共图及 SKU 图、原键回查、同会话创建草稿及独立渠道确认；[增量回归](https://github.com/henryxu1008/shuomi-ai-commerce/pull/2062#discussion_r4905100100) 验证了明确拒绝后可修改、结果未知时保留原请求。不能用模拟回执证明真实 Shopify 发布或公众可访问。
- **实际环境仍未验收：** 37544 保留库增量安装、以用户实际照片从浏览器录入及查回、真实 Shopify 草稿与发布均未经本批验证。安装、部署和真实写入应分别取得对应授权。

## 2026-12-15 商品图和文字一起发送（37544 本地增量）

Design Basis Independent Architecture，延续 #2059、#2074。用户本会话授权本地设计及独立复核。仅替代通用 Chat 手动打开并逐项填写表单的默认交互。原独立页、已有草稿、原采用、存储及商业合同继续有效。

- 明确点「商品图片」选商品原图，在输入框写资料后点发送或回车。先告知图片链接可访问及发送后由企业模型整理、可能收费。选图、粘贴预览、换页、恢复和刷新都不会触发整理。非商品图的私有问答与资料截图维持原用途，不能默认公开、自动搬用历史或混发。新会话显式发送先建会话，使用返回的精确会话及原身份继续操作，进入详情只读展示。已有会话走同一动作。无文字先提示补一句资料。一般对话无须填写清单。
- 一次明确发送只开一张本人的新卡。沿原 Chat 资格、开卡键、SourceMedia 原文件确认和同一消息的完整工作副本，按现有智能整理图片限制先预检。只对本轮明确创建的空卡写入图文。旧键、身份变化、不明、超限或存储失败不继续。核准消息、动作键、版本和原图回执后，只有当前授予整理且无在途请求才按原协议 claim 一次。受限试用先同步该卡，未获许可明确告知，获准后允许手动继续。未决只查原记录，不自动重发。无通用模型、提案或刊登旁路，不扩授权或另建业务状态。
- 原草稿及建议可读回。新建议按同一 mergeProposal、选定字段和证据预览标题、描述、属性、规格、价格库存和图片用途，保留不确定性和来源。只追问原保存校验所缺项目，选填资料、补拍建议和未知库存不阻塞，明确零保留。缺编码允许用户选择按原前缀加序号补齐，标明为新编码，不冒充来源。跳过图片需明确处理。人工确认采用与保存分离，采用只按原版本和摘要落到原草稿，人工补项沿原编辑/保存校验，不另行分析。原编辑器按需展开，不覆盖已有编辑。
- 本地验收含新旧会话、不同屏宽、重开只读、无许可及请求异常、身份和资料隔离、缺项及完整资料。37544 实测沿原单卡许可另获授权后到待确认。无自动采用、保存、生图或 Shopify 行为，不推送、不合并。

## 在原卡补一张使用场景图（本地试用）

Design Basis 为 Independent Architecture，沿 #2074、#2064 和商品图片智能体已有手工单图流程。本会话用户授权本地设计，保留独立复核。当前 37544 沿企业商品整理连接授权，不另设逐卡启动许可。

- 新的来源绑定输出版本增加可为空的场景建议，只能引用本次列为共用的商品原图。真实细节和缺角度建议用户补拍。模型不发命令，补图不阻塞保存。继续使用原图片、手工补拍和按建议生成均可选。
- 保存后沿原消息的创建证明与同一保存摘要读取原建议，只为仍在共用图库的原图提供操作。原所有者继续核实成员、单件转入、来源版本、图片和权限。原保存回执范围派生转入、准备、确认、采用四个稳定标识，仅供各服务按原键定位，不设第二份业务状态。重开只读，不访问店铺。
- 点击准备只固定本件来源和单图方案。核实企业 OpenAI、当前激活的原版场景模板、同一原图、不加字和一张输出。界面明示企业用量计费，用户确认生成后才外发。响应不明只查原操作，明确继续也只能使用原动作及相同内容。
- 生成后回同卡对照原图。仅在原正式集合为空且完整选择预览一致时允许单独确认保存到正式素材，不覆盖原图。已存在正式集合时转完整图片审核。现有授权仅验收到待采用，不自动采用、不刊登。

本次试用取得真实白底图可作主图但未说明场景覆盖的结果。按用户决定及独立复核，新整理在同一请求单列场景判断，必须说明理由和引用一张本次商品图。区分已有场景、建议补场景、需要实拍、无需场景和无法判断。只有明确建议且引用共用原图时才沿用上述补图入口。其余只作说明。既有结果保持原格式和原判断，不重新派发。

### 用户主动补一张场景图（同一试用）

本节替代上述只有明确建议才提供入口的条件。保留智能体的原判断。没有建议时，用户可从已保存的卡片主动补图，限整理回执中确认共用且能同时核实原始输入与实际保存图库首图的照片。有建议时仍绑定被引用的共用照片。资料截图和未保存的照片不可作为参考。

选择居家场景只展示方案。用户明确准备方案后，先按完整参数查找可用的企业模板。缺少时，仅有图片智能体配置权限的当前成员可用独立请求键创建服务端定义的固定居家模板。企业内串行复查，已有则复用，已改动或归档且无可用匹配则停止，不改默认，不覆盖。不明结果先只读核对，核对当前确切版本后才能准备。沿用同卡一次方案、确认生成和人工采用的原有边界。刷新、重开和查看均不提交。

### 商品套图与首张确认（37544 本地试用）

专项执行范围为 #2074、#2064 的 Chat 新品整理和已保存商品的图片建议。Design Basis 为 Independent Architecture。本次沿用用户指定的会话内设计职责和独立工程复核，单 Writer 本地试用。旧版本继续读取原回执和单张补图。

- 新版沿原整理调用一次评估白底、使用场景、结构、材质、画册首屏和可见卖点。已有图直接保留。建议必须引用本批商品照片。只有同时属于整理结果共用图和已保存商品图库的原图可用于生成。资料截图、规格专图和跳过图不得作为共用参考。未知、实拍和无需生成的用途均不得转为自动生成。没有缺图时不发起生成，仍允许用户明确要求另补场景。
- 已保存的原消息沿原供给来源、企业图片渠道、模板配置权限和计量。准备首张先复用完整匹配模板，确实缺少时仅配置人可按原事务内查重流程保存固定商品套图模板，不改默认。首张按模板顺序取首个建议生成的图位，同一计划冻结全部待生成图位、逐图原图及原动作键。其余图位沿独立稳定键准备，哪怕只有一张也必须提供同一首张任务、计划版本和摘要、结果摘要、图位、尝试和候选标识。
- 服务在余图准备和首次生成准入核对身份、来源、版本、渠道、完整方案、原确认动作与首张闭合的待审核候选。用户看过首张后明确确认余图方案和报价才可执行。已准入回执沿原服务恢复。重开只读，不明不自动重发。原图、首张与余图分组展示，不自动采用、不替代正式素材审批、不触发刊登。没有新增数据库结构、模型规划调用或权限。
