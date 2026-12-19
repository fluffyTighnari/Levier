# Levier functional tests

黑盒功能测试，规范见 `docs/specs/FUNCTIONAL_TEST_PARADIGM.md`，实施计划见
`docs/logs/plans/FUNCTIONAL_TEST_BUILD_PLAN.md`。

## 运行

```sh
make functional-test
# 或
python -m tests.functional.run -v
```

可选环境变量：

- `LEVIER_FUNCTIONAL_BIN` / `LEVIER_BIN`：指定被测 `levier` 可执行文件；未设置时使用 `go build ./cmd/levier` 构建到临时目录。使用 Make 时建议 `make functional-test LEVIER_BIN=...` 或设置 `LEVIER_FUNCTIONAL_BIN`（Makefile 内部 `LEVIER_BIN` 变量不会覆盖显式指定）。
- `LEVIER_FUNCTIONAL_PATTERN`：unittest discover 文件名模式，默认 `test_*.py`。
- `LEVIER_FUNCTIONAL_REPORT`：把机器可读 JSON 汇总写到指定文件（含 counts、唯一失败用例、失败摘要、跳过 case/原因、coverage 摘要）。
- `LEVIER_FUNCTIONAL_COVERAGE`：把注册表/schema/入口覆盖明细（命令详情、clause/gate、别名、schema、入口资产）写到指定 JSON 文件。
- `LEVIER_FUNCTIONAL_PYTHON`：指定 Python 产品 CLI 功能测试优先使用的解释器；否则按当前 Python 与项目 venv 执行 `--version` 探测，缺依赖时明确 skip。
- `LEVIER_TEST_POSTGRES=1` + `LEVIER_TEST_DATABASE_URL`：启用真实 PostgreSQL opt-in 测试（未启用时 skip 并记录原因）。
- `LEVIER_DOCKER_E2E=1` + `LEVIER_DOCKER_E2E_IMAGE`：启用真实 Docker E2E opt-in 测试（未启用时 skip 并记录原因）。

依赖：`CLI_PYTHON` 需可导入 `PyYAML`、`jsonschema`；`go` 用于构建 `levier`、兼容入口和 fake tool；Python 产品 CLI 用例需要相应 runtime/App 包（CI `python` job 已安装；本地无依赖时明确 skip 并写明原因）。

## 约定

- 每个用例在独立临时目录和隔离 `LEVIER_HOME` 下运行，默认清除 `LEVIER_*` / `MCP_*` / `RUNNER_*` / `MIDDLEWARE_*` / `MW_*` 等环境变量。
- 命令行、flag、别名与 JSON schema 从 `contracts/cli/commands.yaml` 与 `contracts/cli/schemas/` 读取，不在测试里复制注册表。
- 外部边界用 loopback HTTP 假控制面和 fake Compose/Python 可执行文件替代；默认套件不依赖 Docker、PostgreSQL 或外网。
- 失败输出包含命令、退出码、stdout、stderr；不要写入真实秘密值，测试哨兵只用于泄露扫描。

## 分层

- `test_cli_matrix.py`：全注册表 help/解析/参数/别名/禁用命令。
- `test_profile_tokens.py`：profile、凭据、token 来源与目标绑定。
- `test_secrets.py`：全入口秘密哨兵扫描与脱敏。
- `test_http_errors.py`：loopback HTTP 错误、重试、请求头。
- `test_output_exit_codes.py`：JSON envelope/schema、human/JSON 退出码一致性。
- `test_confirm_dryrun.py`：确认、非 TTY、`--yes`、`--dry-run`、破坏性命令。
- `test_processes.py`：fake Compose/Python、子进程退出码、信号与 wrapper。
- `test_entrypoints.py`：兼容二进制、Python Runtime/App CLI 入口矩阵与入口秘密脱敏。
- `test_real_integration.py`：真实依赖 opt-in 套件。
- `test_traceability.py`：注册表/条款/入口/JSON schema 覆盖报告。
