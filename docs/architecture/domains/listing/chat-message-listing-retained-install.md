# 存量 Workbench 安装消息刊登表

适用 #1842。基线 `7e88d52cd258bbdb24e7ba42cbde72a8f081518b`。本页补充[已审消息关联设计](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1842#issuecomment-7550086436)的存量安装边界。用户在 36520 可从原 Chat 消息打开「核对刊登」，重开后沿原消息查看同一件商品和回执。试用实例的更新和真实业务试用沿各自授权执行。

## 所有者与入口

Workbench 继续持有消息关联和各阶段的原请求键。原 Listing Submission 继续持有外部执行、未知结果和回执。表定义、应用读写和外部动作沿已合入的 #1877。新库与存量库共用这一份已批准的表定义。存量库通过原 `ai-workbench-schema-init` 的单一显式操作准备。应用启动仅检查是否可用。历史记录沿原入口读取，没有回填。

## 事务与授权

- 从既有 owner 入口核对精确数据库名、服务端地址和端口，并核对执行角色对消息表的所有者权限，沿用 Workbench 受限运行角色的权限检查。数据库级事务锁与有限锁等待串行安装。必要的消息表锁保护已核对的父键。
- 仅接受两表全缺或两表均完整且具有原约束和权限的布局。全缺时在同一事务创建绑定与阶段表，只给原受限角色 SELECT 和 INSERT，提交前核对边界。两表已满足合同时重跑无写入。单表、形状或权限异常、错误目标、锁超时或任何语句失败均退出，事务回滚。原会话、消息、业务请求键及原权限保留。
- 继续沿原商品、店铺与发布授权。该命令只准备 Workbench 库，无队列、模型调用或 Shopify 请求。

## 配对与验证

36520 的已知 Chat V1 约束先按已合入的 `--chat-turn-only` 升到 V1/V2，随后独立安装消息刊登表。使用配对前后端确认旧会话、原回执和新消息入口。停止试用时保留新增表和任何已经记录的阶段。恢复旧应用前按精确版本核对它能否读取当前 Chat 布局，已发或待核实的原操作按原键回查。


`--message-listings-only` 由 Workbench schema owner 使用。连接通过私有 `AI_WORKBENCH_SCHEMA_DSN` 提供。

```text
go run ./cmd/ai-workbench-schema-init --message-listings-only --runtime-role ai_workbench_runtime --expected-database <approved-database> --expected-server-address <approved-server-IP> --expected-server-port <approved-server-port>
```
复用[隔离结构副本和 #1877 正常入口证据](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1842#issuecomment-7559660254)。本次新增验证集中在 owner 入口的全缺安装、重复执行、错误目标或部分安装、权限漂移及失败回滚。核对原消息和授权，随后用配对候选确认正常 Chat 入口。已验证的独立 Shopify 发布试用留在原证据。
