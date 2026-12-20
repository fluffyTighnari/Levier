import { Box, Stack, Typography } from "@mui/material";
import { useTheme } from "@mui/material/styles";
import { colors } from "../../theme/tokens";

export const TONES = {
  neutral: { fg: colors.ink2, bg: colors.sunken, border: colors.line },
  accent: { fg: colors.accent, bg: colors.accentSoft, border: colors.accentSoft },
  navy: { fg: colors.navy, bg: colors.navySoft, border: colors.navySoft },
  info: { fg: colors.info, bg: colors.infoSoft, border: colors.infoSoft },
  success: { fg: colors.success, bg: colors.sunken, border: colors.line }
};

export function MonoLabel({ children, color = colors.muted, sx }) {
  return (
    <Typography
      component="span"
      sx={{
        fontFamily: (theme) => theme.fonts.mono,
        fontSize: "0.6875rem",
        lineHeight: 1.35,
        letterSpacing: "0.06em",
        textTransform: "uppercase",
        color,
        ...sx
      }}
    >
      {children}
    </Typography>
  );
}

export function Pill({ children, tone = "neutral" }) {
  const palette = TONES[tone] || TONES.neutral;
  return (
    <Box
      component="span"
      sx={{
        display: "inline-flex",
        alignItems: "center",
        gap: 0.35,
        px: 0.7,
        py: 0.18,
        borderRadius: "999px",
        border: `1px solid ${palette.border}`,
        backgroundColor: palette.bg,
        color: palette.fg,
        fontFamily: (theme) => theme.fonts.mono,
        fontSize: "0.6875rem",
        lineHeight: 1.35,
        whiteSpace: "nowrap"
      }}
    >
      {children}
    </Box>
  );
}

export function StatusDot({ tone = "success" }) {
  const palette = TONES[tone] || TONES.success;
  return (
    <Box
      component="span"
      aria-hidden="true"
      sx={{ width: 6, height: 6, borderRadius: "50%", backgroundColor: palette.fg, flex: "none" }}
    />
  );
}

export function MiniStat({ label, value, tone = "neutral", helper, valueSize = "1.125rem" }) {
  const palette = TONES[tone] || TONES.neutral;
  return (
    <Box
      sx={{
        minWidth: 0,
        px: 0.85,
        py: 0.65,
        border: `1px solid ${colors.line}`,
        borderRadius: "6px",
        backgroundColor: colors.paper
      }}
    >
      <MonoLabel sx={{ display: "block", fontSize: "0.6875rem" }}>{label}</MonoLabel>
      <Typography
        component="div"
        noWrap
        sx={{
          mt: 0.2,
          fontFamily: (theme) => theme.fonts.display,
          fontSize: valueSize,
          lineHeight: 1.15,
          color: palette.fg === colors.ink2 ? colors.ink : palette.fg
        }}
      >
        {value}
      </Typography>
      {helper ? (
        <Typography
          component="div"
          sx={{ mt: 0.15, fontSize: "0.6875rem", color: colors.muted, lineHeight: 1.35 }}
        >
          {helper}
        </Typography>
      ) : null}
    </Box>
  );
}

export function MiniCard({ children, accent = colors.line, sx }) {
  return (
    <Box
      sx={{
        minWidth: 0,
        p: 0.9,
        border: `1px solid ${colors.line}`,
        borderTop: `2px solid ${accent}`,
        borderRadius: "7px",
        backgroundColor: colors.paper,
        ...sx
      }}
    >
      {children}
    </Box>
  );
}

export function TinyButton({ children, primary = false }) {
  return (
    <Box
      component="span"
      sx={{
        display: "inline-flex",
        alignItems: "center",
        px: 0.75,
        py: 0.3,
        borderRadius: "4px",
        border: primary ? "none" : `1px solid ${colors.line}`,
        backgroundColor: primary ? colors.accent : colors.paper,
        color: primary ? colors.onAccent : colors.ink2,
        fontFamily: (theme) => theme.fonts.body,
        fontSize: "0.6875rem",
        lineHeight: 1.3,
        whiteSpace: "nowrap"
      }}
    >
      {children}
    </Box>
  );
}

export function CapacityBar({ used, total, width = "100%" }) {
  const ratio = total > 0 ? Math.min(1, used / total) : 0;
  const tone = ratio >= 0.9 ? colors.warning : colors.accent;
  return (
    <Box sx={{ width, height: 6, borderRadius: "999px", backgroundColor: colors.sunkenStrong, overflow: "hidden" }}>
      <Box sx={{ width: `${ratio * 100}%`, height: "100%", backgroundColor: tone }} />
    </Box>
  );
}

export function PreviewEditor({ lines }) {
  const theme = useTheme();
  return (
    <Box
      sx={{
        p: 0.9,
        borderRadius: "7px",
        backgroundColor: colors.terminal,
        color: colors.terminalInk,
        fontFamily: theme.fonts.mono,
        fontSize: "0.6875rem",
        lineHeight: 1.6,
        overflow: "hidden"
      }}
    >
      <Stack component="pre" sx={{ m: 0, font: "inherit", whiteSpace: "pre-wrap" }}>
        {lines.map((line, index) => (
          <Box
            key={`${index}-${line}`}
            component="span"
            sx={{ display: "block", color: line.includes("#") ? colors.terminalMuted : colors.terminalInk }}
          >
            <Box component="span" sx={{ display: "inline-block", width: 16, color: colors.terminalMuted, userSelect: "none" }}>
              {index + 1}
            </Box>
            {line}
          </Box>
        ))}
      </Stack>
    </Box>
  );
}
