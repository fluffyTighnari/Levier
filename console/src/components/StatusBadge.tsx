import { Box } from "@mui/material";

import { colors } from "../theme";

export interface StatusTone {
  label: string;
  color: string;
  background: string;
  pulse?: boolean;
}

const STATUS_TONES: Record<string, StatusTone> = {
  queued: { label: "排队中", color: "#5f5a66", background: "rgba(95, 90, 102, 0.08)" },
  assigned: { label: "已分配", color: "#0277bd", background: "rgba(3, 169, 244, 0.10)" },
  running: {
    label: "运行中",
    color: colors.primary,
    background: "rgba(124, 77, 255, 0.10)",
    pulse: true
  },
  waiting: { label: "等待中", color: "#8a6100", background: "rgba(255, 222, 3, 0.20)" },
  completed: { label: "已完成", color: "#1b7f3a", background: "rgba(0, 200, 83, 0.12)" },
  failed: { label: "失败", color: "#c51162", background: "rgba(255, 2, 102, 0.10)" },
  cancelled: { label: "已取消", color: "#5f5a66", background: "rgba(95, 90, 102, 0.08)" },
  timeout: { label: "超时", color: colors.rust, background: "rgba(193, 39, 0, 0.10)" },
  active: { label: "活跃", color: "#1b7f3a", background: "rgba(0, 200, 83, 0.12)" },
  disabled: { label: "已禁用", color: "#8a6100", background: "rgba(255, 222, 3, 0.20)" },
  online: { label: "在线", color: "#1b7f3a", background: "rgba(0, 200, 83, 0.12)" },
  offline: { label: "离线", color: "#5f5a66", background: "rgba(95, 90, 102, 0.08)" },
  draining: { label: "排水中", color: "#8a6100", background: "rgba(255, 222, 3, 0.20)" },
  healthy: { label: "健康", color: "#1b7f3a", background: "rgba(0, 200, 83, 0.12)" },
  unhealthy: { label: "异常", color: "#c51162", background: "rgba(255, 2, 102, 0.10)" },
  pending: { label: "等待中", color: "#8a6100", background: "rgba(255, 222, 3, 0.20)" },
  in_flight: {
    label: "执行中",
    color: colors.primary,
    background: "rgba(124, 77, 255, 0.10)",
    pulse: true
  },
  leased: { label: "已租用", color: "#0277bd", background: "rgba(3, 169, 244, 0.10)" },
  done: { label: "完成", color: "#1b7f3a", background: "rgba(0, 200, 83, 0.12)" },
  dead: { label: "死信", color: "#c51162", background: "rgba(255, 2, 102, 0.10)" }
};

export function statusTone(status?: string): StatusTone {
  if (!status) {
    return { label: "未知", color: "#5f5a66", background: "rgba(95, 90, 102, 0.08)" };
  }
  return (
    STATUS_TONES[status] ?? {
      label: status,
      color: "#5f5a66",
      background: "rgba(95, 90, 102, 0.08)"
    }
  );
}

interface StatusBadgeProps {
  status?: string;
  label?: string;
  size?: "small" | "medium";
}

export default function StatusBadge({ status, label, size = "medium" }: StatusBadgeProps) {
  const tone = statusTone(status);
  const text = label ?? tone.label;
  const height = size === "small" ? 22 : 26;
  return (
    <Box
      component="span"
      role="status"
      aria-label={`状态：${text}`}
      sx={{
        display: "inline-flex",
        alignItems: "center",
        gap: 0.75,
        height,
        px: 1.25,
        borderRadius: 999,
        backgroundColor: tone.background,
        color: tone.color,
        fontSize: 12,
        fontWeight: 500,
        lineHeight: 1,
        whiteSpace: "nowrap"
      }}
    >
      <Box
        component="span"
        aria-hidden="true"
        className={tone.pulse ? "status-dot-live" : undefined}
        sx={{
          width: 6,
          height: 6,
          borderRadius: "50%",
          backgroundColor: "currentColor",
          flexShrink: 0
        }}
      />
      {text}
    </Box>
  );
}
