import type { ReactNode } from "react";
import { Box, Stack, Typography } from "@mui/material";
import { useLocation } from "react-router-dom";

import { moduleAccent, moduleForPath } from "../navigation";
import { colors } from "../theme";

interface PageHeaderProps {
  title: string;
  description?: ReactNode;
  actions?: ReactNode;
  eyebrow?: string;
  meta?: ReactNode;
}

export default function PageHeader({ title, description, actions, eyebrow, meta }: PageHeaderProps) {
  const location = useLocation();
  const module = moduleForPath(location.pathname);
  const accent = module ? moduleAccent(module) : null;
  const contextLabel = eyebrow ?? module?.label ?? "Workspace";

  return (
    <Box sx={{ mb: 2.75, pb: 2.25, borderBottom: `1px solid ${colors.line}` }}>
      <Stack
        direction={{ xs: "column", md: "row" }}
        spacing={2}
        sx={{
          alignItems: { xs: "flex-start", md: "flex-end" },
          justifyContent: "space-between"
        }}
      >
        <Box sx={{ minWidth: 0 }}>
          <Stack direction="row" spacing={0.9} sx={{ alignItems: "center", mb: 0.65 }}>
            {accent ? (
              <Box
                aria-hidden="true"
                sx={{ width: 6, height: 6, borderRadius: "50%", backgroundColor: accent.color }}
              />
            ) : null}
            <Typography
              variant="overline"
              component="div"
              sx={{
                color: accent?.color ?? colors.primary,
                fontSize: 9.5,
                letterSpacing: "0.12em"
              }}
            >
              {contextLabel}
            </Typography>
          </Stack>
          <Typography
            variant="h2"
            component="h1"
            sx={{ color: colors.ink, fontSize: { xs: 30, md: 35 }, lineHeight: 1.05 }}
          >
            {title}
          </Typography>
          {description ? (
            <Typography
              variant="body2"
              color="text.secondary"
              component="div"
              sx={{ mt: 0.85, maxWidth: 820, fontSize: 12.5, lineHeight: 1.7 }}
            >
              {description}
            </Typography>
          ) : null}
          {meta ? <Box sx={{ mt: 1.1 }}>{meta}</Box> : null}
        </Box>
        {actions ? (
          <Stack
            direction="row"
            spacing={1}
            useFlexGap
            sx={{ alignItems: "center", flexShrink: 0, flexWrap: "wrap" }}
          >
            {actions}
          </Stack>
        ) : null}
      </Stack>
    </Box>
  );
}
