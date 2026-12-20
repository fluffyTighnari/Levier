import { useState } from "react";
import { Box, Stack, Tab, Tabs, Typography } from "@mui/material";
import { alpha } from "@mui/material/styles";
import iconURL from "../assets/wrench-icon.png";
import { CONSOLE_SCENES } from "../content/consoleShowcase";
import { colors } from "../theme/tokens";
import { AppsPreview } from "./console/AppsPreview";
import { MiniNav } from "./console/MiniNav";
import { PairsPreview } from "./console/PairsPreview";
import { RuntimesPreview } from "./console/RuntimesPreview";
import { RuntimeWorkspacePreview } from "./console/RuntimeWorkspacePreview";

const SCENES = {
  apps: AppsPreview,
  runtimes: RuntimesPreview,
  workspace: RuntimeWorkspacePreview,
  pairs: PairsPreview
};

const NAV_ACTIVE = {
  apps: "Apps",
  runtimes: "Runtimes",
  workspace: "Runtimes",
  pairs: "Pairs"
};

export function ConsolePreview() {
  const [sceneId, setSceneId] = useState("apps");
  const activeScene = CONSOLE_SCENES.find((entry) => entry.id === sceneId) || CONSOLE_SCENES[0];

  return (
    <Box
      role="region"
      aria-label="Static preview of the web console"
      sx={{
        border: `1px solid ${colors.line}`,
        borderRadius: 2,
        overflow: "hidden",
        backgroundColor: colors.paper,
        boxShadow: `0 1px 2px ${alpha(colors.ink, 0.05)}`
      }}
    >
      <Box
        aria-hidden="true"
        sx={{
          display: "flex",
          alignItems: "center",
          gap: 1,
          px: 1.5,
          py: 1,
          borderBottom: `1px solid ${colors.line}`,
          backgroundColor: colors.paper
        }}
      >
        <Stack direction="row" spacing={0.75} sx={{ alignItems: "center", minWidth: 0 }}>
          <Box
            component="img"
            src={iconURL}
            alt=""
            sx={{ width: 22, height: 22, display: "block", objectFit: "contain", flexShrink: 0 }}
          />
          <Typography sx={{ fontFamily: (theme) => theme.fonts.display, fontSize: "1rem", lineHeight: 1, color: colors.ink }}>
            Levier<span style={{ color: colors.accent }}>.</span>
          </Typography>
          <Typography
            sx={{
              display: { xs: "none", sm: "block" },
              fontFamily: (theme) => theme.fonts.mono,
              fontSize: "0.6875rem",
              letterSpacing: "0.12em",
              textTransform: "uppercase",
              color: colors.muted
            }}
          >
            Console
          </Typography>
        </Stack>
        <Box
          sx={{
            display: { xs: "none", md: "flex" },
            alignItems: "center",
            gap: 0.5,
            ml: "auto",
            px: 0.8,
            py: 0.35,
            border: `1px solid ${colors.line}`,
            borderRadius: "4px",
            color: colors.muted,
            fontFamily: (theme) => theme.fonts.mono,
            fontSize: "0.6875rem",
            whiteSpace: "nowrap"
          }}
        >
          Search or jump <span style={{ color: colors.disabled }}>⌘K</span>
        </Box>
        <Stack
          direction="row"
          spacing={0.5}
          sx={{
            alignItems: "center",
            ml: { xs: "auto", md: 0.75 },
            px: 0.8,
            py: 0.35,
            borderRadius: 999,
            backgroundColor: alpha(colors.success, 0.08),
            color: colors.success,
            flexShrink: 0
          }}
        >
          <Box sx={{ width: 6, height: 6, borderRadius: "50%", backgroundColor: "currentColor" }} />
          <Typography sx={{ fontFamily: (theme) => theme.fonts.mono, fontSize: "0.6875rem", whiteSpace: "nowrap" }}>
            Control plane online
          </Typography>
        </Stack>
      </Box>

      <Box sx={{ display: "grid", gridTemplateColumns: { xs: "1fr", md: "132px minmax(0, 1fr)" } }}>
        <MiniNav active={NAV_ACTIVE[activeScene.id] || "Apps"} />
        <Box sx={{ minWidth: 0, backgroundColor: colors.canvas }}>
          <Box
            sx={{
              display: "flex",
              alignItems: "center",
              gap: 1.25,
              px: 1.25,
              borderBottom: `1px solid ${colors.line}`,
              backgroundColor: alpha(colors.canvas, 0.92)
            }}
          >
            <Typography
              component="span"
              sx={{
                display: { xs: "none", sm: "block" },
                fontFamily: (theme) => theme.fonts.mono,
                fontSize: "0.6875rem",
                letterSpacing: "0.08em",
                textTransform: "uppercase",
                color: colors.ink,
                whiteSpace: "nowrap"
              }}
            >
              Orchestration
            </Typography>
            <Box sx={{ display: { xs: "none", sm: "block" }, width: "1px", height: 16, backgroundColor: colors.line, flexShrink: 0 }} />
            <Tabs
              value={activeScene.id}
              onChange={(_event, next) => setSceneId(next)}
              aria-label="Console page preview"
              variant="scrollable"
              scrollButtons={false}
              sx={{
                minHeight: 0,
                minWidth: 0,
                "& .MuiTabs-indicator": { backgroundColor: colors.accent, height: 2 },
                "& .MuiTab-root": {
                  minHeight: 0,
                  minWidth: 0,
                  px: { xs: 0.5, sm: 0.75 },
                  py: 0.85,
                  fontFamily: (theme) => theme.fonts.body,
                  fontSize: "0.6875rem",
                  fontWeight: 500,
                  lineHeight: 1.2,
                  textTransform: "none",
                  color: colors.muted
                },
                "& .Mui-selected": { color: colors.accent, fontWeight: 600 }
              }}
            >
              {CONSOLE_SCENES.map((item) => (
                <Tab
                  key={item.id}
                  value={item.id}
                  label={item.label}
                  id={`console-preview-tab-${item.id}`}
                  aria-controls={`console-preview-panel-${item.id}`}
                />
              ))}
            </Tabs>
          </Box>

          {CONSOLE_SCENES.map((scene) => {
            const Scene = SCENES[scene.id] || AppsPreview;
            const active = scene.id === activeScene.id;
            return (
              <Box
                key={scene.id}
                role="tabpanel"
                id={`console-preview-panel-${scene.id}`}
                aria-labelledby={`console-preview-tab-${scene.id}`}
                hidden={!active}
                tabIndex={0}
                sx={{
                  outline: "none",
                  "&:focus-visible": { boxShadow: `inset 0 0 0 2px ${colors.accent}` }
                }}
              >
                <Box aria-hidden="true" sx={{ p: { xs: 1.1, sm: 1.4 } }}>
                  <Scene />
                </Box>
                <Stack
                  direction={{ xs: "column", sm: "row" }}
                  spacing={0.75}
                  sx={{
                    px: { xs: 1.1, sm: 1.4 },
                    py: 0.9,
                    borderTop: `1px solid ${colors.line}`,
                    backgroundColor: colors.paper,
                    alignItems: { sm: "center" },
                    justifyContent: "space-between"
                  }}
                >
                  <Typography sx={{ fontSize: "0.6875rem", lineHeight: 1.5, color: colors.muted }}>
                    {scene.summary}
                  </Typography>
                  <Typography
                    component="a"
                    href={scene.docsHref}
                    sx={{
                      fontFamily: (theme) => theme.fonts.mono,
                      fontSize: "0.6875rem",
                      color: colors.accent,
                      textDecoration: "none",
                      whiteSpace: "nowrap",
                      "&:hover": { textDecoration: "underline" }
                    }}
                  >
                    Read the guide →
                  </Typography>
                </Stack>
              </Box>
            );
          })}
        </Box>
      </Box>
    </Box>
  );
}
