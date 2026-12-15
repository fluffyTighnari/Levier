import { useState } from "react";
import {
  AddOutlined,
  DeleteOutlineOutlined,
  EditOutlined,
  ExtensionOutlined,
  PlayArrow,
  Refresh as RefreshIcon
} from "@mui/icons-material";
import {
  Alert,
  Box,
  Button,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControl,
  IconButton,
  InputLabel,
  MenuItem,
  Select,
  Stack,
  TextField,
  Tooltip,
  Typography
} from "@mui/material";

import { ApiError, deleteJSON, getJSON, postJSON } from "../api/client";
import type { MCPCheckResult, MCPListResponse, MCPServerView } from "../api/types";
import { EmptyState, ErrorState, LoadingState, StaleNotice } from "../components/AsyncState";
import DataTable, { type Column } from "../components/DataTable";
import MCPCheckDialog from "../components/MCPCheckDialog";
import PageHeader from "../components/PageHeader";
import Panel from "../components/Panel";
import { useApi } from "../hooks/useApi";
import { t } from "../i18n";


type MCPTransport = "stdio" | "sse" | "streamable_http";

type MCPServerDetail = {
  name: string;
  transport: MCPTransport;
  config: Record<string, unknown>;
  allowed_tools: string[];
  secret_refs: string[];
};

type MCPForm = {
  name: string;
  transport: MCPTransport;
  config: string;
  allowedTools: string;
};

const emptyForm: MCPForm = {
  name: "",
  transport: "stdio",
  config: '{\n  "command": ""\n}',
  allowedTools: ""
};

function splitList(value: string): string[] {
  return value
    .split(",")
    .map((item) => item.trim())
    .filter(Boolean);
}

export default function McpPage() {
  const servers = useApi<MCPListResponse>((signal) => getJSON("/admin/mcp", signal), []);
  const [dialogOpen, setDialogOpen] = useState(false);
  const [checking, setChecking] = useState("");
  const [checkError, setCheckError] = useState<string | null>(null);
  const [checkResult, setCheckResult] = useState<MCPCheckResult | null>(null);
  const [selected, setSelected] = useState<MCPServerView | null>(null);
  const [formOpen, setFormOpen] = useState(false);
  const [form, setForm] = useState<MCPForm>(emptyForm);
  const [editing, setEditing] = useState(false);
  const [editingName, setEditingName] = useState("");
  const [formError, setFormError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [secretRefs, setSecretRefs] = useState<string[]>([]);
  const [busyServer, setBusyServer] = useState("");

  const unavailable = servers.error instanceof ApiError && servers.error.status === 501;
  const rows = servers.data?.servers ?? [];

  const check = async (server: MCPServerView) => {
    setSelected(server);
    setDialogOpen(true);
    setChecking(server.name);
    setCheckError(null);
    setCheckResult(null);
    try {
      const result = await postJSON<MCPCheckResult>(
        `/admin/mcp/${encodeURIComponent(server.name)}/check`
      );
      setCheckResult(result);
    } catch (error) {
      setCheckError(error instanceof Error ? error.message : t("MCP 检查失败"));
    } finally {
      setChecking("");
    }
  };

  const openCreate = () => {
    setForm(emptyForm);
    setEditing(false);
    setEditingName("");
    setFormError(null);
    setSecretRefs([]);
    setFormOpen(true);
  };

  const openEdit = async (server: MCPServerView) => {
    setEditing(true);
    setEditingName(server.name);
    setFormError(null);
    setBusyServer(server.name);
    try {
      const detail = await getJSON<MCPServerDetail>(
        `/admin/mcp/${encodeURIComponent(server.name)}`
      );
      setForm({
        name: detail.name,
        transport: detail.transport,
        config: JSON.stringify(detail.config ?? {}, null, 2),
        allowedTools: (detail.allowed_tools ?? []).join(", ")
      });
      setSecretRefs(detail.secret_refs ?? []);
      setFormOpen(true);
    } catch (error) {
      window.alert(error instanceof Error ? error.message : t("读取 MCP 配置失败"));
    } finally {
      setBusyServer("");
    }
  };

  const saveServer = async () => {
    const name = form.name.trim();
    if (!name) {
      setFormError(t("请输入 MCP Server 名称。"));
      return;
    }
    let config: unknown;
    try {
      config = JSON.parse(form.config);
    } catch {
      setFormError(t("Config 必须是合法 JSON。"));
      return;
    }
    if (!config || typeof config !== "object" || Array.isArray(config)) {
      setFormError(t("Config 必须是 JSON object。"));
      return;
    }
    setSaving(true);
    setFormError(null);
    try {
      await postJSON<MCPServerView>("/admin/mcp", {
        name,
        transport: form.transport,
        config,
        allowed_tools: splitList(form.allowedTools)
      });
      setFormOpen(false);
      servers.reload();
    } catch (error) {
      setFormError(error instanceof Error ? error.message : t("保存 MCP Server 失败"));
    } finally {
      setSaving(false);
    }
  };

  const remove = async (server: MCPServerView) => {
    if (!window.confirm(t("删除 MCP Server {0}？", [server.name]))) {
      return;
    }
    setBusyServer(server.name);
    try {
      await deleteJSON(`/admin/mcp/${encodeURIComponent(server.name)}`);
      servers.reload();
    } catch (error) {
      if (error instanceof ApiError && error.code === "MCP_IN_USE") {
        if (window.confirm(t("该 MCP Server 仍被 App 引用。强制删除并解除引用？"))) {
          try {
            await deleteJSON(`/admin/mcp/${encodeURIComponent(server.name)}?force=true`);
            servers.reload();
            return;
          } catch (forceError) {
            window.alert(forceError instanceof Error ? forceError.message : t("强制删除失败"));
            return;
          }
        }
      } else {
        window.alert(error instanceof Error ? error.message : t("删除 MCP Server 失败"));
      }
    } finally {
      setBusyServer("");
    }
  };

  const columns: Array<Column<MCPServerView>> = [
    {
      id: "name",
      label: t("名称"),
      width: 180,
      render: (server) => (
        <Typography variant="body2" className="mono" sx={{ fontWeight: 500 }}>
          {server.name}
        </Typography>
      )
    },
    {
      id: "transport",
      label: "Transport",
      width: 150,
      render: (server) => <Chip size="small" label={server.transport} variant="outlined" />
    },
    {
      id: "allowed",
      label: "Allowed tools",
      width: 240,
      render: (server) =>
        server.allowed_tools.length === 0 ? (
          <Typography variant="caption" color="text.secondary">
            {t("全部")}</Typography>
        ) : (
          <Stack direction="row" spacing={0.5} useFlexGap sx={{ flexWrap: "wrap" }}>
            {server.allowed_tools.map((tool) => (
              <Chip key={tool} size="small" label={tool} />
            ))}
          </Stack>
        )
    },
    {
      id: "secrets",
      label: "Secret refs",
      width: 180,
      hideOnSmall: true,
      render: (server) =>
        server.secret_refs.length === 0 ? (
          <Typography variant="caption" color="text.secondary">
            —
          </Typography>
        ) : (
          <Stack direction="row" spacing={0.5} useFlexGap sx={{ flexWrap: "wrap" }}>
            {server.secret_refs.map((ref) => (
              <Chip key={ref} size="small" color="warning" variant="outlined" label={ref} />
            ))}
          </Stack>
        )
    },
    {
      id: "check",
      label: t("检查"),
      width: 120,
      render: (server) => (
        <Button
          size="small"
          variant="outlined"
          startIcon={<PlayArrow />}
          disabled={checking === server.name}
          onClick={() => void check(server)}
        >
          {checking === server.name ? t("检查中…") : t("测试")}
        </Button>
      )
    },
    {
      id: "actions",
      label: t("操作"),
      width: 110,
      render: (server) => (
        <Stack direction="row" spacing={0.5}>
          <Tooltip title={t("编辑 MCP Server")}>
            <span>
              <IconButton
                size="small"
                disabled={busyServer === server.name}
                onClick={() => void openEdit(server)}
                aria-label={t("编辑 MCP {0}", [server.name])}
              >
                <EditOutlined fontSize="small" />
              </IconButton>
            </span>
          </Tooltip>
          <Tooltip title={t("删除 MCP Server")}>
            <span>
              <IconButton
                size="small"
                color="error"
                disabled={busyServer === server.name}
                onClick={() => void remove(server)}
                aria-label={t("删除 MCP {0}", [server.name])}
              >
                <DeleteOutlineOutlined fontSize="small" />
              </IconButton>
            </span>
          </Tooltip>
        </Stack>
      )
    }
  ];

  return (
    <Box>
      <PageHeader
        eyebrow="Server directory"
        title="MCP"
        description={t("MCP Server 目录、配置和连通性测试。测试会通过共享 MCP Runtime 打开临时会话并列工具，不调用任何工具。")}
        actions={
          <Stack direction="row" spacing={1}>
            <Button
              variant="contained"
              size="small"
              startIcon={<AddOutlined />}
              onClick={openCreate}
            >
              {t("添加 MCP")}</Button>
            <Button
              variant="outlined"
              size="small"
              startIcon={<RefreshIcon />}
              onClick={servers.reload}
              disabled={servers.loading}
            >
              {t("刷新")}</Button>
          </Stack>
        }
      />

      {servers.data ? <StaleNotice error={servers.error} onRetry={servers.reload} /> : null}

      {unavailable ? (
        <EmptyState
          icon={<ExtensionOutlined />}
          title={t("MCP 检查未配置")}
          description={t("控制面需要 mcp.runtime_addr（或 LEVIER_MCP_RUNTIME_ADDR）指向运行中的 MCP Runtime。")}
        />
      ) : servers.error && !servers.data ? (
        <ErrorState error={servers.error} onRetry={servers.reload} />
      ) : servers.loading && !servers.data ? (
        <Panel title="MCP Server">
          <LoadingState />
        </Panel>
      ) : (
        <Panel title="MCP Server" subtitle={t("{0} 个", [rows.length])} disablePadding>
          {rows.length === 0 ? (
            <EmptyState
              icon={<ExtensionOutlined />}
              title={t("还没有 MCP Server")}
              description={t("点击“添加 MCP”注册第一个 Server。")}
            />
          ) : (
            <DataTable
              columns={columns}
              rows={rows}
              getRowKey={(server) => server.name}
              minWidth={980}
            />
          )}
        </Panel>
      )}

      <Dialog open={formOpen} onClose={() => setFormOpen(false)} maxWidth="md" fullWidth>
        <DialogTitle>
          {editing ? t("编辑 MCP Server · {0}", [editingName]) : t("添加 MCP Server")}
        </DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ mt: 1 }}>
            <TextField
              autoFocus
              fullWidth
              label={t("名称")}
              value={form.name}
              onChange={(event) => setForm({ ...form, name: event.target.value })}
              disabled={editing || saving}
            />
            <FormControl fullWidth disabled={saving}>
              <InputLabel id="mcp-transport-label">Transport</InputLabel>
              <Select
                labelId="mcp-transport-label"
                label="Transport"
                value={form.transport}
                onChange={(event) =>
                  setForm({ ...form, transport: event.target.value as MCPTransport })
                }
              >
                <MenuItem value="stdio">stdio</MenuItem>
                <MenuItem value="sse">sse</MenuItem>
                <MenuItem value="streamable_http">streamable_http</MenuItem>
              </Select>
            </FormControl>
            <TextField
              fullWidth
              label="Config JSON"
              multiline
              minRows={8}
              value={form.config}
              onChange={(event) => setForm({ ...form, config: event.target.value })}
              disabled={saving}
              helperText={t("使用 ${secret:name} 占位符引用 secret，不要直接写入密钥。")}
              slotProps={{ htmlInput: { style: { fontFamily: "Roboto Mono, ui-monospace, monospace" } } }}
            />
            <TextField
              fullWidth
              label="Allowed tools"
              value={form.allowedTools}
              onChange={(event) => setForm({ ...form, allowedTools: event.target.value })}
              disabled={saving}
              helperText={t("逗号分隔；留空表示允许全部工具。")}
            />
            {editing && secretRefs.length > 0 ? (
              <Stack direction="row" spacing={0.5} useFlexGap sx={{ flexWrap: "wrap" }}>
                <Typography variant="caption" color="text.secondary" sx={{ mr: 0.5 }}>
                  Secret refs:
                </Typography>
                {secretRefs.map((ref) => (
                  <Chip key={ref} size="small" color="warning" variant="outlined" label={ref} />
                ))}
              </Stack>
            ) : null}
            {formError ? <Alert severity="error">{formError}</Alert> : null}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setFormOpen(false)}>{t("取消")}</Button>
          <Button variant="contained" disabled={saving} onClick={() => void saveServer()}>
            {saving ? t("保存中…") : t("保存")}
          </Button>
        </DialogActions>
      </Dialog>

      <MCPCheckDialog
        open={dialogOpen}
        title={selected ? t("MCP 检查：{0}", [selected.name]) : t("MCP 检查")}
        loading={Boolean(checking)}
        error={checkError}
        result={checkResult}
        onClose={() => setDialogOpen(false)}
      />
    </Box>
  );
}
