import type { ReactNode } from "react";
import { Box, Card, CardContent, Divider, Stack, Typography } from "@mui/material";
import type { SxProps, Theme } from "@mui/material/styles";

interface PanelProps {
  title: ReactNode;
  subtitle?: ReactNode;
  action?: ReactNode;
  children: ReactNode;
  sx?: SxProps<Theme>;
  contentSx?: SxProps<Theme>;
  disablePadding?: boolean;
}

export default function Panel({
  title,
  subtitle,
  action,
  children,
  sx,
  contentSx,
  disablePadding = false
}: PanelProps) {
  return (
    <Card sx={sx}>
      <Stack
        direction={{ xs: "column", sm: "row" }}
        spacing={1}
        sx={{
          px: 2,
          py: 1.75,
          alignItems: { xs: "flex-start", sm: "center" },
          justifyContent: "space-between"
        }}
      >
        <Box sx={{ minWidth: 0 }}>
          <Typography variant="h6" component="h2" sx={{ fontWeight: 500, lineHeight: 1.4 }}>
            {title}
          </Typography>
          {subtitle ? (
            <Typography variant="caption" color="text.secondary" component="div" sx={{ mt: 0.25 }}>
              {subtitle}
            </Typography>
          ) : null}
        </Box>
        {action ? <Box sx={{ flexShrink: 0 }}>{action}</Box> : null}
      </Stack>
      <Divider />
      {disablePadding ? children : <CardContent sx={contentSx}>{children}</CardContent>}
    </Card>
  );
}
