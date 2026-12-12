import { useState } from "react";
import {
  AddOutlined,
  AppsOutlined,
  AutorenewOutlined,
  BlockOutlined,
  CheckCircleOutlined,
  DeleteOutlineOutlined,
  Refresh as RefreshIcon,
  Search as SearchIcon
} from "@mui/icons-material";
import {
  Alert,
  Avatar,
  Box,
  Button,
  Checkbox,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControl,
  FormControlLabel,
  IconButton,
  InputAdornment,
  MenuItem,
  Select,
  Snackbar,
  Stack,
  TextField,
  Tooltip,
  Typography
} from "@mui/material";

import { deleteJSON, getJSON, postJSON, putJSON } from "../api/client";
import type {
  AdminAppBindingListResponse,
  AdminDaemonListResponse,
  AppListResponse,
  AppView,
  ProbeResponse
} from "../api/types";
import { EmptyState, ErrorState, LoadingState, StaleNotice } from "../components/AsyncState";
import BindingGraph from "../components/BindingGraph";
import CopyButton from "../components/CopyButton";
import DataTable, { type Column } from "../components/DataTable";
import PageHeader from "../components/PageHeader";
import Panel from "../components/Panel";
import ProbeDialog from "../components/ProbeDialog";
import StatusBadge from "../components/StatusBadge";
import { useApi } from "../hooks/useApi";
import { formatDate, shortId } from "../lib/format";
import { colors } from "../theme";

export default function AppsPage() {
  const [search, setSearch] = useState("");
  const [savingApp, setSavingApp] = useState("");
  const [toast, setToast] = useState<{
    severity: "success" | "error" | "warning";
    message: string;
  } | null>(null);
  const [probeOpen, setProbeOpen] = useState(false);
  const [probingApp, setProbingApp] = useState<AppView | null>(null);
  const [probeLoading, setProbeLoading] = useState(false);
  const [probeError, setProbeError] = useState<string | null>(null);
  const [probeResult, setProbeResult] = useState<ProbeResponse | null>(null);
  const [createOpen, setCreateOpen] = useState(false);
  const [createName, setCreateName] = useState("");
  const [createMultiagent, setCreateMultiagent] = useState(false);
  const [createError, setCreateError] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const [actingApp, setActingApp] = useState("");
  const [credentials, setCredentials] = useState<{ app: AppView; apiKey: string } | null>(null);

  const apps = useApi<AppListResponse>((signal) => getJSON("/admin/apps", signal), [], {
    intervalMs: 15000
  });
  const bindings = useApi<AdminAppBindingListResponse>(
    (signal) => getJSON("/admin/app-bindings", signal),
    [],
    { intervalMs: 15000 }
  );
  const daemons = useApi<AdminDaemonListResponse>((signal) => getJSON("/admin/daemons", signal), [], {
    intervalMs: 15000
  });

  const allApps = apps.data?.apps ?? [];
  const bindingRows = bindings.data?.bindings ?? [];
  const bindingByApp = new Map(bindingRows.map((binding) => [binding.app_id, binding]));
  const runtimeOptions = Array.from(
    new Set([
      ...(daemons.data?.daemons ?? []).map((daemon) => daemon.runtime_name).filter(Boolean),
      ...bindingRows.map((binding) => binding.runtime_name)
    ])
  ).sort();

  const needle = search.trim().toLowerCase();
  const filtered = needle
    ? allApps.filter((app) =>
        [app.name, app.app_id, app.tenant_id].some((value) => value.toLowerCase().includes(needle))
      )
    : allApps;

  const saveBinding = async (appID: string, runtimeName: string) => {
    setSavingApp(appID);
    try {
      if (runtimeName === "") {
        await deleteJSON(`/admin/apps/${encodeURIComponent(appID)}/binding`);
        setToast({ severity: "success", message: "已清除默认 Runtime" });
      } else {
        const saved = await putJSON<{ warning?: string }>(
          `/admin/apps/${encodeURIComponent(appID)}/binding`,
          { runtime_name: runtimeName }
        );
        setToast({
          severity: saved.warning ? "warning" : "success",
          message: saved.warning ?? `已绑定默认 Runtime：${runtimeName}`
        });
      }
      bindings.reload();
    } catch (error) {
      setToast({
        severity: "error",
        message: error instanceof Error ? error.message : "保存默认 Runtime 失败"
      });
    } finally {
      setSavingApp("");
    }
  };

  const createApp = async () => {
    const name = createName.trim();
    if (!name) {
      setCreateError("请输入 App 名称。");
      return;
    }
    setCreating(true);
    setCreateError(null);
    try {
      const created = await postJSON<{ app: AppView; api_key: string }>("/admin/apps", {
        name,
        multiagent: createMultiagent
      });
      setCreateOpen(false);
      setCreateName("");
      setCreateMultiagent(false);
      setCredentials({ app: created.app, apiKey: created.api_key });
      apps.reload();
    } catch (error) {
      setCreateError(error instanceof Error ? error.message : "注册 App 失败");
    } finally {
      setCreating(false);
    }
  };

  const rotateKey = async (app: AppView) => {
    if (!window.confirm(`轮换 ${app.name} 的 API key？旧 key 会立即失效。`)) {
      return;
    }
    setActingApp(app.app_id);
    try {
      const rotated = await postJSON<{ api_key: string }>(
        `/admin/apps/${encodeURIComponent(app.app_id)}/rotate-key`
      );
      setCredentials({ app, apiKey: rotated.api_key });
      apps.reload();
    } catch (error) {
      setToast({
        severity: "error",
        message: error instanceof Error ? error.message : "轮换 API key 失败"
      });
    } finally {
      setActingApp("");
    }
  };

  const toggleStatus = async (app: AppView) => {
    const next = app.status === "active" ? "disabled" : "active";
    setActingApp(app.app_id);
    try {
      await putJSON(`/admin/apps/${encodeURIComponent(app.app_id)}/status`, { status: next });
      apps.reload();
      setToast({
        severity: "success",
        message: next === "disabled" ? `已禁用 ${app.name}` : `已启用 ${app.name}`
      });
    } catch (error) {
      setToast({
        severity: "error",
        message: error instanceof Error ? error.message : "更新 App 状态失败"
      });
    } finally {
      setActingApp("");
    }
  };

  const deleteApp = async (app: AppView) => {
    if (!window.confirm(`删除 App ${app.name}？没有 Run 历史的 App 可以直接删除。`)) {
      return;
    }
    setActingApp(app.app_id);
    try {
      await deleteJSON(`/admin/apps/${encodeURIComponent(app.app_id)}`);
      apps.reload();
      bindings.reload();
      setToast({ severity: "success", message: `已删除 ${app.name}` });
    } catch (error) {
      setToast({
        severity: "error",
        message: error instanceof Error ? error.message : "删除 App 失败"
      });
    } finally {
      setActingApp("");
    }
  };

  const checkConnection = async (app: AppView) => {
    setProbingApp(app);
    setProbeOpen(true);
    setProbeLoading(true);
    setProbeError(null);
    setProbeResult(null);
    try {
      const result = await postJSON<ProbeResponse>("/admin/probes", { app_id: app.app_id });
      setProbeResult(result);
    } catch (error) {
      setProbeError(error instanceof Error ? error.message : "检查连接失败");
    } finally {
      setProbeLoading(false);
    }
  };

  const columns: Array<Column<AppView>> = [
    {
      id: "name",
      label: "名称",
      width: 180,
      render: (app) => (
        <Stack direction="row" spacing={1.25} sx={{ alignItems: "center" }}>
          <Avatar
            sx={{
              width: 28,
              height: 28,
              fontSize: 12,
              fontWeight: 500,
              backgroundColor: colors.primarySoft,
              color: colors.primary
            }}
          >
            {app.name.slice(0, 1).toUpperCase()}
          </Avatar>
          <Typography variant="body2" sx={{ fontWeight: 500 }}>
            {app.name}
          </Typography>
        </Stack>
      )
    },
    {
      id: "app_id",
      label: "App ID",
      width: 180,
      render: (app) => (
        <Stack direction="row" spacing={0.5} sx={{ alignItems: "center" }}>
          <Typography variant="body2" className="mono" color="text.secondary">
            {shortId(app.app_id, 18)}
          </Typography>
          <CopyButton value={app.app_id} label="复制 App ID" />
        </Stack>
      )
    },
    {
      id: "binding",
      label: "默认 Runtime",
      width: 180,
      render: (app) => {
        const binding = bindingByApp.get(app.app_id);
        const value = binding?.runtime_name ?? "";
        const saving = savingApp === app.app_id;
        return (
          <FormControl size="small" fullWidth disabled={!bindings.data || saving}>
            <Select
              value={value}
              displayEmpty
              onChange={(event) => void saveBinding(app.app_id, String(event.target.value))}
              renderValue={(selected) =>
                saving ? (
                  <Typography variant="body2" color="text.secondary">
                    保存中…
                  </Typography>
                ) : selected ? (
                  <span className="mono">{selected}</span>
                ) : (
                  <Typography variant="body2" color="text.secondary">
                    未绑定
                  </Typography>
                )
              }
              aria-label={`${app.name} 默认 Runtime`}
            >
              <MenuItem value="">
                <em>未绑定</em>
              </MenuItem>
              {runtimeOptions.map((runtime) => (
                <MenuItem key={runtime} value={runtime}>
                  {runtime}
                </MenuItem>
              ))}
            </Select>
          </FormControl>
        );
      }
    },
    {
      id: "tenant",
      label: "Tenant",
      width: 140,
      hideOnSmall: true,
      render: (app) => <span className="mono">{app.tenant_id}</span>
    },
    {
      id: "status",
      label: "状态",
      width: 80,
      render: (app) => <StatusBadge status={app.status} size="small" />
    },
    {
      id: "connection",
      label: "连接 / 检查",
      width: 120,
      render: (app) => {
        const count = app.websocket_connections;
        const busy = probeLoading && probingApp?.app_id === app.app_id;
        const label =
          count === undefined
            ? "检查"
            : count > 0
              ? `在线 ${count}`
              : "未连接";
        return (
          <Tooltip title="点击检查连接（不执行工具、不创建 Run）">
            <span>
              <Chip
                size="small"
                clickable
                disabled={busy}
                color={count !== undefined && count > 0 ? "success" : "default"}
                variant="outlined"
                label={busy ? "检查中…" : label}
                aria-label={`检查连接：${app.name}`}
                onClick={() => void checkConnection(app)}
              />
            </span>
          </Tooltip>
        );
      }
    },
    {
      id: "multiagent",
      label: "Multiagent",
      width: 100,
      hideOnSmall: true,
      render: (app) => (app.multiagent ? "是" : "否")
    },
    {
      id: "created",
      label: "创建时间",
      width: 190,
      hideOnSmall: true,
      render: (app) => formatDate(app.created_at)
    },
    {
      id: "actions",
      label: "操作",
      width: 240,
      render: (app) => {
        const busy = actingApp === app.app_id;
        const active = app.status === "active";
        return (
          <Stack direction="row" spacing={0.5} useFlexGap sx={{ alignItems: "center", flexWrap: "wrap" }}>
            <Tooltip title="轮换 API key；旧 key 立即失效">
              <span>
                <IconButton
                  size="small"
                  disabled={busy}
                  onClick={() => void rotateKey(app)}
                  aria-label={`轮换 ${app.name} 的 API key`}
                >
                  <AutorenewOutlined fontSize="small" />
                </IconButton>
              </span>
            </Tooltip>
            <Button
              size="small"
              variant="text"
              disabled={busy}
              startIcon={active ? <BlockOutlined /> : <CheckCircleOutlined />}
              onClick={() => void toggleStatus(app)}
            >
              {active ? "禁用" : "启用"}
            </Button>
            <Tooltip title="删除 App（有 Run 历史时需先禁用）">
              <span>
                <IconButton
                  size="small"
                  color="error"
                  disabled={busy}
                  onClick={() => void deleteApp(app)}
                  aria-label={`删除 App ${app.name}`}
                >
                  <DeleteOutlineOutlined fontSize="small" />
                </IconButton>
              </span>
            </Tooltip>
          </Stack>
        );
      }
    }
  ];

  return (
    <Box>
      <PageHeader
        title="Apps"
        description="已注册的 App。默认 Runtime 决定未显式指定 runtime_name 的 Run 落到哪个 Runtime。"
        actions={
          <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: "wrap" }}>
            <Button
              variant="contained"
              size="small"
              startIcon={<AddOutlined />}
              onClick={() => {
                setCreateName("");
                setCreateMultiagent(false);
                setCreateError(null);
                setCreateOpen(true);
              }}
            >
              注册 App
            </Button>
            <Button
              variant="outlined"
              size="small"
              startIcon={<RefreshIcon />}
              onClick={() => {
                apps.reload();
                bindings.reload();
                daemons.reload();
              }}
              disabled={apps.loading}
            >
              刷新
            </Button>
          </Stack>
        }
      />

      <Panel
        title="App 注册表"
        subtitle={`${filtered.length} / ${allApps.length} 个 App`}
        action={
          <TextField
            value={search}
            onChange={(event) => setSearch(event.target.value)}
            placeholder="搜索名称、ID 或租户"
            size="small"
            sx={{ width: { xs: "100%", sm: 260 } }}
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
        }
        disablePadding
      >
        {apps.data ? <StaleNotice error={apps.error} onRetry={apps.reload} /> : null}
        {bindings.data ? <StaleNotice error={bindings.error} onRetry={bindings.reload} /> : null}
        {bindings.error && !bindings.data ? (
          <Box sx={{ px: 2, pt: 2 }}>
            <Alert severity="warning">
              默认 Runtime 绑定不可用；请确认控制面已升级到包含 app_bindings 的版本。
            </Alert>
          </Box>
        ) : null}
        {apps.error && !apps.data ? (
          <Box sx={{ p: 2 }}>
            <ErrorState error={apps.error} onRetry={apps.reload} />
          </Box>
        ) : apps.loading && !apps.data ? (
          <LoadingState />
        ) : allApps.length === 0 ? (
          <EmptyState
            icon={<AppsOutlined />}
            title="还没有 App"
            description="运行 levier init 或 POST /admin/apps 后，App 会出现在这里。"
          />
        ) : filtered.length === 0 ? (
          <EmptyState
            icon={<SearchIcon />}
            title="没有匹配的 App"
            description="换一个名称、App ID 或租户关键字。"
            action={
              <Button variant="outlined" size="small" onClick={() => setSearch("")}>
                清除搜索
              </Button>
            }
          />
        ) : (
          <DataTable
            columns={columns}
            rows={filtered}
            getRowKey={(app) => app.app_id}
            ariaLabel="App 列表"
            minWidth={900}
          />
        )}
      </Panel>

      {filtered.length > 0 ? (
        <Panel
          title="App → Runtime 关系"
          subtitle="默认绑定的只读视图；在注册表里修改后立即生效"
          sx={{ mt: 2 }}
        >
          <BindingGraph apps={filtered} bindings={bindingRows} />
        </Panel>
      ) : null}

      <Dialog open={createOpen} onClose={() => setCreateOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>注册 App</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ mt: 1 }}>
            <TextField
              autoFocus
              fullWidth
              label="App 名称"
              value={createName}
              onChange={(event) => setCreateName(event.target.value)}
              error={Boolean(createError)}
              helperText={createError ?? "注册后会返回一次 API key，请立即保存。"}
            />
            <FormControlLabel
              control={
                <Checkbox
                  checked={createMultiagent}
                  onChange={(event) => setCreateMultiagent(event.target.checked)}
                />
              }
              label="Multi-agent"
            />
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setCreateOpen(false)}>取消</Button>
          <Button variant="contained" disabled={creating} onClick={() => void createApp()}>
            {creating ? "注册中…" : "注册"}
          </Button>
        </DialogActions>
      </Dialog>

      <Dialog open={Boolean(credentials)} onClose={() => setCredentials(null)} maxWidth="sm" fullWidth>
        <DialogTitle>App 凭据 · 只显示一次</DialogTitle>
        <DialogContent>
          {credentials ? (
            <Stack spacing={2} sx={{ mt: 1 }}>
              <Alert severity="warning">
                API key 不会再次显示。请立即写入 App 的凭据文件或 secret 管理。
              </Alert>
              <Stack direction="row" spacing={1} sx={{ alignItems: "center" }}>
                <Typography variant="body2" sx={{ minWidth: 80 }}>App ID</Typography>
                <Typography variant="body2" className="mono">{credentials.app.app_id}</Typography>
                <CopyButton value={credentials.app.app_id} label="复制 App ID" />
              </Stack>
              <Stack direction="row" spacing={1} sx={{ alignItems: "center" }}>
                <Typography variant="body2" sx={{ minWidth: 80 }}>API Key</Typography>
                <Typography variant="body2" className="mono" sx={{ wordBreak: "break-all" }}>
                  {credentials.apiKey}
                </Typography>
                <CopyButton value={credentials.apiKey} label="复制 API key" />
              </Stack>
            </Stack>
          ) : null}
        </DialogContent>
        <DialogActions>
          <Button variant="contained" onClick={() => setCredentials(null)}>我已保存</Button>
        </DialogActions>
      </Dialog>

      <ProbeDialog
        open={probeOpen}
        title={probingApp ? `连接检查：${probingApp.name}` : "连接检查"}
        loading={probeLoading}
        error={probeError}
        result={probeResult}
        onClose={() => setProbeOpen(false)}
      />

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
