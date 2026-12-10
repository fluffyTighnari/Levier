import {
  AppsOutlined,
  CloudDoneOutlined,
  InboxOutlined,
  MemoryOutlined,
  PlayCircleOutlined,
  Refresh as RefreshIcon
} from "@mui/icons-material";
import { Box, Button, Stack, Typography } from "@mui/material";
import { Link } from "react-router-dom";

import { ApiError, getJSON } from "../api/client";
import { RUN_STATUSES } from "../api/types";
import type { AdminDaemonListResponse, AdminRunListResponse, StatusSnapshot } from "../api/types";
import { EmptyState, ErrorState, LoadingState, StaleNotice } from "../components/AsyncState";
import CapacityBar from "../components/CapacityBar";
import KpiCard from "../components/KpiCard";
import PageHeader from "../components/PageHeader";
import Panel from "../components/Panel";
import RunTable from "../components/RunTable";
import StatusBadge, { statusTone } from "../components/StatusBadge";
import { useApi } from "../hooks/useApi";
import { formatTime, formatUptime, percent } from "../lib/format";

function StatusDistribution({ snapshot }: { snapshot: StatusSnapshot }) {
  const total = snapshot.runs.total;
  if (total <= 0) {
    return (
      <EmptyState
        icon={<InboxOutlined />}
        title="还没有 Run"
        description="App 提交 Run 后，状态分布会在这里按实时数据展示。"
      />
    );
  }
  return (
    <Stack spacing={1.5}>
      {RUN_STATUSES.map((status) => {
        const count = snapshot.runs.by_status[status] ?? 0;
        const tone = statusTone(status);
        return (
          <Box key={status}>
            <Stack direction="row" spacing={1} sx={{ alignItems: "center", justifyContent: "space-between" }}>
              <StatusBadge status={status} size="small" />
              <Typography variant="body2" className="mono" color="text.secondary">
                {count}
              </Typography>
            </Stack>
            <Box sx={{ mt: 0.5, height: 6, borderRadius: 3, backgroundColor: "#f5f5f5", overflow: "hidden" }}>
              <Box
                sx={{
                  height: "100%",
                  width: `${percent(count, total)}%`,
                  borderRadius: 3,
                  backgroundColor: tone.color,
                  transition: "width 250ms cubic-bezier(0.4, 0, 0.2, 1)"
                }}
              />
            </Box>
          </Box>
        );
      })}
    </Stack>
  );
}

export default function OverviewPage() {
  const snapshot = useApi<StatusSnapshot>((signal) => getJSON("/status", signal), [], { intervalMs: 10000 });
  const runs = useApi<AdminRunListResponse>(
    (signal) => getJSON("/admin/runs?limit=8", signal),
    [],
    { intervalMs: 10000 }
  );
  const daemons = useApi<AdminDaemonListResponse>((signal) => getJSON("/admin/daemons", signal), [], {
    intervalMs: 10000
  });

  const initialLoading = snapshot.loading && !snapshot.data;
  const initialError = snapshot.error && !snapshot.data;
  const reloadAll = () => {
    snapshot.reload();
    runs.reload();
    daemons.reload();
  };
  const daemonsUnavailable = daemons.error instanceof ApiError && daemons.error.status === 501;

  return (
    <Box>
      <PageHeader
        title="总览"
        description={
          snapshot.data
            ? `控制面快照 · ${formatTime(snapshot.data.as_of)} · 已运行 ${formatUptime(snapshot.data.uptime_seconds)}`
            : "控制面、Runtime、App 与 Run 的实时快照。"
        }
        actions={
          <Stack direction="row" spacing={1} sx={{ alignItems: "center" }}>
            <Typography variant="caption" color="text.secondary">
              {snapshot.loading && snapshot.data ? "正在刷新…" : ""}
            </Typography>
            <Button
              variant="outlined"
              size="small"
              startIcon={<RefreshIcon />}
              onClick={reloadAll}
              disabled={snapshot.loading}
            >
              刷新
            </Button>
          </Stack>
        }
      />

      {initialError ? (
        <ErrorState error={snapshot.error} onRetry={snapshot.reload} />
      ) : initialLoading ? (
        <>
          <Box
            sx={{
              display: "grid",
              gridTemplateColumns: { xs: "1fr", sm: "repeat(2, minmax(0, 1fr))", lg: "repeat(4, minmax(0, 1fr))" },
              gap: 2
            }}
          >
            {[0, 1, 2, 3].map((key) => (
              <KpiCard key={key} label="加载中" value="—" loading />
            ))}
          </Box>
          <Panel title="实时状态" sx={{ mt: 2 }}>
            <LoadingState />
          </Panel>
        </>
      ) : snapshot.data ? (
        <>
          <StaleNotice error={snapshot.error} onRetry={snapshot.reload} />
          <Box
            sx={{
              display: "grid",
              gridTemplateColumns: { xs: "1fr", sm: "repeat(2, minmax(0, 1fr))", lg: "repeat(4, minmax(0, 1fr))" },
              gap: 2
            }}
          >
            <KpiCard
              label="控制面"
              value={snapshot.data.health.readiness === "ok" ? "正常" : "降级"}
              helper={`数据库 ${snapshot.data.health.database} · 运行 ${formatUptime(snapshot.data.uptime_seconds)}`}
              icon={<CloudDoneOutlined />}
              tone={snapshot.data.health.readiness === "ok" ? "success" : "warning"}
            />
            <KpiCard
              label="Runtime"
              value={snapshot.data.daemons.connected}
              helper={`健康 ${snapshot.data.daemons.healthy} · 可用容量 ${snapshot.data.daemons.available}`}
              icon={<MemoryOutlined />}
              tone="primary"
            />
            <KpiCard
              label="活跃 Run"
              value={snapshot.data.runs.active}
              helper={`总计 ${snapshot.data.runs.total} · 队列 ${snapshot.data.workflow.pending}`}
              icon={<PlayCircleOutlined />}
              tone="info"
            />
            <KpiCard
              label="App"
              value={snapshot.data.apps.registered}
              helper={`WebSocket ${snapshot.data.apps.websocket_connections} 个连接`}
              icon={<AppsOutlined />}
              tone="neutral"
            />
          </Box>

          <Box
            sx={{
              display: "grid",
              gridTemplateColumns: { xs: "1fr", lg: "minmax(0, 1.4fr) minmax(0, 1fr)" },
              gap: 2,
              mt: 2
            }}
          >
            <Panel title="Run 状态分布" subtitle={`共 ${snapshot.data.runs.total} 个 Run`}>
              <StatusDistribution snapshot={snapshot.data} />
            </Panel>
            <Panel title="Runtime 容量" subtitle={`${snapshot.data.daemons.connected} 个在线实例`}>
              {daemonsUnavailable ? (
                <EmptyState
                  icon={<MemoryOutlined />}
                  title="当前部署没有 daemon hub"
                  description="控制面以独立角色运行时，Runtime 清单需要连接到 Runtime Gateway 后才会出现。"
                />
              ) : daemons.error && !daemons.data ? (
                <ErrorState error={daemons.error} onRetry={daemons.reload} />
              ) : daemons.loading && !daemons.data ? (
                <LoadingState />
              ) : Object.keys(snapshot.data.daemons.by_runtime).length === 0 ? (
                <EmptyState
                  icon={<MemoryOutlined />}
                  title="还没有 Runtime 连接"
                  description="启动一个 Runtime 后，容量和健康状态会实时出现在这里。"
                />
              ) : (
                <Stack spacing={2}>
                  {Object.entries(snapshot.data.daemons.by_runtime).map(([name, summary]) => (
                    <Box key={name}>
                      <Stack direction="row" spacing={1} sx={{ alignItems: "baseline", justifyContent: "space-between" }}>
                        <Typography variant="body2" sx={{ fontWeight: 500 }}>
                          {name}
                        </Typography>
                        <Typography variant="caption" color="text.secondary">
                          {summary.connected} 连接 · {summary.healthy} 健康
                        </Typography>
                      </Stack>
                      <Box sx={{ mt: 0.75 }}>
                        <CapacityBar used={summary.used} total={summary.capacity} />
                      </Box>
                    </Box>
                  ))}
                </Stack>
              )}
            </Panel>
          </Box>

          <Panel title="最近 Run" action={<Typography variant="caption" color="text.secondary">点击一行查看详情</Typography>} sx={{ mt: 2 }} disablePadding>
            {runs.error && !runs.data ? (
              <Box sx={{ p: 2 }}>
                <ErrorState error={runs.error} onRetry={runs.reload} />
              </Box>
            ) : runs.loading && !runs.data ? (
              <LoadingState />
            ) : (runs.data?.runs.length ?? 0) === 0 ? (
              <EmptyState
                icon={<InboxOutlined />}
                title="还没有 Run"
                description="提交第一个 Run 后，这里会显示最近的执行记录。"
                action={
                  <Typography variant="caption" color="text.secondary">
                    从 App 使用 <span className="mono">levier run</span> 提交
                  </Typography>
                }
              />
            ) : (
              <RunTable runs={runs.data?.runs ?? []} compact />
            )}
          </Panel>

          <Stack direction="row" sx={{ justifyContent: "flex-end", mt: 1 }}>
            <Typography variant="caption" color="text.secondary">
              <Link to="/runs" style={{ color: "inherit", textDecoration: "underline" }}>
                查看全部 Run
              </Link>
            </Typography>
          </Stack>
        </>
      ) : null}

    </Box>
  );
}
