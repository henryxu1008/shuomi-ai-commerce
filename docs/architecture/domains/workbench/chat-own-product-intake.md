# Chat 自有商品录入与 Shopify 刊登 (#2059)

Design Basis: **Independent Architecture**. Admission: **NOT_READY / DESIGN_REVIEW_PENDING**.
Baseline: `2651dacb79825af60bde5a2e60559bdc7fc55183`.
[执行 Issue #2059](https://github.com/henryxu1008/shuomi-ai-commerce/issues/2059)。Henry 已确认用户结果；本稿为指定产品/架构顾问设计候选，非独立评审通过或真实写入授权。

## Product Outcome / Scope
在同一私有 Chat 会话明确选择“添加自有商品”，上传用户提供的几张照片，核对并显式保存一件自有商品；使用该准确商品创建 Shopify DRAFT，再独立确认发布 Online Store，重开会话回查同一商品和渠道。37544 隔离验收。支持现有单规格/多规格和 SKU 配图；一件商品一个店铺为本批操作范围。复用原工作台组件及现行 UI/IA；会话内非模态录入区域，原独立录入页不变。自然语言触发非 Must。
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
1. 一个明确创建的录入卡片/消息具有稳定服务端身份，属于准确 org/actor/effective member/conversation/message；打开新录入是显式操作，不以会话或商品名称作为唯一键。复用原 Workbench 持久命令/消息关联接缝，保存前在其原事务原子冻结该录入身份、原 Collection 请求键、action=create_product、原规范输入摘要及必要的可恢复输入或原不可变引用。摘要使用原 Collection 校验/规范化语义，不另造 JS hash。独立评审须定位具体原存储及唯一仲裁接口；若不足，只批准最窄关联扩展，不预批新表或状态机。
2. 先冻结再调用 Collection。只有赢得该卡片原子认领的确认者可以首次提交。相同键相同输入读取原结果；同键异载荷或同卡片不同键拒绝，不覆盖。原 Collection UoW 保持原子性和原幂等。Workbench 不持商品成功事实，只持关联。禁止以最新商品、名称、SKU、图片相似、时间或客户端 itemId 推断成功。
3. 原保存回执成功后，以原 key/action/scope/digest 验证 receipt，原 ReadItem/VersionedSnapshotReader 验证 itemId、来源 publication/version 及当前权限，再幂等写入会话关联。若商品已保存但关联失败，显示“商品已保存，正在核对会话关联”（仅有准确回执才可称已保存）；刷新按冻结原键查回同一 item，显式恢复关联只写 Workbench，不再 create_product。GET 只读原事实/投影，不创建商品、绑定、采用或发送；缺关联可展示经授权的准确回执及显式恢复按钮。绑定失败不删除已保存商品。
4. 网络丢失/超时/进程崩溃：已冻结键保持，先原键只读。空读不证明未接受。仅在原 Collection 合同允许且当前授权有效时，由用户显式继续同一键同一冻结输入（原 owner 原子幂等），不得自动重发或新键替换；无证据或原输入缺失保持待核实。明确终局拒绝且证明无接受/无副作用时允许纠正；普通400/409或单次拒绝不自动证明全键终局。冻结前的本地输入可编辑。不同卡片的独立显式创建仍允许，不做全局 SKU 去重。
5. 刷新/多窗口/换设备按服务端卡片及冻结记录恢复；客户端 pending 必须限域 org/actor/member/conversation/message/key，不认领原全局 Collection/SourceMedia pending 为本卡片；原共享 hook 若不足做窄作用域接线，不改其他消费者合同。发送前本地持久化失败不得盲发；服务端冻结为权威。已知未知不清理，迟到响应只影响准确键。身份切换不搬运资料，归属/权限撤销拒绝新操作及未授权读取。当前会话权限与原 collection.manage/read、supply/manage/submit、店铺及渠道授权分别重验。归档会话禁止新写入，历史读沿原权限。不能从 Chat 访问其他 actor 的商品或媒体。
6. 原录入媒体上传及保存输入的对象引用必须按原 SourceMedia/Collection 归属验证；若原保存不验证受管对象归属，补最窄原 owner 校验，不能仅靠前端。取消未保存录入沿原媒体生命周期；不自动删除已保存事实。上传不公开、不发模型、不发 Shopify。采用时原 Asset 验证精确版本、上传者、对象引用、大小、SHA-256、JPEG/PNG；仅原草稿确认后的许可允许 Shopify 暂存及发送，公开仅按原渠道合同。不得使用任意 URL、其他会话附件或历史样品。

## 原刊登及发布边界
从准确已保存 item/version 开始，继续原 Chat 刊登绑定，原 Target/Plan/Asset 及 Store 权限不变；旧版本按原重新核对，不静默改用最新商品。复用 #1842/#2054/#2058 的原图采用、SKU 价格配图、草稿与渠道原回查证据。草稿和渠道各独立确认；发布沿原主确认、激活/Publication 子意图、SendPermit、安装 fencing、唯一索引、UNKNOWN 只读及原受控窗口。只有同一 Product GID ACTIVE 且指定 Publication 实际 published 才显示已发布；不等于公众可访问或成交。现有在线渠道付费及资格合同不变；#1613 免费草稿不扩展渠道。原 Shopify 店主 OAuth account_owner=true、本地有权人员确认店铺、逐件确认不变。37544 当前发布窗口已关闭；不得复用旧授权。实际写入前另获本轮准确图片/商品、店铺、安装、操作者、渠道、期限及写入许可，满足原独占窗口、渠道覆盖、自动发布及当前权限核验；缺条件停在实际阶段。不得为验收改 app、公开分发或部署。

## Legacy decision
N/A：现行 Product/Collection/Workbench/Listing；不迁移历史、不双写商品、不增加 fallback，不改原独立录入页或通用问答。原冻结/安全/计费/恢复合同保留。新增关联仅本批入口，原历史记录不推断补绑。

## 独立评审及测试
Must: 原命令与关联的真实存储/事务/唯一键落点；原 Collection 原键只读及规范摘要、原回执身份；媒体 pending 隔离及归属；无跨 owner 假原子性；三确认及原渠道资格。缺接口先举证最窄接缝，未评审不改生产路径。
隔离正常 HTTP + 原 PostgreSQL + Shopify transport 替身：
T1 用户多图、人工字段、原 SourceMedia、保存一次，准确 item/publication/version、公共及 SKU 图读回；零模型/AI账本。
T2 保存失败原 UoW 回滚；无成功卡片、无刊登；未知库存不变0。
T3 冻结前/后崩溃、Collection commit 后响应丢失、关联失败；原键恢复同一 item，显式补关联不再创建；GET 零业务写入。
T4 双窗口同卡片不同键、同键异输入、重复确认、迟到响应、刷新/换设备；最多一次创建；不同卡片不误去重；明确拒绝与未知区分。
T5 两租户、不同 actor/member、权限撤销、归档、跨会话/媒体/商品引用、身份切换；拒绝越权，原独立录入与问答不变。
T6 原图采用及 SKU 配图、旧版本拒绝、摘要/对象越界拒绝；确认前零 Shopify 写入，未采用不外发。
T7 原草稿一次发送、丢响应原键读回同一 DRAFT/GID；重复不创建；未确认发布零激活/渠道写入。
T8 原渠道两阶段各一次，丢响应原对象核对；撤权/旧安装/窗口关闭/其他渠道风险阻断；只读不重发；原账本与商业准入不扩大。
T9 浏览器同会话录入、刷新、继续刊登、返回、权限/错误/不同屏宽；原商品库准确读回。复用有效后半段证据，仅对新接缝定向回归。
实际37544：先核对固定实现HEAD、CI、独立评审及环境授权；用户自己的照片和人工字段，核对真实商品库和原会话引用。仅在另获准确真实写入许可且原窗口门禁满足时创建 DRAFT，再由用户独立确认发布，读回同一 GID、实际 SKU/价格/图片及 Online Store；缺权限标注停点，不冒充通过。不得继承其他照片/店铺许可。
## Admission
产品结果已确认；入口 A、非模态、单商品、无强制模型为顾问限域决定，无新增商业决策。用户实际字段及真实平台写入/窗口需届时明确；不要求现在授权。Design Review Pending / NOT_READY，原独立 Reviewer 通过且顾问明确准入后才正式实现。设计 PR 不授权合并、部署、真实店铺操作。所有测试 NOT_RUN。
