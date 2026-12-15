import type { ReactNode } from "react";
import { Box, Card, CardContent, Skeleton, Stack, Typography } from "@mui/material";

import { colors } from "../theme";

export type KpiTone = "primary" | "success" | "error" | "warning" | "info" | "neutral" | "navy";

const TONE_COLORS: Record<KpiTone, { color: string; background: string }> = {
  primary: { color: colors.primary, background: colors.primarySoft },
  navy: { color: colors.navy, background: colors.navySoft },
  success: { color: colors.success, background: colors.successSoft },
  error: { color: colors.error, background: colors.errorSoft },
  warning: { color: colors.warning, background: colors.warningSoft },
  info: { color: colors.info, background: colors.infoSoft },
  neutral: { color: colors.inkMuted, background: colors.surfaceSunken }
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
    <Card
      sx={{
        height: "100%",
        backgroundColor: colors.surface,
        "&:hover": { borderColor: colors.lineStrong }
      }}
    >
      <CardContent sx={{ p: 2 }}>
        <Stack direction="row" spacing={1.5} sx={{ alignItems: "flex-start", justifyContent: "space-between" }}>
          <Box sx={{ minWidth: 0 }}>
            <Typography
              variant="overline"
              color="text.secondary"
              component="div"
              sx={{ lineHeight: 1.4, fontSize: 9, letterSpacing: "0.1em" }}
            >
              {label}
            </Typography>
            <Typography
              component="div"
              sx={{
                fontFamily: (theme) => theme.fonts.display,
                fontSize: 29,
                fontWeight: 500,
                lineHeight: 1.08,
                mt: 0.45,
                color: colors.ink,
                wordBreak: "break-word"
              }}
            >
              {loading ? <Skeleton width={72} /> : value}
            </Typography>
            {helper ? (
              <Typography variant="caption" color="text.secondary" component="div" sx={{ mt: 0.6 }}>
                {loading ? <Skeleton width={120} /> : helper}
              </Typography>
            ) : null}
          </Box>
          {icon ? (
            <Box
              aria-hidden="true"
              sx={{
                width: 32,
                height: 32,
                borderRadius: 1.1,
                display: "grid",
                placeItems: "center",
                flexShrink: 0,
                backgroundColor: palette.background,
                color: palette.color,
                "& svg": { fontSize: 18 }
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
