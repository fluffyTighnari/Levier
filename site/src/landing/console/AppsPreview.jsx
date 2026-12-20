import { Box, Stack, Typography } from "@mui/material";
import { colors } from "../../theme/tokens";
import { APPS, SELECTED_APP } from "./fixtures";
import { MiniCard, MonoLabel, Pill, StatusDot, TinyButton } from "./previewUtils";

function Fact({ label, children }) {
  return (
    <Box sx={{ minWidth: 0 }}>
      <MonoLabel sx={{ display: "block", fontSize: "0.6875rem" }}>{label}</MonoLabel>
      <Typography
        component="div"
        noWrap
        sx={{ mt: 0.2, fontFamily: (theme) => theme.fonts.mono, fontSize: "0.6875rem", color: colors.ink, lineHeight: 1.4 }}
      >
        {children}
      </Typography>
    </Box>
  );
}

function AppRow({ app }) {
  const selected = app.id === SELECTED_APP.id;
  return (
    <Box
      sx={{
        px: 0.75,
        py: 0.65,
        borderBottom: `1px solid ${colors.lineSoft}`,
        borderLeft: `2px solid ${selected ? colors.accent : "transparent"}`,
        backgroundColor: selected ? colors.accentSoft : "transparent"
      }}
    >
      <Stack direction="row" spacing={0.55} sx={{ alignItems: "center", minWidth: 0 }}>
        <StatusDot tone={app.status === "online" ? "success" : "neutral"} />
        <Typography
          noWrap
          sx={{
            fontFamily: (theme) => theme.fonts.body,
            fontSize: "0.6875rem",
            fontWeight: selected ? 600 : 400,
            color: colors.ink,
            minWidth: 0
          }}
        >
          {app.name}
        </Typography>
      </Stack>
      <Typography
        noWrap
        sx={{ pl: 1.1, mt: 0.15, fontFamily: (theme) => theme.fonts.mono, fontSize: "0.6875rem", color: colors.muted }}
      >
        {app.status} · default {app.defaultRuntime}
      </Typography>
    </Box>
  );
}

export function AppsPreview() {
  const app = SELECTED_APP;
  return (
    <Box
      sx={{
        display: "grid",
        gridTemplateColumns: { xs: "1fr", md: "132px minmax(0, 1fr)" },
        gap: 1,
        alignItems: "start"
      }}
    >
      <Box sx={{ border: `1px solid ${colors.line}`, borderRadius: "7px", overflow: "hidden", backgroundColor: colors.paper }}>
        <Box sx={{ px: 0.75, py: 0.65, borderBottom: `1px solid ${colors.line}`, backgroundColor: colors.sunken }}>
          <Stack direction="row" spacing={0.5} sx={{ alignItems: "center", justifyContent: "space-between" }}>
            <MonoLabel>App registry</MonoLabel>
            <Typography component="span" sx={{ fontFamily: (theme) => theme.fonts.mono, fontSize: "0.6875rem", color: colors.muted }}>
              {APPS.length} / {APPS.length}
            </Typography>
          </Stack>
          <Box
            sx={{
              mt: 0.5,
              px: 0.55,
              py: 0.35,
              border: `1px solid ${colors.line}`,
              borderRadius: "4px",
              backgroundColor: colors.paper,
              fontSize: "0.6875rem",
              color: colors.muted,
              fontFamily: (theme) => theme.fonts.body
            }}
          >
            Search name, ID or tenant
          </Box>
        </Box>
        {APPS.map((entry) => (
          <AppRow key={entry.id} app={entry} />
        ))}
      </Box>

      <Stack spacing={0.75} sx={{ minWidth: 0 }}>
        <Stack direction="row" spacing={0.75} sx={{ alignItems: "center", justifyContent: "space-between", flexWrap: "wrap" }}>
          <Box sx={{ minWidth: 0 }}>
            <Stack direction="row" spacing={0.55} sx={{ alignItems: "center", flexWrap: "wrap" }}>
              <Typography
                component="span"
                sx={{ fontFamily: (theme) => theme.fonts.body, fontSize: "0.9375rem", fontWeight: 600, color: colors.ink, lineHeight: 1.15 }}
              >
                {app.name}
              </Typography>
              <Pill tone="success">
                <StatusDot tone="success" />
                connected
              </Pill>
            </Stack>
            <Typography sx={{ mt: 0.25, fontFamily: (theme) => theme.fonts.mono, fontSize: "0.6875rem", color: colors.muted }}>
              {app.id} · tenant default
            </Typography>
          </Box>
          <Stack direction="row" spacing={0.5}>
            <TinyButton>Check connection</TinyButton>
            <TinyButton>Rotate key</TinyButton>
          </Stack>
        </Stack>

        <Box
          sx={{
            display: "grid",
            gridTemplateColumns: "repeat(auto-fit, minmax(140px, 1fr))",
            gap: 0.75,
            p: 0.8,
            border: `1px solid ${colors.line}`,
            borderRadius: "7px",
            backgroundColor: colors.paper
          }}
        >
          <Fact label="WebSocket">online {app.connections}</Fact>
          <Fact label="Connection source">{app.source}</Fact>
          <Fact label="Tenant">default</Fact>
          <Fact label="Default runtime">{app.defaultRuntime}</Fact>
        </Box>

        <Box sx={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(210px, 1fr))", gap: 0.75 }}>
          <MiniCard accent={colors.accent}>
            <Stack direction="row" spacing={0.45} sx={{ alignItems: "center", justifyContent: "space-between" }}>
              <MonoLabel color={colors.accent}>Default runtime</MonoLabel>
              <Pill tone="accent">fallback</Pill>
            </Stack>
            <Typography
              sx={{
                mt: 0.4,
                fontFamily: (theme) => theme.fonts.mono,
                fontSize: "0.8125rem",
                color: colors.ink,
                lineHeight: 1.15
              }}
            >
              {app.defaultRuntime}
            </Typography>
            <Typography sx={{ mt: 0.3, fontSize: "0.6875rem", color: colors.muted, lineHeight: 1.45 }}>
              Used when a Run omits runtime_name; candidate routes live in Pairs.
            </Typography>
          </MiniCard>

          <MiniCard accent={colors.accent}>
            <Stack direction="row" spacing={0.45} sx={{ alignItems: "center", justifyContent: "space-between" }}>
              <MonoLabel color={colors.accent}>Credentials</MonoLabel>
              <Pill>write-only</Pill>
            </Stack>
            <Typography
              noWrap
              sx={{
                mt: 0.4,
                fontFamily: (theme) => theme.fonts.mono,
                fontSize: "0.6875rem",
                color: colors.ink,
                lineHeight: 1.4
              }}
            >
              .levier/credentials.json
            </Typography>
            <Typography sx={{ mt: 0.3, fontSize: "0.6875rem", color: colors.muted, lineHeight: 1.45 }}>
              API key is shown once; the control plane stores only a hash.
            </Typography>
          </MiniCard>
        </Box>

        <Box sx={{ p: 0.8, border: `1px solid ${colors.line}`, borderRadius: "7px", backgroundColor: colors.paper }}>
          <Stack direction="row" spacing={0.5} sx={{ alignItems: "center", justifyContent: "space-between" }}>
            <MonoLabel>Lifecycle</MonoLabel>
            <Typography component="span" sx={{ fontSize: "0.6875rem", color: colors.muted }}>
              Disable blocks auth · delete only without Run history
            </Typography>
          </Stack>
          <Stack direction="row" spacing={0.5} sx={{ mt: 0.55, alignItems: "center", flexWrap: "wrap" }}>
            <TinyButton>Disable</TinyButton>
            <TinyButton>Delete App</TinyButton>
            <Typography sx={{ fontSize: "0.6875rem", color: colors.muted }}>
              Connect: CLI handoff or Runner initialization
            </Typography>
          </Stack>
        </Box>

        <Typography sx={{ fontSize: "0.6875rem", color: colors.muted, lineHeight: 1.45 }}>
          Local and global tool catalogs are managed on the Tools page.
        </Typography>
      </Stack>
    </Box>
  );
}
