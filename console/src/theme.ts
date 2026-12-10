import { createTheme } from "@mui/material/styles";
import type { Theme, ThemeOptions } from "@mui/material/styles";

declare module "@mui/material/styles" {
  interface Theme {
    fonts: { body: string; mono: string };
  }
  interface ThemeOptions {
    fonts?: { body: string; mono: string };
  }
}

// Material light palette from the supplied style reference, with the primary
// violet lifted from #6200ee to #7c4dff so it reads lighter on white.
export const colors = {
  primary: "#7c4dff",
  primaryLight: "#b39dff",
  primaryDark: "#6a3ff0",
  primarySoft: "rgba(124, 77, 255, 0.08)",
  primarySoftStrong: "rgba(124, 77, 255, 0.14)",
  secondary: "#03dac6",
  secondaryInk: "#00332c",
  error: "#ff0266",
  warning: "#ffde03",
  success: "#00c853",
  rust: "#c12700",
  info: "#03a9f4",
  ink: "#1d1b20",
  inkSecondary: "#5f5a66",
  inkMuted: "#79747e",
  disabled: "#9e9e9e",
  line: "#e0e0e0",
  lineSoft: "#eeeeee",
  canvas: "#ffffff",
  surface: "#ffffff",
  surfaceSunken: "#fafafa",
  surfaceHover: "#f5f5f5"
} as const;

const elevation1 = "0 1px 3px rgba(0, 0, 0, 0.12), 0 1px 2px rgba(0, 0, 0, 0.24)";
const elevation2 = "0 3px 6px rgba(0, 0, 0, 0.16), 0 3px 6px rgba(0, 0, 0, 0.23)";
const elevation4 = "0 10px 20px rgba(0, 0, 0, 0.19), 0 6px 6px rgba(0, 0, 0, 0.23)";
const elevation8 = "0 14px 28px rgba(0, 0, 0, 0.25), 0 10px 10px rgba(0, 0, 0, 0.22)";

export const shadows = [
  "none",
  elevation1,
  elevation2,
  elevation4,
  elevation4,
  elevation4,
  elevation4,
  elevation8,
  elevation8,
  elevation8,
  elevation8,
  elevation8,
  elevation8,
  elevation8,
  elevation8,
  elevation8,
  elevation8,
  elevation8,
  elevation8,
  elevation8,
  elevation8,
  elevation8,
  elevation8,
  elevation8,
  elevation8
] as ThemeOptions["shadows"];

const fontFamily = [
  "Roboto",
  "\"Helvetica Neue\"",
  "\"Noto Sans SC\"",
  "\"PingFang SC\"",
  "\"Microsoft YaHei\"",
  "Arial",
  "sans-serif"
].join(", ");

const monoFamily = [
  "\"Roboto Mono\"",
  "ui-monospace",
  "\"Cascadia Mono\"",
  "\"SFMono-Regular\"",
  "Consolas",
  "monospace"
].join(", ");

const theme = createTheme({
  palette: {
    mode: "light",
    primary: {
      main: colors.primary,
      light: colors.primaryLight,
      dark: colors.primaryDark,
      contrastText: "#ffffff"
    },
    secondary: {
      main: colors.secondary,
      contrastText: colors.secondaryInk
    },
    error: { main: colors.error },
    warning: { main: colors.warning, contrastText: colors.ink },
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
      focus: colors.primarySoftStrong
    }
  },
  shape: { borderRadius: 4 },
  spacing: 8,
  shadows,
  typography: {
    fontFamily,
    fontWeightLight: 300,
    fontWeightRegular: 400,
    fontWeightMedium: 500,
    fontWeightBold: 700,
    h1: { fontSize: 34, fontWeight: 400, lineHeight: 1.2, letterSpacing: 0 },
    h2: { fontSize: 24, fontWeight: 400, lineHeight: 1.25, letterSpacing: 0 },
    h3: { fontSize: 20, fontWeight: 500, lineHeight: 1.3, letterSpacing: 0 },
    h4: { fontSize: 20, fontWeight: 500, lineHeight: 1.3, letterSpacing: 0 },
    h5: { fontSize: 16, fontWeight: 500, lineHeight: 1.4, letterSpacing: 0 },
    h6: { fontSize: 14, fontWeight: 500, lineHeight: 1.5, letterSpacing: 0 },
    body1: { fontSize: 14, lineHeight: 1.5, letterSpacing: 0 },
    body2: { fontSize: 13, lineHeight: 1.5, letterSpacing: 0 },
    button: { fontSize: 14, fontWeight: 500, lineHeight: 1.2, letterSpacing: "0.04em", textTransform: "uppercase" },
    caption: { fontSize: 12, lineHeight: 1.4, letterSpacing: 0 },
    overline: { fontSize: 12, fontWeight: 500, lineHeight: 1.4, letterSpacing: "0.08em", textTransform: "uppercase" }
  },
  components: {
    MuiCssBaseline: {
      styleOverrides: {
        body: {
          backgroundColor: colors.canvas,
          color: colors.ink,
          fontFamily,
          WebkitFontSmoothing: "antialiased",
          textRendering: "optimizeLegibility"
        },
        "code, pre, kbd, samp": { fontFamily: monoFamily },
        "::selection": { backgroundColor: colors.primary, color: "#ffffff" },
        ":focus-visible": { outline: `2px solid ${colors.primary}`, outlineOffset: 2 },
        "@media (prefers-reduced-motion: reduce)": {
          "*, *::before, *::after": {
            animationDuration: "0.01ms !important",
            animationIterationCount: "1 !important",
            transitionDuration: "0.01ms !important"
          }
        }
      }
    },
    MuiPaper: {
      styleOverrides: {
        rounded: { borderRadius: 4 }
      }
    },
    MuiCard: {
      defaultProps: { elevation: 1 },
      styleOverrides: {
        root: {
          borderRadius: 4,
          transition: "box-shadow 250ms cubic-bezier(0.4, 0, 0.2, 1)",
          "&:hover": { boxShadow: elevation4 }
        }
      }
    },
    MuiCardContent: {
      styleOverrides: {
        root: { padding: 16, "&:last-child": { paddingBottom: 16 } }
      }
    },
    MuiButton: {
      defaultProps: { disableElevation: false },
      styleOverrides: {
        root: {
          borderRadius: 4,
          minHeight: 40,
          padding: "10px 24px",
          fontWeight: 500,
          letterSpacing: "0.04em",
          transition:
            "background-color 250ms cubic-bezier(0.4, 0, 0.2, 1), box-shadow 250ms cubic-bezier(0.4, 0, 0.2, 1), transform 120ms cubic-bezier(0.4, 0, 0.2, 1)",
          "&:active": { transform: "scale(0.98)" }
        },
        sizeSmall: { minHeight: 32, padding: "6px 16px", fontSize: 13 },
        contained: {
          boxShadow: elevation2,
          "&:hover": { backgroundColor: colors.primaryDark, boxShadow: elevation4 },
          "&:active": { boxShadow: elevation8 }
        },
        outlined: {
          borderColor: colors.line,
          "&:hover": { borderColor: colors.primary, backgroundColor: colors.primarySoft }
        }
      }
    },
    MuiIconButton: {
      styleOverrides: {
        root: {
          borderRadius: 4,
          transition: "background-color 250ms cubic-bezier(0.4, 0, 0.2, 1), color 250ms",
          "&:hover": { backgroundColor: colors.primarySoft, color: colors.primary }
        }
      }
    },
    MuiFab: {
      defaultProps: { color: "primary" },
      styleOverrides: {
        root: {
          width: 56,
          height: 56,
          borderRadius: 999,
          boxShadow: elevation4,
          transition: "box-shadow 250ms cubic-bezier(0.4, 0, 0.2, 1), background-color 250ms",
          "&:hover": { boxShadow: elevation8 },
          "&:active": { transform: "scale(0.96)" }
        }
      }
    },
    MuiAppBar: {
      defaultProps: { elevation: 0, color: "inherit" },
      styleOverrides: {
        root: {
          backgroundColor: colors.surface,
          color: colors.ink,
          borderBottom: `1px solid ${colors.line}`
        }
      }
    },
    MuiToolbar: {
      styleOverrides: {
        root: { minHeight: 64, paddingInline: 24 }
      }
    },
    MuiDrawer: {
      styleOverrides: {
        paper: {
          backgroundColor: colors.surface,
          borderRight: `1px solid ${colors.line}`,
          backgroundImage: "none"
        }
      }
    },
    MuiListItemButton: {
      styleOverrides: {
        root: {
          minHeight: 44,
          borderRadius: 4,
          marginInline: 8,
          color: colors.inkSecondary,
          transition: "background-color 250ms cubic-bezier(0.4, 0, 0.2, 1), color 250ms",
          "&:hover": { backgroundColor: colors.surfaceHover, color: colors.ink },
          "&.Mui-selected": {
            backgroundColor: colors.primarySoft,
            color: colors.primary,
            "&:hover": { backgroundColor: colors.primarySoftStrong }
          }
        }
      }
    },
    MuiListItemIcon: {
      styleOverrides: {
        root: { minWidth: 40, color: "inherit" }
      }
    },
    MuiListItemText: {
      styleOverrides: {
        primary: { fontSize: 14, fontWeight: 500 }
      }
    },
    MuiTableCell: {
      styleOverrides: {
        root: {
          borderColor: colors.line,
          padding: "12px 16px",
          fontSize: 14
        },
        head: {
          backgroundColor: colors.surfaceSunken,
          color: colors.inkSecondary,
          fontSize: 12,
          fontWeight: 500,
          letterSpacing: "0.08em",
          textTransform: "uppercase",
          whiteSpace: "nowrap",
          borderBottomColor: colors.line
        },
        body: { color: colors.ink }
      }
    },
    MuiTableRow: {
      styleOverrides: {
        root: {
          transition: "background-color 150ms ease",
          "&:hover": { backgroundColor: colors.surfaceHover }
        }
      }
    },
    MuiChip: {
      styleOverrides: {
        root: { borderRadius: 999, fontWeight: 500, fontSize: 12 },
        sizeSmall: { height: 24, fontSize: 12 },
        label: { paddingInline: 10 }
      }
    },
    MuiTextField: {
      defaultProps: { size: "small", variant: "outlined" }
    },
    MuiOutlinedInput: {
      styleOverrides: {
        root: {
          borderRadius: 4,
          backgroundColor: colors.surface,
          fontSize: 14,
          transition: "box-shadow 250ms cubic-bezier(0.4, 0, 0.2, 1)",
          "& .MuiOutlinedInput-notchedOutline": { borderColor: "#9e9e9e" },
          "&:hover .MuiOutlinedInput-notchedOutline": { borderColor: colors.inkSecondary },
          "&.Mui-focused": { boxShadow: "0 0 0 4px rgba(124, 77, 255, 0.12)" },
          "&.Mui-focused .MuiOutlinedInput-notchedOutline": {
            borderColor: colors.primary,
            borderWidth: 2
          }
        }
      }
    },
    MuiInputLabel: {
      styleOverrides: {
        root: { fontSize: 14, "&.Mui-focused": { color: colors.primary } }
      }
    },
    MuiSelect: {
      styleOverrides: { select: { fontSize: 14 } }
    },
    MuiMenu: {
      styleOverrides: {
        paper: {
          borderRadius: 4,
          border: `1px solid ${colors.line}`,
          boxShadow: elevation4
        }
      }
    },
    MuiMenuItem: {
      styleOverrides: {
        root: { fontSize: 14, minHeight: 40 }
      }
    },
    MuiTabs: {
      styleOverrides: {
        root: { minHeight: 48 },
        indicator: { height: 2 }
      }
    },
    MuiTab: {
      styleOverrides: {
        root: {
          minHeight: 48,
          paddingInline: 16,
          fontSize: 13,
          fontWeight: 500,
          letterSpacing: "0.04em",
          textTransform: "uppercase",
          "&.Mui-selected": { fontWeight: 500 }
        }
      }
    },
    MuiAlert: {
      styleOverrides: {
        root: { borderRadius: 4, alignItems: "flex-start" },
        message: { fontSize: 14, paddingTop: 2 }
      }
    },
    MuiDialog: {
      styleOverrides: {
        paper: { borderRadius: 4, boxShadow: elevation8 }
      }
    },
    MuiTooltip: {
      styleOverrides: {
        tooltip: {
          backgroundColor: "#323232",
          fontSize: 12,
          borderRadius: 4,
          padding: "6px 10px"
        },
        arrow: { color: "#323232" }
      }
    },
    MuiLinearProgress: {
      styleOverrides: {
        root: { height: 6, borderRadius: 3, backgroundColor: colors.lineSoft },
        bar: { borderRadius: 3 }
      }
    },
    MuiDivider: {
      styleOverrides: { root: { borderColor: colors.line } }
    },
    MuiSkeleton: {
      styleOverrides: { root: { backgroundColor: "#f0f0f0", borderRadius: 4 } }
    },
    MuiSnackbarContent: {
      styleOverrides: {
        root: {
          backgroundColor: "#323232",
          color: "#ffffff",
          borderRadius: 4,
          boxShadow: elevation4,
          fontSize: 14
        }
      }
    }
  }
});

const themed = theme as Theme & { fonts: { body: string; mono: string } };
themed.fonts = {
  body: fontFamily,
  mono: monoFamily
};

export default themed;
