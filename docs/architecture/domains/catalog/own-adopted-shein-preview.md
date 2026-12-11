# 自有商品已采用版本的 SHEIN 只读预览

Design Basis: Independent Architecture。基线 `3c3f10bf7e1c95b527778e2d3ae1de28002a2566`。独立架构复核通过（`IMPLEMENTATION_READY`），依据初版 `9dd2db8a6ac7e7d675e4e7b678943c6befcd35ac` 和以下投影收窄。

## 产品结果

当前企业成员从自有商品详情打开「预览已采用版本」，按已采用的商品版本号查看 SHEIN 美国站草稿中的标题、卖点和每个 SKU 的包装缺项。保温杯第 7 版是实际离线验收数据。未填的规格显示「未填写」。入口只提供查看。

依据：[商品历史读取](own-product-history.md)、[商品内容审核采用](product-content-localization.md)、[商品事实和权限](product-domain-contracts.md)、[平台草稿分工](../listing/README.md) 和已经合并的 #1951。手工保存历史和对比的集合维持原样。已采用旧版单独核对 Review 回执，无须安装 SHEIN 离线记录或受控草稿模块，也无须有模型资格或选择店铺。排除历史编辑、批量预览、正式材料校验、草稿保存、部署及外部调用。

## 读取合同

新增现有 Collections 用途内一条 GET `/collections/items/:item_id/adopted/:version/shein-preview`。沿 verified identity、live membership、`workbench.collection.read`、现有限时和 no-store。BFF 只放行规范 item UUID、正十进制版本和无副作用 GET。body、query、幂等头和 Content-Encoding 拒绝。客户端不能提交商品键、组织、采用证据、快照、店铺或源版本授权。

Collection 在找旧快照前，复用原私有 item 与批次读取，要求有效 own 条目。服务端用条目推导商品身份，按指定版本从 Catalog 读固定快照，确认相同租户/商品和准确版本。只有 review 发布才能继续。调用 `review.ResolveAppliedSnapshot`，以同 org 和当前条目的 actor 验证逐条已采用回执、精确 base/发布 ID 以及补丁复放与完整快照一致。根必须通过原手工历史 `historyVersion` 对同一条目、原 actor、可读自有 Source 发布和快照的核验，确认完整根快照与链路根一致。只验证传入的一个版本，不增加历史枚举、不以当前 Catalog 头回退、不借管理员扩大旧回执的可见性。当前第 8 版的 Collection 引用仍可合法读同商品第 7 版的已采用事实。未采用、手工版本、无对应回执、其它商品、归档或换企业均不给预览。

用既有的 Review repository 只读能力，不要求修改 grant、迁移、运行模型。配置已有 Review owner 时由应用组合注入，只用现有 Review pool，不通过 Collection pool 读 Review 表。普通详情响应以可选能力位告知预览入口可用，Review 未装时原商品详情仍可用。所有权复核在投影后再次走原 live 读取，作用域必须相同、条目仍活跃且同商品。并发出现新版本仍返回已选的不可变版。不进入其他写 owner。

## 投影与页面

应用展示适配器将该授权快照交 #1951 的 SHEIN draft Builder，传空素材库存，仅生成内存中的预览资料。安全投影仅返回 item ID、版本、英文标题、卖点和各 SKU 已保存的包装长宽高和重量；不返回草稿原始载荷、Review 内容、资产、平台授权或原商品内部证据。包装只消费 SKU 自身已保存的类型化数值。当前没有 SKU 包装件数来源，页面显示「未填写」，不从库存、SPU 或提交准备推断。回包有界，合法显式值按原样，缺值省略。原商品事实仍归 Catalog，预览无 durable ID、账本、事务、重试状态或外部副作用。无历史兼容、无双读迁移。

详情页的已采用版本面板使用同身份和版本发一条只读 GET。异步切企业、切商品、撤权、输入或响应版本不匹配时，取消或清除旧结果。复用离线 POC 的 Console/Card 展示，浏览器没有提交任何 SHEIN、采用或费用的操作。调用方对 item 和版本作响应复核。测试数据不成为正式 SKU、语言、条数或版本限制。

## 验证

以同主体的原第 7 版、同采用回执及根手工发布、当前第 8 版，用正式路由在隔离环境读入并断言原英文标题、两条卖点、五项规格空值。覆盖无权限、跨主体、别商品、撤权、非采用/坏回执，不回退到最新，另复用旧手工历史和 #1951 基础测试。正常商品详情页面桌面和手机至少一条通路，必需 CI 和独立最终复核。真实实例、写入、模型、扣费和提交均未授权。
