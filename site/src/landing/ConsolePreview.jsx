import { Box, Stack, Typography } from "@mui/material";
import { alpha, useTheme } from "@mui/material/styles";
import iconURL from "../assets/wrench-icon.png";
import { colors } from "../theme/tokens";

const NAV_GROUPS = [
  {
    label: "Workbench",
    accent: colors.accent,
    items: [
      { label: "Overview", active: false },
      { label: "Runs", active: false }
    ]
  },
  {
    label: "Orchestration",
    accent: colors.accent,
    items: [
      { label: "Apps", active: false },
      { label: "Runtimes", active: false },
      { label: "Pairs", active: true },
      { label: "Runners", active: false }
    ]
  },
  {
    label: "Capabilities",
    accent: colors.navy,
    items: [
      { label: "Models", active: false },
      { label: "Tools", active: false },
      { label: "MCP", active: false }
    ]
  },
  {
    label: "Observability",
    accent: colors.info,
    items: [
      { label: "Traces", active: false },
      { label: "Metrics", active: false },
      { label: "Logs", active: false }
    ]
  }
];

const TABS = ["Apps", "Runtimes", "Pairs", "Runners"];

function MiniNav() {
  return (
    <Box
      aria-hidden="true"
      sx={{
        display: { xs: "none", sm: "block" },
        borderRight: `1px solid ${colors.line}`,
        backgroundColor: colors.canvas,
        px: 1.25,
        py: 1.25,
        minWidth: 0
      }}
    >
      <Stack direction="row" spacing={0.65} sx={{ alignItems: "center", mb: 1.25 }}>
        <Box
          component="img"
          src={iconURL}
          alt=""
          aria-hidden="true"
          sx={{ width: 18, height: 18, display: "block", objectFit: "contain", flexShrink: 0 }}
        />
        <Typography sx={{ fontFamily: (theme) => theme.fonts.display, fontSize: "0.8rem", color: colors.ink, lineHeight: 1 }}>
          Levier<span style={{ color: colors.accent }}>.</span>
        </Typography>
      </Stack>

      {NAV_GROUPS.map((group) => (
        <Box key={group.label} sx={{ mb: 1 }}>
          <Stack direction="row" spacing={0.5} sx={{ alignItems: "center", mb: 0.35, px: 0.4 }}>
            <Box sx={{ width: 3, height: 3, borderRadius: "50%", backgroundColor: group.accent }} />
            <Typography
              sx={{
                fontFamily: (theme) => theme.fonts.mono,
                fontSize: "0.44rem",
                letterSpacing: "0.1em",
                textTransform: "uppercase",
                color: colors.muted
              }}
            >
              {group.label}
            </Typography>
          </Stack>
          {group.items.map((item) => (
            <Box
              key={item.label}
              sx={{
                px: 0.6,
                py: 0.28,
                borderRadius: "3px",
                fontSize: "0.54rem",
                lineHeight: 1.35,
                color: item.active ? colors.ink : colors.ink2,
                backgroundColor: item.active ? colors.paper : "transparent",
                fontWeight: item.active ? 600 : 400,
                boxShadow: item.active ? `inset 1.5px 0 0 ${colors.accent}` : "none"
              }}
            >
              {item.label}
            </Box>
          ))}
        </Box>
      ))}
    </Box>
  );
}

function MiniGraph({ theme }) {
  return (
    <Box
      aria-hidden="true"
      sx={{
        position: "relative",
        mt: 1.25,
        border: `1px solid ${colors.line}`,
        borderRadius: "8px",
        backgroundImage: `radial-gradient(${alpha(colors.ink, 0.09)} 0.6px, transparent 0.6px)`,
        backgroundSize: "13px 13px",
        backgroundColor: colors.canvas
      }}
    >
      <Box
        component="svg"
        viewBox="0 0 440 190"
        sx={{ display: "block", width: "100%", height: "auto", overflow: "visible" }}
        role="presentation"
      >
        <defs>
          <marker id="route-arrow" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="5" markerHeight="5" orient="auto">
            <path d="M0,0 L8,4 L0,8 z" fill={colors.navy} />
          </marker>
        </defs>

        <text x="4" y="14" fill={colors.muted} fontSize="7" fontFamily={theme.fonts.mono} letterSpacing="1">
          APPS
        </text>
        <text x="292" y="14" fill={colors.muted} fontSize="7" fontFamily={theme.fonts.mono} letterSpacing="1">
          RUNTIMES
        </text>
        <text x="196" y="14" fill={colors.muted} fontSize="7" fontFamily={theme.fonts.mono} letterSpacing="1">
          ROUTES
        </text>

        <rect x="0" y="24" width="148" height="52" rx="7" fill={colors.paper} stroke={colors.line} />
        <rect x="0" y="104" width="148" height="52" rx="7" fill={colors.paper} stroke={colors.line} />
        <rect x="292" y="28" width="148" height="52" rx="7" fill={colors.paper} stroke={colors.line} />
        <rect x="292" y="110" width="148" height="52" rx="7" fill={colors.paper} stroke={colors.line} />

        <circle cx="12" cy="42" r="6" fill={colors.accentSoft} />
        <circle cx="12" cy="122" r="6" fill={colors.accentSoft} />
        <text x="10.5" y="44.5" fill={colors.accent} fontSize="6" fontFamily={theme.fonts.body} fontWeight="600">
          C
        </text>
        <text x="10.5" y="124.5" fill={colors.accent} fontSize="6" fontFamily={theme.fonts.body} fontWeight="600">
          R
        </text>

        <text x="24" y="43" fill={colors.ink} fontSize="7.5" fontFamily={theme.fonts.body} fontWeight="600">
          counter-agent
        </text>
        <text x="24" y="56" fill={colors.muted} fontSize="6" fontFamily={theme.fonts.mono}>
          1 connection · default echo1
        </text>
        <text x="24" y="67" fill={colors.muted} fontSize="6" fontFamily={theme.fonts.mono}>
          2 routes
        </text>

        <text x="24" y="123" fill={colors.ink} fontSize="7.5" fontFamily={theme.fonts.body} fontWeight="600">
          research-copilot
        </text>
        <text x="24" y="136" fill={colors.muted} fontSize="6" fontFamily={theme.fonts.mono}>
          2 connections · default react1
        </text>
        <text x="24" y="147" fill={colors.muted} fontSize="6" fontFamily={theme.fonts.mono}>
          2 routes
        </text>

        <text x="306" y="47" fill={colors.ink} fontSize="7.5" fontFamily={theme.fonts.mono} fontWeight="600">
          echo1
        </text>
        <text x="306" y="60" fill={colors.muted} fontSize="6" fontFamily={theme.fonts.mono}>
          container · 1 healthy
        </text>
        <text x="306" y="71" fill={colors.muted} fontSize="6" fontFamily={theme.fonts.mono}>
          capacity 2/4
        </text>

        <text x="306" y="129" fill={colors.ink} fontSize="7.5" fontFamily={theme.fonts.mono} fontWeight="600">
          react1
        </text>
        <text x="306" y="142" fill={colors.muted} fontSize="6" fontFamily={theme.fonts.mono}>
          host runner · 1 healthy
        </text>
        <text x="306" y="153" fill={colors.muted} fontSize="6" fontFamily={theme.fonts.mono}>
          capacity 4/8
        </text>

        <path d="M148 50 C 210 50, 236 54, 292 54" fill="none" stroke={colors.navy} strokeWidth="1.7" />
        <path d="M148 50 C 206 50, 234 136, 292 136" fill="none" stroke={colors.accent} strokeWidth="1.4" strokeDasharray="5 4" />
        <path d="M148 130 C 208 130, 236 136, 292 136" fill="none" stroke={colors.navy} strokeWidth="1.7" />
        <path
          d="M148 130 C 206 130, 236 54, 292 54"
          fill="none"
          stroke={colors.lineStrong}
          strokeWidth="1"
          strokeDasharray="2 5"
          opacity="0.75"
        />

        <circle cx="148" cy="50" r="2.5" fill={colors.navy} />
        <circle cx="292" cy="54" r="2.5" fill={colors.navy} />
        <circle cx="148" cy="130" r="2.5" fill={colors.navy} />
        <circle cx="292" cy="136" r="2.5" fill={colors.navy} />
        <circle cx="148" cy="50" r="2.5" fill={colors.accent} />
        <circle cx="292" cy="136" r="2.5" fill={colors.accent} />

        <rect x="197" y="82" width="36" height="16" rx="4" fill={colors.paper} stroke={colors.line} />
        <text x="206" y="93" fill={colors.ink} fontSize="6" fontFamily={theme.fonts.mono}>
          w3 · default
        </text>
      </Box>
    </Box>
  );
}

export function ConsolePreview() {
  const theme = useTheme();
  return (
    <Box
      role="img"
      aria-label="Web console preview showing the Pairs routing graph, module navigation and runtime capacity."
      sx={{
        border: `1px solid ${colors.line}`,
        borderRadius: 2,
        overflow: "hidden",
        backgroundColor: colors.paper,
        boxShadow: `0 1px 2px ${alpha(colors.ink, 0.05)}`
      }}
    >
      <Box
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
        <Stack direction="row" spacing={0.65} sx={{ alignItems: "center", minWidth: 0 }}>
          <Box
            component="img"
            src={iconURL}
            alt=""
            aria-hidden="true"
            sx={{ width: 22, height: 22, display: "block", objectFit: "contain", flexShrink: 0 }}
          />
          <Typography sx={{ fontFamily: theme.fonts.display, fontSize: "0.92rem", lineHeight: 1, color: colors.ink }}>
            Levier<span style={{ color: colors.accent }}>.</span>
          </Typography>
          <Typography
            sx={{
              display: { xs: "none", sm: "block" },
              fontFamily: theme.fonts.mono,
              fontSize: "0.46rem",
              letterSpacing: "0.16em",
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
            px: 0.7,
            py: 0.28,
            border: `1px solid ${colors.line}`,
            borderRadius: "4px",
            color: colors.muted,
            fontFamily: theme.fonts.mono,
            fontSize: "0.46rem",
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
            px: 0.7,
            py: 0.3,
            borderRadius: 999,
            backgroundColor: alpha(colors.success, 0.08),
            color: colors.success,
            flexShrink: 0
          }}
        >
          <Box sx={{ width: 4, height: 4, borderRadius: "50%", backgroundColor: "currentColor" }} />
          <Typography sx={{ fontFamily: theme.fonts.mono, fontSize: "0.44rem", whiteSpace: "nowrap" }}>
            Control plane online
          </Typography>
        </Stack>
      </Box>

      <Box sx={{ display: "grid", gridTemplateColumns: { xs: "1fr", sm: "122px minmax(0, 1fr)" } }}>
        <MiniNav />
        <Box sx={{ minWidth: 0, backgroundColor: colors.canvas }}>
          <Box
            sx={{
              display: "flex",
              alignItems: "center",
              gap: 1.5,
              px: 1.5,
              py: 0.7,
              borderBottom: `1px solid ${colors.line}`,
              backgroundColor: alpha(colors.canvas, 0.92)
            }}
          >
            <Typography
              sx={{
                fontFamily: theme.fonts.mono,
                fontSize: "0.46rem",
                letterSpacing: "0.1em",
                textTransform: "uppercase",
                color: colors.ink,
                whiteSpace: "nowrap"
              }}
            >
              Orchestration
            </Typography>
            <Box sx={{ width: "1px", height: 14, backgroundColor: colors.line }} />
            <Stack direction="row" spacing={1.1} sx={{ overflow: "hidden" }}>
              {TABS.map((tab) => (
                <Typography
                  key={tab}
                  sx={{
                    fontFamily: theme.fonts.body,
                    fontSize: "0.52rem",
                    color: tab === "Pairs" ? colors.accent : colors.muted,
                    fontWeight: tab === "Pairs" ? 600 : 400,
                    borderBottom: tab === "Pairs" ? `1.5px solid ${colors.accent}` : "1.5px solid transparent",
                    pb: 0.25,
                    whiteSpace: "nowrap"
                  }}
                >
                  {tab}
                </Typography>
              ))}
            </Stack>
          </Box>

          <Box sx={{ p: { xs: 1.25, sm: 1.5 } }}>
            <Stack direction="row" sx={{ alignItems: "baseline", justifyContent: "space-between", gap: 1 }}>
              <Box>
                <Typography
                  sx={{
                    fontFamily: theme.fonts.mono,
                    fontSize: "0.43rem",
                    letterSpacing: "0.12em",
                    textTransform: "uppercase",
                    color: colors.accent
                  }}
                >
                  Routing graph
                </Typography>
                <Typography
                  sx={{
                    fontFamily: theme.fonts.display,
                    fontSize: { xs: "1.25rem", sm: "1.55rem" },
                    lineHeight: 1,
                    color: colors.ink
                  }}
                >
                  Pairs
                </Typography>
              </Box>
              <Box
                sx={{
                  px: 0.8,
                  py: 0.35,
                  borderRadius: "4px",
                  backgroundColor: colors.accent,
                  color: colors.paper,
                  fontFamily: theme.fonts.body,
                  fontSize: "0.48rem",
                  fontWeight: 600,
                  whiteSpace: "nowrap"
                }}
              >
                + Add pair
              </Box>
            </Stack>

            <Box
              sx={{
                display: "grid",
                gridTemplateColumns: "repeat(4, minmax(0, 1fr))",
                gap: 0.6,
                mt: 1.1
              }}
            >
              {[
                ["Apps", "3"],
                ["Runtimes", "3"],
                ["Routes", "4"],
                ["Defaults", "2"]
              ].map(([label, value]) => (
                <Box
                  key={label}
                  sx={{
                    px: 0.75,
                    py: 0.55,
                    border: `1px solid ${colors.line}`,
                    borderRadius: "5px",
                    backgroundColor: colors.paper
                  }}
                >
                  <Typography sx={{ fontFamily: theme.fonts.mono, fontSize: "0.4rem", color: colors.muted }}>
                    {label}
                  </Typography>
                  <Typography
                    sx={{
                      fontFamily: theme.fonts.display,
                      fontSize: "0.95rem",
                      color: colors.ink,
                      lineHeight: 1.05
                    }}
                  >
                    {value}
                  </Typography>
                </Box>
              ))}
            </Box>

            <MiniGraph theme={theme} />

            <Stack direction="row" spacing={1.1} sx={{ alignItems: "center", mt: 0.9, flexWrap: "wrap" }}>
              <Stack direction="row" spacing={0.45} sx={{ alignItems: "center" }}>
                <Box sx={{ width: 12, borderTop: `1.5px solid ${colors.navy}` }} />
                <Typography sx={{ fontSize: "0.44rem", color: colors.muted }}>Default binding</Typography>
              </Stack>
              <Stack direction="row" spacing={0.45} sx={{ alignItems: "center" }}>
                <Box sx={{ width: 12, borderTop: `1.5px dashed ${colors.accent}` }} />
                <Typography sx={{ fontSize: "0.44rem", color: colors.muted }}>Candidate route</Typography>
              </Stack>
              <Typography sx={{ ml: "auto", fontSize: "0.44rem", color: colors.muted, whiteSpace: "nowrap" }}>
                Click or drag to connect
              </Typography>
            </Stack>
          </Box>
        </Box>
      </Box>
    </Box>
  );
}
