import type { ReactNode } from "react";
import { Box, Card, CardContent, Skeleton, Stack, Typography } from "@mui/material";

import { colors } from "../theme";

export type KpiTone = "primary" | "success" | "error" | "warning" | "info" | "neutral";

const TONE_COLORS: Record<KpiTone, { color: string; background: string }> = {
  primary: { color: colors.primary, background: "rgba(124, 77, 255, 0.10)" },
  success: { color: "#1b7f3a", background: "rgba(0, 200, 83, 0.12)" },
  error: { color: "#c51162", background: "rgba(255, 2, 102, 0.10)" },
  warning: { color: "#8a6100", background: "rgba(255, 222, 3, 0.20)" },
  info: { color: "#0277bd", background: "rgba(3, 169, 244, 0.10)" },
  neutral: { color: "#5f5a66", background: "rgba(95, 90, 102, 0.08)" }
};

interface KpiCardProps {
  label: string;
  value: ReactNode;
  helper?: ReactNode;
  icon?: ReactNode;
  tone?: KpiTone;
  loading?: boolean;
}

export default function KpiCard({ label, value, helper, icon, tone = "primary", loading }: KpiCardProps) {
  const palette = TONE_COLORS[tone];
  return (
    <Card sx={{ height: "100%" }}>
      <CardContent>
        <Stack direction="row" spacing={2} sx={{ alignItems: "flex-start", justifyContent: "space-between" }}>
          <Box sx={{ minWidth: 0 }}>
            <Typography variant="overline" color="text.secondary" component="div" sx={{ lineHeight: 1.4 }}>
              {label}
            </Typography>
            <Typography
              component="div"
              sx={{ fontSize: 34, fontWeight: 400, lineHeight: 1.2, mt: 0.75, wordBreak: "break-word" }}
            >
              {loading ? <Skeleton width={80} /> : value}
            </Typography>
            {helper ? (
              <Typography variant="caption" color="text.secondary" component="div" sx={{ mt: 0.75 }}>
                {loading ? <Skeleton width={140} /> : helper}
              </Typography>
            ) : null}
          </Box>
          {icon ? (
            <Box
              aria-hidden="true"
              sx={{
                width: 44,
                height: 44,
                borderRadius: 1,
                display: "grid",
                placeItems: "center",
                flexShrink: 0,
                backgroundColor: palette.background,
                color: palette.color,
                "& svg": { fontSize: 24 }
              }}
            >
              {icon}
            </Box>
          ) : null}
        </Stack>
      </CardContent>
    </Card>
  );
}
