import { TimelineOutlined } from "@mui/icons-material";
import { Box, Chip, Stack, Typography } from "@mui/material";

import type { AdminToolInvocationView, RunEventView } from "../api/types";
import { formatDuration, formatTime, shortId } from "../lib/format";
import { colors } from "../theme";
import { EmptyState } from "./AsyncState";
import CopyButton from "./CopyButton";
import JsonDisclosure from "./JsonDisclosure";
import StatusBadge from "./StatusBadge";
import { t } from "../i18n";


type TimelineEntry =
  | { kind: "event"; key: string; at: number; event: RunEventView }
  | { kind: "tool"; key: string; at: number; tool: AdminToolInvocationView };

function eventDotColor(type: string): string {
  switch (type) {
    case "ERROR":
      return colors.error;
    case "RUN_STATUS":
      return colors.primary;
    case "TOOL_CALL_BEGIN":
    case "TOOL_CALL_END":
      return colors.info;
    case "MESSAGE_COMPLETED":
      return colors.success;
    default:
      return colors.inkMuted;
  }
}

function toolDotColor(status: string): string {
  switch (status) {
    case "completed":
      return colors.success;
    case "failed":
      return colors.error;
    case "in_flight":
      return colors.primary;
    default:
      return colors.inkMuted;
  }
}

interface TimelineViewProps {
  events: RunEventView[];
  tools: AdminToolInvocationView[];
}

export default function TimelineView({ events, tools }: TimelineViewProps) {
  const entries: TimelineEntry[] = [
    ...events.map((event) => ({
      kind: "event" as const,
      key: `event-${event.attempt}-${event.seq}`,
      at: event.ts_ms,
      event
    })),
    ...tools.map((tool) => ({
      kind: "tool" as const,
      key: `tool-${tool.invocation_id}`,
      at: new Date(tool.completed_at ?? tool.created_at).getTime(),
      tool
    }))
  ].sort((left, right) => left.at - right.at || left.key.localeCompare(right.key));

  if (entries.length === 0) {
    return (
      <EmptyState
        icon={<TimelineOutlined />}
        title={t("还没有可展示的事件")}
        description={t("Run 开始执行后，事件和工具调用会出现在这里。")}
      />
    );
  }

  return (
    <Box sx={{ position: "relative", px: 2, py: 2 }}>
      <Box
        aria-hidden="true"
        sx={{
          position: "absolute",
          left: 27,
          top: 20,
          bottom: 20,
          width: 2,
          backgroundColor: "divider"
        }}
      />
      <Stack spacing={0}>
        {entries.map((entry) => (
          <Box key={entry.key} sx={{ position: "relative", pl: 4, pb: 2.5 }}>
            <Box
              aria-hidden="true"
              sx={{
                position: "absolute",
                left: 9,
                top: 6,
                width: 10,
                height: 10,
                borderRadius: "50%",
                backgroundColor: entry.kind === "event" ? eventDotColor(entry.event.event_type) : toolDotColor(entry.tool.status),
                outline: "3px solid #ffffff",
                zIndex: 1
              }}
            />
            <Stack direction={{ xs: "column", sm: "row" }} spacing={1.5} sx={{ alignItems: "flex-start" }}>
              <Typography variant="caption" className="mono" color="text.secondary" sx={{ width: 72, flexShrink: 0, pt: 0.25 }}>
                {formatTime(entry.at)}
              </Typography>
              <Box sx={{ flexGrow: 1, minWidth: 0 }}>
                {entry.kind === "event" ? (
                  <EventCard event={entry.event} />
                ) : (
                  <ToolCard tool={entry.tool} />
                )}
              </Box>
            </Stack>
          </Box>
        ))}
      </Stack>
    </Box>
  );
}

function EventCard({ event }: { event: RunEventView }) {
  return (
    <Box>
      <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: "center", flexWrap: "wrap" }}>
        <Chip
          size="small"
          label={event.event_type}
          sx={{ fontFamily: "Roboto Mono, ui-monospace, monospace", fontSize: 11, height: 22 }}
        />
        {event.name ? (
          <Typography variant="caption" className="mono" color="text.secondary">
            {event.name}
          </Typography>
        ) : null}
        <Typography variant="caption" color="text.secondary" className="mono">
          attempt {event.attempt} · seq {event.seq} · {event.source}
        </Typography>
      </Stack>
      <JsonDisclosure value={event.data} label={t("查看 payload")} />
    </Box>
  );
}

function ToolCard({ tool }: { tool: AdminToolInvocationView }) {
  return (
    <Box
      sx={{
        border: 1,
        borderColor: "divider",
        borderRadius: 1,
        p: 1.5,
        backgroundColor: "rgba(124, 77, 255, 0.025)"
      }}
    >
      <Stack direction="row" spacing={1} useFlexGap sx={{ alignItems: "center", flexWrap: "wrap" }}>
        <Typography variant="body2" sx={{ fontWeight: 500 }}>
          Tool · {tool.tool_name}
        </Typography>
        <StatusBadge status={tool.status} size="small" />
        <Typography variant="caption" color="text.secondary" className="mono">
          {shortId(tool.invocation_id, 12)}
        </Typography>
        <CopyButton value={tool.invocation_id} label={t("复制 invocation_id")} />
        <Typography variant="caption" color="text.secondary">
          {formatDuration(tool.created_at, tool.completed_at)}
        </Typography>
      </Stack>
      <JsonDisclosure value={tool.result} label={t("查看结果")} />
      <JsonDisclosure value={tool.error} label={t("查看错误")} />
    </Box>
  );
}
