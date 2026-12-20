import { Box, Stack, Typography } from "@mui/material";
import { colors } from "../../theme/tokens";
import {
  MANAGED_RUNTIMES,
  OBSERVED_RUNTIMES,
  RUNTIME_CAPACITY,
  RUNTIMES
} from "./fixtures";
import { MiniCard, MiniStat, MonoLabel, Pill, StatusDot, TinyButton } from "./previewUtils";

const INIT_PATHS = [
  {
    title: "Create managed",
    meta: "Container · Managed",
    description: "Creates workspace, runtime.py, initial revision and container"
  },
  {
    title: "Import host dir",
    meta: "Import · Snapshot",
    description: "One-time allowlist copy; skips .venv, .git and binaries"
  },
  {
    title: "Host-local Runner",
    meta: "Runner · Approved spec",
    description: "Writes runtime.py, .levier-runtime.json, optional .venv; proposes runner.yaml"
  }
];

function RuntimeCard({ runtime }) {
  const online = runtime.health !== "Offline";
  return (
    <MiniCard accent={colors.accent}>
      <Stack direction="row" spacing={0.45} sx={{ alignItems: "center", justifyContent: "space-between", gap: 0.5 }}>
        <Typography
          noWrap
          sx={{
            fontFamily: (theme) => theme.fonts.mono,
            fontSize: "0.75rem",
            fontWeight: 600,
            color: colors.ink,
            lineHeight: 1.15
          }}
        >
          {runtime.name}
        </Typography>
        <Stack direction="row" spacing={0.35}>
          <Pill>{runtime.source}</Pill>
          <Pill>{runtime.execution}</Pill>
        </Stack>
      </Stack>

      <Box sx={{ display: "grid", gridTemplateColumns: "1fr 1fr", gap: 0.6, mt: 0.65 }}>
        <Box sx={{ minWidth: 0 }}>
          <MonoLabel sx={{ fontSize: "0.6875rem" }}>Workspace</MonoLabel>
          <Typography noWrap sx={{ fontFamily: (theme) => theme.fonts.mono, fontSize: "0.6875rem", color: colors.ink2 }}>
            {runtime.workspace}
          </Typography>
        </Box>
        <Box sx={{ minWidth: 0 }}>
          <MonoLabel sx={{ fontSize: "0.6875rem" }}>Active revision</MonoLabel>
          <Typography noWrap sx={{ fontFamily: (theme) => theme.fonts.mono, fontSize: "0.6875rem", color: colors.ink2 }}>
            {runtime.revision}
          </Typography>
        </Box>
        <Box sx={{ minWidth: 0 }}>
          <MonoLabel sx={{ fontSize: "0.6875rem" }}>Health</MonoLabel>
          <Stack direction="row" spacing={0.4} sx={{ alignItems: "center" }}>
            <StatusDot tone={online ? "success" : "neutral"} />
            <Typography noWrap sx={{ fontSize: "0.6875rem", color: colors.ink2 }}>
              {runtime.health}
            </Typography>
          </Stack>
        </Box>
        <Box sx={{ minWidth: 0 }}>
          <MonoLabel sx={{ fontSize: "0.6875rem" }}>Updated</MonoLabel>
          <Typography noWrap sx={{ fontSize: "0.6875rem", color: colors.ink2 }}>
            {runtime.updated}
          </Typography>
        </Box>
      </Box>

      <Stack direction="row" spacing={0.5} sx={{ mt: 0.7, alignItems: "center", flexWrap: "wrap" }}>
        <TinyButton primary>Open workspace</TinyButton>
        <TinyButton>Check</TinyButton>
        <TinyButton>Clone</TinyButton>
      </Stack>
    </MiniCard>
  );
}

export function RuntimesPreview() {
  const liveDaemons = RUNTIMES.filter((runtime) => runtime.health !== "Offline").length;
  return (
    <Stack spacing={0.85} sx={{ minWidth: 0 }}>
      <Box sx={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(150px, 1fr))", gap: 0.6 }}>
        <MiniStat label="Managed" value={MANAGED_RUNTIMES.length} helper="editable workspace" tone="accent" />
        <MiniStat label="Registered" value={OBSERVED_RUNTIMES.length} helper="host / built-in" />
        <MiniStat label="Live daemons" value={liveDaemons} helper={`capacity ${RUNTIME_CAPACITY.available} available`} />
        <MiniStat
          label="Capacity"
          value={`${RUNTIME_CAPACITY.used} / ${RUNTIME_CAPACITY.total}`}
          helper={`${RUNTIME_CAPACITY.used} running · ${RUNTIME_CAPACITY.available} available`}
          tone="accent"
        />
      </Box>

      <Box sx={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(220px, 1fr))", gap: 0.65 }}>
        {INIT_PATHS.map((path) => (
          <MiniCard key={path.title} accent={colors.accent} sx={{ p: 0.8 }}>
            <Typography
              sx={{ fontFamily: (theme) => theme.fonts.body, fontSize: "0.6875rem", fontWeight: 600, color: colors.ink, lineHeight: 1.25 }}
            >
              {path.title}
            </Typography>
            <Typography sx={{ mt: 0.2, fontFamily: (theme) => theme.fonts.mono, fontSize: "0.6875rem", color: colors.accent }}>
              {path.meta}
            </Typography>
            <Typography sx={{ mt: 0.3, fontSize: "0.6875rem", color: colors.muted, lineHeight: 1.45 }}>
              {path.description}
            </Typography>
          </MiniCard>
        ))}
      </Box>

      <Box>
        <Stack direction="row" spacing={0.5} sx={{ alignItems: "baseline", justifyContent: "space-between", mb: 0.5 }}>
          <Typography component="span" sx={{ fontFamily: (theme) => theme.fonts.display, fontSize: "0.9375rem", color: colors.ink }}>
            Managed runtimes
          </Typography>
          <MonoLabel>{MANAGED_RUNTIMES.length} runtimes</MonoLabel>
        </Stack>
        <Box sx={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(240px, 1fr))", gap: 0.7 }}>
          {MANAGED_RUNTIMES.map((runtime) => (
            <RuntimeCard key={runtime.name} runtime={runtime} />
          ))}
        </Box>
      </Box>

      <Box sx={{ p: 0.8, border: `1px solid ${colors.line}`, borderRadius: "7px", backgroundColor: colors.paper }}>
        <Stack direction="row" spacing={0.5} sx={{ alignItems: "baseline", justifyContent: "space-between", mb: 0.45 }}>
          <Typography component="span" sx={{ fontFamily: (theme) => theme.fonts.display, fontSize: "0.8125rem", color: colors.ink }}>
            Host runtimes / built-in services
          </Typography>
          <MonoLabel>read-only source</MonoLabel>
        </Stack>
        {OBSERVED_RUNTIMES.map((runtime, index) => (
          <Box
            key={runtime.name}
            sx={{
              display: "flex",
              alignItems: "center",
              gap: 0.55,
              py: 0.45,
              borderTop: index === 0 ? "none" : `1px solid ${colors.lineSoft}`,
              flexWrap: "wrap"
            }}
          >
            <Typography
              sx={{ fontFamily: (theme) => theme.fonts.mono, fontSize: "0.6875rem", fontWeight: 600, color: colors.ink }}
            >
              {runtime.name}
            </Typography>
            <Pill>{runtime.source}</Pill>
            <Pill>{runtime.execution}</Pill>
            <Stack direction="row" spacing={0.4} sx={{ alignItems: "center", ml: "auto" }}>
              <StatusDot tone={runtime.health === "Offline" ? "neutral" : "success"} />
              <Typography sx={{ fontSize: "0.6875rem", color: colors.muted }}>{runtime.health}</Typography>
            </Stack>
          </Box>
        ))}
      </Box>
    </Stack>
  );
}
