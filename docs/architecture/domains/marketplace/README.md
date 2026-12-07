# Marketplace：平台协议与当前授权边界

> **导航，不代表平台能力正式开放。** 先读 [项目边界](../../project-boundaries.md)、[目标架构](../../project-target-architecture.md)和[店铺合同](../../store-center-application.md)。Refs [#1351](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1351)。

## 按目标平台阅读

- [商品图片交付规格](product-image-delivery-specs.md)（#1643，原三图通用方图合同；[限定试用及撤权/恢复证据](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1643#issuecomment-7344074077)）。
- [自有商品多图文件交付](product-image-delivery-batch.md)（#1685，1–12 张，[实现 #1784 已合并](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1784)，[36522 限定试用已签收](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1685#issuecomment-7451073902)）。通用文件交付由 Product Asset 持有；原三图 v1 回执仍沿原规格读取及恢复，文件交付不等于平台草稿、正式素材采用或新增生图。
- [Google Shopping 与 Meta 商品上传首版](google-meta-product-upload.md) — [#1617](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1617) 的设计候选，准入状态见 Issue。

| 平台 | 当前领域合同 | 实际代码入口 |
| --- | --- | --- |
| SHEIN 美国站 | [SHEIN 发布、审核与首次上架](../listing/shein-publication-flow.md)、[原生校验](shein-native-validator-contract.md)、[提交动作分类](shein-submit-readiness-action-policy.md) | `internal/marketplace/shein`、`internal/listing/submission` |
| TEMU（模式和站点须分别准入） | [TEMU 设计](temu-platform.md)、[官方合同证据](temu-official-contract-evidence.md) | `internal/marketplace/temu` |
| TikTok Shop 美国跨境 | [TikTok Shop US](tiktok-shop-us.md)、[官方合同证据](tiktok-shop-us-contract-evidence.md)、[发送前恢复](../listing/tiktok-pre-dispatch-no-send.md) | `internal/marketplace/tiktokshop` |
| Walmart 美国站 | [Walmart US](walmart-us.md)、[官方合同证据](walmart-us-contract-evidence.md)、[Feed 恢复](../listing/walmart-feed-recovery.md) | `internal/marketplace/walmart` |
| Amazon 美国站 | [店铺授权与商品上传合同](amazon-us-product-publication.md)（隔离实现已准入） | Store Center、Listing Submission、Amazon SP-API |

- [Shopify 店铺自助授权与商品草稿上传](shopify-product-draft.md)（#1613，已合入的 [#1615](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1615) 与 [#1625](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1625)；正式开放与客户试用见该 Issue）。
- [Shopify 草稿上传已采用商品图片](shopify-draft-approved-image-transfer.md)（#1634 原三图路径；#1644/#1648 扩展已合并并完成开发店 12 图/6 规格用户验收，正式开放另计）。
- [工作台按颜色生成商品图组](shopify-color-image-sets.md)（#1637）。
- [工作台同步图片到已有 Shopify 草稿](shopify-draft-image-sync.md)（#1639，[实现 #1640 已合入并有开发店证据](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1639#issuecomment-7287674261)）；[新建草稿最多 12 张及规格配图 #1648](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1648) 已合入并有开发店证据，两种操作各沿原合同。
- [单张返工设计候选](shopify-color-image-sets.md#1642-分色图组单张返工设计候选)（#1642，准入状态见 Issue）。

当前代码中的平台目录不证明该平台全部站点、经营模式、官方应用、API 凭据或客户验收已经可用。Amazon 研究与来源采集是独立来源/研究能力，不自动等同于当前已开通的 Amazon Listing 平台适配器。

## 与 Product / Listing 的复用边界

[Product 跨域总合同](../catalog/product-domain-contracts.md) 定义通用商品事实、版本和素材批准；[Catalog 导航](../catalog/README.md) 定位生成、处理与通用文件交付合同。平台 adapter 消费当前授权的准确版本及正式素材，不复制通用商品、素材、生成计费或交付回执；真实平台差异留在站点/模式的规则、协议及原生校验。新增平台能力仍按实际合同准入，不能据通用文件规格推断各平台均支持上传。

## 三个不同的事实责任

- **Store Center** 拥有企业的店铺记录、当前官方连接、授权范围与官方观察（`internal/storecenter`）。已保存店铺不等于已批准外部操作。见[Store 平台观察](../../store-center-platform-observations.md)。
- **Listing** 持有准备资料、目标商品版本、稳定提交身份、原回执和 UNKNOWN；其 submission owner 决定可否外部提交，复用 [Listing 原任务继续](../listing/supply-four-step-continuation.md) 与现有 ExecutionKernel；前端、Agent、平台 adapter 不直接签发许可。
- **Marketplace Adapter** 提供具体站点/模式的规则、校验、协议映射及受控平台端点，不拥有 Product、Asset、Money、Resource、Review 或另一套提交状态机。SDK 的成功/失败、平台审核与在售观测必须保留准确语义和时间。

**本地草稿不是远端 AS_DRAFT，上传受理不是平台审核通过，当前在架状态不证明原请求已成功。** 平台连接、经营模式、资料版本、权限、人工确认、额度和未知结果恢复依原 owner 逐项核实；不跨平台复用外部操作键。共同商品事实核验沿既有 Listing/EffectiveProductReader，平台特定规则与发送前复核仍独立；#1796 的重复核验收敛仅为评估候选，不新增通用服务。

查找用户端操作先看 [Listing 导航](../listing/README.md)。真实平台和客户发布验收看 [#28](https://github.com/henryxu1008/shuomi-ai-commerce/issues/28)、[#33](https://github.com/henryxu1008/shuomi-ai-commerce/issues/33)及各平台具体执行任务。本页不修改外部 API 或真实部署。
