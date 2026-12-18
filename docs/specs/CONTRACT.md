<!-- Levier — RuntimeChannel contract compatibility rules. -->

# RuntimeChannel 契约冻结规则

| 项目 | 内容 |
|---|---|
| 版本 | v1 |
| 源文件 | `proto/middleware/runtime/v1/runtime.proto` |
| 生成物 | `gen/`、`execution/runtime_sdk/src/middleware/` |
| 基线 | `buf breaking --against '.git#branch=main'` |
| 黄金样本 | `tests/contract/envelopes.json` |
| 关联规范 | [`DAEMON_CONTRACT.md`](DAEMON_CONTRACT.md)、[`SDK_PARADIGM.md`](SDK_PARADIGM.md)、[`../api/openapi.yaml`](../api/openapi.yaml)、`contracts/app-ws.schema.json` |

## 1. 唯一事实来源

- proto 是 RuntimeChannel 的唯一事实来源；`DESIGN.md`、`ARCHITECTURE.md` 与本文件是说明镜像。
- Go/Python 生成代码只由 `buf generate` 产生，不手工修改。
- 字段/语义变更必须先改 proto，再改文档/实现/黄金样本与测试。
- App HTTP 契约以 `docs/api/openapi.yaml` 为准；App WS 以 `contracts/app-ws.schema.json` 为准；
  SDK 语言无关行为以 `docs/specs/SDK_PARADIGM.md` + `contracts/sdk/` 为准。

## 2. v1 允许的变更

1. 新增 message 字段（使用新的未占用 field number）。
2. 新增 enum value（保留 `*_UNSPECIFIED = 0`）。
3. 新增 message 类型。
4. 新增 service method（需明确兼容策略；现有 `RuntimeService.Channel` 不变）。

## 3. v1 禁止的变更

1. 删除字段或 message。
2. 重命名字段/消息/enum value。
3. 修改字段类型或 field number。
4. 复用已删除的 field number（必须 `reserved` 编号和名称）。
5. 改变 oneof 成员语义或增删 oneof 成员而不确认所有 Handler 的 default 分支拒绝未知 payload。
6. 把必填语义改成可选或反之，除非同步更新所有校验/文档/黄金样本。
7. 修改 `Envelope.attempt` / `Envelope.lease_epoch` 的作用域与 fencing 语义。

任何破坏性变更必须新建 `middleware.runtime.v2` 包，而不是修改 v1。

## 4. 字段编号

- 新增字段使用下一个未使用编号；删除字段必须 `reserved` 编号和名称。
- `Envelope` 的 field 10–20 已分配；新增 payload 从 21 开始。
- `Hello`/`TaskAssign`/`Event` 等新增字段不得改变已有字段含义。

## 5. 事件与 fencing

- 持久事件才消耗 `seq`（每个 `(run_id, attempt)` 从 1 递增）；ephemeral 固定 `seq=0`。
- daemon 事件 `seq < 2^62`；MW 事件 `seq >= 2^62` 且 `source=mw`。
- 旧 daemon 由 `Envelope.lease_epoch` 识别；Run 重排队后必须递增。
- 事件的 `attempt` 来自 `Envelope.attempt`，用于 `(run_id, attempt, seq)` 分区。
- terminal 后禁止持久事件；`waiting` 前必须有成功 checkpoint；事件/字段规范见
  [`SDK_PARADIGM.md`](SDK_PARADIGM.md) §7.6。

## 6. JSON 表示

- 文档与黄金样本使用 proto 原字段名（snake_case）。
- 服务端 protojson 使用 `UseProtoNames: true`，避免生成代码默认 camelCase 与文档漂移；gRPC JS/TS 客户端按 proto 字段名/生成映射处理。
- App HTTP API 使用 snake_case JSON；不要直接复用 protojson 默认命名。
- proto3 JSON 的 int64 编码为字符串时，黄金样本遵循该规则；`arguments_json/result_json` 等协议字符串内容为 JSON 文本。

## 7. 检查

```sh
buf lint
buf build
buf breaking --against '.git#branch=main'
go test ./internal/contract/protocol -run TestContractGolden
PYTHONPATH=execution/runtime_sdk/src python tests/contract/test_contract.py -v
```

黄金样本必须同时被 Go 与 Python 解析；任何一侧失败都视为契约破坏。SDK 行为基准测试（含 profile
同步与 conformance fixture）同样在 `tests/contract/test_contract.py` 中执行。
