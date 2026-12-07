# Product Sourcing Handoff

Source work follows the [Product Domain contract](../architecture/domains/catalog/product-domain-contracts.md), [current owners](../architecture/project-boundaries.md) and **PD-GREENFIELD-NO-LEGACY-MIGRATION-2026-09-08**: fresh installation and empty business data.

## 相关领域入口

- [Sourcing：来源证据与采集、发布](../architecture/domains/sourcing/README.md)
- [Catalog：版本、我的数据和素材批准](../architecture/domains/catalog/README.md)
- [Research：市场证据与人工选品](../architecture/domains/research/README.md)

本页是业务交接概览，不重新定义上述 owner 的授权、事务、发布与来源可用性。1688 新采集通道以已批准浏览器 collector 为准，[历史静态 HTTP 来源证据](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1193)不能被当作新的默认采集能力。

## Current path

Verified effective Organization / actor / source access -> current acquisition adapter -> SourceEnvelope -> admitted InternalProducer / SRC transaction -> Catalog publisher -> immutable ProductSnapshot -> explicit asset approval -> deterministic downstream readiness.

| Responsibility | Current owner |
| --- | --- |
| 1688 browser evidence | `internal/integration/acquisition/a1688/browser` and `internal/integration/acquisition/browsercollector` |
| Amazon acquisition | `internal/integration/acquisition/amazon` and the admitted browser/plugin entry |
| POD / SDS specialization | `internal/integration/sds` and `internal/app/pod` |
| Source identity and publication values | `internal/product/sourcing` |
| Authorized operation and transaction assembly | `internal/app/productsourcing` |
| Canonical facts and approved assets | `internal/product/catalog` and `internal/product/asset` |

## Contract

来源平台不等于目标销售平台；下游 Marketplace 独占协议与载荷。来源版本/fingerprint、raw reference、warnings、lineage、publication 身份、幂等及明确批准按 [Product Domain Contracts](../architecture/domains/catalog/product-domain-contracts.md) 和 [来源闭环](../architecture/domains/sourcing/source-business-flow.md)；本页不再重述冻结合同。原交接约束见 [原固定合同与历史证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/54e63c0930ba8bc48953ad85d22d4589d1d2ad25/docs/product/product-sourcing-handoff.md#L28-L32)。

## Recovery and delivery

原 actor、Organization 与 key 的核实、UNKNOWN 及拒绝换键沿原总合同与来源闭环 §5；缺失/不可见不证明未提交。

Normal configuration and user operations are documented in [operations](../operations/README.md#products), the [capture extension](../../extensions/product-capture/README.md) and [batch import contract](../architecture/domains/sourcing/1688-batch-import.md). Current execution scope, real-source availability and acceptance evidence belong to the current Issue / PR, not a static status snapshot.
