import { Box, LinearProgress, Stack, Typography } from "@mui/material";

import { colors } from "../theme";
import { t } from "../i18n";


interface CapacityBarProps {
  used: number;
  total: number;
  label?: string;
}

export default function CapacityBar({ used, total, label }: CapacityBarProps) {
  const safeTotal = Math.max(0, total);
  const safeUsed = Math.max(0, used);
  const value = safeTotal > 0 ? Math.min(100, Math.round((safeUsed / safeTotal) * 100)) : 0;
  const tone = value >= 100 ? colors.error : value >= 80 ? colors.warning : colors.primary;

  return (
    <Box sx={{ minWidth: 148 }}>
      <Stack direction="row" spacing={1} sx={{ alignItems: "baseline", justifyContent: "space-between" }}>
        <Typography variant="caption" color="text.secondary">
          {label ?? `${safeUsed} / ${safeTotal}`}
        </Typography>
        <Typography variant="caption" color="text.secondary" className="mono">
          {safeTotal > 0 ? `${value}%` : "—"}
        </Typography>
      </Stack>
      <LinearProgress
        variant="determinate"
        value={value}
        aria-label={label ?? t("容量使用 {0}%", [value])}
        sx={{
          mt: 0.5,
          backgroundColor: colors.surfaceSunken,
          "& .MuiLinearProgress-bar": { backgroundColor: tone }
        }}
      />
    </Box>
  );
}
