import { useState } from "react";
import {
  ArticleOutlined,
  DnsOutlined,
  PlayArrow,
  Refresh as RefreshIcon,
  Stop
} from "@mui/icons-material";
import {
  Alert,
  Box,
  Button,
  Chip,
  IconButton,
  Snackbar,
  Stack,
  Tooltip,
  Typography
} from "@mui/material";

import { ApiError, getJSON, postJSON } from "../api/client";
import type {
  AdminManagedProcessListResponse,
  AdminRunnerListResponse,
  ManagedProcessActionResponse,
  ManagedProcessView,
  RunnerView
} from "../api/types";
import { EmptyState, ErrorState, LoadingState, StaleNotice } from "../components/AsyncState";
import DataTable, { type Column } from "../components/DataTable";
import KpiCard from "../components/KpiCard";
import PageHeader from "../components/PageHeader";
import Panel from "../components/Panel";
import RunnerLogsDialog from "../components/RunnerLogsDialog";
import StatusBadge from "../components/StatusBadge";
import { useApi } from "../hooks/useApi";
import { formatDate, formatRelative } from "../lib/format";

const PROCESS_STATE: Record<string, { label: string; color: "default" | "success" | "warning" | "error" | "info" }> = {
  unknown: { label: "未知", color: "default" },
  stopped: { label: "已停止", color: "default" },
  starting: { label: "启动中", color: "info" },
  running: { label: "运行中", color: "success" },
  stopping: { label: "停止中", color: "warning" },
  exited: { label: "已退出", color: "default" },
  failed: { label: "失败", color: "error" }
};

function processState(state?: string) {
  return PROCESS_STATE[state ?? ""] ?? { label: state ?? "未知", color: "default" as const };
}

export default function RunnersPage() {
  const runners = useApi<AdminRunnerListResponse>((signal) => getJSON("/admin/runners", signal), [], {
    intervalMs: 5000
  });
  const processes = useApi<AdminManagedProcessListResponse>(
    (signal) => getJSON("/admin/managed-processes", signal),
    [],
    { intervalMs: 3000 }
  );
  const [busy, setBusy] = useState("");
  const [toast, setToast] = useState<{ severity: "success" | "warning" | "error"; message: string } | null>(null);
  const [logTarget, setLogTarget] = useState<ManagedProcessView | null>(null);

  const unavailable = runners.error instanceof ApiError && runners.error.status === 501;
  const runnerRows = runners.data?.runners ?? [];
  const processRows = processes.data?.processes ?? [];
  const running = processRows.filter((process) => process.actual_state === "running").length;
  const failed = processRows.filter((process) => process.actual_state === "failed").length;
  const online = runnerRows.filter((runner) => runner.online).length;

  const action = async (process: ManagedProcessView, verb: "start" | "stop") => {
    setBusy(`${process.runner_id}:${process.name}:${verb}`);
    try {
      const result = await postJSON<ManagedProcessActionResponse>(
        `/admin/managed-processes/${encodeURIComponent(process.name)}/${verb}`,
        { runner_id: process.runner_id }
      );
      setToast(
        result.warning
          ? { severity: "warning", message: result.warning }
          : { severity: "success", message: `${process.name} 已设置为 ${verb === "start" ? "运行" : "停止"}` }
      );
      runners.reload();
      processes.reload();
    } catch (error) {
      setToast({
        severity: "error",
        message: error instanceof Error ? error.message : "更新进程状态失败"
      });
    } finally {
      setBusy("");
    }
  };

  const runnerColumns: Array<Column<RunnerView>> = [
    {
      id: "runner",
      label: "Runner",
      width: 190,
      render: (runner) => (
        <Stack spacing={0.25}>
          <Typography variant="body2" className="mono" sx={{ fontWeight: 500 }}>
            {runner.runner_id}
          </Typography>
          <Typography variant="caption" color="text.secondary" className="mono">
            {runner.hostname || "—"}
          </Typography>
        </Stack>
      )
    },
    {
      id: "status",
      label: "状态",
      width: 100,
      render: (runner) => <StatusBadge status={runner.online ? "online" : "offline"} size="small" />
    },
    {
      id: "processes",
      label: "进程",
      width: 150,
      render: (runner) => (
        <span className="mono">
          {runner.running_processes} / {runner.process_count} 运行
        </span>
      )
    },
    {
      id: "version",
      label: "版本",
      width: 140,
      hideOnSmall: true,
      render: (runner) => <span className="mono">{runner.version || "—"}</span>
    },
    {
      id: "seen",
      label: "最近心跳",
      width: 150,
      hideOnSmall: true,
      render: (runner) => (
        <Tooltip title={formatDate(runner.last_seen_at)}>
          <span>{formatRelative(runner.last_seen_at)}</span>
        </Tooltip>
      )
    }
  ];

  const processColumns: Array<Column<ManagedProcessView>> = [
    {
      id: "name",
      label: "规格",
      width: 180,
      render: (process) => (
        <Stack spacing={0.25}>
          <Typography variant="body2" className="mono" sx={{ fontWeight: 500 }}>
            {process.name}
          </Typography>
          <Chip
            size="small"
            variant="outlined"
            label={process.kind === "app" ? "App" : "Runtime"}
            sx={{ alignSelf: "flex-start", height: 20 }}
          />
          {process.runtime_name ? (
            <Typography variant="caption" color="text.secondary" className="mono">
              runtime {process.runtime_name}
            </Typography>
          ) : null}
        </Stack>
      )
    },
    {
      id: "runner",
      label: "Runner",
      width: 160,
      render: (process) => <span className="mono">{process.runner_id}</span>
    },
    {
      id: "desired",
      label: "期望",
      width: 90,
      render: (process) => (
        <Chip
          size="small"
          variant="outlined"
          color={process.desired_state === "running" ? "primary" : "default"}
          label={process.desired_state === "running" ? "运行" : "停止"}
        />
      )
    },
    {
      id: "actual",
      label: "实际",
      width: 100,
      render: (process) => {
        const state = processState(process.actual_state);
        return <Chip size="small" color={state.color} variant="outlined" label={state.label} />;
      }
    },
    {
      id: "pid",
      label: "PID",
      width: 90,
      hideOnSmall: true,
      render: (process) => <span className="mono">{process.pid || "—"}</span>
    },
    {
      id: "error",
      label: "最近错误",
      width: 220,
      render: (process) =>
        process.last_error ? (
          <Tooltip title={process.last_error}>
            <Typography variant="caption" color="error" noWrap sx={{ display: "block", maxWidth: 200 }}>
              {process.last_error}
            </Typography>
          </Tooltip>
        ) : (
          <Typography variant="caption" color="text.secondary">
            —
          </Typography>
        )
    },
    {
      id: "actions",
      label: "操作",
      width: 160,
      render: (process) => {
        const isRunning = process.actual_state === "running" || process.actual_state === "starting";
        const actionName = isRunning ? "stop" : "start";
        const key = `${process.runner_id}:${process.name}:${actionName}`;
        return (
          <Stack direction="row" spacing={0.5} sx={{ alignItems: "center" }}>
            <Button
              size="small"
              variant="outlined"
              color={isRunning ? "error" : "primary"}
              startIcon={isRunning ? <Stop /> : <PlayArrow />}
              disabled={busy === key}
              sx={{ whiteSpace: "nowrap" }}
              onClick={() => void action(process, actionName)}
            >
              {busy === key ? "处理中…" : isRunning ? "停止" : "启动"}
            </Button>
            <Tooltip title="查看 stdout/stderr">
              <IconButton
                size="small"
                aria-label={`查看日志：${process.name}`}
                onClick={() => setLogTarget(process)}
              >
                <ArticleOutlined fontSize="small" />
              </IconButton>
            </Tooltip>
          </Stack>
        );
      }
    }
  ];

  return (
    <Box>
      <PageHeader
        title="Runners"
        description="本机 Runner 托管的 App / Runtime。启动和停止只作用于 runner.yaml 中已批准的规格。"
        actions={
          <Button
            variant="outlined"
            size="small"
            startIcon={<RefreshIcon />}
            onClick={() => {
              runners.reload();
              processes.reload();
            }}
            disabled={runners.loading || processes.loading}
          >
            刷新
          </Button>
        }
      />

      {unavailable ? (
        <EmptyState
          icon={<DnsOutlined />}
          title="Runner API 未配置"
          description="控制面需要 runner.token（或 LEVIER_RUNNER_TOKEN），并在宿主机启动 levier runner --config runner.yaml。"
        />
      ) : runners.error && !runners.data ? (
        <ErrorState
          error={runners.error}
          onRetry={() => {
            runners.reload();
            processes.reload();
          }}
        />
      ) : (
        <>
          {runners.data ? <StaleNotice error={runners.error} onRetry={runners.reload} /> : null}
          {processes.data ? <StaleNotice error={processes.error} onRetry={processes.reload} /> : null}
          <Box
            sx={{
              display: "grid",
              gridTemplateColumns: { xs: "1fr", sm: "repeat(2, minmax(0, 1fr))", lg: "repeat(4, minmax(0, 1fr))" },
              gap: 2
            }}
          >
            <KpiCard label="在线 Runner" value={online} helper={`共 ${runnerRows.length} 个注册`} icon={<DnsOutlined />} tone="primary" />
            <KpiCard label="已批准规格" value={processRows.length} helper="只能在 runner.yaml 中新增" icon={<ArticleOutlined />} tone="info" />
            <KpiCard label="运行中" value={running} helper={`失败 ${failed}`} icon={<PlayArrow />} tone="success" />
            <KpiCard
              label="离线 Runner"
              value={runnerRows.length - online}
              helper={runnerRows.length - online > 0 ? "期望状态会在重新上线后应用" : "全部在线"}
              icon={<DnsOutlined />}
              tone={runnerRows.length - online > 0 ? "warning" : "neutral"}
            />
          </Box>

          {runners.loading && !runners.data ? (
            <Panel title="Runners" sx={{ mt: 2 }}>
              <LoadingState />
            </Panel>
          ) : runnerRows.length === 0 ? (
            <Panel title="Runners" sx={{ mt: 2 }}>
              <EmptyState
                icon={<DnsOutlined />}
                title="还没有 Runner"
                description="在宿主机执行 levier runner --config runner.yaml --server http://127.0.0.1:8080 --token-file PATH。"
              />
            </Panel>
          ) : (
            <Panel title="Runner" subtitle={`${runnerRows.length} 个注册`} sx={{ mt: 2 }} disablePadding>
              <DataTable
                columns={runnerColumns}
                rows={runnerRows}
                getRowKey={(runner) => runner.runner_id}
                ariaLabel="Runner 列表"
                minWidth={680}
              />
            </Panel>
          )}

          <Panel
            title="受管进程"
            subtitle="启动/停止只发送期望状态；进程由本机 Runner 实际执行"
            sx={{ mt: 2 }}
            disablePadding
          >
            {processes.loading && !processes.data ? (
              <LoadingState />
            ) : processRows.length === 0 ? (
              <EmptyState
                icon={<ArticleOutlined />}
                title="没有已批准规格"
                description="在宿主机 runner.yaml 中声明 specs，Runner 注册后这里会出现对应的 App / Runtime。"
              />
            ) : (
              <DataTable
                columns={processColumns}
                rows={processRows}
                getRowKey={(process) => `${process.runner_id}:${process.name}`}
                ariaLabel="受管进程列表"
                minWidth={760}
              />
            )}
          </Panel>
        </>
      )}

      <RunnerLogsDialog
        open={Boolean(logTarget)}
        runnerID={logTarget?.runner_id ?? ""}
        name={logTarget?.name ?? ""}
        onClose={() => setLogTarget(null)}
      />

      <Snackbar
        open={Boolean(toast)}
        autoHideDuration={5000}
        onClose={() => setToast(null)}
        anchorOrigin={{ vertical: "bottom", horizontal: "center" }}
      >
        <Alert severity={toast?.severity ?? "info"} variant="filled" onClose={() => setToast(null)}>
          {toast?.message}
        </Alert>
      </Snackbar>
    </Box>
  );
}
