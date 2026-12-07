# 35444 试用库接入店铺查询与语音界面

> **历史隔离原型，不可执行。** 2026-11-13 的完整设计、评审、命令约束、分层验证及失败记录见[固定历史](https://github.com/henryxu1008/shuomi-ai-commerce/blob/10f475bf5f3c170b1f6442dfe48da9dc10a63f05/docs/architecture/domains/workbench/chat-retained-1260-trial.md)。原准入仅限当时隔离原型，不是原实例或通用数据迁移许可。

现行入口及授权查[正式接线设计](chat-35444-retained-wiring-design.md)、[开发试用最小准入](chat-retained-minimal-admission-proposal.md)、[#1263](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1263)。后续原实例已按当次授权接线启动，不反推旧原型可用于原库；当前现场和完整产品验收仍按实际证据。业务查询沿[店铺查询架构](chat-visible-store-query.md)。

## 用户结果与边界

原目标为保留会话、业务资料、身份与账本，接入店铺概况和语音草稿。显式店铺概况可走零模型路径；自由文本意图仍依赖受管模型，不用关键词猜测替代。

## 数据与权限：候选接入合同

仅历史原型，准确 schema、ACL、身份、锁及旧列差异见固定历史；实际操作以正式入口及当前目标核验为准。原 aiworkbench owner、单库事务、最小列权限、原调用/预留及 UNKNOWN 保持，不盲目执行旧 DDL、不授予整表写入。

## 一致性、回退和验证

旧快照不能覆盖新版写入；任何恢复须保全当前数据、准确回执及必要 owner，无法证明一致性时停止写入并核实。禁止把旧版拒绝新版结构当作可无损回退的证明，禁止清理共享卷。

## 语音组合

保留原有界语音草稿可编辑、不自动发送的合同；真实麦克风与外部语音识别未由隔离替身证明。

## 评审结论

原 IMPLEMENTATION_READY 仅对应隔离原型及其独立检查。实际原实例接线须沿正式合同和单独授权。

## 2026-11-13 隔离验证记录

原 schema/ACL 比较、受控浏览器、合成模型与故障验证仅绑定当时版本。完整数据、SHA 和未执行项见[原记录](https://github.com/henryxu1008/shuomi-ai-commerce/blob/10f475bf5f3c170b1f6442dfe48da9dc10a63f05/docs/architecture/domains/workbench/chat-retained-1260-trial.md#2026-11-13-隔离验证记录)。

## 本轮增量与后续缺口

旧临时原型不能用于原库；后续正式入口及恢复边界见文首。

## 2026-11-13 真实 owner 浏览器与服务增量

原真实 owner 浏览器测试使用合成身份/店铺；服务启动使用隔离合成配置，不证明原实例全量运行。

## 新版写入后的恢复方案与隔离证据

有新版写入后保全并验证支持该结构的新版恢复；旧快照仅供隔离诊断，不覆盖后续事实。真实跨库与外部系统恢复仍按原证据。

## 完整配置与真实登录的进度

合成身份登录与原实例登录、完整内容任务运行分别验证；不将历史阶段记录当作当前现场。

## 2026-11-13 新空项目组合与写入后恢复

原隔离恢复核对保留完整证据，但不证明对象存储、身份、Temporal 等全系统恢复或在途任务恢复。原引擎中断、恢复及 15.445282 AI 点预留事实见[原完整记录](https://github.com/henryxu1008/shuomi-ai-commerce/blob/10f475bf5f3c170b1f6442dfe48da9dc10a63f05/docs/architecture/domains/workbench/chat-retained-1260-trial.md#2026-11-13-新空项目组合与写入后恢复)；不推断当前状态、不释放或重发原调用。
