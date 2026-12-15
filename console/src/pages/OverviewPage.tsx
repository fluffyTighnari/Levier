import type { ReactNode } from "react";
import {
  AppsOutlined,
  ArrowForwardOutlined,
  CheckCircleOutlined,
  DnsOutlined,
  HistoryOutlined,
  HubOutlined,
  InboxOutlined,
  MemoryOutlined,
  PauseCircleOutlined,
  Refresh as RefreshIcon,
  SpeedOutlined,
  TerminalOutlined,
  WarningAmberOutlined
} from "@mui/icons-material";
import { Box, Button, Paper, Stack, Typography } from "@mui/material";
import { alpha } from "@mui/material/styles";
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
import { colors } from "../theme";
import { t } from "../i18n";


function shareLabel(count: number, total: number): string {
  if (count <= 0 || total <= 0) {
    return "0%";
  }
  const raw = (count / total) * 100;
  if (raw < 1) {
    return "<1%";
  }
  if (raw < 10) {
    return `${raw.toFixed(1)}%`;
  }
  return `${Math.round(raw)}%`;
}

function QuickAction({
  to,
  icon,
  label,
  detail
}: {
  to: string;
  icon: ReactNode;
  label: string;
  detail: string;
}) {
  return (
    <Box
      component={Link}
      to={to}
      sx={{
        display: "flex",
        alignItems: "center",
        gap: 1.1,
        px: 1.2,
        py: 0.9,
        border: `1px solid ${colors.line}`,
        borderRadius: 1.5,
        backgroundColor: alpha(colors.surface, 0.72),
        color: colors.ink,
        transition: "border-color 160ms ease, background-color 160ms ease, transform 160ms ease",
        "&:hover": {
          borderColor: colors.lineStrong,
          backgroundColor: colors.surface,
          transform: "translateY(-1px)"
        },
        "&:focus-visible": { outline: `2px solid ${colors.primary}`, outlineOffset: 2 }
      }}
    >
      <Box
        aria-hidden="true"
        sx={{
          width: 28,
          height: 28,
          borderRadius: 1,
          display: "grid",
          placeItems: "center",
          flexShrink: 0,
          backgroundColor: colors.primarySoft,
          color: colors.primary,
          "& svg": { fontSize: 16 }
        }}
      >
        {icon}
      </Box>
      <Box sx={{ minWidth: 0, flexGrow: 1 }}>
        <Typography variant="body2" sx={{ fontWeight: 600, lineHeight: 1.3 }}>
          {label}
        </Typography>
        <Typography variant="caption" color="text.secondary" component="div" noWrap>
          {detail}
        </Typography>
      </Box>
      <ArrowForwardOutlined sx={{ fontSize: 15, color: colors.disabled, flexShrink: 0 }} />
    </Box>
  );
}

function StatusDistribution({ snapshot }: { snapshot: StatusSnapshot }) {
  const total = snapshot.runs.total;
  const visible = RUN_STATUSES.map((status) => ({
    status,
    count: snapshot.runs.by_status[status] ?? 0
  })).filter((entry) => entry.count > 0);

  if (total <= 0 || visible.length === 0) {
    return (
      <EmptyState
        icon={<InboxOutlined />}
        title={t("还没有 Run")}
        description={t("App 提交 Run 后，状态分布会在这里按实时数据展示。")}
      />
    );
  }

  return (
    <Stack spacing={2.1}>
      <Box
        sx={{
          display: "flex",
          gap: "2px",
          height: 9,
          borderRadius: 999,
          overflow: "hidden",
          backgroundColor: colors.surfaceSunken
        }}
        role="img"
        aria-label={t("Run 状态占比")}
      >
        {visible.map((entry) => (
          <Box
            key={entry.status}
            sx={{
              width: `${percent(entry.count, total)}%`,
              minWidth: entry.count > 0 ? 4 : 0,
              backgroundColor: statusTone(entry.status).color,
              transition: "width 250ms cubic-bezier(0.4, 0, 0.2, 1)"
            }}
          />
        ))}
      </Box>
      <Stack spacing={1.15}>
        {visible.map((entry) => {
          const share = percent(entry.count, total);
          return (
            <Stack key={entry.status} direction="row" spacing={1.4} sx={{ alignItems: "center" }}>
              <Box sx={{ width: 88, flexShrink: 0 }}>
                <StatusBadge status={entry.status} size="small" />
              </Box>
              <Box sx={{ flexGrow: 1, minWidth: 0 }}>
                <Box
                  sx={{
                    height: 4,
                    borderRadius: 2,
                    backgroundColor: colors.surfaceSunken,
                    overflow: "hidden"
                  }}
                >
                  <Box
                    sx={{
                      height: "100%",
                      width: `${share}%`,
                      borderRadius: 2,
                      backgroundColor: statusTone(entry.status).color
                    }}
                  />
                </Box>
              </Box>
              <Typography
                variant="caption"
                className="mono"
                color="text.secondary"
                sx={{ width: 70, textAlign: "right", flexShrink: 0 }}
              >
                {entry.count} · {shareLabel(entry.count, total)}
              </Typography>
            </Stack>
          );
        })}
      </Stack>
      <Typography variant="caption" color="text.secondary" sx={{ pt: 0.25 }}>
        {t("当前活跃")}{" "}{snapshot.runs.active} {t("个 · 队列中")}{" "}{snapshot.workflow.pending} {t("个 · 最近 10 秒自动刷新")}</Typography>
    </Stack>
  );
}

interface AttentionItem {
  key: string;
  label: string;
  detail: string;
  to: string;
}

function attentionItems(snapshot: StatusSnapshot): AttentionItem[] {
  const items: AttentionItem[] = [];
  if (snapshot.health.readiness !== "ok") {
    items.push({
      key: "readiness",
      label: t("控制面未就绪"),
      detail: `readiness=${snapshot.health.readiness}`,
      to: "/"
    });
  }
  if (snapshot.workflow.dead > 0) {
    items.push({
      key: "dead",
      label: t("{0} 个死信任务", [snapshot.workflow.dead]),
      detail: t("需要检查 workflow 重试与失败原因"),
      to: "/runs"
    });
  }
  if (snapshot.workflow.oldest_pending_seconds >= 60) {
    items.push({
      key: "queue-age",
      label: t("队列等待时间偏长"),
      detail: t("最老任务已等待 {0}", [formatUptime(snapshot.workflow.oldest_pending_seconds)]),
      to: "/runs"
    });
  }
  for (const [name, summary] of Object.entries(snapshot.daemons.by_runtime)) {
    if (summary.healthy < summary.connected) {
      items.push({
        key: `runtime-${name}`,
        label: t("{0} 有实例不健康", [name]),
        detail: t("{0} / {1} 实例未通过健康检查", [summary.connected - summary.healthy, summary.connected]),
        to: "/runtimes"
      });
    }
  }
  return items;
}

function AttentionBar({ items }: { items: AttentionItem[] }) {
  if (items.length === 0) {
    return null;
  }
  return (
    <Paper
      variant="outlined"
      sx={{
        mb: 2,
        px: 2,
        py: 1.25,
        borderColor: "rgba(138, 90, 22, 0.22)",
        backgroundColor: colors.warningSoft,
        borderRadius: 2
      }}
    >
      <Stack direction="row" spacing={1.25} sx={{ alignItems: "flex-start" }}>
        <WarningAmberOutlined sx={{ fontSize: 18, color: colors.warning, mt: 0.15 }} />
        <Box sx={{ flexGrow: 1, minWidth: 0 }}>
          <Typography variant="body2" sx={{ color: colors.ink, fontWeight: 600 }}>
            {t("需要关注")}</Typography>
          <Stack direction="row" spacing={2} useFlexGap sx={{ flexWrap: "wrap", mt: 0.5 }}>
            {items.map((item) => (
              <Box
                key={item.key}
                component={Link}
                to={item.to}
                sx={{
                  display: "inline-flex",
                  alignItems: "baseline",
                  gap: 0.6,
                  fontSize: 11.5,
                  color: colors.inkSecondary,
                  "&:hover": { color: colors.primary }
                }}
              >
                <span style={{ fontWeight: 600 }}>{item.label}</span>
                <span style={{ color: colors.inkMuted }}>{item.detail}</span>
              </Box>
            ))}
          </Stack>
        </Box>
      </Stack>
    </Paper>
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
  const healthy = snapshot.data?.health.readiness === "ok";
  const issues = snapshot.data ? attentionItems(snapshot.data) : [];

  return (
    <Box className="page-reveal">
      <PageHeader
        eyebrow="Live snapshot"
        title="Overview"
        description={
          snapshot.data
            ? t("控制面快照 · {0} · 已运行 {1}", [formatTime(snapshot.data.as_of), formatUptime(snapshot.data.uptime_seconds)])
            : t("控制面、Runtime、App 与 Run 的实时快照。")
        }
        actions={
          <>
            <Typography variant="caption" color="text.secondary" sx={{ mr: 0.5 }}>
              {snapshot.loading && snapshot.data ? t("正在刷新…") : t("10s 自动刷新")}
            </Typography>
            <Button
              variant="outlined"
              size="small"
              startIcon={<RefreshIcon />}
              onClick={reloadAll}
              disabled={snapshot.loading}
            >
              {t("刷新")}</Button>
          </>
        }
      />

      {initialError ? (
        <ErrorState error={snapshot.error} onRetry={snapshot.reload} />
      ) : initialLoading ? (
        <Paper variant="outlined" sx={{ p: 3, borderColor: colors.line }}>
          <LoadingState />
        </Paper>
      ) : snapshot.data ? (
        <>
          <StaleNotice error={snapshot.error} onRetry={snapshot.reload} />

          <Paper
            variant="outlined"
            sx={{
              position: "relative",
              overflow: "hidden",
              p: { xs: 2.25, md: 2.75 },
              mb: 2,
              borderColor: colors.line,
              borderRadius: 2,
              backgroundColor: colors.surface
            }}
          >
            <Box
              aria-hidden="true"
              sx={{
                position: "absolute",
                right: -70,
                top: -110,
                width: 280,
                height: 280,
                borderRadius: "50%",
                border: `1px solid ${alpha(colors.primary, 0.12)}`,
                pointerEvents: "none"
              }}
            />
            <Box
              aria-hidden="true"
              sx={{
                position: "absolute",
                right: 10,
                top: -55,
                width: 160,
                height: 160,
                borderRadius: "50%",
                border: `1px solid ${alpha(colors.primary, 0.09)}`,
                pointerEvents: "none"
              }}
            />
            <Box
              sx={{
                position: "relative",
                display: "grid",
                gridTemplateColumns: { xs: "1fr", lg: "minmax(0, 1.1fr) minmax(360px, 0.9fr)" },
                gap: { xs: 2.5, lg: 4 },
                alignItems: "center"
              }}
            >
              <Box>
                <Stack direction="row" spacing={0.9} sx={{ alignItems: "center", mb: 0.5 }}>
                  <Box
                    aria-hidden="true"
                    sx={{
                      width: 7,
                      height: 7,
                      borderRadius: "50%",
                      backgroundColor: healthy ? colors.success : colors.warning
                    }}
                    className={healthy ? "status-dot-live" : undefined}
                  />
                  <Typography
                    variant="overline"
                    sx={{ color: colors.inkMuted, fontSize: 9.5, letterSpacing: "0.12em" }}
                  >
                    Control plane
                  </Typography>
                </Stack>
                <Stack direction="row" spacing={1.5} useFlexGap sx={{ alignItems: "baseline", flexWrap: "wrap" }}>
                  <Typography
                    component="div"
                    sx={{
                      fontFamily: (theme) => theme.fonts.display,
                      fontSize: { xs: 36, md: 42 },
                      fontWeight: 500,
                      lineHeight: 1,
                      color: colors.ink
                    }}
                  >
                    {healthy ? t("正常") : t("降级")}
                  </Typography>
                  <Typography variant="caption" color="text.secondary">
                    {snapshot.data.health.readiness} / database {snapshot.data.health.database}
                  </Typography>
                </Stack>
                <Typography variant="body2" color="text.secondary" sx={{ mt: 1, maxWidth: 560 }}>
                  {healthy
                    ? t("控制面、调度队列与 Runtime 心跳均已就绪。优先关注容量与失败 Run。")
                    : t("部分依赖没有就绪。先检查数据库、Runtime 心跳和队列积压。")}
                </Typography>
              </Box>
              <Box>
                <Typography
                  variant="overline"
                  sx={{ color: colors.inkMuted, fontSize: 9, letterSpacing: "0.12em", mb: 0.75, display: "block" }}
                >
                  {t("常用操作")}</Typography>
                <Box
                  sx={{
                    display: "grid",
                    gridTemplateColumns: { xs: "1fr", sm: "repeat(2, minmax(0, 1fr))" },
                    gap: 1
                  }}
                >
                  <QuickAction to="/apps" icon={<AppsOutlined />} label={t("接入 App")} detail={t("CLI 或 Runner")} />
                  <QuickAction to="/runtimes" icon={<DnsOutlined />} label={t("初始化 Runtime")} detail={t("容器 / 导入 / 宿主")} />
                  <QuickAction to="/pairs" icon={<HubOutlined />} label={t("连接 Pair")} detail={t("拖出 App → Runtime")} />
                  <QuickAction to="/runners" icon={<TerminalOutlined />} label={t("宿主 Runner")} detail={t("批准 specs 并启动")} />
                </Box>
              </Box>
            </Box>
          </Paper>

          <Box
            sx={{
              display: "grid",
              gridTemplateColumns: {
                xs: "minmax(0, 1fr)",
                sm: "repeat(2, minmax(0, 1fr))",
                md: "repeat(3, minmax(0, 1fr))"
              },
              gap: 1.5,
              mb: 2
            }}
          >
            <KpiCard
              label="Active runs"
              value={snapshot.data.runs.active}
              helper={t("总计 {0}", [snapshot.data.runs.total])}
              icon={<HistoryOutlined />}
              tone="primary"
            />
            <KpiCard
              label="Queue depth"
              value={snapshot.data.workflow.pending}
              helper={`leased ${snapshot.data.workflow.leased}`}
              icon={<PauseCircleOutlined />}
              tone="navy"
            />
            <KpiCard
              label="Free capacity"
              value={snapshot.data.daemons.available}
              helper={t("{0} / {1} 已使用", [snapshot.data.daemons.used, snapshot.data.daemons.capacity])}
              icon={<SpeedOutlined />}
              tone="info"
            />
            <KpiCard
              label="Apps online"
              value={snapshot.data.apps.websocket_connections}
              helper={t("{0} 个已注册", [snapshot.data.apps.registered])}
              icon={<AppsOutlined />}
              tone="primary"
            />
            <KpiCard
              label="Dead letters"
              value={snapshot.data.workflow.dead}
              helper={snapshot.data.workflow.dead > 0 ? t("需要人工处理") : t("没有死信任务")}
              icon={snapshot.data.workflow.dead > 0 ? <WarningAmberOutlined /> : <CheckCircleOutlined />}
              tone={snapshot.data.workflow.dead > 0 ? "error" : "neutral"}
            />
            <KpiCard
              label="Uptime"
              value={formatUptime(snapshot.data.uptime_seconds).replace(/\s+/g, "")}
              helper={t("控制面连续运行")}
              icon={<MemoryOutlined />}
              tone="neutral"
            />
          </Box>

          <AttentionBar items={issues} />

          <Box
            sx={{
              display: "grid",
              gridTemplateColumns: { xs: "1fr", lg: "minmax(0, 1.25fr) minmax(0, 1fr)" },
              gap: 2,
              mb: 2
            }}
          >
            <Panel
              title="Run pipeline"
              subtitle={t("共 {0} 个 Run · 活跃 {1}", [snapshot.data.runs.total, snapshot.data.runs.active])}
              icon={<HistoryOutlined />}
              action={
                <Button component={Link} to="/runs" size="small" variant="text" endIcon={<ArrowForwardOutlined />}>
                  {t("查看 Runs")}</Button>
              }
            >
              <StatusDistribution snapshot={snapshot.data} />
            </Panel>
            <Panel
              title="Runtime capacity"
              subtitle={t("{0} 个在线实例 · {1} 个健康", [snapshot.data.daemons.connected, snapshot.data.daemons.healthy])}
              icon={<DnsOutlined />}
              accent={colors.info}
            >
              <Stack spacing={2.1}>
                {daemonsUnavailable ? (
                  <EmptyState
                    icon={<MemoryOutlined />}
                    title={t("当前部署没有 daemon hub")}
                    description={t("控制面以独立角色运行时，Runtime 清单需要连接到 Runtime Gateway 后才会出现。")}
                  />
                ) : daemons.error && !daemons.data ? (
                  <ErrorState error={daemons.error} onRetry={daemons.reload} />
                ) : daemons.loading && !daemons.data ? (
                  <LoadingState />
                ) : Object.keys(snapshot.data.daemons.by_runtime).length === 0 ? (
                  <EmptyState
                    icon={<MemoryOutlined />}
                    title={t("还没有 Runtime 连接")}
                    description={t("启动一个 Runtime 后，容量和健康状态会实时出现在这里。")}
                  />
                ) : (
                  Object.entries(snapshot.data.daemons.by_runtime).map(([name, summary]) => (
                    <Box key={name}>
                      <Stack direction="row" spacing={1} sx={{ alignItems: "baseline", justifyContent: "space-between" }}>
                        <Stack direction="row" spacing={0.75} sx={{ alignItems: "center", minWidth: 0 }}>
                          <Box
                            aria-hidden="true"
                            sx={{
                              width: 6,
                              height: 6,
                              borderRadius: "50%",
                              backgroundColor: summary.healthy > 0 ? colors.success : colors.warning
                            }}
                          />
                          <Typography variant="body2" className="mono" sx={{ color: colors.ink }} noWrap>
                            {name}
                          </Typography>
                        </Stack>
                        <Typography variant="caption" color="text.secondary" sx={{ flexShrink: 0 }}>
                          {t("{0} 连接 · {1} 健康", [summary.connected, summary.healthy])}</Typography>
                      </Stack>
                      <Box sx={{ mt: 0.7 }}>
                        <CapacityBar used={summary.used} total={summary.capacity} />
                      </Box>
                    </Box>
                  ))
                )}
                <Box sx={{ pt: 2, borderTop: `1px solid ${colors.line}` }}>
                  <Typography
                    variant="overline"
                    sx={{ color: colors.inkMuted, fontSize: 9, letterSpacing: "0.12em" }}
                  >
                    Workflow
                  </Typography>
                  <Box
                    sx={{
                      display: "grid",
                      gridTemplateColumns: "repeat(4, minmax(0, 1fr))",
                      gap: 1.5,
                      mt: 0.9
                    }}
                  >
                    {[
                      ["Pending", snapshot.data.workflow.pending],
                      ["Leased", snapshot.data.workflow.leased],
                      ["Done", snapshot.data.workflow.done],
                      ["Dead", snapshot.data.workflow.dead]
                    ].map(([label, value]) => (
                      <Box key={String(label)}>
                        <Typography
                          component="div"
                          sx={{
                            fontFamily: (theme) => theme.fonts.display,
                            fontSize: 23,
                            fontWeight: 500,
                            lineHeight: 1.1,
                            color: label === "Dead" && Number(value) > 0 ? colors.error : colors.ink
                          }}
                        >
                          {value}
                        </Typography>
                        <Typography variant="caption" color="text.secondary">
                          {label}
                        </Typography>
                      </Box>
                    ))}
                  </Box>
                </Box>
              </Stack>
            </Panel>
          </Box>

          <Panel
            title="Recent runs"
            subtitle={t("最近 8 个执行记录")}
            icon={<HistoryOutlined />}
            action={
              <Button component={Link} to="/runs" size="small" variant="text" endIcon={<ArrowForwardOutlined />}>
                {t("查看全部")}</Button>
            }
            disablePadding
          >
            {runs.error && !runs.data ? (
              <Box sx={{ p: 2 }}>
                <ErrorState error={runs.error} onRetry={runs.reload} />
              </Box>
            ) : runs.loading && !runs.data ? (
              <LoadingState />
            ) : (runs.data?.runs.length ?? 0) === 0 ? (
              <EmptyState
                icon={<InboxOutlined />}
                title={t("还没有 Run")}
                description={t("提交第一个 Run 后，这里会显示最近的执行记录。")}
              />
            ) : (
              <RunTable runs={runs.data?.runs ?? []} compact />
            )}
          </Panel>
        </>
      ) : null}
    </Box>
  );
}
