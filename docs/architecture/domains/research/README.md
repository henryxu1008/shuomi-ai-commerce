# Research：市场证据、商业评估与人工选品

> **阅读导航，不替代现行 Research 合同与产品决定。** 当前事实边界以 [项目边界](../../project-boundaries.md)、[最小研究领域合同](market-research-selection.md) 为准。Refs [#1343](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1343)。

## 用户流程与权威材料

| 用户操作/关键问题 | 适用文档 | 当前 owner / 源码 |
| --- | --- | --- |
| 在保留37544现有Product数据时准备研究基础 | [保留Product库的研究基础增量安装](market-research-retained-product-install.md)（仅代码与合成隔离准入） | 原Product installer、Data Services／Research及独立Project Center；现场、来源与AI分别验证 |
| 从目标市场、关键词/类目、商品链接或已有货源选择研究路径 | [市场调研与智能选品产品流程](../../../product/flows/market-research-selection-centers-v1.md)、[多来源规划](../../../product/market-research-multi-source-plan.md) | 研究项目/入口按当前 Project Center 和 Research 合同 |
| 在研究项目中引用已保存的来源观察和候选 | [市场研究与选品最小领域合同](market-research-selection.md)、[研究证据分析增量](market-research-evidence-analysis-v1.md) | `internal/product/research/`（准确引用与决定），Collection/Data Services（来源读回） |
| 在批准的一笔试用中取得 Amazon 美国站关键词第一页的样本 | [ZenRows 单页试用](../../amazon-us-zenrows-first-page.md) | Product Data Acquisition（取数与保存），Research（比较） |
| 在准确候选内人工核对供应货源、SKU 与数量 | [人工货源核对合同](research-supplier-review-v1.md) | `internal/product/research/supplier_review.go` |
| 录入费用假设，计算并保存经营评估 | [评估持久化现行增量](research-commercial-assessment-persistence-v1.md)；[人工参考试算历史合同](research-manual-cost-preview-v1.md)仅供追溯 | `internal/product/research/cost.go`、`assessment.go` |
| 比较 2–5 件自己已保存的商品，按需生成有据建议 | [独立商品对比合同](product-selection-comparison-agent.md)、[智能体业务职责](../../../product/decisions/business-agent-responsibilities.md) | Collection/Catalog（私有候选和固定版本）、`internal/product/selection/`（比较）、Agent/agentconfig（运行与配置） |
| 在受限单企业组合中接通研究／选品的企业自有官方文本 | [企业自有文本增量](research-selection-enterprise-owned-text.md) | 原 AgentConfig／Research／Selection／AI Capability；仅本地代码和合成隔离准入，现场启用另行授权 |
| 从已保存的 Amazon 样本确认商品方向，再进入同项目选品 | [Amazon 历史离线交接设计](amazon-opportunity-handoff-v1.md) | Research/Project Center（项目与人工交接）、Data Services/Collection（原件）、Preparation（原转入回执） |
| 查阅固定合成原件与分页的历史技术验证 | [固定合成来源夹具](../sourcing/issue1070-local-acceptance-fixture.md) | Data Services（装配）、Sourcing/Catalog/Collection（固定来源与原件），不替代 Research 的证据授权 |
| 用户作出人工决定，并显式转入商品准备 | [市场研究与选品合同](market-research-selection.md)、[商业评估产品边界](../../../product/flows/research-commercial-assessment-v1.md) | Research 决定及原 Collection/Listing 交接，各自持有事实 |

## 当前业务职责与事实边界

业务入口和交接以 [产品流程](../../../product/flows/market-research-selection-centers-v1.md)、[现行产品流程总览](../../../product/flows/README.md) 及 [#1070 已确认业务顺序](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1070#issuecomment-6723153232) 为准，UI/IA 遵循 [新原型及现行产品决定](../../../product/final-ui-ia-authority.md)。已有商品可直接进入原商品准备，不以调研或经营评估为必经前置；探索路径中，市场调研输出有依据的机会与产品要求，智能选品核对实际供货商品/SKU、经营条件与风险，人工决定后才走原转入。已有货源也可选择反向验证目标市场。两者不复制商品事实、运行状态或转入回执。

- **市场观察不等于真实销量/市场整体趋势。** 保留来源、采集时间、站点/国家、版本及数据可得性；缺真实销量、采购报价、MOQ 或适用费用时明确 UNKNOWN，不自动补齐。
- **Research 不复制 Canonical ProductSnapshot。** 研究证据关系、候选比较、经营假设/评估及人工决定属于 Research；原始来源/商品/已批准素材仍分别属于 Sourcing、Catalog、Collection、Asset；平台提交由 Listing/Marketplace 负责。
- **参考成本计算与人工决定分开。** 早期浏览器内临时试算方案已由 [#1205 评估持久化增量](research-commercial-assessment-persistence-v1.md) 进一步收敛，不能恢复两份并行的权威利润计算，也不能把正利润自动转成批准/采购。
- **销售目标与资料来源分开。** 当前优先研究目标为 SHEIN 美国站；Amazon 可作为竞品/市场资料、1688 可作为供货来源，不能把来源平台当作销售目标或由合成样本推断真实平台已接通。
- **2–5 件候选的固定对比只是获准窄切片。** 原合同/测试能证明准确样本比较与人工决定路径，不证明从任意市场方向主动发现机会的完整智能体已经可用。AI 执行仍需要单独启用、允许工具、当前预算/权限与准确回执。

## 交付状态在哪里查询

[市场调研 Epic #1070](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1070)、[竞品调研 #1072](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1072)、[选品决策 #1073](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1073)、[货源/利润 #1074](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1074) 和 [执行排序 #137](https://github.com/henryxu1008/shuomi-ai-commerce/issues/137)。不能用设计冻结、PR 合并或离线 PASS 替代真实来源、模型、费用、企业权限或客户验收。[#1205](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1205#issuecomment-6738952334) 已按限定工程范围关闭，重新登录找回、修改条件另存及完整现场验收在该收口记录中仍为 NOT_RUN；不据此重开旧任务或声称完整业务已验收。

原冻结合同保留路径及历史证据；旧部署、Figma 或授权记录不构成当前运行许可。
