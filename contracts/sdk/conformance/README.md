<!-- Levier — SDK conformance fixtures. -->

# SDK 一致性 Fixture

这里的 JSON 用例是语言无关的 SDK 行为契约，供各语言 App/Runtime SDK 的测试 runner 复用。
设计门禁见 `docs/specs/SDK_PARADIGM.md` 第 8.3 节。

| 文件 | 覆盖 | Python 参考 runner |
|---|---|---|
| `messages.json` | App `run.submit` 的 prompt / 结构化 messages 规范化与拒绝规则 | `tests/contract/test_contract.py` |
| `capabilities.json` | Runtime 执行能力准入（声明 vs 拒绝，错误 code 稳定） | 同上（构造 `RunContext` 执行操作） |
| `context_operations.json` | App 上下文/运行客户端线请求（`context.*` / `run.submit` / pending 读模型） | 同上（`LevierClient` + fake transport） |

已有协议 golden 仍在本目录之外：

- App HTTP 路由：`docs/api/openapi.yaml`
- App WebSocket：`contracts/app-ws.schema.json`、`sdk/python/tests/fixtures/*`
- RuntimeChannel：`tests/contract/envelopes.json`、`proto/middleware/runtime/v1/runtime.proto`
- Agent 循环事件序列：`execution/agent_core/conformance/fixtures/*`

## 运行（Python 参考实现）

```sh
PYTHONPATH=execution/runtime_sdk/src python tests/contract/test_contract.py -v
```

## 新增语言绑定要求

- **G0**：必须跑通 `messages.json` 全部用例、`context_operations.json` 中的 `run.submit`
  用例，以及 App/Runtime 协议 golden。输入校验错误必须归一为规范错误 kind
  `INVALID_ARGUMENT`（Python 参考实现由 `ValueError`/`TypeError` 映射）。
- **G1**：若实现了对应操作，必须跑通 `capabilities.json` 中相关用例与
  `context_operations.json` 的 `context.*`/`pending_request` 用例，验收稳定错误 code、
  事件/结果形状与线请求；未实现的操作跳过但需在语言 SDK 文档声明。
- `declared: []` 在能力 fixture 中表示**显式空声明**（严格模式）；`capabilities=null/未声明`
  的 legacy 宽松行为由各语言自己的单元测试覆盖，不混入 fixture。
- 本目录只做增量扩展：新增字段/用例不改变已有用例含义；破坏性变更提升 `version`。
