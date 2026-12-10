import { Box, LinearProgress, Stack, Typography } from "@mui/material";

interface CapacityBarProps {
  used: number;
  total: number;
  label?: string;
}

export default function CapacityBar({ used, total, label }: CapacityBarProps) {
  const safeTotal = Math.max(0, total);
  const safeUsed = Math.max(0, used);
  const value = safeTotal > 0 ? Math.min(100, Math.round((safeUsed / safeTotal) * 100)) : 0;
  const tone = value >= 100 ? "error" : value >= 80 ? "warning" : "primary";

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
        color={tone === "primary" ? "primary" : "error"}
        aria-label={label ?? `容量使用 ${value}%`}
        sx={{
          mt: 0.5,
          "& .MuiLinearProgress-bar": {
            backgroundColor: tone === "warning" ? "#ffb300" : undefined
          }
        }}
      />
    </Box>
  );
}
