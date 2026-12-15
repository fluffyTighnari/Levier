import { Fragment } from "react";
import { ArrowForwardOutlined, LinkOffOutlined } from "@mui/icons-material";
import { Avatar, Box, Chip, Stack, Typography } from "@mui/material";

import type { AdminAppBindingView, AppView } from "../api/types";
import { shortId } from "../lib/format";
import { colors } from "../theme";
import { t } from "../i18n";


interface BindingGraphProps {
  apps: AppView[];
  bindings: AdminAppBindingView[];
}

export default function BindingGraph({ apps, bindings }: BindingGraphProps) {
  const byApp = new Map(bindings.map((binding) => [binding.app_id, binding]));
  return (
    <Box
      sx={{
        display: "grid",
        gridTemplateColumns: { xs: "minmax(0, 1fr)", sm: "minmax(0, 1fr) 96px minmax(0, 1fr)" },
        columnGap: 1,
        rowGap: 1.25,
        alignItems: "center"
      }}
    >
      {apps.map((app) => {
        const binding = byApp.get(app.app_id);
        const runtime = binding?.runtime_name;
        return (
          <Fragment key={app.app_id}>
            <Box
              sx={{
                display: "flex",
                alignItems: "center",
                gap: 1.25,
                minWidth: 0,
                px: 1.25,
                py: 1,
                border: 1,
                borderColor: "divider",
                borderRadius: 1,
                backgroundColor: "background.paper"
              }}
            >
              <Avatar
                sx={{
                  width: 28,
                  height: 28,
                  fontSize: 12,
                  fontWeight: 500,
                  backgroundColor: colors.primarySoft,
                  color: colors.primary
                }}
              >
                {app.name.slice(0, 1).toUpperCase()}
              </Avatar>
              <Box sx={{ minWidth: 0 }}>
                <Typography variant="body2" sx={{ fontWeight: 500 }} noWrap>
                  {app.name}
                </Typography>
                <Typography variant="caption" color="text.secondary" className="mono" component="div" noWrap>
                  {shortId(app.app_id, 16)}
                </Typography>
              </Box>
            </Box>

            <Box sx={{ display: "flex", alignItems: "center", gap: 0.5, minWidth: 0 }}>
              <Box
                sx={{
                  flexGrow: 1,
                  borderTop: runtime ? "2px solid" : "2px dashed",
                  borderColor: runtime ? "primary.main" : "divider"
                }}
              />
              {runtime ? (
                <ArrowForwardOutlined color="primary" fontSize="small" />
              ) : (
                <LinkOffOutlined color="disabled" fontSize="small" />
              )}
            </Box>

            <Box sx={{ display: "flex", alignItems: "center", minWidth: 0, pl: { xs: 1.25, sm: 0 } }}>
              {runtime ? (
                <Chip
                  size="small"
                  label={`Runtime · ${runtime}`}
                  sx={{
                    backgroundColor: colors.primarySoft,
                    color: colors.primary,
                    fontFamily: "Roboto Mono, ui-monospace, monospace",
                    fontSize: 11
                  }}
                />
              ) : (
                <Stack direction="row" spacing={0.75} sx={{ alignItems: "center" }}>
                  <Typography variant="caption" color="text.secondary">
                    {t("未绑定")}</Typography>
                  <Typography variant="caption" color="text.disabled">
                    {t("使用调用方显式 runtime_name")}</Typography>
                </Stack>
              )}
            </Box>
          </Fragment>
        );
      })}
    </Box>
  );
}
