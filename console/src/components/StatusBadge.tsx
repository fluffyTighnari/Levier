import { Box } from "@mui/material";

import { colors } from "../theme";
import { t } from "../i18n";


export interface StatusTone {
  label: string;
  color: string;
  background: string;
  pulse?: boolean;
}

const neutral = { color: colors.inkMuted, background: colors.surfaceSunken };
const navy = { color: colors.navy, background: colors.navySoft };
const success = { color: colors.success, background: colors.successSoft };
const warning = { color: colors.warning, background: colors.warningSoft };
const danger = { color: colors.error, background: colors.errorSoft };
const rust = { color: colors.rust, background: colors.rustSoft };

const STATUS_TONES: Record<string, StatusTone> = {
  queued: { label: "排队中", ...neutral },
  assigned: { label: "已分配", ...navy },
  running: { label: "运行中", ...navy, pulse: true },
  waiting: { label: "等待中", ...warning },
  completed: { label: "已完成", ...success },
  failed: { label: "失败", ...danger },
  cancelled: { label: "已取消", ...neutral },
  timeout: { label: "超时", ...rust },
  active: { label: "活跃", ...success },
  disabled: { label: "已禁用", ...neutral },
  online: { label: "在线", ...success },
  offline: { label: "离线", ...neutral },
  draining: { label: "排水中", ...warning },
  healthy: { label: "健康", ...success },
  unhealthy: { label: "异常", ...danger },
  pending: { label: "等待中", ...warning },
  in_flight: { label: "执行中", ...navy, pulse: true },
  leased: { label: "已租用", ...navy },
  done: { label: "完成", ...success },
  dead: { label: "死信", ...danger }
};

export function statusTone(status?: string): StatusTone {
  if (!status) {
    return { label: t("未知"), ...neutral };
  }
  const tone = STATUS_TONES[status];
  return tone ? { ...tone, label: t(tone.label) } : { label: status, ...neutral };
}

interface StatusBadgeProps {
  status?: string;
  label?: string;
  size?: "small" | "medium";
}

export default function StatusBadge({ status, label, size = "medium" }: StatusBadgeProps) {
  const tone = statusTone(status);
  const text = label ?? tone.label;
  const height = size === "small" ? 21 : 25;
  return (
    <Box
      component="span"
      role="status"
      aria-label={t("状态：{0}", [text])}
      sx={{
        display: "inline-flex",
        alignItems: "center",
        gap: 0.75,
        height,
        px: 1,
        borderRadius: 999,
        backgroundColor: tone.background,
        color: tone.color,
        fontSize: size === "small" ? 10.5 : 11,
        fontWeight: 600,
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
