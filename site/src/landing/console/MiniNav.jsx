import { Box, Stack, Typography } from "@mui/material";
import { alpha } from "@mui/material/styles";
import iconURL from "../../assets/wrench-icon.png";
import { colors } from "../../theme/tokens";

const NAV_GROUPS = [
  {
    label: "Workbench",
    accent: colors.accent,
    items: ["Overview", "Runs"]
  },
  {
    label: "Orchestration",
    accent: colors.accent,
    items: ["Apps", "Runtimes", "Pairs", "Runners"]
  },
  {
    label: "Capabilities",
    accent: colors.navy,
    items: ["Models", "Tools", "MCP"]
  },
  {
    label: "Observability",
    accent: colors.info,
    items: ["Traces", "Metrics", "Logs"]
  }
];

export function MiniNav({ active = "Apps" }) {
  return (
    <Box
      aria-hidden="true"
      sx={{
        display: { xs: "none", md: "block" },
        borderRight: `1px solid ${colors.line}`,
        backgroundImage: `linear-gradient(180deg, ${alpha(colors.sunken, 0.45)}, ${colors.canvas})`,
        px: 1.25,
        py: 1.25,
        minWidth: 0
      }}
    >
      <Stack direction="row" spacing={0.65} sx={{ alignItems: "center", mb: 1.35 }}>
        <Box
          component="img"
          src={iconURL}
          alt=""
          sx={{ width: 20, height: 20, display: "block", objectFit: "contain", flexShrink: 0 }}
        />
        <Typography sx={{ fontFamily: (theme) => theme.fonts.display, fontSize: "0.9rem", color: colors.ink, lineHeight: 1 }}>
          Levier<span style={{ color: colors.accent }}>.</span>
        </Typography>
      </Stack>

      {NAV_GROUPS.map((group) => (
        <Box key={group.label} sx={{ mb: 1.15 }}>
          <Stack direction="row" spacing={0.5} sx={{ alignItems: "center", mb: 0.4, px: 0.4 }}>
            <Box sx={{ width: 4, height: 4, borderRadius: "50%", backgroundColor: group.accent }} />
            <Typography
              component="span"
              sx={{
                fontFamily: (theme) => theme.fonts.mono,
                fontSize: "0.6875rem",
                letterSpacing: "0.08em",
                textTransform: "uppercase",
                color: colors.muted
              }}
            >
              {group.label}
            </Typography>
          </Stack>
          {group.items.map((item) => {
            const selected = item.toLowerCase() === active.toLowerCase();
            return (
              <Box
                key={item}
                component="span"
                sx={{
                  display: "block",
                  px: 0.7,
                  py: 0.35,
                  borderRadius: "4px",
                  fontSize: "0.6875rem",
                  lineHeight: 1.4,
                  color: selected ? colors.ink : colors.ink2,
                  backgroundColor: selected ? colors.paper : "transparent",
                  fontWeight: selected ? 600 : 400,
                  boxShadow: selected ? `inset 2px 0 0 ${colors.accent}` : "none"
                }}
              >
                {item}
              </Box>
            );
          })}
        </Box>
      ))}
    </Box>
  );
}
