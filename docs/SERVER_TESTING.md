<!-- Levier — bare Linux server acceptance. -->
# 裸 Linux 服务器验收

> 目的：在没有预装 Go/Docker 的服务器上，从零验证 Levier 的工业化和功能承诺。
>
> 本文只记录可复现步骤和结果，不包含任何服务器地址、账号或密码。

---

## 1. 已验证的环境

| 项 | 值 |
|---|---|
| OS | Ubuntu 24.04 amd64 |
| 内存 | 1.6 GB + 2 GB swap（验收时新增） |
| 磁盘 | 40 GB，剩余 33 GB |
| 预装 | PostgreSQL 16、Python 3.12、git、psql |
| 验收时安装 | Go 1.26.4、make、python3.12-venv、Docker 29 + Compose v2 |
| 端口占用 | 8080 已被其他服务占用，验收使用 18080 / 9090 |

> 1.6 GB 内存可以完成全部测试，但建议加 swap；Go 编译和 pip 安装峰值较高。

---

## 2. 从零准备

### 2.1 Go

官方 `go.dev` 在部分网络不可达，使用镜像：

```sh
curl -fsSL https://mirrors.aliyun.com/golang/go1.26.4.linux-amd64.tar.gz -o /tmp/go.tgz
tar -C /usr/local -xzf /tmp/go.tgz
echo 'export PATH=/usr/local/go/bin:$PATH' >> /root/.profile
echo 'export GOPROXY=https://goproxy.cn,direct' >> /root/.profile
```

### 2.2 Python 与 make

```sh
apt-get update
apt-get install -y python3.12-venv make
```

### 2.3 PostgreSQL

使用独立的库，避免影响服务器已有数据：

```sh
su - postgres -c "psql -c \"CREATE ROLE levier LOGIN PASSWORD 'change-me';\""
su - postgres -c "psql -c \"CREATE DATABASE levier_ci OWNER levier;\""
export LEVIER_DATABASE_URL='postgres://levier:change-me@127.0.0.1:5432/levier_ci?sslmode=disable'
```

### 2.4 Python 依赖

```sh
cd <repo>
python3 -m venv execution/react_runtime/.venv
python3 -m venv execution/mcp_runtime/.venv
execution/react_runtime/.venv/bin/pip install -e execution/agent_core \
  -e execution/runtime_sdk -e execution/echo_runtime -e execution/react_runtime \
  -e execution/langgraph_runtime -e execution/mcp_runtime -e sdk/python -e sdk/levier
execution/mcp_runtime/.venv/bin/pip install -e execution/mcp_runtime
```

### 2.5 Docker（可选）

如果要做真实 sandbox E2E：

```sh
apt-get install -y docker.io docker-compose-v2
systemctl enable --now docker
```

Docker Hub 可能不可达；可以本地 `docker save` 后上传，再 `docker load`：

```sh
docker save alpine:3.20 -o alpine320.tar
scp alpine320.tar <server>:/root/
ssh <server> 'docker load -i /root/alpine320.tar'
```

Sandbox E2E 需要一个长驻镜像；可以用本地 alpine 构建：

```dockerfile
FROM alpine:3.20
CMD ["sleep","3600"]
```

---

## 3. 拉取代码

私有仓库没有服务器凭据时，直接打包当前工作区：

```sh
tar -czf levier-src.tgz --exclude=.git --exclude=bin --exclude=data \
  --exclude=temp --exclude=.venv --exclude=__pycache__ \
  --exclude=.env --exclude=.env.local .
scp levier-src.tgz <server>:/root/
ssh <server> 'mkdir -p /root/levier && tar -xzf /root/levier-src.tgz -C /root/levier'
```

**重要：** 从 Windows 打包会把 CRLF 带过去，Linux 上 `gofmt` 会把所有 Go 文件判为未格式化。上传后统一转 LF：

```sh
python3 - <<'PY'
import os
skip = {'.git', '.venv', 'bin', 'data', 'node_modules', '__pycache__', 'dist'}
for root, dirs, files in os.walk('.'):
    dirs[:] = [d for d in dirs if d not in skip]
    for name in files:
        path = os.path.join(root, name)
        data = open(path, 'rb').read()
        if b'\x00' in data or b'\r\n' not in data:
            continue
        open(path, 'wb').write(data.replace(b'\r\n', b'\n'))
PY
```

如果上传的是 git bundle，`git clone` 后不会出现这个问题。

---

## 4. 验收命令

```sh
export PATH=/usr/local/go/bin:$PATH
export GOPROXY=https://goproxy.cn,direct

make lint
go test ./... -count=1
LEVIER_TEST_POSTGRES=1 \
  LEVIER_TEST_DATABASE_URL="$LEVIER_DATABASE_URL" \
  go test ./... -count=1

make deps-check
make runtime-sdk-test
make react-runtime-test
make mcp-runtime-test
make langgraph-runtime-test
make sdk-test
make counter-agent-test
make crewai-agent-test

LEVIER_I3_DATABASE_URL="$LEVIER_DATABASE_URL" \
  LEVIER_I3_PSQL=/usr/bin/psql \
  python3 tests/e2e/i3_multireplica.py
```

真实 sandbox（需要 Docker）：

```sh
LEVIER_DOCKER_E2E=1 \
LEVIER_DOCKER_E2E_IMAGE=levier-e2e:local \
LEVIER_DOCKER_TEST_IMAGE=levier-e2e:local \
  go test ./internal/runtime/sandbox -run 'TestSandboxE2EMatrix|TestDockerProviderLive' -count=1 -v
```

---

## 5. Fault matrix（无真实模型 key）

`tests/e2e/fault_matrix.py` 需要一个模型 provider。没有可用 key 时，用本地确定性 stub：

```sh
LEVIER_DATABASE_URL="$LEVIER_DATABASE_URL" \
LEVIER_CONFIG=/path/to/control.yaml \
LEVIER_URL=http://127.0.0.1:18080 \
  make fault-matrix-stub
```

它做三件事：

1. 启动 `tests/e2e/stub_provider.py`（OpenAI-compatible SSE，返回固定的 counter 工具调用）；
2. 迁移数据库并写入 provider `deepseek`，`base_url` 指向 stub，`secret_ref=fake`，环境变量 `LEVIER_SECRET_FAKE=dummy`；
3. 运行 `tests/e2e/fault_matrix.py`，结束后停止 stub。

如果控制面配置仍监听 `127.0.0.1:8080`，可以省略 `LEVIER_URL`。如果端口被占用，复制一份配置并把 `http.addr` 改成空闲端口，同时设置 `LEVIER_URL`。

---

## 6. 验收结果（2026-12-09）

| 项 | 结果 |
|---|---|
| `make lint` | PASS（gofmt/vet/secrets/structure/scripts） |
| `go test ./...` | PASS |
| `LEVIER_TEST_POSTGRES=1 go test ./...` | PASS |
| `make deps-check` | PASS（35 packages / 9 rules） |
| runtime-sdk | 160 PASS（Linux 下 MCP integration 1 skip，单独 mcp venv 后覆盖） |
| mcp-runtime | 28 PASS（Unix socket 用例全跑） |
| langgraph-runtime | 9 PASS |
| sdk / examples | 26 + 4 + 4 PASS |
| I3 多副本 | 11/11 PASS |
| fault matrix | 5/5 PASS（react kill、MW restart、App disconnect、cancel、timeout） |
| sandbox Docker E2E | 通过（生命周期、会话卷跨容器、回收、冷启动、加固；网络边界需配置网关后单独跑） |

---

## 7. 注意事项

- **真实模型路径**仍需可用 key。fault matrix 的 stub 只验证调度、重试、租约、事件和工具桥，不验证模型质量。
- **Docker Hub 可能被墙**：镜像用 `docker save/load` 或先在其他机器拉取。
- **8080 常被占用**：验收配置应使用空闲端口，并同步设置 `LEVIER_URL`。
- **Windows 打包必须转 LF**，否则 `make lint` 会误报。
- **1.6 GB 内存**建议加 2 GB swap，否则 Go 编译和 pip 安装可能 OOM。
- 服务器上的密码/密钥不要写进仓库；本文件不记录任何凭据。
