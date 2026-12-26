import { ArticleOutlined, Refresh as RefreshIcon, Search as SearchIcon } from "@mui/icons-material";
import {
  Box,
  Button,
  FormControl,
  InputAdornment,
  InputLabel,
  MenuItem,
  Select,
  Stack,
  TextField,
  Tooltip,
  Typography
} from "@mui/material";

import { ApiError, getJSON, queryString } from "../api/client";
import type { AdminLogListResponse, LogEntry } from "../api/types";
import { EmptyState, ErrorState, LoadingState, StaleNotice } from "../components/AsyncState";
import JsonDisclosure from "../components/JsonDisclosure";
import PageHeader from "../components/PageHeader";
import Panel from "../components/Panel";
import { useApi } from "../hooks/useApi";
import { useDebouncedValue } from "../hooks/useDebouncedValue";
import { usePersistedState } from "../hooks/usePersistedState";
import { formatTimestampSeconds, shortId } from "../lib/format";
import { colors } from "../theme";
import { t } from "../i18n";


const LEVEL_STYLES: Record<string, { color: string; background: string }> = {
  debug: { color: "#5f5a66", background: "rgba(95, 90, 102, 0.08)" },
  info: { color: "#0277bd", background: "rgba(3, 169, 244, 0.10)" },
  warn: { color: "#8a6100", background: "rgba(255, 222, 3, 0.20)" },
  error: { color: "#c51162", background: "rgba(255, 2, 102, 0.10)" }
};

function LevelBadge({ level }: { level: string }) {
  const key = level.toLowerCase();
  const style = LEVEL_STYLES[key] ?? { color: colors.inkMuted, background: "rgba(95, 90, 102, 0.08)" };
  return (
    <Box
      component="span"
      sx={{
        display: "inline-flex",
        alignItems: "center",
        justifyContent: "center",
        minWidth: 52,
        height: 22,
        px: 0.75,
        borderRadius: 999,
        backgroundColor: style.background,
        color: style.color,
        fontFamily: "Roboto Mono, ui-monospace, monospace",
        fontSize: 11,
        fontWeight: 500,
        letterSpacing: "0.04em",
        textTransform: "uppercase"
      }}
    >
      {key}
    </Box>
  );
}

function LogRow({ entry }: { entry: LogEntry }) {
  const attrs = entry.attrs ?? {};
  const runID = typeof attrs.run_id === "string" ? attrs.run_id : "";
  return (
    <Box
      sx={{
        display: "grid",
        gridTemplateColumns: { xs: "1fr", sm: "150px 64px minmax(0, 1fr)" },
        gap: { xs: 0.75, sm: 1.5 },
        alignItems: "start",
        px: 2,
        py: 1.25,
        borderBottom: 1,
        borderColor: "divider",
        "&:hover": { backgroundColor: "action.hover" }
      }}
    >
      <Typography variant="caption" className="mono" color="text.secondary" sx={{ pt: 0.25 }}>
        {formatTimestampSeconds(entry.at)}
      </Typography>
      <LevelBadge level={entry.level} />
      <Box sx={{ minWidth: 0 }}>
        <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: "baseline", flexWrap: "wrap" }}>
          <Typography variant="body2" component="span" sx={{ whiteSpace: "pre-wrap", wordBreak: "break-word" }}>
            {entry.message || "—"}
          </Typography>
          {runID ? (
            <Tooltip title={runID}>
              <Typography variant="caption" className="mono" color="text.secondary">
                run_id={shortId(runID, 16)}
              </Typography>
            </Tooltip>
          ) : null}
        </Stack>
        <JsonDisclosure value={attrs} label={t("查看字段")} />
      </Box>
    </Box>
  );
}

function isLogLevel(value: unknown): value is string {
  return value === "" || value === "debug" || value === "info" || value === "warn" || value === "error";
}

export default function LogsPage() {
  const [level, setLevel] = usePersistedState("logs.level", "", isLogLevel);
  const [runID, setRunID] = usePersistedState("logs.runID", "");
  const debouncedRunID = useDebouncedValue(runID.trim(), 300);

  const logs = useApi<AdminLogListResponse>(
    (signal) =>
      getJSON(
        `/admin/logs${queryString({
          limit: 500,
          level: level || undefined,
          run_id: debouncedRunID || undefined
        })}`,
        signal
      ),
    [level, debouncedRunID],
    { intervalMs: 5000 }
  );

  const notConfigured = logs.error instanceof ApiError && logs.error.status === 501;
  const entries = [...(logs.data?.logs ?? [])].reverse();
  const hasFilter = level !== "" || debouncedRunID !== "";

  return (
    <Box>
      <PageHeader
        eyebrow="Platform log ring"
        title="Logs"
        description={t("控制面结构化日志环（最近 10,000 行，服务端已脱敏）。每 5 秒自动刷新。")}
        actions={
          <Button
            variant="outlined"
            size="small"
            startIcon={<RefreshIcon />}
            onClick={logs.reload}
            disabled={logs.loading}
          >
            {t("刷新")}</Button>
        }
      />

      <Panel
        title={t("平台日志")}
        subtitle={logs.data ? t("显示 {0} 条", [entries.length]) : t("正在读取")}
        action={
          <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: "center", flexWrap: "wrap" }}>
            <FormControl size="small" sx={{ minWidth: 130 }}>
              <InputLabel id="log-level-label">{t("级别")}</InputLabel>
              <Select
                labelId="log-level-label"
                value={level}
                label={t("级别")}
                onChange={(event) => setLevel(String(event.target.value))}
              >
                <MenuItem value="">{t("全部级别")}</MenuItem>
                <MenuItem value="debug">DEBUG</MenuItem>
                <MenuItem value="info">INFO</MenuItem>
                <MenuItem value="warn">WARN</MenuItem>
                <MenuItem value="error">ERROR</MenuItem>
              </Select>
            </FormControl>
            <TextField
              value={runID}
              onChange={(event) => setRunID(event.target.value)}
              placeholder={t("按 run_id 过滤")}
              size="small"
              sx={{ width: { xs: "100%", sm: 220 } }}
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
          </Stack>
        }
        disablePadding
      >
        {logs.data ? <StaleNotice error={logs.error} onRetry={logs.reload} /> : null}
        {notConfigured ? (
          <EmptyState
            icon={<ArticleOutlined />}
            title={t("当前部署没有平台日志环")}
            description={t("控制面启动时会创建有界结构化日志环；独立角色或旧版本可能不提供这个接口。")}
          />
        ) : logs.error && !logs.data ? (
          <Box sx={{ p: 2 }}>
            <ErrorState error={logs.error} onRetry={logs.reload} />
          </Box>
        ) : logs.loading && !logs.data ? (
          <LoadingState />
        ) : entries.length === 0 ? (
          <EmptyState
            icon={<ArticleOutlined />}
            title={hasFilter ? t("没有匹配的日志") : t("还没有日志")}
            description={
              hasFilter
                ? t("换一个级别或 run_id。清除筛选可以查看全部日志。")
                : t("控制面写入日志后，这里会显示最近的记录。")
            }
            action={
              hasFilter ? (
                <Button
                  variant="outlined"
                  size="small"
                  onClick={() => {
                    setLevel("");
                    setRunID("");
                  }}
                >
                  {t("清除筛选")}</Button>
              ) : undefined
            }
          />
        ) : (
          <Box>
            {entries.map((entry, index) => (
              <LogRow key={`${entry.at}-${index}-${entry.message}`} entry={entry} />
            ))}
          </Box>
        )}
      </Panel>
    </Box>
  );
}
