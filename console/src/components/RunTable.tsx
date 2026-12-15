import { Tooltip, Typography } from "@mui/material";
import { useNavigate } from "react-router-dom";

import type { AdminRunView } from "../api/types";
import { formatDuration, formatTimestamp, shortId } from "../lib/format";
import CopyButton from "./CopyButton";
import DataTable, { type Column } from "./DataTable";
import StatusBadge from "./StatusBadge";
import { t } from "../i18n";


interface RunTableProps {
  runs: AdminRunView[];
  compact?: boolean;
}

const terminalStatuses = new Set(["completed", "failed", "cancelled", "timeout"]);

export default function RunTable({ runs, compact = false }: RunTableProps) {
  const navigate = useNavigate();

  const columns: Array<Column<AdminRunView>> = [
    {
      id: "status",
      label: t("状态"),
      width: 120,
      render: (run) => <StatusBadge status={run.status} size="small" />
    },
    {
      id: "run_id",
      label: "Run ID",
      width: 200,
      render: (run) => (
        <Typography
          component="span"
          variant="body2"
          className="mono"
          sx={{ display: "inline-flex", alignItems: "center", gap: 0.5 }}
        >
          <Tooltip title={run.run_id}>
            <span>{shortId(run.run_id, 14)}</span>
          </Tooltip>
          <CopyButton value={run.run_id} label={t("复制 Run ID")} />
        </Typography>
      )
    },
    ...(compact
      ? []
      : [
          {
            id: "app",
            label: "App",
            width: 150,
            hideOnSmall: true,
            render: (run: AdminRunView) => (
              <Typography variant="body2" className="mono" color="text.secondary">
                {shortId(run.app_id, 14)}
              </Typography>
            )
          }
        ]),
    {
      id: "runtime",
      label: "Runtime",
      width: 140,
      render: (run) => run.runtime_name || run.runtime || "—"
    },
    ...(compact
      ? []
      : [
          {
            id: "attempt",
            label: "Attempt",
            width: 90,
            align: "right" as const,
            hideOnSmall: true,
            render: (run: AdminRunView) => run.attempt
          }
        ]),
    {
      id: "created",
      label: t("创建时间"),
      width: 190,
      hideOnSmall: !compact,
      render: (run) => (
        <Tooltip title={run.created_at}>
          <span className="mono" style={{ whiteSpace: "nowrap" }}>
            {formatTimestamp(run.created_at)}
          </span>
        </Tooltip>
      )
    },
    {
      id: "duration",
      label: t("耗时"),
      width: 140,
      render: (run) =>
        formatDuration(run.created_at, terminalStatuses.has(run.status) ? run.updated_at : undefined)
    }
  ];

  return (
    <DataTable
      columns={columns}
      rows={runs}
      getRowKey={(run) => run.run_id}
      onRowClick={(run) => navigate(`/runs/${encodeURIComponent(run.run_id)}`)}
      ariaLabel={t("Run 列表")}
      minWidth={compact ? 620 : undefined}
    />
  );
}
