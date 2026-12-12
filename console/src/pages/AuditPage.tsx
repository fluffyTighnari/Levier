import { useState } from "react";
import { FactCheckOutlined, Refresh as RefreshIcon } from "@mui/icons-material";
import {
  Box,
  Button,
  Chip,
  Stack,
  TextField,
  Typography
} from "@mui/material";

import { ApiError, getJSON, queryString } from "../api/client";
import type { AdminAuditEntry, AdminAuditListResponse } from "../api/types";
import { EmptyState, ErrorState, LoadingState, StaleNotice } from "../components/AsyncState";
import DataTable, { type Column } from "../components/DataTable";
import PageHeader from "../components/PageHeader";
import Panel from "../components/Panel";
import { useApi } from "../hooks/useApi";
import { useDebouncedValue } from "../hooks/useDebouncedValue";
import { formatDate, shortId } from "../lib/format";

export default function AuditPage() {
  const [action, setAction] = useState("");
  const [targetType, setTargetType] = useState("");
  const [targetID, setTargetID] = useState("");
  const [actor, setActor] = useState("");
  const debouncedAction = useDebouncedValue(action.trim(), 300);
  const debouncedTargetType = useDebouncedValue(targetType.trim(), 300);
  const debouncedTargetID = useDebouncedValue(targetID.trim(), 300);
  const debouncedActor = useDebouncedValue(actor.trim(), 300);

  const audit = useApi<AdminAuditListResponse>(
    (signal) =>
      getJSON(
        `/admin/audit${queryString({
          action: debouncedAction || undefined,
          target_type: debouncedTargetType || undefined,
          target_id: debouncedTargetID || undefined,
          actor: debouncedActor || undefined,
          limit: 200
        })}`,
        signal
      ),
    [debouncedAction, debouncedTargetType, debouncedTargetID, debouncedActor],
    { intervalMs: 10000 }
  );

  const entries = audit.data?.entries ?? [];
  const notConfigured = audit.error instanceof ApiError && audit.error.status === 501;

  const columns: Array<Column<AdminAuditEntry>> = [
    {
      id: "at",
      label: "时间",
      width: 180,
      render: (entry) => (
        <Typography variant="caption" className="mono">
          {formatDate(entry.at)}
        </Typography>
      )
    },
    {
      id: "action",
      label: "动作",
      width: 190,
      render: (entry) => <Chip size="small" label={entry.action} />
    },
    {
      id: "actor",
      label: "操作者",
      width: 160,
      render: (entry) => (
        <Stack spacing={0.25}>
          <Typography variant="body2">{entry.actor_nickname || "—"}</Typography>
          <Typography variant="caption" className="mono" color="text.secondary">
            {entry.actor_ip || "—"}
          </Typography>
        </Stack>
      )
    },
    {
      id: "target",
      label: "目标",
      width: 230,
      render: (entry) => (
        <Stack spacing={0.25}>
          <Typography variant="body2" className="mono">
            {entry.target_type || "—"}
          </Typography>
          <Typography variant="caption" className="mono" color="text.secondary">
            {entry.target_id || "—"}
          </Typography>
        </Stack>
      )
    },
    {
      id: "detail",
      label: "详情",
      width: 280,
      hideOnSmall: true,
      render: (entry) => (
        <Typography
          variant="caption"
          className="mono"
          title={JSON.stringify(entry.detail ?? {}, null, 2)}
          sx={{ display: "block", maxWidth: 260, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}
        >
          {JSON.stringify(entry.detail ?? {})}
        </Typography>
      )
    },
    {
      id: "request",
      label: "Request",
      width: 130,
      hideOnSmall: true,
      render: (entry) => (
        <Typography variant="caption" className="mono" color="text.secondary">
          {entry.request_id ? shortId(entry.request_id) : "—"}
        </Typography>
      )
    }
  ];

  return (
    <Box>
      <PageHeader
        title="Audit"
        description="持久化的管理员操作记录。高危写操作会记录动作、目标、操作者、来源 IP 和 request_id。"
        actions={
          <Button
            variant="outlined"
            size="small"
            startIcon={<RefreshIcon />}
            onClick={audit.reload}
            disabled={audit.loading}
          >
            刷新
          </Button>
        }
      />

      {audit.data ? <StaleNotice error={audit.error} onRetry={audit.reload} /> : null}

      <Panel title="过滤" sx={{ mb: 2 }}>
        <Box
          sx={{
            display: "grid",
            gridTemplateColumns: { xs: "1fr", sm: "repeat(2, minmax(0, 1fr))", lg: "repeat(4, minmax(0, 1fr))" },
            gap: 1.5
          }}
        >
          <TextField
            size="small"
            label="动作"
            placeholder="app.status"
            value={action}
            onChange={(event) => setAction(event.target.value)}
          />
          <TextField
            size="small"
            label="目标类型"
            placeholder="app / runtime"
            value={targetType}
            onChange={(event) => setTargetType(event.target.value)}
          />
          <TextField
            size="small"
            label="目标 ID"
            value={targetID}
            onChange={(event) => setTargetID(event.target.value)}
          />
          <TextField
            size="small"
            label="操作者"
            value={actor}
            onChange={(event) => setActor(event.target.value)}
          />
        </Box>
      </Panel>

      <Panel title="审计记录" subtitle={`${entries.length} 条`} disablePadding>
        {notConfigured ? (
          <EmptyState
            icon={<FactCheckOutlined />}
            title="审计日志未配置"
            description="控制面没有启用持久化 audit store。"
          />
        ) : audit.loading && !audit.data ? (
          <LoadingState />
        ) : audit.error && !audit.data ? (
          <Box sx={{ p: 2 }}>
            <ErrorState error={audit.error} onRetry={audit.reload} />
          </Box>
        ) : entries.length === 0 ? (
          <EmptyState
            icon={<FactCheckOutlined />}
            title="没有匹配的审计记录"
            description="执行一次配置或运行操作后，这里会出现记录。"
          />
        ) : (
          <DataTable
            columns={columns}
            rows={entries}
            getRowKey={(entry) => entry.id}
            ariaLabel="审计记录"
            minWidth={1120}
          />
        )}
      </Panel>
    </Box>
  );
}
