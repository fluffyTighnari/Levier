import { useEffect, useRef, useState } from "react";
import { DarkModeOutlined, LightModeOutlined } from "@mui/icons-material";
import { FitAddon } from "@xterm/addon-fit";
import { Terminal } from "@xterm/xterm";
import type { ITheme } from "@xterm/xterm";
import "@xterm/xterm/css/xterm.css";
import { Box, Button, Chip, IconButton, Stack, Tooltip, Typography } from "@mui/material";
import { useTheme } from "@mui/material/styles";

import { colors } from "../theme";
import { t } from "../i18n";

type TerminalStatus = "connecting" | "connected" | "closed" | "error";
type TerminalThemeMode = "paper" | "dark";

const TERMINAL_THEME_KEY = "levier-runtime-terminal-theme";

function storedTheme(): TerminalThemeMode {
  if (typeof window === "undefined") {
    return "paper";
  }
  try {
    return window.localStorage.getItem(TERMINAL_THEME_KEY) === "dark" ? "dark" : "paper";
  } catch {
    return "paper";
  }
}

function paletteFor(mode: TerminalThemeMode): ITheme {
  if (mode === "dark") {
    return {
      background: colors.terminal,
      foreground: colors.terminalInk,
      cursor: colors.terminalAccent,
      cursorAccent: colors.terminal,
      selectionBackground: "rgba(231, 176, 155, 0.28)",
      black: "#3a3530",
      red: "#f08a7a",
      green: "#8fc7a5",
      yellow: "#e8c27c",
      blue: "#8fb3d9",
      magenta: "#d3a6dc",
      cyan: "#8fc9d1",
      white: "#f3eee5",
      brightBlack: "#8f8678",
      brightRed: "#ffab9c",
      brightGreen: "#acd8bd",
      brightYellow: "#f2d395",
      brightBlue: "#aac7e6",
      brightMagenta: "#e4bde9",
      brightCyan: "#a9dbe2",
      brightWhite: "#fffaf2"
    };
  }
  return {
    background: colors.surfaceSunken,
    foreground: colors.ink,
    cursor: colors.primary,
    cursorAccent: colors.surfaceSunken,
    selectionBackground: "rgba(164, 71, 44, 0.2)",
    black: colors.ink,
    red: colors.error,
    green: colors.success,
    yellow: colors.warning,
    blue: colors.navy,
    magenta: "#7a3e7f",
    cyan: "#2c6e7a",
    white: colors.lineStrong,
    brightBlack: colors.inkMuted,
    brightRed: "#c2412d",
    brightGreen: "#3d8464",
    brightYellow: "#a57222",
    brightBlue: "#28527a",
    brightMagenta: "#96509b",
    brightCyan: "#3b8794",
    brightWhite: colors.surface
  };
}

export default function RuntimeTerminal({
  runtimeName,
  height = 320
}: {
  runtimeName: string;
  height?: number | string;
}) {
  const theme = useTheme();
  const containerRef = useRef<HTMLDivElement | null>(null);
  const terminalRef = useRef<Terminal | null>(null);
  const [status, setStatus] = useState<TerminalStatus>("connecting");
  const [error, setError] = useState<string | null>(null);
  const [attempt, setAttempt] = useState(0);
  const [themeMode, setThemeMode] = useState<TerminalThemeMode>(storedTheme);

  useEffect(() => {
    try {
      window.localStorage.setItem(TERMINAL_THEME_KEY, themeMode);
    } catch {
      // Local persistence is optional.
    }
    if (terminalRef.current) {
      terminalRef.current.options.theme = paletteFor(themeMode);
    }
  }, [themeMode]);

  useEffect(() => {
    const container = containerRef.current;
    if (!container) {
      return;
    }
    if (typeof WebSocket === "undefined") {
      setStatus("error");
      setError(t("当前环境不支持 WebSocket。"));
      return;
    }
    let active = true;

    const terminal = new Terminal({
      cursorBlink: true,
      convertEol: false,
      fontFamily: theme.fonts.mono,
      fontSize: 13,
      lineHeight: 1.45,
      scrollback: 5000,
      theme: paletteFor(themeMode)
    });
    terminalRef.current = terminal;
    const fit = new FitAddon();
    terminal.loadAddon(fit);
    terminal.open(container);

    const protocol = window.location.protocol === "https:" ? "wss:" : "ws:";
    const query = `cols=${terminal.cols}&rows=${terminal.rows}`;
    const socket = new WebSocket(
      `${protocol}//${window.location.host}/admin/runtimes/${encodeURIComponent(runtimeName)}/workspace/terminal?${query}`
    );
    setStatus("connecting");
    setError(null);

    const send = (payload: unknown) => {
      if (socket.readyState === WebSocket.OPEN) {
        socket.send(JSON.stringify(payload));
      }
    };
    const resize = () => {
      if (!active || !container.isConnected || container.clientWidth === 0 || container.clientHeight === 0) {
        return;
      }
      try {
        fit.fit();
      } catch {
        return;
      }
      send({ type: "resize", cols: terminal.cols, rows: terminal.rows });
    };

    socket.onopen = () => {
      if (!active) {
        return;
      }
      setStatus("connected");
      setError(null);
      terminal.write(`\u001b[2m${t("已连接 workspace terminal")}\u001b[0m\r\n`);
      resize();
    };
    socket.onmessage = (event) => {
      if (!active) {
        return;
      }
      try {
        const frame = JSON.parse(String(event.data)) as { type?: string; data?: string };
        if (frame.type === "output" && typeof frame.data === "string") {
          terminal.write(frame.data);
        } else if (frame.type === "error" && frame.data) {
          terminal.write(`\r\n\u001b[31m${frame.data}\u001b[0m\r\n`);
        }
      } catch {
        terminal.write(String(event.data));
      }
    };
    socket.onerror = () => {
      if (!active) {
        return;
      }
      setStatus("error");
      setError(t("终端连接失败。"));
    };
    socket.onclose = () => {
      if (!active) {
        return;
      }
      setStatus("closed");
      terminal.write(`\r\n\u001b[33m${t("终端已断开")}\u001b[0m\r\n`);
    };
    const dataDisposable = terminal.onData((data) => send({ type: "input", data }));

    const observer =
      typeof ResizeObserver !== "undefined"
        ? new ResizeObserver(() => resize())
        : null;
    observer?.observe(container);
    window.addEventListener("resize", resize);
    // The terminal can mount while the dock is collapsed; fit once visible.
    const frame = window.requestAnimationFrame(resize);

    return () => {
      active = false;
      window.cancelAnimationFrame(frame);
      dataDisposable.dispose();
      observer?.disconnect();
      window.removeEventListener("resize", resize);
      socket.close();
      terminal.dispose();
      terminalRef.current = null;
    };
    // themeMode is handled by the dedicated theme effect; reconnecting on a
    // colour change would destroy the shell session.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [runtimeName, attempt]);

  const palette = paletteFor(themeMode);
  const fillsHeight = typeof height === "string";

  return (
    <Box
      sx={{
        display: "flex",
        flexDirection: "column",
        height: fillsHeight ? height : undefined,
        minHeight: 0
      }}
    >
      <Stack
        direction="row"
        spacing={1}
        sx={{ alignItems: "center", justifyContent: "space-between", flexShrink: 0, mb: 0.75 }}
      >
        <Stack direction="row" spacing={1} sx={{ alignItems: "center", minWidth: 0 }}>
          <Chip
            size="small"
            color={status === "connected" ? "success" : status === "error" ? "error" : "default"}
            label={
              status === "connected"
                ? t("已连接")
                : status === "connecting"
                  ? t("连接中…")
                  : status === "closed"
                    ? t("已断开")
                    : t("连接失败")
            }
            sx={{ height: 20, fontSize: 10.5 }}
          />
          <Typography variant="caption" color="text.secondary" noWrap>
            {runtimeName} · /workspace
          </Typography>
        </Stack>
        <Stack direction="row" spacing={0.5} sx={{ alignItems: "center", flexShrink: 0 }}>
          <Tooltip title={themeMode === "paper" ? t("切换为深色终端") : t("切换为浅色终端")}>
            <IconButton
              size="small"
              aria-label={t("切换终端主题")}
              onClick={() => setThemeMode((mode) => (mode === "paper" ? "dark" : "paper"))}
              sx={{ width: 26, height: 26, color: colors.inkMuted }}
            >
              {themeMode === "paper" ? (
                <DarkModeOutlined sx={{ fontSize: 15 }} />
              ) : (
                <LightModeOutlined sx={{ fontSize: 15 }} />
              )}
            </IconButton>
          </Tooltip>
          <Button
            size="small"
            variant="outlined"
            onClick={() => setAttempt((value) => value + 1)}
            sx={{ height: 26, minWidth: 0, px: 1, fontSize: 11 }}
          >
            {t("重新连接")}
          </Button>
        </Stack>
      </Stack>
      {error ? (
        <Typography variant="caption" color="error" sx={{ mb: 0.5, flexShrink: 0 }}>
          {error}
        </Typography>
      ) : null}
      <Box
        ref={containerRef}
        sx={{
          flex: fillsHeight ? 1 : undefined,
          height: fillsHeight ? undefined : height,
          minHeight: 0,
          p: 0.75,
          borderRadius: 1.25,
          border: `1px solid ${themeMode === "paper" ? colors.line : colors.terminal}`,
          backgroundColor: palette.background,
          overflow: "hidden",
          "& .xterm": { height: "100%" },
          "& .xterm-viewport": { backgroundColor: `${palette.background} !important` }
        }}
      />
    </Box>
  );
}
