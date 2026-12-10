import { useState } from "react";
import { ExtensionOutlined, PlayArrow, Refresh as RefreshIcon } from "@mui/icons-material";
import { Box, Button, Chip, Stack, Typography } from "@mui/material";

import { ApiError, getJSON, postJSON } from "../api/client";
import type { MCPCheckResult, MCPListResponse, MCPServerView } from "../api/types";
import { EmptyState, ErrorState, LoadingState, StaleNotice } from "../components/AsyncState";
import DataTable, { type Column } from "../components/DataTable";
import MCPCheckDialog from "../components/MCPCheckDialog";
import PageHeader from "../components/PageHeader";
import Panel from "../components/Panel";
import { useApi } from "../hooks/useApi";

export default function McpPage() {
  const servers = useApi<MCPListResponse>((signal) => getJSON("/admin/mcp", signal), []);
  const [dialogOpen, setDialogOpen] = useState(false);
  const [checking, setChecking] = useState("");
  const [checkError, setCheckError] = useState<string | null>(null);
  const [checkResult, setCheckResult] = useState<MCPCheckResult | null>(null);
  const [selected, setSelected] = useState<MCPServerView | null>(null);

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
      setCheckError(error instanceof Error ? error.message : "MCP 检查失败");
    } finally {
      setChecking("");
    }
  };

  const columns: Array<Column<MCPServerView>> = [
    {
      id: "name",
      label: "名称",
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
            全部
          </Typography>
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
      label: "检查",
      width: 120,
      render: (server) => (
        <Button
          size="small"
          variant="outlined"
          startIcon={<PlayArrow />}
          disabled={checking === server.name}
          onClick={() => void check(server)}
        >
          {checking === server.name ? "检查中…" : "测试"}
        </Button>
      )
    }
  ];

  return (
    <Box>
      <PageHeader
        title="MCP"
        description="已注册的 MCP Server。测试会通过共享 MCP Runtime 打开临时会话并列工具，不调用任何工具。"
        actions={
          <Button
            variant="outlined"
            size="small"
            startIcon={<RefreshIcon />}
            onClick={servers.reload}
            disabled={servers.loading}
          >
            刷新
          </Button>
        }
      />

      {servers.data ? <StaleNotice error={servers.error} onRetry={servers.reload} /> : null}

      {unavailable ? (
        <EmptyState
          icon={<ExtensionOutlined />}
          title="MCP 检查未配置"
          description="控制面需要 mcp.runtime_addr（或 LEVIER_MCP_RUNTIME_ADDR）指向运行中的 MCP Runtime。"
        />
      ) : servers.error && !servers.data ? (
        <ErrorState error={servers.error} onRetry={servers.reload} />
      ) : servers.loading && !servers.data ? (
        <Panel title="MCP Server">
          <LoadingState />
        </Panel>
      ) : (
        <Panel title="MCP Server" subtitle={`${rows.length} 个`} disablePadding>
          {rows.length === 0 ? (
            <EmptyState
              icon={<ExtensionOutlined />}
              title="还没有 MCP Server"
              description="用 `levier mcp add` 或 API 注册一个 MCP Server 后即可测试。"
            />
          ) : (
            <DataTable columns={columns} rows={rows} getRowKey={(server) => server.name} />
          )}
        </Panel>
      )}

      <MCPCheckDialog
        open={dialogOpen}
        title={selected ? `MCP 检查：${selected.name}` : "MCP 检查"}
        loading={Boolean(checking)}
        error={checkError}
        result={checkResult}
        onClose={() => setDialogOpen(false)}
      />
    </Box>
  );
}
