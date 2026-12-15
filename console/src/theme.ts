import { alpha, createTheme } from "@mui/material/styles";
import type { Theme, ThemeOptions } from "@mui/material/styles";

declare module "@mui/material/styles" {
  interface Theme {
    fonts: { body: string; mono: string; display: string };
  }
  interface ThemeOptions {
    fonts?: { body: string; mono: string; display: string };
  }
}

// Warm paper palette shared with the publicLevier site. Rust is the action
// colour; navy is the secondary signal colour. Status colours are muted so the
// console reads like an editorial field notebook rather than a dashboard demo.
export const colors = {
  primary: "#a4472c",
  primaryLight: "#c97b62",
  primaryDark: "#7f3220",
  primarySoft: "rgba(164, 71, 44, 0.08)",
  primarySoftStrong: "rgba(164, 71, 44, 0.14)",
  secondary: "#1a3a5c",
  secondaryInk: "#ffffff",
  navy: "#1a3a5c",
  navySoft: "#eef3f8",
  error: "#a83022",
  errorSoft: "#fbeeea",
  warning: "#8a5a16",
  warningSoft: "#fbf3e4",
  success: "#2f6b50",
  successSoft: "#edf6f0",
  rust: "#a4472c",
  rustSoft: "#faeee9",
  info: "#35505f",
  infoSoft: "#eff4f6",
  ink: "#1d1b17",
  inkSecondary: "#4e4940",
  inkMuted: "#6b6458",
  disabled: "#a29a8d",
  line: "#e8e3da",
  lineSoft: "#f1ede6",
  lineStrong: "#d2cabe",
  canvas: "#fbfaf7",
  surface: "#ffffff",
  surfaceSunken: "#f5f2ec",
  surfaceHover: "#f8f5ef",
  terminal: "#211e1a",
  terminalInk: "#f3eee5",
  terminalMuted: "#a79e90",
  terminalAccent: "#e7b09b"
} as const;

// Each console domain owns one accent. The colours are deliberately close in
// value so status colours remain the only loud signal on a page.
export const moduleAccents = {
  orchestrate: { color: colors.primary, soft: colors.primarySoft, strong: colors.primarySoftStrong },
  capabilities: { color: colors.navy, soft: colors.navySoft, strong: "rgba(26, 58, 92, 0.14)" },
  observe: { color: colors.info, soft: colors.infoSoft, strong: "rgba(53, 80, 95, 0.14)" }
} as const;

export type ModuleAccent = keyof typeof moduleAccents;

const softShadow = "0 1px 2px rgba(29, 27, 23, 0.06)";
const liftedShadow = "0 16px 40px rgba(29, 27, 23, 0.13), 0 2px 8px rgba(29, 27, 23, 0.05)";
export const shadows = [
  "none",
  softShadow,
  softShadow,
  softShadow,
  softShadow,
  softShadow,
  softShadow,
  softShadow,
  liftedShadow,
  liftedShadow,
  liftedShadow,
  liftedShadow,
  liftedShadow,
  liftedShadow,
  liftedShadow,
  liftedShadow,
  liftedShadow,
  liftedShadow,
  liftedShadow,
  liftedShadow,
  liftedShadow,
  liftedShadow,
  liftedShadow,
  liftedShadow,
  liftedShadow
] as ThemeOptions["shadows"];

const fontFamily = [
  "\"IBM Plex Sans\"",
  "\"Noto Sans SC\"",
  "\"PingFang SC\"",
  "\"Microsoft YaHei\"",
  "sans-serif"
].join(", ");

const displayFamily = [
  "\"Newsreader\"",
  "\"Noto Serif SC\"",
  "\"Songti SC\"",
  "\"STSong\"",
  "serif"
].join(", ");

const monoFamily = [
  "\"IBM Plex Mono\"",
  "ui-monospace",
  "\"Cascadia Mono\"",
  "\"SFMono-Regular\"",
  "Consolas",
  "monospace"
].join(", ");

const focusRing = {
  outline: `2px solid ${colors.primary}`,
  outlineOffset: 2
};

const theme = createTheme({
  palette: {
    mode: "light",
    primary: {
      main: colors.primary,
      light: colors.primaryLight,
      dark: colors.primaryDark,
      contrastText: colors.surface
    },
    secondary: {
      main: colors.secondary,
      contrastText: colors.secondaryInk
    },
    error: { main: colors.error },
    warning: { main: colors.warning, contrastText: colors.surface },
    success: { main: colors.success },
    info: { main: colors.info },
    text: {
      primary: colors.ink,
      secondary: colors.inkSecondary,
      disabled: colors.disabled
    },
    background: {
      default: colors.canvas,
      paper: colors.surface
    },
    divider: colors.line,
    action: {
      hover: colors.surfaceHover,
      selected: colors.primarySoft,
      focus: colors.primarySoftStrong,
      disabled: alpha(colors.ink, 0.38),
      disabledBackground: alpha(colors.ink, 0.1)
    }
  },
  shape: { borderRadius: 8 },
  spacing: 8,
  shadows,
  typography: {
    fontFamily,
    fontWeightLight: 300,
    fontWeightRegular: 400,
    fontWeightMedium: 500,
    fontWeightBold: 600,
    h1: {
      fontFamily: displayFamily,
      fontSize: 40,
      fontWeight: 400,
      lineHeight: 1.06,
      letterSpacing: "-0.025em"
    },
    h2: {
      fontFamily: displayFamily,
      fontSize: 35,
      fontWeight: 500,
      lineHeight: 1.08,
      letterSpacing: "-0.022em"
    },
    h3: {
      fontFamily: displayFamily,
      fontSize: 24,
      fontWeight: 500,
      lineHeight: 1.15,
      letterSpacing: "-0.012em"
    },
    h4: { fontSize: 17, fontWeight: 600, lineHeight: 1.4, letterSpacing: 0 },
    h5: { fontSize: 14, fontWeight: 600, lineHeight: 1.45, letterSpacing: 0 },
    h6: { fontSize: 13, fontWeight: 600, lineHeight: 1.45, letterSpacing: 0 },
    body1: { fontSize: 14, lineHeight: 1.65, letterSpacing: 0 },
    body2: { fontSize: 13, lineHeight: 1.65, letterSpacing: 0 },
    button: { fontSize: 13, fontWeight: 600, lineHeight: 1.2, letterSpacing: 0, textTransform: "none" },
    caption: { fontSize: 11, lineHeight: 1.5, letterSpacing: 0 },
    overline: {
      fontSize: 10,
      fontWeight: 600,
      lineHeight: 1.5,
      letterSpacing: "0.1em",
      textTransform: "uppercase"
    }
  },
  components: {
    MuiCssBaseline: {
      styleOverrides: {
        html: { scrollBehavior: "smooth", scrollPaddingTop: 72 },
        body: {
          backgroundColor: colors.canvas,
          color: colors.inkSecondary,
          fontFamily,
          WebkitFontSmoothing: "antialiased",
          textRendering: "optimizeLegibility"
        },        "code, pre, kbd, samp": { fontFamily: monoFamily },
        "::selection": { backgroundColor: colors.primary, color: colors.surface },
        ":focus-visible": focusRing,
        "*": { scrollbarWidth: "thin", scrollbarColor: `${colors.lineStrong} transparent` },
        "*::-webkit-scrollbar": { width: 10, height: 10 },
        "*::-webkit-scrollbar-track": { background: "transparent" },
        "*::-webkit-scrollbar-thumb": {
          backgroundColor: colors.lineStrong,
          border: `3px solid ${colors.canvas}`,
          borderRadius: 8
        },
        "@media (prefers-reduced-motion: reduce)": {
          html: { scrollBehavior: "auto" },
          "*, *::before, *::after": {
            animationDuration: "0.01ms !important",
            animationIterationCount: "1 !important",
            transitionDuration: "0.01ms !important"
          }
        }
      }
    },
    MuiPaper: {
      defaultProps: { elevation: 0 },
      styleOverrides: {
        root: { backgroundImage: "none" }
      }
    },
    MuiCard: {
      defaultProps: { elevation: 0 },
      styleOverrides: {
        root: {
          borderRadius: 12,
          border: `1px solid ${colors.line}`,
          backgroundColor: colors.surface,
          backgroundImage: "none",
          boxShadow: "none",
          transition: "border-color 180ms ease, box-shadow 180ms ease, transform 180ms ease"
        }
      }
    },
    MuiCardContent: {
      styleOverrides: {
        root: { padding: 20, "&:last-child": { paddingBottom: 20 } }
      }
    },
    MuiButton: {
      defaultProps: { disableElevation: true },
      styleOverrides: {
        root: {
          borderRadius: 6,
          minHeight: 36,
          paddingInline: 14,
          fontWeight: 600,
          letterSpacing: 0,
          transition:
            "background-color 160ms ease, border-color 160ms ease, color 160ms ease, transform 80ms ease",
          "&:active": { transform: "translateY(1px)" },
          "&.Mui-focusVisible": focusRing
        },
        sizeSmall: { minHeight: 32, fontSize: 12, paddingInline: 11 },
        sizeLarge: { minHeight: 42, fontSize: 14, paddingInline: 20 },
        contained: {
          backgroundColor: colors.primary,
          color: colors.surface,
          boxShadow: "none",
          "&:hover": { backgroundColor: colors.primaryDark, boxShadow: "none" },
          "&.MuiButton-containedError": {
            backgroundColor: colors.error,
            "&:hover": { backgroundColor: "#8f281d" }
          },
          "&.MuiButton-containedSecondary": {
            backgroundColor: colors.navy,
            "&:hover": { backgroundColor: "#122c46" }
          }
        },
        outlined: {
          borderColor: colors.lineStrong,
          color: colors.ink,
          "&:hover": { backgroundColor: colors.surfaceSunken, borderColor: colors.inkSecondary }
        },
        text: {
          color: colors.inkSecondary,
          "&:hover": { backgroundColor: colors.surfaceSunken, color: colors.ink }
        }
      }
    },
    MuiIconButton: {
      styleOverrides: {
        root: {
          borderRadius: 6,
          color: colors.inkSecondary,
          transition: "background-color 160ms ease, color 160ms ease",
          "&:hover": { backgroundColor: colors.surfaceSunken, color: colors.ink },
          "&.Mui-focusVisible": focusRing,
          "&.Mui-disabled": { color: colors.disabled }
        }
      }
    },
    MuiAppBar: {
      defaultProps: { elevation: 0, color: "inherit" },
      styleOverrides: {
        root: {
          backgroundColor: "rgba(255, 254, 251, 0.92)",
          color: colors.ink,
          borderBottom: `1px solid ${colors.line}`,
          backgroundImage: "none",
          backdropFilter: "blur(14px) saturate(1.15)"
        }
      }
    },
    MuiToolbar: {
      styleOverrides: {
        root: { minHeight: 60, paddingInline: 24 }
      }
    },
    MuiDrawer: {
      styleOverrides: {
        paper: {
          backgroundColor: colors.canvas,
          borderRight: `1px solid ${colors.line}`,
          backgroundImage: "none"
        }
      }
    },
    MuiListItemButton: {
      styleOverrides: {
        root: {
          position: "relative",
          minHeight: 31,
          borderRadius: 7,
          marginInline: 10,
          padding: "4px 9px",
          color: colors.inkSecondary,
          transition: "background-color 160ms ease, color 160ms ease, box-shadow 160ms ease",
          "&:hover": { backgroundColor: colors.surfaceHover, color: colors.ink },
          "&.Mui-selected": {
            backgroundColor: colors.primarySoft,
            color: colors.ink,
            fontWeight: 600,
            boxShadow: "0 1px 2px rgba(29, 27, 23, 0.04)",
            "&:hover": { backgroundColor: colors.primarySoftStrong }
          },
          "&.Mui-focusVisible": { outline: focusRing.outline, outlineOffset: 1 }
        }
      }
    },
    MuiListItemIcon: {
      styleOverrides: {
        root: { minWidth: 24, color: "inherit" }
      }
    },
    MuiListItemText: {
      styleOverrides: {
        primary: { fontSize: 12.5, fontWeight: 500, lineHeight: 1.45 }
      }
    },
    MuiTableCell: {
      styleOverrides: {
        root: {
          borderColor: colors.line,
          padding: "10px 12px",
          fontSize: 12.5,
          lineHeight: 1.55
        },
        head: {
          backgroundColor: colors.surfaceSunken,
          color: colors.ink,
          fontSize: 10,
          fontWeight: 600,
          letterSpacing: "0.075em",
          textTransform: "uppercase",
          whiteSpace: "nowrap",
          borderBottomColor: colors.lineStrong
        },
        body: { color: colors.inkSecondary }
      }
    },
    MuiTableRow: {
      styleOverrides: {
        root: {
          transition: "background-color 140ms ease",
          "&:hover": { backgroundColor: colors.surfaceHover }
        }
      }
    },
    MuiChip: {
      styleOverrides: {
        root: {
          height: 24,
          borderRadius: 6,
          fontSize: 11,
          fontWeight: 500,
          color: colors.inkSecondary,
          borderColor: colors.lineStrong,
          backgroundColor: "transparent"
        },
        sizeSmall: { height: 22, fontSize: 10.5 },
        label: { paddingInline: 8 }
      }
    },
    MuiTextField: {
      defaultProps: { size: "small", variant: "outlined" }
    },
    MuiOutlinedInput: {
      styleOverrides: {
        root: {
          borderRadius: 6,
          backgroundColor: colors.surface,
          fontSize: 13,
          "& .MuiOutlinedInput-notchedOutline": { borderColor: colors.line },
          "&:hover .MuiOutlinedInput-notchedOutline": { borderColor: colors.lineStrong },
          "&.Mui-focused": { boxShadow: `0 0 0 3px ${colors.primarySoft}` },
          "&.Mui-focused .MuiOutlinedInput-notchedOutline": {
            borderColor: colors.primary,
            borderWidth: 1
          }
        }
      }
    },
    MuiInputLabel: {
      styleOverrides: {
        root: { fontSize: 13, "&.Mui-focused": { color: colors.primary } }
      }
    },
    MuiSelect: {
      styleOverrides: { select: { fontSize: 13 } }
    },
    MuiMenu: {
      styleOverrides: {
        paper: {
          borderRadius: 8,
          border: `1px solid ${colors.line}`,
          boxShadow: liftedShadow,
          backgroundColor: colors.surface
        }
      }
    },
    MuiMenuItem: {
      styleOverrides: {
        root: { fontSize: 12.5, minHeight: 34 }
      }
    },
    MuiTabs: {
      styleOverrides: {
        root: { minHeight: 42 },
        indicator: { height: 2 }
      }
    },
    MuiTab: {
      styleOverrides: {
        root: {
          minHeight: 42,
          paddingInline: 12,
          fontSize: 12.5,
          fontWeight: 500,
          textTransform: "none",
          "&.Mui-selected": { fontWeight: 600 },
          "&.Mui-focusVisible": { outline: `2px solid ${colors.primary}`, outlineOffset: -2 }
        }
      }
    },
    MuiAlert: {
      styleOverrides: {
        root: {
          borderRadius: 9,
          border: `1px solid ${colors.line}`,
          alignItems: "flex-start",
          fontSize: 12.5,
          lineHeight: 1.65,
          backgroundColor: colors.surface,
          "&.MuiAlert-standard.MuiAlert-colorSuccess": {
            backgroundColor: colors.successSoft,
            borderColor: "rgba(47, 107, 80, 0.18)"
          },
          "&.MuiAlert-standard.MuiAlert-colorWarning": {
            backgroundColor: colors.warningSoft,
            borderColor: "rgba(138, 90, 22, 0.18)"
          },
          "&.MuiAlert-standard.MuiAlert-colorError": {
            backgroundColor: colors.errorSoft,
            borderColor: "rgba(168, 48, 34, 0.18)"
          },
          "&.MuiAlert-standard.MuiAlert-colorInfo": {
            backgroundColor: colors.navySoft,
            borderColor: "rgba(26, 58, 92, 0.14)"
          },
          "&.MuiAlert-filled": {
            color: colors.surface,
            backgroundColor: colors.ink,
            borderColor: "transparent",
            boxShadow: "0 8px 24px rgba(29, 27, 23, 0.18)",
            "& .MuiAlert-icon, & .MuiAlert-message": { color: "inherit" }
          },
          "&.MuiAlert-filled.MuiAlert-colorSuccess": { backgroundColor: colors.success },
          "&.MuiAlert-filled.MuiAlert-colorWarning": { backgroundColor: colors.warning },
          "&.MuiAlert-filled.MuiAlert-colorError": { backgroundColor: colors.error },
          "&.MuiAlert-filled.MuiAlert-colorInfo": { backgroundColor: colors.info }
        },
        icon: { marginTop: 2, marginRight: 10, padding: 0 },
        message: { padding: 0, width: "100%" }
      }
    },
    MuiDialog: {
      styleOverrides: {
        paper: {
          borderRadius: 14,
          border: `1px solid ${colors.line}`,
          boxShadow: liftedShadow,
          backgroundImage: "none"
        }
      }
    },
    MuiTooltip: {
      styleOverrides: {
        tooltip: {
          backgroundColor: colors.ink,
          color: colors.surface,
          fontSize: 11,
          borderRadius: 6,
          padding: "6px 9px"
        },
        arrow: { color: colors.ink }
      }
    },
    MuiLinearProgress: {
      styleOverrides: {
        root: { height: 4, borderRadius: 4, backgroundColor: colors.lineSoft },
        bar: { borderRadius: 4 }
      }
    },
    MuiDivider: {
      styleOverrides: { root: { borderColor: colors.line } }
    },
    MuiSkeleton: {
      styleOverrides: { root: { backgroundColor: colors.surfaceSunken, borderRadius: 4 } }
    },
    MuiSnackbarContent: {
      styleOverrides: {
        root: {
          backgroundColor: colors.ink,
          color: colors.surface,
          borderRadius: 8,
          border: `1px solid ${colors.lineStrong}`,
          boxShadow: "none",
          fontSize: 12.5
        }
      }
    },
    MuiBreadcrumbs: {
      styleOverrides: {
        separator: { color: colors.lineStrong, marginInline: 6 },
        li: { fontSize: 11 }
      }
    },
    MuiLink: {
      defaultProps: { underline: "hover" },
      styleOverrides: {
        root: {
          color: "inherit",
          textUnderlineOffset: "0.18em",
          textDecorationThickness: 1,
          "&:hover": { color: colors.primary }
        }
      }
    }
  }
});

const themed = theme as Theme & { fonts: { body: string; mono: string; display: string } };
themed.fonts = {
  body: fontFamily,
  mono: monoFamily,
  display: displayFamily
};

export default themed;
