# Echo Runtime

最小的一致性夹具（conformance fixture），不是可选的产品 runtime。

它只做一件事：

```python
async def run(ctx: RunContext) -> str:
    await ctx.reply("echo")
    return "completed"
```

存在的意义有三个，都和功能无关：

1. **冒烟门禁**。`docker compose --profile smoke` 用它跑通"提交 run → 派发 → 事件 → 完成"
   整条链路，不需要模型 key，也不依赖外部 API。门禁应该测机制，不应该测第三方服务。
2. **最小可用 runtime 的活文档**。45 行、零额外依赖，新接入者照着它能写出自己的 runtime。
3. **零能力 daemon 的行为基准**。它什么都不声明，所以只会被"不要求任何能力"的 run 选中；
   控制面在只有一个无能力 daemon 时的表现，用它就能复现。

别和 `levier daemon check` 混淆：那是 `internal/runtime/daemoncheck` 里一个 **Go** 写的
协议级假 daemon，用来检查一个控制面能不能正常握手和派发，和这个 Python 包没有关系。

如果要一个能干活的 runtime，用 `execution/react_runtime`（内置常驻 runtime，能力齐全）；
如果要图执行，用 `execution/langgraph_runtime`（可选 helper 包）。

## 它声明什么能力

什么都不声明。这个 runtime 没有 `checkpoint`、没有 `session`、没有 `waiting`，
所以它只会被"不要求任何能力"的 run 选中——这本身就是能力选点的一条活体测试。

## 运行

```sh
PYTHONPATH=execution/runtime_sdk/src \
  python -m levier_echo_runtime \
  --config execution/echo_runtime/runtime.yaml
```

CLI：

```text
--config PATH       runtime YAML
--check             validate and exit
--print-config      print redacted effective config
--version           print package version
--log-level LEVEL   override logging level
```

该包同时是 Runtime SDK 的最小集成示例：没有 LLM、没有策略、没有 MCP client。
