import {
  BuildOutlined,
  Refresh as RefreshIcon,
  Search as SearchIcon
} from "@mui/icons-material";
import {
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

import { ApiError, getJSON, queryString } from "../api/client";
import type {
  AdminToolListResponse,
  AdminToolView,
  AppListResponse
} from "../api/types";
import { EmptyState, ErrorState, LoadingState, StaleNotice } from "../components/AsyncState";
import DataTable, { type Column } from "../components/DataTable";
import JsonDisclosure from "../components/JsonDisclosure";
import PageHeader from "../components/PageHeader";
import Panel from "../components/Panel";
import { useApi } from "../hooks/useApi";
import { useDebouncedValue } from "../hooks/useDebouncedValue";
import { usePersistedState } from "../hooks/usePersistedState";
import { formatRelative, shortId } from "../lib/format";
import { t } from "../i18n";


type ScopeFilter = "local" | "global" | "";

function isScopeFilter(value: unknown): value is ScopeFilter {
  return value === "" || value === "local" || value === "global";
}

export default function ToolsPage() {
  const [scope, setScope] = usePersistedState<ScopeFilter>("tools.scope", "local", isScopeFilter);
  const [appID, setAppID] = usePersistedState("tools.appID", "");
  const [search, setSearch] = usePersistedState("tools.search", "");
  const debouncedSearch = useDebouncedValue(search.trim().toLowerCase(), 300);

  const apps = useApi<AppListResponse>((signal) => getJSON("/admin/apps", signal), [], {
    intervalMs: 15000
  });
  const tools = useApi<AdminToolListResponse>(
    (signal) =>
      getJSON(
        `/admin/tools${queryString({
          scope: scope || undefined,
          app_id: appID || undefined
        })}`,
        signal
      ),
    [scope, appID],
    { intervalMs: 10000 }
  );

  const appList = apps.data?.apps ?? [];
  const toolList = tools.data?.tools ?? [];
  const visible = debouncedSearch
    ? toolList.filter((tool) =>
        [tool.name, tool.description, tool.app_name, tool.app_id]
          .filter((value): value is string => Boolean(value))
          .some((value) => value.toLowerCase().includes(debouncedSearch))
      )
    : toolList;
  const localCount = toolList.filter((tool) => tool.scope === "local").length;
  const globalCount = toolList.filter((tool) => tool.scope === "global").length;
  const notConfigured = tools.error instanceof ApiError && tools.error.status === 501;

  const columns: Array<Column<AdminToolView>> = [
    {
      id: "name",
      label: "Tool",
      width: 260,
      render: (tool) => (
        <Box>
          <Stack direction="row" spacing={0.75} sx={{ alignItems: "center" }}>
            <Typography variant="body2" className="mono" sx={{ fontWeight: 500 }}>
              {tool.name}
            </Typography>
            {tool.approval === "human" ? <Chip size="small" color="warning" label={t("需人工批准")} /> : null}
          </Stack>
          <Typography variant="caption" color="text.secondary">
            {tool.description || t("没有说明")}
          </Typography>
          <JsonDisclosure value={tool.schema} label={t("查看 schema")} />
        </Box>
      )
    },
    {
      id: "scope",
      label: t("范围"),
      width: 90,
      render: (tool) => (
        <Chip
          size="small"
          color={tool.scope === "local" ? "primary" : "default"}
          variant={tool.scope === "local" ? "filled" : "outlined"}
          label={tool.scope === "local" ? "Local" : "Global"}
        />
      )
    },
    {
      id: "app",
      label: "App",
      width: 180,
      render: (tool) =>
        tool.app_name ? (
          <Stack spacing={0.25}>
            <Typography variant="body2">{tool.app_name}</Typography>
            <Typography variant="caption" className="mono" color="text.secondary" title={tool.app_id}>
              {shortId(tool.app_id)}
            </Typography>
          </Stack>
        ) : (
          <Typography variant="caption" color="text.secondary">—</Typography>
        )
    },
    {
      id: "timeout",
      label: "Timeout",
      width: 100,
      align: "right",
      render: (tool) => `${tool.timeout_ms} ms`
    },
    {
      id: "version",
      label: "Version",
      width: 80,
      align: "right",
      render: (tool) => <span className="mono">{tool.version}</span>
    },
    {
      id: "executor",
      label: "Executor",
      width: 160,
      hideOnSmall: true,
      render: (tool) =>
        tool.executor_ref ? (
          <Typography variant="caption" className="mono">{tool.executor_ref}</Typography>
        ) : (
          <Typography variant="caption" color="text.secondary">App Runtime</Typography>
        )
    },
    {
      id: "updated",
      label: t("更新时间"),
      width: 130,
      hideOnSmall: true,
      render: (tool) => formatRelative(tool.updated_at)
    }
  ];

  return (
    <Box>
      <PageHeader
        eyebrow="Tool directory"
        title="Tools"
        description={t("App 上报的本地工具和全局工具目录。Local 工具属于某个 App，Global 工具通过 gateway 执行；此页只读。")}
        actions={
          <Button
            variant="outlined"
            size="small"
            startIcon={<RefreshIcon />}
            onClick={tools.reload}
            disabled={tools.loading}
          >
            {t("刷新")}</Button>
        }
      />

      {tools.data ? <StaleNotice error={tools.error} onRetry={tools.reload} /> : null}

      <Panel title={t("过滤")} sx={{ mb: 2 }}>
        <Stack direction={{ xs: "column", md: "row" }} spacing={1.5} useFlexGap sx={{ flexWrap: "wrap" }}>
          <TextField
            size="small"
            placeholder={t("搜索工具、App")}
            value={search}
            onChange={(event) => setSearch(event.target.value)}
            sx={{ minWidth: { md: 240 } }}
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
          <FormControl size="small" sx={{ minWidth: 120 }}>
            <InputLabel id="tool-scope-label">{t("范围")}</InputLabel>
            <Select
              labelId="tool-scope-label"
              label={t("范围")}
              value={scope}
              onChange={(event) => setScope(event.target.value as ScopeFilter)}
            >
              <MenuItem value="local">Local</MenuItem>
              <MenuItem value="global">Global</MenuItem>
              <MenuItem value="">{t("全部")}</MenuItem>
            </Select>
          </FormControl>
          <FormControl size="small" sx={{ minWidth: 200 }}>
            <InputLabel id="tool-app-label">App</InputLabel>
            <Select
              labelId="tool-app-label"
              label="App"
              value={appID}
              onChange={(event) => setAppID(event.target.value)}
            >
              <MenuItem value="">{t("全部 App")}</MenuItem>
              {appList.map((app) => (
                <MenuItem key={app.app_id} value={app.app_id}>
                  {app.name}
                </MenuItem>
              ))}
            </Select>
          </FormControl>
        </Stack>
      </Panel>

      <Panel
        title={t("工具目录")}
        subtitle={t("{0} / {1} 个 · local {2} · global {3}", [visible.length, toolList.length, localCount, globalCount])}
        disablePadding
      >
        {notConfigured ? (
          <EmptyState
            icon={<BuildOutlined />}
            title={t("工具目录未配置")}
            description={t("控制面没有启用 tool registry。")}
          />
        ) : tools.loading && !tools.data ? (
          <LoadingState />
        ) : tools.error && !tools.data ? (
          <Box sx={{ p: 2 }}>
            <ErrorState error={tools.error} onRetry={tools.reload} />
          </Box>
        ) : visible.length === 0 ? (
          <EmptyState
            icon={<BuildOutlined />}
            title={scope === "local" ? t("没有本地工具") : t("没有匹配的工具")}
            description={t("本地工具由 App 在 WebSocket hello 中声明，或通过 POST /api/v1/apps 写入。")}
          />
        ) : (
          <DataTable
            columns={columns}
            rows={visible}
            getRowKey={(tool) => tool.tool_id}
            ariaLabel={t("工具列表")}
            minWidth={1000}
          />
        )}
      </Panel>
    </Box>
  );
}
