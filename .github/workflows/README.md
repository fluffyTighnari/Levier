# .github

职责：GitHub Actions CI。

入口：`.github/workflows/ci.yml`。

发布工作流：`release.yml`（tag 触发 GitHub Release/GHCR）、`pypi.yml`（tag/手动发布 PyPI）、`npm-publish.yml`（仅手动发布 TypeScript SDK 到 npm，不触发 tag 相关发布）。

当前 CI job：

```text
go            make lint / deps-check / test / build / functional-test
console       npm ci / generate:api / typecheck / test / build
typescript    npm ci / check-generated / typecheck / test / build / conformance / boundary
go-postgres   go test ./... with LEVIER_TEST_POSTGRES=1
i3-multireplica  multireplica E2E
proto         make proto-lint / proto-check
python        runtime / contract / Python CLI / make cli-check / make functional-test
cli-wrappers  Windows/macOS wrapper 契约与 test_processes/test_entrypoints 功能测试
```

不负责：本地开发脚本、部署、运行时配置。

本地对应：

```sh
make lint
make test
make build
make proto-lint
make proto-check
make react-runtime-test
```
