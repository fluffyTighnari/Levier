import { useEffect, useMemo } from "react";
import { Link as RouterLink } from "react-router-dom";
import {
  HistoryOutlined,
  Refresh as RefreshIcon,
  Search as SearchIcon,
  TimelineOutlined
} from "@mui/icons-material";
import {
  Alert,
  Box,
  Button,
  Chip,
  FormControl,
  InputAdornment,
  InputLabel,
  MenuItem,
  Select,
  Stack,
  TextField,
  Typography
} from "@mui/material";

import { getJSON, queryString } from "../api/client";
import type { AdminLogListResponse, AdminRunListResponse, AdminRunView, LogEntry } from "../api/types";
import { EmptyState, ErrorState, LoadingState, StaleNotice } from "../components/AsyncState";
import DataTable, { type Column } from "../components/DataTable";
import PageHeader from "../components/PageHeader";
import Panel from "../components/Panel";
import StatusBadge from "../components/StatusBadge";
import { useApi } from "../hooks/useApi";
import { usePersistedState } from "../hooks/usePersistedState";
import { formatDate, formatRelative, shortId } from "../lib/format";
import { t } from "../i18n";


function LogLine({ entry }: { entry: LogEntry }) {
  return (
    <Box
      sx={{
        display: "grid",
        gridTemplateColumns: { xs: "1fr", sm: "150px 64px minmax(0, 1fr)" },
        gap: { xs: 0.5, sm: 1.5 },
        px: 2,
        py: 1,
        borderBottom: 1,
        borderColor: "divider",
        alignItems: "start"
      }}
    >
      <Typography variant="caption" className="mono" color="text.secondary">
        {formatDate(entry.at)}
      </Typography>
      <Chip size="small" label={entry.level} variant="outlined" />
      <Typography variant="body2" sx={{ whiteSpace: "pre-wrap", wordBreak: "break-word" }}>
        {entry.message || "—"}
      </Typography>
    </Box>
  );
}

export default function TracesPage() {
  const [input, setInput] = usePersistedState("traces.input", "");
  const [traceID, setTraceID] = usePersistedState("traces.traceID", "");
  const [selectedRunID, setSelectedRunID] = usePersistedState("traces.selectedRunID", "");

  const runs = useApi<AdminRunListResponse>(
    (signal) =>
      getJSON(
        `/admin/runs${queryString({
          trace_id: traceID || undefined,
          limit: 50
        })}`,
        signal
      ),
    [traceID],
    { intervalMs: 10000 }
  );

  const rawRuns = runs.data?.runs ?? [];
  const runList = traceID ? rawRuns.filter((run) => run.trace_id === traceID) : rawRuns;
  const selectedRun = runList.find((run) => run.run_id === selectedRunID) ?? runList[0];

  useEffect(() => {
    if (runList.length > 0 && !runList.some((run) => run.run_id === selectedRunID)) {
      setSelectedRunID(runList[0].run_id);
    }
    if (runList.length === 0 && selectedRunID) {
      setSelectedRunID("");
    }
  }, [runList, selectedRunID]);

  const logs = useApi<AdminLogListResponse>(
    (signal) => {
      if (!selectedRun?.run_id) {
        return Promise.resolve({ logs: [] });
      }
      return getJSON(
        `/admin/logs${queryString({
          run_id: selectedRun.run_id,
          limit: 300
        })}`,
        signal
      );
    },
    [selectedRun?.run_id],
    { intervalMs: 5000 }
  );

  const statusCounts = useMemo(() => {
    const counts = new Map<string, number>();
    for (const run of runList) {
      counts.set(run.status, (counts.get(run.status) ?? 0) + 1);
    }
    return Array.from(counts.entries()).sort((left, right) => left[0].localeCompare(right[0]));
  }, [runList]);

  const columns: Array<Column<AdminRunView>> = [
    {
      id: "run",
      label: "Run",
      width: 210,
      render: (run) => (
        <Stack spacing={0.25}>
          <Button
            component={RouterLink}
            to={`/runs/${encodeURIComponent(run.run_id)}`}
            size="small"
            sx={{ justifyContent: "flex-start", p: 0, minWidth: 0 }}
          >
            <span className="mono">{shortId(run.run_id)}</span>
          </Button>
          <Typography variant="caption" className="mono" color="text.secondary">
            {run.trace_id || "—"}
          </Typography>
        </Stack>
      )
    },
    {
      id: "app",
      label: "App",
      width: 170,
      render: (run) => (
        <Stack spacing={0.25}>
          <Typography variant="body2" className="mono" title={run.app_id}>
            {shortId(run.app_id)}
          </Typography>
          <Typography variant="caption" color="text.secondary">{run.tenant_id}</Typography>
        </Stack>
      )
    },
    {
      id: "runtime",
      label: "Runtime",
      width: 150,
      render: (run) => (
        <Stack spacing={0.25}>
          <Typography variant="body2" className="mono">{run.runtime_name || "—"}</Typography>
          <Typography variant="caption" color="text.secondary">
            {run.assigned_daemon_id ? shortId(run.assigned_daemon_id) : t("未分配")}
          </Typography>
        </Stack>
      )
    },
    {
      id: "status",
      label: t("状态"),
      width: 110,
      render: (run) => <StatusBadge status={run.status} />
    },
    {
      id: "created",
      label: t("创建时间"),
      width: 130,
      hideOnSmall: true,
      render: (run) => formatRelative(run.created_at)
    },
    {
      id: "actions",
      label: t("操作"),
      width: 110,
      render: (run) => (
        <Button
          component={RouterLink}
          to={`/runs/${encodeURIComponent(run.run_id)}`}
          size="small"
          variant="outlined"
          startIcon={<TimelineOutlined />}
        >
          {t("时间线")}</Button>
      )
    }
  ];

  const applyTrace = () => {
    setTraceID(input.trim());
    setSelectedRunID("");
  };

  const title = traceID ? `Trace ${traceID}` : t("最近 Run");

  return (
    <Box>
      <PageHeader
        eyebrow="Trace explorer"
        title="Traces"
        description={t("按 trace_id 聚合 Run，并查看该 Trace 的日志。Run 详情页提供完整事件时间线和工具调用。")}
        actions={
          <Button
            variant="outlined"
            size="small"
            startIcon={<RefreshIcon />}
            onClick={() => {
              runs.reload();
              if (selectedRun) {
                logs.reload();
              }
            }}
            disabled={runs.loading}
          >
            {t("刷新")}</Button>
        }
      />

      <Panel title={t("Trace 查询")} sx={{ mb: 2 }}>
        <Stack
          component="form"
          direction={{ xs: "column", sm: "row" }}
          spacing={1}
          onSubmit={(event) => {
            event.preventDefault();
            applyTrace();
          }}
        >
          <TextField
            fullWidth
            size="small"
            label="trace_id"
            placeholder={t("留空查看最近 Run")}
            value={input}
            onChange={(event) => setInput(event.target.value)}
            slotProps={{
              input: {
                startAdornment: (
                  <InputAdornment position="start">
                    <SearchIcon fontSize="small" />
                  </InputAdornment>
                )
              }
            }}
          />
          <Button type="submit" variant="contained" sx={{ flexShrink: 0 }}>
            {t("查询")}</Button>
          {traceID ? (
            <Button
              variant="text"
              sx={{ flexShrink: 0 }}
              onClick={() => {
                setInput("");
                setTraceID("");
                setSelectedRunID("");
              }}
            >
              {t("清除")}</Button>
          ) : null}
        </Stack>
      </Panel>

      {runs.data ? <StaleNotice error={runs.error} onRetry={runs.reload} /> : null}

      <Panel
        title={title}
        subtitle={
          runs.data
            ? t("{0} 个 Run{1}", [runList.length, statusCounts.length > 0 ? ` · ${statusCounts.map(([status, count]) => `${status} ${count}`).join(" · ")}` : ""])
            : t("正在读取")
        }
        disablePadding
        sx={{ mb: 2 }}
      >
        {runs.loading && !runs.data ? (
          <LoadingState />
        ) : runs.error && !runs.data ? (
          <Box sx={{ p: 2 }}>
            <ErrorState error={runs.error} onRetry={runs.reload} />
          </Box>
        ) : runList.length === 0 ? (
          <EmptyState
            icon={<HistoryOutlined />}
            title={traceID ? t("该 Trace 没有 Run") : t("还没有 Run")}
            description={traceID ? t("检查 trace_id 是否正确，或清除查询查看最近 Run。") : t("提交一个 Run 后，这里会显示它的 Trace。")}
          />
        ) : (
          <DataTable
            columns={columns}
            rows={runList}
            getRowKey={(run) => run.run_id}
            ariaLabel={t("Trace Run 列表")}
            minWidth={860}
          />
        )}
      </Panel>

      <Panel
        title={t("Trace 日志")}
        subtitle={selectedRun ? t("Run {0} · {1} 条", [shortId(selectedRun.run_id), logs.data?.logs.length ?? 0]) : t("选择一个 Run")}
        action={
          runList.length > 1 ? (
            <FormControl size="small" sx={{ minWidth: 260 }}>
              <InputLabel id="trace-run-label">Run</InputLabel>
              <Select
                labelId="trace-run-label"
                label="Run"
                value={selectedRun?.run_id ?? ""}
                onChange={(event) => setSelectedRunID(event.target.value)}
              >
                {runList.map((run) => (
                  <MenuItem key={run.run_id} value={run.run_id}>
                    {shortId(run.run_id)} · {run.status}
                  </MenuItem>
                ))}
              </Select>
            </FormControl>
          ) : null
        }
        disablePadding
      >
        {!selectedRun ? (
          <EmptyState title={t("没有可显示的日志")} description={t("查询一个 Trace 或选择最近 Run。")} />
        ) : logs.loading && !logs.data ? (
          <LoadingState />
        ) : logs.error && !logs.data ? (
          <Box sx={{ p: 2 }}>
            <ErrorState error={logs.error} onRetry={logs.reload} />
          </Box>
        ) : (logs.data?.logs.length ?? 0) === 0 ? (
          <EmptyState title={t("这个 Run 没有日志")} description={t("日志环可能已轮转，或该 Run 尚未产生日志。")} />
        ) : (
          <Box sx={{ maxHeight: 560, overflow: "auto" }}>
            {(logs.data?.logs ?? []).map((entry, index) => (
              <LogLine key={`${entry.at}-${index}`} entry={entry} />
            ))}
          </Box>
        )}
      </Panel>

      {traceID ? (
        <Alert severity="info" sx={{ mt: 2 }}>
          {t("当前 Trace 过滤使用 `trace_id`；若 Trace 包含多个 Run，可在上方切换 Run 查看日志。")}</Alert>
      ) : null}
    </Box>
  );
}
