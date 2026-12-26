import { useEffect, useState } from "react";
import { HistoryOutlined, Refresh as RefreshIcon } from "@mui/icons-material";
import {
  Box,
  Button,
  CircularProgress,
  FormControl,
  InputLabel,
  MenuItem,
  Select,
  Stack,
  Tab,
  Tabs
} from "@mui/material";

import { getJSON, queryString } from "../api/client";
import type {
  AdminRunListResponse,
  AppListResponse,
  StatusSnapshot
} from "../api/types";
import { EmptyState, ErrorState, LoadingState, StaleNotice } from "../components/AsyncState";
import PageHeader from "../components/PageHeader";
import Panel from "../components/Panel";
import RunTable from "../components/RunTable";
import { useApi } from "../hooks/useApi";
import { usePersistedState } from "../hooks/usePersistedState";
import { t } from "../i18n";


const FILTERS = [
  { value: "", label: "全部" },
  { value: "assigned,running", label: "进行中" },
  { value: "queued", label: "排队中" },
  { value: "waiting", label: "等待中" },
  { value: "failed,timeout", label: "失败" },
  { value: "completed", label: "已完成" },
  { value: "cancelled", label: "已取消" }
];

function isRunStatusFilter(value: unknown): value is string {
  return typeof value === "string" && FILTERS.some((filter) => filter.value === value);
}

function filterCount(status: string, snapshot?: StatusSnapshot): number | undefined {
  if (!snapshot) {
    return undefined;
  }
  const byStatus = snapshot.runs.by_status;
  switch (status) {
    case "":
      return snapshot.runs.total;
    case "assigned,running":
      return (byStatus.assigned ?? 0) + (byStatus.running ?? 0);
    case "failed,timeout":
      return (byStatus.failed ?? 0) + (byStatus.timeout ?? 0);
    default:
      return byStatus[status] ?? 0;
  }
}

export default function RunsPage() {
  const [statusFilter, setStatusFilter] = usePersistedState("runs.statusFilter", "", isRunStatusFilter);
  const [appFilter, setAppFilter] = usePersistedState("runs.appFilter", "");
  const [extraRuns, setExtraRuns] = useState<AdminRunListResponse["runs"]>([]);
  const [nextCursor, setNextCursor] = useState<string | undefined>();
  const [loadingMore, setLoadingMore] = useState(false);
  const [loadMoreError, setLoadMoreError] = useState<Error>();

  const snapshot = useApi<StatusSnapshot>((signal) => getJSON("/status", signal), [], { intervalMs: 10000 });
  const apps = useApi<AppListResponse>((signal) => getJSON("/admin/apps", signal), [], { intervalMs: 30000 });
  const page = useApi<AdminRunListResponse>(
    (signal) =>
      getJSON(
        `/admin/runs${queryString({
          limit: 50,
          status: statusFilter || undefined,
          app_id: appFilter || undefined
        })}`,
        signal
      ),
    [statusFilter, appFilter]
  );

  useEffect(() => {
    setExtraRuns([]);
    setNextCursor(page.data?.next_cursor);
    setLoadMoreError(undefined);
  }, [page.data]);

  const runs = [...(page.data?.runs ?? []), ...extraRuns];
  const hasFilter = statusFilter !== "" || appFilter !== "";

  const loadMore = async () => {
    if (!nextCursor || loadingMore) {
      return;
    }
    setLoadingMore(true);
    setLoadMoreError(undefined);
    try {
      const next = await getJSON<AdminRunListResponse>(
        `/admin/runs${queryString({
          limit: 50,
          status: statusFilter || undefined,
          app_id: appFilter || undefined,
          cursor: nextCursor
        })}`
      );
      setExtraRuns((current) => [...current, ...next.runs]);
      setNextCursor(next.next_cursor);
    } catch (error) {
      setLoadMoreError(error instanceof Error ? error : new Error(String(error)));
    } finally {
      setLoadingMore(false);
    }
  };

  const clearFilters = () => {
    setStatusFilter("");
    setAppFilter("");
  };

  return (
    <Box>
      <PageHeader
        eyebrow="Run explorer"
        title="Runs"
        description={t("按状态和 App 筛选；点击一行查看事件、工具调用、失败解释与取消/恢复操作。")}
        actions={
          <Button
            variant="outlined"
            size="small"
            startIcon={<RefreshIcon />}
            onClick={page.reload}
            disabled={page.loading}
          >
            {t("刷新")}</Button>
        }
      />

      <Panel
        title={t("执行记录")}
        subtitle={page.data ? t("已加载 {0} 条{1}", [runs.length, nextCursor ? t("，还有更多") : ""]) : t("正在读取")}
        action={
          <FormControl size="small" sx={{ minWidth: 180 }}>
            <InputLabel id="app-filter-label">App</InputLabel>
            <Select
              labelId="app-filter-label"
              value={appFilter}
              label="App"
              onChange={(event) => setAppFilter(String(event.target.value))}
            >
              <MenuItem value="">{t("全部 App")}</MenuItem>
              {(apps.data?.apps ?? []).map((app) => (
                <MenuItem key={app.app_id} value={app.app_id}>
                  {app.name}
                </MenuItem>
              ))}
            </Select>
          </FormControl>
        }
        disablePadding
      >
        <Tabs
          value={statusFilter}
          onChange={(_, value: string) => setStatusFilter(value)}
          variant="scrollable"
          scrollButtons="auto"
          aria-label={t("Run 状态过滤")}
          sx={{ px: 1, borderBottom: 1, borderColor: "divider" }}
        >
          {FILTERS.map((filter) => {
            const count = filterCount(filter.value, snapshot.data);
            return (
              <Tab
                key={filter.value || "all"}
                value={filter.value}
                label={count === undefined ? t(filter.label) : `${t(filter.label)} ${count}`}
              />
            );
          })}
        </Tabs>

        {page.data ? <StaleNotice error={page.error} onRetry={page.reload} /> : null}
        {page.error && !page.data ? (
          <Box sx={{ p: 2 }}>
            <ErrorState error={page.error} onRetry={page.reload} />
          </Box>
        ) : page.loading && !page.data ? (
          <LoadingState />
        ) : runs.length === 0 ? (
          <EmptyState
            icon={<HistoryOutlined />}
            title={hasFilter ? t("没有匹配的 Run") : t("还没有 Run")}
            description={
              hasFilter
                ? t("当前状态或 App 过滤条件下没有记录。清除筛选可以查看全部 Run。")
                : t("App 提交 Run 后，执行记录会出现在这里。")
            }
            action={
              hasFilter ? (
                <Button variant="outlined" size="small" onClick={clearFilters}>
                  {t("清除筛选")}</Button>
              ) : undefined
            }
          />
        ) : (
          <>
            <RunTable runs={runs} />
            <Box sx={{ display: "flex", justifyContent: "center", alignItems: "center", gap: 2, p: 2 }}>
              {loadMoreError ? (
                <Stack spacing={1} sx={{ alignItems: "center" }}>
                  <StaleNotice error={loadMoreError} onRetry={loadMore} />
                  <Button variant="outlined" size="small" onClick={loadMore}>
                    {t("重试加载更多")}</Button>
                </Stack>
              ) : nextCursor ? (
                <Button
                  variant="outlined"
                  size="small"
                  onClick={loadMore}
                  disabled={loadingMore}
                  startIcon={loadingMore ? <CircularProgress size={14} /> : undefined}
                >
                  {loadingMore ? t("加载中…") : t("加载更多")}
                </Button>
              ) : (
                <Box component="span" sx={{ fontSize: 12, color: "text.secondary" }}>
                  {t("已到列表末尾")}</Box>
              )}
            </Box>
          </>
        )}
      </Panel>
    </Box>
  );
}
