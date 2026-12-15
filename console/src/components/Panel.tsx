import type { ReactNode } from "react";
import { Box, Divider, Paper, Stack, Typography } from "@mui/material";
import type { SxProps, Theme } from "@mui/material/styles";

import { colors } from "../theme";

interface PanelProps {
  title: ReactNode;
  subtitle?: ReactNode;
  action?: ReactNode;
  icon?: ReactNode;
  accent?: string;
  children: ReactNode;
  sx?: SxProps<Theme>;
  contentSx?: SxProps<Theme>;
  disablePadding?: boolean;
}

export default function Panel({
  title,
  subtitle,
  action,
  icon,
  accent,
  children,
  sx,
  contentSx,
  disablePadding = false
}: PanelProps) {
  return (
    <Paper
      variant="outlined"
      sx={{
        position: "relative",
        borderColor: colors.line,
        borderRadius: 2,
        backgroundColor: colors.surface,
        overflow: "hidden",
        boxShadow: "0 1px 2px rgba(29, 27, 23, 0.025)",
        ...sx
      }}
    >
      <Stack
        direction={{ xs: "column", sm: "row" }}
        spacing={1}
        sx={{
          px: 2.5,
          py: 1.7,
          alignItems: { xs: "flex-start", sm: "center" },
          justifyContent: "space-between"
        }}
      >
        <Stack direction="row" spacing={1.1} sx={{ alignItems: "center", minWidth: 0 }}>
          {icon ? (
            <Box
              aria-hidden="true"
              sx={{
                width: 28,
                height: 28,
                borderRadius: 1,
                display: "grid",
                placeItems: "center",
                flexShrink: 0,
                backgroundColor: accent ? `${accent}14` : colors.primarySoft,
                color: accent ?? colors.primary,
                "& svg": { fontSize: 16 }
              }}
            >
              {icon}
            </Box>
          ) : null}
          <Box sx={{ minWidth: 0 }}>
            <Typography
              variant="h5"
              component="h2"
              sx={{ color: colors.ink, fontSize: 13.5, fontWeight: 600, lineHeight: 1.35 }}
            >
              {title}
            </Typography>
            {subtitle ? (
              <Typography variant="caption" color="text.secondary" component="div" sx={{ mt: 0.25 }}>
                {subtitle}
              </Typography>
            ) : null}
          </Box>
        </Stack>
        {action ? <Box sx={{ flexShrink: 0 }}>{action}</Box> : null}
      </Stack>
      <Divider />
      {disablePadding ? (
        children
      ) : (
        <Box sx={{ p: 2.5, ...contentSx }}>{children}</Box>
      )}
    </Paper>
  );
}
