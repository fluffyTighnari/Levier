# levier-langgraph-runtime

Run a LangGraph graph as a Levier runtime. **The graph is the only thing you
write** — the daemon, the connection, sessions, pauses, and event emission are
already here.

## Start a daemon

```yaml
# langgraph.yaml
middleware:
  address: "levier:9090"
  auth_token: "change-me"

runtime:
  name: "lg1"
  instance_id: "daemon-langgraph-1"
  graph: "my_graph:build"       # module:factory, called once per run
  final: "my_graph:final"       # optional: turn the final state into the reply
  session:
    store: "file"
    path: "/var/lib/levier/sessions/langgraph"
```

```bash
python -m levier_langgraph_runtime --config langgraph.yaml
```

## Write the graph

```python
from langgraph.graph import END, START, StateGraph
from langgraph.types import interrupt
from levier_langgraph_runtime import tool_caller


def build(ctx, saver):
    """Called once per run. Nothing here is shared between runs."""
    call_tool = tool_caller(ctx)          # safe to use inside sync nodes

    def plan(state):
        result = call_tool("search_places", {"city": state["city"]})
        return {"places": result.result_json if result.ok else ""}

    def approve(state):
        answer = interrupt({"question": "ok?", "plan": state})   # pauses the run
        return {"approved": str(answer) == "yes"}

    graph = StateGraph(State)
    graph.add_node("plan", plan)
    graph.add_node("approve", approve)
    graph.add_edge(START, "plan")
    graph.add_edge("plan", "approve")
    graph.add_edge("approve", END)
    return graph.compile(checkpointer=saver)


def final(state):
    return state.get("plan_text", "")
```

## What the helper does for you

| 事情 | 说明 |
| --- | --- |
| 暂停与恢复 | `interrupt()` → 运行进入 `waiting`，人工答复后同一 run 从断点继续 |
| 会话 | 声明 `session` 时，图状态存到 `runtime.session.path`，下一轮接着聊 |
| 重试 | 同一 run 重试时，优先用它自己的 checkpoint（比会话副本新） |
| 事件 | 每个节点的 `graph.node.started/finished`、`graph.interrupted`、`graph.completed` |
| 工具 | `tool_caller(ctx)` 返回同步调用器，节点里直接调 App 工具 |

## 三条注意事项

1. **`build` 每次 run 调用一次**，不要把状态放在模块级变量里——那个进程可能同时在跑多个 run。
2. **节点里不能用 `await ctx.call_tool`**：LangGraph 在 worker 线程跑同步节点，用 `tool_caller(ctx)`。
3. **没有 `final` 就没有回复**：图的结果在 state 里，App 收不到消息。给一个 `final` 函数把它转成文本。
