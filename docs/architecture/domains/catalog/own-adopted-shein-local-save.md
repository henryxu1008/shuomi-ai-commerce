# 已采用版本的 SHEIN 本地草稿保存与读回

Design Basis: Independent Architecture。评审基线 `c6c38a3a714dee88b3526c218489b93938e26b9a`。独立架构复核通过，`IMPLEMENTATION_READY`，含以下运行启用边界。

## 用户结果

在 [现有的已采用版本预览](own-adopted-shein-preview.md) 读到指定版本后，从同一卡片明确保存为 SHEIN 美国站本地草稿。关页或刷新后，通过同一商品和版本重开原草稿，读取当时完整保存的标题、卖点与 SKU 包装值。保温杯第 7 版为验收样例。保留买家文案的原标题和卖点，也保留未填写值。本次只有创建与读回，不提供编辑、删除、复制、选择店铺、正式验证、提交、模型或费用入口。试用实例不更新。

## 事实与保存 owner

Catalog 持有不可变快照，Review 持有原采用回执，Collection 持有原私有商品及实时权限。新业务事实是已明确保存的无店铺 SHEIN 本地草稿，沿 Listing Record owner。复用 #1951 离线包 Builder 及 #1955 的安全字段投影。现有 CompletionDraft 与准备来源关联，只支持候选编辑和当前来源；现有 Target 要求店铺与规则；现有 SHEIN diagnostic Record 要求真实 Store 键及诊断，且与当前受控试用组合互斥。三者不被静默改作本用途，不伪造店铺或把草稿变成诊断。以一个最小的 append-only Listing 记录保存明确签收的字段和原证据，不复制整个商品、发请求、写 Review 或改变任何原 owner。一个私有条目的一个已采用版本只有一份本地草稿。

## 接口与状态

- 沿 #1955 现有读取证明，Collection 提供已验证的快照、该版本采用 ID、Catalog 发布与原商品键；从私有条目推导源，检查原手工根，证明及投影完成后再核对当前 scope、条目和批次。无客户端提交原采用 ID、商品键、内容、店铺或租户。
- 使用原预览 GET 返回本地草稿能力，以及绑定当前来源及显示字段的 SHA-256。现有预览可无本地草稿能力。新增同路径下 `/draft` 的 GET/POST，均以 item ID 和 version 精确绑定。POST 只接受刚显示草稿内容的摘要，服务端按同一 Builder、来源和权限重新核对。
- 创建需要原私有 Collection 读取权限和已有刊登管理权限 `workbench.supply.manage`，恢复读取需要原私有 Collection 读取权限和已有刊登查看权限 `workbench.supply.read`。沿 verified identity 和实时成员核验，重新读取不得超越此前的 Collection 和 Review 授权。保存成功还需原 scope、同商品 active item、active batch 和相同来源。已保存的文案/规格直接从原草稿读回，重新核对来源和权限但不重新投影文案；只返回受限视图和草稿 ID，不返回内部采用身份。
- PostgreSQL 仍用 Product/Listing 配套的现有库与角色。以租户、actor、商品条目、版本为唯一键，在原 ProductAcquisitionDB 上，按 Collection 既有 batch→item 顺序，锁住证明记下的批次后再锁条目，核对条目同原批次、active、同成员和同原商品键，再复核实时权限及原发布身份。先查已存行；同一摘要直接读回原草稿 ID，与当前 Builder 输出无关。只有首次创建才接受当前 Builder 对应的摘要，INSERT ... ON CONFLICT DO NOTHING 后读回赢家。同一记录同一摘要返回原草稿 ID，同键不同摘要不覆盖并提示重新打开原草稿。遇响应丢失或结果未知，GET 只按原 item/version 查原保存结果；无记录可按原摘要再次确认，禁止另造记录。读回后做最后一次 Collection 权限核对。Draft 不删除、不改头、不进入任何 Listing 发送队列。
- 数据表沿 Product/Listing 已有安装维护入口显式准备和验证，新草稿表运行时最小 SELECT/INSERT，不给 UPDATE/DELETE/DDL。批次与条目的共享行锁沿原 Collection 已有的 UPDATE 权限，不给额外权限；没有自动迁移、补权或历史回填。同一现有 Product 角色申请精确新表 ACL。空库以 `adoptedSheinLocalDrafts` 声明，现有库仅通过原 `product-acquisition-init` 的 `--enable-adopted-shein-local-drafts` 明确增量；跟随 `--confirm-database` 和准确现行能力清单。应用 manifest 同名开关声明后才启用保存。旧二进制或未声明该能力的配置可能拒绝新表 ACL；若后续获准回退，应先禁用入口并在原维护权限下移除新增访问，保留表、记录和回执。配置切换、共享实例 ACL 及上线均为后续独立操作。
- BFF 继续同一授权会话和请求范围断言，校验 item ID/version/digest/回包大小，写使用原同源及请求防护，拒绝未知字段和外部地址；返回 no-store。沿原页面组件显示保存、重开及失效或结果未知文本。离开商品、企业或更改版本取消旧显示；同一次保存结果只按原版本核对。响应与原预览均只见业务字段。

## 离线验证

用原第 7 版快照、原 Review 采用链和 root 手工发布、现行商品第 8 版，在隔离 PostgreSQL 经正式 HTTP 与 BFF/详情页保存一次、刷新、重开同一个本地草稿。断言原标题、两条原卖点、五项未填规格值；并发同摘要只有一条、异摘要和撤权拒绝、错误 item/版本/企业/来源不读到、查询未知无写。复用之前的第 7 版只读取证及现有正常链路，用隔离数据测试新增业务。真实实例、平台、模型和点数均不操作。
