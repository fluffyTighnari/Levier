<!-- Levier — Sandbox 路径实现记录（由开发节点 A 覆盖写入）。 -->

# 本轮实现记录

## 步骤

- 编号与标题：**0.2 会话存储外部化契约** — store 路径由外部提供，换进程可续。
- 状态：**已完成**。类型为文档标注的「通用（零代码）」：`FileSessionStore` 已支持
  从外部目录读写、原子写（临时文件 + rename）、按 session id 一文件，本轮不需要改
  任何产品代码，只补上把「换进程能续」这条假设真正跑出来的验证。

## 做了什么

按文档 0.2 的「做什么 / 依赖 / 证明」验证「store 路径由外部提供，换进程可续」：

1. **环境变量把 store 外部化（配置层证据）**：`load_runtime_config` 的 `_apply_env`
   已把 `LEVIER_SESSION_STORE` / `LEVIER_SESSION_PATH` 写入 `runtime.session.*`，
   解析为 `RuntimeConfig.session_store` / `session_path`。新增 `test_config.py`
   用例 `test_session_store_path_comes_from_env` 断言语义：跑一次配置即得到
   `store=file`、`path=/sessions`，证明路径由启动方通过环境给出，而非写死在代码里。
2. **换进程后会话仍接上（运行时层证据）**：新增
   `test_session.py::CrossProcessTest.test_state_survives_a_process_swap_through_the_env_path`。
   该用例用同一份 `runtime.yaml` + 同一组 `LEVIER_SESSION_STORE/PATH` 启动**两个独立
   子进程**：
   - 进程 1：`load_runtime_config → from_config → FileSessionStore → save('session-1', ...)`
     后退出（模拟容器/进程销毁）。
   - 进程 2：全新进程、同一外部路径，重新 `load_runtime_config → from_config → load`
     并断言读回 `round-one`（模拟新容器挂同一宿主卷继续第二轮）。
   两个子进程用同一个解释器 `sys.executable`，`PYTHONPATH` 指向 SDK `src`；父进程不持有
   任何内存态，唯一跨进程载体就是环境指定的目录，从而闭合文档的「杀进程 → 换新进程 →
   第二轮仍接上」。

## 改动文件

- `execution/runtime_sdk/tests/test_config.py` — 新增
  `test_session_store_path_comes_from_env`（env → `RuntimeConfig.session_store/path`）。
- `execution/runtime_sdk/tests/test_session.py` — 新增 `CrossProcessTest`，用两个
  子进程验证外部路径上的状态跨进程续接（导入 `os` / `subprocess` / `sys`）。
- `docs/loop/progress.md` — 勾选 0.2 并写摘要。

未改任何生产代码（`FileSessionStore` / `from_config` / `config.py` 均原样复用）。

## 关键设计取舍

- **零代码，只加验证**：文档把 0.2 定为通用零代码步骤，实现已存在。本轮把「声称支持」
  换成「实测支持」，避免后面 2.2 的容器卷接的是没验证过的前提。
- **用真子进程而非同进程新实例**：已有 `test_round_trip_survives_a_new_store_instance`
  只证明「同进程内重建对象能读到」。0.2 的证明要求「换进程」，因此真正起两个
  `python -c` 子进程，进程 1 退出后进程 2 再读，排除任何进程内缓存。
- **走完整 env → config → store 链路**：子进程不直接读 `os.environ` 拼 store，而是
  `load_runtime_config` 解析 YAML + env 覆盖后再 `from_config`，与
  `react_runtime/__main__.py`、`langgraph_runtime/__main__.py` 的真实接线一致。
- **不需要产品代码改动**：`FileSessionStore` 的「路径可注入、目录自动创建、原子写、
  按 id 分文件」正好满足外部化契约；并发写安全由 0.1 的会话租约在派发层串行化保证，
  不在本步范围。

## 验证命令与结果

环境：Python 用平台工具链 `3.12.16`
（`/home/lilex/LoopForge/.data/cli/toolchain/.../python/bin/python3`，系统 `python3` 为
3.11 且无 pip/无 protobuf）；先用该工具链 `pip install protobuf PyYAML grpcio` 安装
SDK 依赖。Go 用 `go1.27.4`。`make` 在沙箱内不可用，按 Makefile 等价命令执行。

- `PYTHONPATH="execution/agent_core/src:execution/runtime_sdk/src" python3 -m unittest discover -s execution/runtime_sdk/tests -p 'test_session.py' -v`
  → **OK（13 tests）**，含新用例 `CrossProcessTest.test_state_survives_a_process_swap_through_the_env_path` PASS。
- `PYTHONPATH="execution/agent_core/src:execution/runtime_sdk/src" python3 -m unittest discover -s execution/runtime_sdk/tests -p 'test_config.py' -v`
  → **OK（10 tests）**，含新用例 `test_session_store_path_comes_from_env` PASS。
- `PYTHONPATH="execution/agent_core/src:execution/runtime_sdk/src" python3 -m unittest discover -s execution/runtime_sdk/tests`
  → **OK（155 tests, 1 skipped）**（补齐 grpcio 后全绿）。
- `go build ./...` → EXIT 0。
- `go vet ./...` → EXIT 0。
- `gofmt -l $(git ls-files '*.go')` → 无输出。
- `bash tests/checks/check_structure.sh` → `structure check: OK (16 units, 7 rules)`。
- `bash tests/checks/check_deps.sh` → `dependency check: OK (9 packages with rules, 35 packages scanned)`。

## 遗留风险

- **跨宿主卷挂载尚未实测**：本步证明的是「同一台机器上换进程能续」。真正的 sandbox
  场景是「换容器挂同一宿主卷」，取决于 2.2 的 `-v levier_sessions:/sessions` 挂载是否
  被 Docker 正确接线，本步不覆盖；2.2 落地后应在验收矩阵第 2 条（换容器）实跑。
- **并发写仍靠上层租约**：`FileSessionStore` 的 rename 是「后写赢」，本身不做并发互斥；
  同会话并发写安全依赖 0.1 的派发租约串行化。若将来出现绕过租约的写路径，需重新评估。
- **无 fsync**：原子写保证不出现半截文件，但未显式 `fsync` 目录/文件；极端掉电可能丢
  最近一次写入。会话可重放/重试，文档允许“不丢卷即可”，暂不加固。
- **SDK 依赖需在目标镜像内预装**：跨进程用例子进程依赖 `protobuf`/`PyYAML`/`grpcio`；
  测试环境通过工具链 pip 安装，容器镜像需在 2.2/2.3 阶段确保这些依赖就位。
