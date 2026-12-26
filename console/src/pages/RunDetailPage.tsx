import { useState } from "react";
import type { ReactNode } from "react";
import {
  ArrowBack,
  AutoAwesomeOutlined,
  InboxOutlined,
  Refresh as RefreshIcon,
  TimelineOutlined
} from "@mui/icons-material";
import {
  Alert,
  Box,
  Button,
  Chip,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogContentText,
  DialogTitle,
  FormControl,
  InputLabel,
  MenuItem,
  Select,
  Snackbar,
  Stack,
  Tab,
  Tabs,
  Typography
} from "@mui/material";
import { useNavigate, useParams } from "react-router-dom";

import { ApiError, getJSON, postJSON } from "../api/client";
import type { AdminTaskView, AdminTimelineResponse } from "../api/types";
import { EmptyState, ErrorState, LoadingState, StaleNotice } from "../components/AsyncState";
import CopyButton from "../components/CopyButton";
import DataTable, { type Column } from "../components/DataTable";
import JsonDisclosure from "../components/JsonDisclosure";
import PageHeader from "../components/PageHeader";
import Panel from "../components/Panel";
import StatusBadge from "../components/StatusBadge";
import TimelineView from "../components/TimelineView";
import { useApi } from "../hooks/useApi";
import { usePersistedState } from "../hooks/usePersistedState";
import { formatDate, formatDuration, formatUptime } from "../lib/format";
import { t } from "../i18n";


function MetaItem({ label, children }: { label: string; children: ReactNode }) {
  return (
    <Box sx={{ minWidth: 0 }}>
      <Typography variant="overline" color="text.secondary" component="div" sx={{ lineHeight: 1.4 }}>
        {label}
      </Typography>
      <Typography variant="body2" component="div" sx={{ mt: 0.25, wordBreak: "break-word" }}>
        {children}
      </Typography>
    </Box>
  );
}

function InputView({ value }: { value: unknown }) {  if (value === undefined || value === null) {
    return null;
  }
  if (!Array.isArray(value)) {
    return <pre className="event-payload">{JSON.stringify(value, null, 2)}</pre>;
  }
  return (
    <Stack spacing={1.5}>
      {value.map((item, index) => {
        if (item && typeof item === "object" && "content" in item) {
          const record = item as Record<string, unknown>;
          const content =
            typeof record.content === "string"
              ? record.content
              : JSON.stringify(record.content, null, 2);
          return (
            <Box key={index}>
              <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: "center", flexWrap: "wrap" }}>
                <Chip size="small" label={String(record.role ?? "message")} />
                {record.name ? (
                  <Typography variant="caption" color="text.secondary" className="mono">
                    {String(record.name)}
                  </Typography>
                ) : null}
              </Stack>
              <Typography variant="body2" component="div" sx={{ mt: 0.75, whiteSpace: "pre-wrap" }}>
                {content}
              </Typography>
            </Box>
          );
        }
        return <pre key={index} className="event-payload">{JSON.stringify(item, null, 2)}</pre>;
      })}
    </Stack>
  );
}

type RunExplanation = {
  explanation: string;
  likely_cause: string;
  next_steps: string[];
  citations: string[];
  provider?: string;
  model?: string;
};

function isRunTab(value: unknown): value is "overview" | "timeline" {
  return value === "overview" || value === "timeline";
}

export default function RunDetailPage() {
  const { runId } = useParams<{ runId: string }>();
  const navigate = useNavigate();
  const [tab, setTab] = usePersistedState<"overview" | "timeline">(
    "runDetail.tab",
    "overview",
    isRunTab
  );
  const [eventFilter, setEventFilter] = usePersistedState("runDetail.eventFilter", "");
  const [confirmCancel, setConfirmCancel] = useState(false);
  const [actionBusy, setActionBusy] = useState(false);
  const [toast, setToast] = useState<{ severity: "success" | "error"; message: string } | null>(null);
  const [explainOpen, setExplainOpen] = useState(false);
  const [explainLoading, setExplainLoading] = useState(false);
  const [explainError, setExplainError] = useState<string | null>(null);
  const [explainResult, setExplainResult] = useState<RunExplanation | null>(null);

  const timeline = useApi<AdminTimelineResponse>(
    (signal) =>
      getJSON(
        `/admin/runs/${encodeURIComponent(runId ?? "")}/timeline?limit=1000&tool_limit=1000`,
        signal
      ),
    [runId]
  );

  const back = () => navigate("/runs");

  if (!runId) {
    return <ErrorState title={t("Run 不存在")} error={new Error(t("URL 中没有 Run ID"))} />;
  }

  if (timeline.error && !timeline.data) {
    const notFound = timeline.error instanceof ApiError && timeline.error.status === 404;
    return (
      <Box>
        <Button startIcon={<ArrowBack />} onClick={back} sx={{ mb: 2 }}>
          {t("返回 Runs")}</Button>
        <ErrorState
          title={notFound ? t("Run 不存在") : t("加载 Run 失败")}
          error={timeline.error}
          onRetry={timeline.reload}
        />
      </Box>
    );
  }

  if (timeline.loading && !timeline.data) {
    return (
      <Box>
        <Button startIcon={<ArrowBack />} onClick={back} sx={{ mb: 2 }}>
          {t("返回 Runs")}</Button>
        <LoadingState label={t("正在加载 Run…")} />
      </Box>
    );
  }

  const run = timeline.data?.run;
  const events = timeline.data?.events ?? [];
  const tools = timeline.data?.tool_invocations ?? [];
  const tasks = run?.tasks ?? [];
  const status = run?.status ?? "";
  const terminal = ["completed", "failed", "cancelled", "timeout"].includes(status);
  const canCancel = !terminal && status !== "";
  const canResume = status === "waiting";

  const eventTypes = Array.from(new Set(events.map((event) => event.event_type))).sort();
  const visibleEvents = eventFilter ? events.filter((event) => event.event_type === eventFilter) : events;

  const runAction = async (action: () => Promise<unknown>, success: string): Promise<boolean> => {
    setActionBusy(true);
    try {
      await action();
      setToast({ severity: "success", message: success });
      timeline.reload();
      return true;
    } catch (error) {
      setToast({
        severity: "error",
        message: error instanceof Error ? error.message : t("操作失败")
      });
      return false;
    } finally {
      setActionBusy(false);
    }
  };

  const explainRun = async () => {
    setExplainOpen(true);
    setExplainLoading(true);
    setExplainError(null);
    setExplainResult(null);
    try {
      const result = await postJSON<RunExplanation>("/admin/assistant/explain", {
        run_id: runId
      });
      setExplainResult(result);
    } catch (error) {
      setExplainError(error instanceof Error ? error.message : t("AI 解释失败"));
    } finally {
      setExplainLoading(false);
    }
  };

  const resumeRun = () => {
    void runAction(
      () => postJSON(`/admin/runs/${encodeURIComponent(runId)}/resume`, {}),
      t("已提交恢复请求")
    );
  };

  const cancelRun = async () => {
    const ok = await runAction(
      () => postJSON(`/admin/runs/${encodeURIComponent(runId)}/cancel`, { reason: "console" }),
      t("已提交取消请求")
    );
    if (ok) {
      setConfirmCancel(false);
    }
  };

  const taskColumns: Array<Column<AdminTaskView>> = [
    {
      id: "type",
      label: t("任务"),
      width: 160,
      render: (task) => <span className="mono">{task.task_type}</span>
    },
    {
      id: "status",
      label: t("状态"),
      width: 110,
      render: (task) => <StatusBadge status={task.status.toLowerCase()} size="small" />
    },
    {
      id: "attempt",
      label: "Attempt",
      width: 90,
      align: "right",
      render: (task) => `${task.attempt} / ${task.max_attempts}`
    },
    {
      id: "lease",
      label: "Lease owner",
      width: 180,
      hideOnSmall: true,
      render: (task) => <span className="mono">{task.lease_owner || "—"}</span>
    },
    {
      id: "available",
      label: "Available at",
      width: 180,
      hideOnSmall: true,
      render: (task) => formatDate(task.available_at)
    },
    {
      id: "error",
      label: "Last error",
      render: (task) => task.last_error || "—"
    }
  ];

  return (
    <Box>
      <Button startIcon={<ArrowBack />} onClick={back} sx={{ mb: 2 }}>
        {t("返回 Runs")}</Button>
      <PageHeader
        eyebrow="Run trace"
        title={t("Run 详情")}
        description={
          <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: "center", flexWrap: "wrap" }}>
            <Typography component="span" variant="body2" className="mono">
              {runId}
            </Typography>
            <CopyButton value={runId} label={t("复制 Run ID")} />
            {run ? <StatusBadge status={run.status} /> : null}
            {timeline.loading ? (
              <Typography component="span" variant="caption" color="text.secondary">
                {t("正在刷新…")}</Typography>
            ) : null}
          </Stack>
        }
        actions={
          <Stack direction="row" spacing={1} sx={{ alignItems: "center", flexWrap: "wrap" }}>
            {status === "failed" || status === "timeout" ? (
              <Button
                variant="contained"
                size="small"
                startIcon={<AutoAwesomeOutlined />}
                onClick={() => void explainRun()}
                disabled={explainLoading}
              >
                {explainLoading ? t("分析中…") : t("AI 解释")}
              </Button>
            ) : null}
            {canResume ? (
              <Button variant="outlined" size="small" onClick={resumeRun} disabled={actionBusy}>
                {t("恢复 Run")}</Button>
            ) : null}
            {canCancel ? (
              <Button
                variant="outlined"
                color="error"
                size="small"
                onClick={() => setConfirmCancel(true)}
                disabled={actionBusy}
              >
                {t("取消 Run")}</Button>
            ) : null}
            <Button
              variant="outlined"
              size="small"
              startIcon={<RefreshIcon />}
              onClick={timeline.reload}
              disabled={timeline.loading}
            >
              {t("刷新")}</Button>
          </Stack>
        }
      />

      <StaleNotice error={timeline.error} onRetry={timeline.reload} />

      <Tabs
        value={tab}
        onChange={(_, value: string) => setTab(isRunTab(value) ? value : "overview")}
        aria-label={t("Run 详情标签")}
        sx={{ mb: 2, borderBottom: 1, borderColor: "divider" }}
      >
        <Tab value="overview" label={t("概览")} />
        <Tab value="timeline" label={t("时间线 {0}", [events.length + tools.length])} />
      </Tabs>

      {tab === "overview" ? (
        <Stack spacing={2}>
          <Panel title={t("状态与归属")}>
            <Box
              sx={{
                display: "grid",
                gridTemplateColumns: {
                  xs: "1fr",
                  sm: "repeat(2, minmax(0, 1fr))",
                  lg: "repeat(3, minmax(0, 1fr))"
                },
                gap: 2
              }}
            >
              <MetaItem label="Status">
                <StatusBadge status={run?.status} />
              </MetaItem>
              <MetaItem label="App">
                <span className="mono">{run?.app_id ?? "—"}</span>
              </MetaItem>
              <MetaItem label="Runtime">
                <span className="mono">{run?.runtime_name || run?.runtime || "—"}</span>
              </MetaItem>
              <MetaItem label="Attempt">{run?.attempt ?? "—"}</MetaItem>
              <MetaItem label="Duration">{formatDuration(run?.created_at, run?.updated_at)}</MetaItem>
              <MetaItem label="Created">{formatDate(run?.created_at)}</MetaItem>
              <MetaItem label="Updated">{formatDate(run?.updated_at)}</MetaItem>
              <MetaItem label="Session">
                <span className="mono">{run?.session_id || "—"}</span>
              </MetaItem>
              <MetaItem label="Trace">
                <span className="mono">{run?.trace_id || "—"}</span>
              </MetaItem>
              <MetaItem label="Assigned daemon">
                <span className="mono">{run?.assigned_daemon_id || "—"}</span>
              </MetaItem>
              <MetaItem label="Lease epoch">
                <span className="mono">{run?.lease_epoch ?? "—"}</span>
              </MetaItem>
              <MetaItem label="Last event">
                <span className="mono">
                  attempt {run?.last_event_attempt ?? "—"} · seq {run?.last_event_seq ?? "—"}
                </span>
              </MetaItem>
              <MetaItem label="Run timeout">
                {run?.run_timeout_ms ? formatUptime(Math.round(run.run_timeout_ms / 1000)) : "—"}
              </MetaItem>
              <MetaItem label="Tool timeout">
                {run?.tool_timeout_ms ? formatUptime(Math.round(run.tool_timeout_ms / 1000)) : "—"}
              </MetaItem>
            </Box>
          </Panel>

          {run?.input || run?.model || run?.params ? (
            <Panel title={t("输入与模型")} subtitle={t("服务端已脱敏")}>
              <Stack spacing={2}>
                {run?.input ? (
                  <Box>
                    <Typography variant="overline" color="text.secondary" component="div">
                      Input
                    </Typography>
                    <Box sx={{ mt: 1 }}>
                      <InputView value={run.input} />
                    </Box>
                  </Box>
                ) : null}
                <Box>
                  <JsonDisclosure value={run?.model} label={t("查看 model")} />
                  <JsonDisclosure value={run?.params} label={t("查看 params")} />
                </Box>
              </Stack>
            </Panel>
          ) : null}

          <Panel title="Workflow tasks" subtitle={t("{0} 个任务", [tasks.length])} disablePadding>
            {tasks.length === 0 ? (
              <EmptyState
                icon={<InboxOutlined />}
                title={t("没有 workflow task")}
                description={t("这个 Run 可能还没有进入调度，或任务记录已被清理。")}
              />
            ) : (
              <DataTable
                columns={taskColumns}
                rows={tasks}
                getRowKey={(task) => task.task_id}
                ariaLabel="Workflow tasks"
                minWidth={640}
              />
            )}
          </Panel>
        </Stack>
      ) : (
        <Panel
          title={t("事件与工具调用")}
          subtitle={t("{0} 条事件 · {1} 次工具调用", [events.length, tools.length])}
          action={
            eventTypes.length > 0 ? (
              <FormControl size="small" sx={{ minWidth: 180 }}>
                <InputLabel id="event-filter-label">{t("事件类型")}</InputLabel>
                <Select
                  labelId="event-filter-label"
                  value={eventFilter}
                  label={t("事件类型")}
                  onChange={(event) => setEventFilter(String(event.target.value))}
                >
                  <MenuItem value="">{t("全部类型")}</MenuItem>
                  {eventTypes.map((type) => (
                    <MenuItem key={type} value={type}>
                      {type}
                    </MenuItem>
                  ))}
                </Select>
              </FormControl>
            ) : undefined
          }
          disablePadding
        >
          {timeline.data?.has_more ? (
            <Alert severity="info" sx={{ m: 2, mb: 0 }}>
              {t("当前视图最多展示 1000 条事件；更早或更晚的事件需要分页。")}</Alert>
          ) : null}
          {timeline.data?.tool_invocations_truncated ? (
            <Alert severity="warning" sx={{ m: 2, mb: 0 }}>
              {t("工具调用超过 1000 条，当前视图已截断。")}</Alert>
          ) : null}
          {eventFilter && visibleEvents.length === 0 ? (
            <Box sx={{ p: 2 }}>
              <EmptyState
                icon={<TimelineOutlined />}
                title={t("没有匹配的事件")}
                description={t("换一个事件类型；工具调用仍然显示在下方。")}
                action={
                  <Button variant="outlined" size="small" onClick={() => setEventFilter("")}>
                    {t("清除筛选")}</Button>
                }
              />
            </Box>
          ) : null}
          <TimelineView events={visibleEvents} tools={tools} />
        </Panel>
      )}

      <Dialog open={confirmCancel} onClose={() => (actionBusy ? undefined : setConfirmCancel(false))}>
        <DialogTitle>{t("取消这个 Run？")}</DialogTitle>
        <DialogContent>
          <DialogContentText>
            {t("取消会终止当前执行，并取消该 Run 的剩余 workflow task。该操作不可撤销。")}</DialogContentText>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setConfirmCancel(false)} disabled={actionBusy}>
            {t("保留")}</Button>
          <Button variant="contained" color="error" onClick={cancelRun} disabled={actionBusy}>
            {actionBusy ? t("提交中…") : t("确认取消")}
          </Button>
        </DialogActions>
      </Dialog>

      <Dialog open={explainOpen} onClose={() => setExplainOpen(false)} maxWidth="md" fullWidth>
        <DialogTitle>{t("AI 解释 ·")}{" "}{runId}</DialogTitle>
        <DialogContent>
          {explainLoading ? (
            <Stack spacing={2} sx={{ py: 2, alignItems: "center" }}>
              <CircularProgress size={28} />
              <Typography variant="body2" color="text.secondary">
                {t("正在读取事件、工具调用和日志并生成解释…")}</Typography>
            </Stack>
          ) : explainError ? (
            <Alert severity="error" sx={{ mt: 1 }}>{explainError}</Alert>
          ) : explainResult ? (
            <Stack spacing={2} sx={{ mt: 1 }}>
              <Box>
                <Typography variant="overline" color="text.secondary">{t("可能原因")}</Typography>
                <Typography variant="body1" sx={{ fontWeight: 500 }}>
                  {explainResult.likely_cause || t("模型未给出明确原因")}
                </Typography>
              </Box>
              <Box>
                <Typography variant="overline" color="text.secondary">{t("解释")}</Typography>
                <Typography variant="body2" sx={{ whiteSpace: "pre-wrap" }}>
                  {explainResult.explanation || t("模型未返回解释")}
                </Typography>
              </Box>
              {explainResult.next_steps.length > 0 ? (
                <Box>
                  <Typography variant="overline" color="text.secondary">{t("下一步")}</Typography>
                  <Box component="ol" sx={{ m: 0, pl: 2.5 }}>
                    {explainResult.next_steps.map((step, index) => (
                      <Typography component="li" variant="body2" key={`${step}-${index}`} sx={{ mb: 0.5 }}>
                        {step}
                      </Typography>
                    ))}
                  </Box>
                </Box>
              ) : null}
              {explainResult.citations.length > 0 ? (
                <Box>
                  <Typography variant="overline" color="text.secondary">{t("引用")}</Typography>
                  <Stack direction="row" spacing={0.5} useFlexGap sx={{ flexWrap: "wrap", mt: 0.5 }}>
                    {explainResult.citations.map((citation, index) => (
                      <Chip key={`${citation}-${index}`} size="small" variant="outlined" label={citation} />
                    ))}
                  </Stack>
                </Box>
              ) : null}
              <Typography variant="caption" color="text.secondary">
                {explainResult.provider ? `${explainResult.provider} / ${explainResult.model ?? "default"}` : ""}
              </Typography>
            </Stack>
          ) : null}
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setExplainOpen(false)}>{t("关闭")}</Button>
          <Button
            variant="outlined"
            onClick={() => void explainRun()}
            disabled={explainLoading}
          >
            {explainLoading ? t("分析中…") : t("重新解释")}
          </Button>
        </DialogActions>
      </Dialog>

      <Snackbar
        open={Boolean(toast)}
        autoHideDuration={4000}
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
