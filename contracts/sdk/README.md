<!-- Levier — SDK canonical contracts (L1 model + operation vocabulary). -->

# SDK 契约（语言无关）

本目录是 `docs/specs/SDK_PARADIGM.md` 中 L1 规范模型与 G0–G2 操作词表的机器可读/可校验
补充。它不替代线上协议：

- HTTP API：`docs/api/openapi.yaml`
- App WebSocket：`contracts/app-ws.schema.json`
- RuntimeChannel：`proto/middleware/runtime/v1/runtime.proto`

## 文件

| 文件 | 内容 |
|---|---|
| `canonical-models.schema.json` | L1 规范模型（Error / ToolSpec / ToolCall / ToolResult / Message / ModelProfile / Timeouts / Event / SessionRef）的 JSON Schema |
| `capabilities.json` | 能力词表：协议特性、执行能力、部署属性、Run 要求，以及依赖与约束 |
| `operations.json` | 统一操作词表：规范操作名、侧别、等级（G0/G1/G2） |
| `profile.md` + `profile_resolution.py` | 共享 profile / 项目配置 / 凭据解析规范与参考实现（Python 两份副本由同步脚本与契约测试锁定） |
| `conformance/` | 语言无关一致性 fixture（消息规范化、能力准入、上下文/客户端操作） |

## 规则

1. 语言 SDK 的公开类型字段名与空值语义必须与 `canonical-models.schema.json` 对齐；
   JSON 线格式中的 `arguments_json` / `result_json` 字符串由 L0/L1 适配器在边界转换一次。
2. 能力名只能在 `capabilities.json` 登记后使用；未登记能力不得写入公开能力表。
3. 操作名用于跨语言文档、错误与一致性测试；语言绑定的命名风格可以不同，语义必须相同。
4. 变更遵循增量原则：新增可选字段/能力/操作可以兼容；破坏性变更提升规范主版本。
5. 修改 profile/凭据解析时先改 `profile.md` 与 `profile_resolution.py`，运行
   `python scripts/sync_sdk_profile.py`，并保持 `conformance/` fixture 与参考 runner 全绿。
