import { Box, Stack, Typography } from "@mui/material";
import { alpha } from "@mui/material/styles";
import { colors } from "../../theme/tokens";
import { PAIR_GRAPH } from "./fixtures";
import { MiniStat, MonoLabel, Pill, StatusDot } from "./previewUtils";

function RouteLine({ color, dashed = false, d }) {
  return (
    <Box
      component="path"
      d={d}
      fill="none"
      stroke={color}
      strokeWidth="2"
      strokeDasharray={dashed ? "1.6 1.4" : undefined}
      vectorEffect="non-scaling-stroke"
    />
  );
}

function MiniGraph() {
  const app = PAIR_GRAPH.app;
  const defaultRuntime = PAIR_GRAPH.runtimes.find((runtime) => runtime.name === PAIR_GRAPH.defaultRuntime);
  const candidateRuntime = PAIR_GRAPH.runtimes.find((runtime) => runtime.name === PAIR_GRAPH.candidate.runtime);
  return (
    <Box
      aria-hidden="true"
      sx={{
        position: "relative",
        mt: 0.75,
        height: { xs: 250, sm: 232 },
        border: `1px solid ${colors.line}`,
        borderRadius: "8px",
        backgroundImage: `radial-gradient(${alpha(colors.ink, 0.09)} 0.6px, transparent 0.6px)`,
        backgroundSize: "13px 13px",
        backgroundColor: colors.canvas,
        overflow: "hidden"
      }}
    >
      <Box
        component="svg"
        viewBox="0 0 100 100"
        preserveAspectRatio="none"
        aria-hidden="true"
        sx={{ position: "absolute", inset: 0, width: "100%", height: "100%", pointerEvents: "none" }}
      >
        <RouteLine color={colors.navy} d="M 36 50 C 45 50, 50 28, 62 28" />
        <RouteLine color={colors.accent} dashed d="M 36 58 C 45 58, 50 72, 62 72" />
      </Box>

      <Box sx={{ position: "absolute", left: "36%", top: "50%", width: 7, height: 7, borderRadius: "50%", bgcolor: colors.navy, transform: "translate(-50%, -50%)" }} />
      <Box sx={{ position: "absolute", left: "36%", top: "58%", width: 7, height: 7, borderRadius: "50%", bgcolor: colors.accent, transform: "translate(-50%, -50%)" }} />
      <Box sx={{ position: "absolute", left: "62%", top: "28%", width: 7, height: 7, borderRadius: "50%", bgcolor: colors.navy, transform: "translate(-50%, -50%)" }} />
      <Box sx={{ position: "absolute", left: "62%", top: "72%", width: 7, height: 7, borderRadius: "50%", bgcolor: colors.accent, transform: "translate(-50%, -50%)" }} />

      <Box
        sx={{
          position: "absolute",
          left: { xs: "3%", sm: "3%" },
          top: "50%",
          width: { xs: "39%", sm: "33%" },
          transform: "translateY(-50%)",
          p: { xs: 0.6, sm: 0.85 },
          border: `1px solid ${colors.line}`,
          borderRadius: "7px",
          backgroundColor: colors.paper
        }}
      >
        <Stack direction="row" spacing={0.6} sx={{ alignItems: "center", minWidth: 0 }}>
          <Box
            component="span"
            sx={{
              display: { xs: "none", sm: "inline-flex" },
              width: 22,
              height: 22,
              borderRadius: "50%",
              backgroundColor: colors.accentSoft,
              color: colors.accent,
              alignItems: "center",
              justifyContent: "center",
              fontSize: "0.6875rem",
              fontWeight: 600,
              flexShrink: 0
            }}
          >
            C
          </Box>
          <Typography
            noWrap
            sx={{ fontFamily: (theme) => theme.fonts.body, fontSize: { xs: "0.6875rem", sm: "0.75rem" }, fontWeight: 600, color: colors.ink }}
          >
            {app.name}
          </Typography>
        </Stack>
        <Typography sx={{ mt: 0.45, fontFamily: (theme) => theme.fonts.mono, fontSize: "0.6875rem", color: colors.muted }}>
          default {app.defaultRuntime}
        </Typography>
        <Typography sx={{ mt: 0.2, fontFamily: (theme) => theme.fonts.mono, fontSize: "0.6875rem", color: colors.muted, display: { xs: "none", sm: "block" } }}>
          {app.connections} conn · 1 route
        </Typography>
      </Box>

      <Box
        sx={{
          position: "absolute",
          right: "3%",
          top: "8%",
          width: { xs: "47%", sm: "35%" },
          p: 0.85,
          border: `1px solid ${colors.line}`,
          borderRadius: "7px",
          backgroundColor: colors.paper
        }}
      >
        <Stack direction="row" spacing={0.45} sx={{ alignItems: "center", justifyContent: "space-between" }}>
          <Typography noWrap sx={{ fontFamily: (theme) => theme.fonts.mono, fontSize: "0.75rem", fontWeight: 600, color: colors.ink }}>
            {defaultRuntime.name}
          </Typography>
          <StatusDot tone="success" />
        </Stack>
        <Typography noWrap sx={{ mt: 0.35, fontFamily: (theme) => theme.fonts.mono, fontSize: "0.6875rem", color: colors.muted }}>
          managed · container
        </Typography>
        <Typography noWrap sx={{ mt: 0.2, fontFamily: (theme) => theme.fonts.mono, fontSize: "0.6875rem", color: colors.muted }}>
          Container running
        </Typography>
      </Box>

      <Box
        sx={{
          position: "absolute",
          right: "3%",
          bottom: "8%",
          width: { xs: "47%", sm: "35%" },
          p: 0.85,
          border: `1px solid ${colors.line}`,
          borderRadius: "7px",
          backgroundColor: colors.paper
        }}
      >
        <Stack direction="row" spacing={0.45} sx={{ alignItems: "center", justifyContent: "space-between" }}>
          <Typography noWrap sx={{ fontFamily: (theme) => theme.fonts.mono, fontSize: "0.75rem", fontWeight: 600, color: colors.ink }}>
            {candidateRuntime.name}
          </Typography>
          <StatusDot tone="success" />
        </Stack>
        <Typography noWrap sx={{ mt: 0.35, fontFamily: (theme) => theme.fonts.mono, fontSize: "0.6875rem", color: colors.muted }}>
          builtin · builtin
        </Typography>
        <Typography noWrap sx={{ mt: 0.2, fontFamily: (theme) => theme.fonts.mono, fontSize: "0.6875rem", color: colors.muted }}>
          1/1 healthy
        </Typography>
      </Box>

      <Box
        sx={{
          display: { xs: "none", sm: "block" },
          position: "absolute",
          left: "48%",
          top: "62%",
          transform: "translate(-50%, -50%)",
          px: 0.65,
          py: 0.3,
          border: `1px solid ${colors.line}`,
          borderRadius: "4px",
          backgroundColor: colors.paper,
          fontFamily: (theme) => theme.fonts.mono,
          fontSize: "0.6875rem",
          color: colors.ink,
          whiteSpace: "nowrap"
        }}
      >
        w{PAIR_GRAPH.candidate.weight} · candidate
      </Box>
    </Box>
  );
}

export function PairsPreview() {
  const app = PAIR_GRAPH.app;
  return (
    <Box>
      <Stack direction="row" spacing={1} sx={{ alignItems: "baseline", justifyContent: "space-between" }}>
        <Box>
          <MonoLabel color={colors.accent}>Routing graph</MonoLabel>
          <Typography
            sx={{
              fontFamily: (theme) => theme.fonts.display,
              fontSize: { xs: "1.2rem", sm: "1.45rem" },
              lineHeight: 1.1,
              color: colors.ink
            }}
          >
            Pairs
          </Typography>
        </Box>
        <Box
          component="span"
          sx={{
            px: 0.8,
            py: 0.4,
            borderRadius: "4px",
            backgroundColor: colors.accent,
            color: colors.paper,
            fontFamily: (theme) => theme.fonts.body,
            fontSize: "0.6875rem",
            fontWeight: 600,
            whiteSpace: "nowrap"
          }}
        >
          + Add pair
        </Box>
      </Stack>

      <Box sx={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(120px, 1fr))", gap: 0.6, mt: 0.85 }}>
        <MiniStat label="App" value={app.name} valueSize="0.75rem" />
        <MiniStat label="Runtimes" value={PAIR_GRAPH.runtimes.length} />
        <MiniStat label="Routes" value="1" helper="candidate" />
        <MiniStat label="Defaults" value="1" helper="selected app" />
      </Box>

      <MiniGraph />

      <Stack direction="row" spacing={1.1} sx={{ alignItems: "center", mt: 0.75, flexWrap: "wrap" }}>
        <Stack direction="row" spacing={0.45} sx={{ alignItems: "center" }}>
          <Box sx={{ width: 14, borderTop: `2px solid ${colors.navy}` }} />
          <Typography sx={{ fontSize: "0.6875rem", color: colors.muted }}>Default binding</Typography>
        </Stack>
        <Stack direction="row" spacing={0.45} sx={{ alignItems: "center" }}>
          <Box sx={{ width: 14, borderTop: `2px dashed ${colors.accent}` }} />
          <Typography sx={{ fontSize: "0.6875rem", color: colors.muted }}>Candidate route</Typography>
        </Stack>
        <Stack direction="row" spacing={0.45} sx={{ alignItems: "center" }}>
          <Box sx={{ width: 14, borderTop: `2px dashed ${colors.lineStrong}` }} />
          <Typography sx={{ fontSize: "0.6875rem", color: colors.muted }}>Disabled</Typography>
        </Stack>
        <Typography sx={{ ml: "auto", fontSize: "0.6875rem", color: colors.muted, whiteSpace: "nowrap" }}>
          Click a route to inspect
        </Typography>
      </Stack>
    </Box>
  );
}
