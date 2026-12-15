import { useEffect, useRef, useState } from "react";
import { FitAddon } from "@xterm/addon-fit";
import { Terminal } from "@xterm/xterm";
import "@xterm/xterm/css/xterm.css";
import { Box, Button, Chip, Stack, Typography } from "@mui/material";

import { colors } from "../theme";
import { t } from "../i18n";


type TerminalStatus = "connecting" | "connected" | "closed" | "error";

export default function RuntimeTerminal({ runtimeName }: { runtimeName: string }) {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const [status, setStatus] = useState<TerminalStatus>("connecting");
  const [error, setError] = useState<string | null>(null);
  const [attempt, setAttempt] = useState(0);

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
      fontFamily: '"Roboto Mono", ui-monospace, SFMono-Regular, Consolas, monospace',
      fontSize: 13,
      lineHeight: 1.4,
      scrollback: 5000,
      theme: {
        background: "#14121a",
        foreground: "#f3efff",
        cursor: colors.primary,
        selectionBackground: "rgba(124, 77, 255, 0.35)"
      }
    });
    const fit = new FitAddon();
    terminal.loadAddon(fit);
    terminal.open(container);
    fit.fit();
    terminal.focus();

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
      fit.fit();
      send({ type: "resize", cols: terminal.cols, rows: terminal.rows });
    };

    socket.onopen = () => {
      if (!active) {
        return;
      }
      setStatus("connected");
      setError(null);
      terminal.write(`\u001b[32m${t("已连接 workspace terminal")}\u001b[0m\r\n`);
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
      terminal.write("\r\n\u001b[33mterminal closed\u001b[0m\r\n");
    };
    const dataDisposable = terminal.onData((data) => send({ type: "input", data }));

    const observer =
      typeof ResizeObserver !== "undefined"
        ? new ResizeObserver(() => resize())
        : null;
    observer?.observe(container);
    window.addEventListener("resize", resize);

    return () => {
      active = false;
      dataDisposable.dispose();
      observer?.disconnect();
      window.removeEventListener("resize", resize);
      socket.close();
      terminal.dispose();
    };
  }, [runtimeName, attempt]);

  return (
    <Box>
      <Stack
        direction="row"
        spacing={1}
        sx={{ alignItems: "center", justifyContent: "space-between", mb: 1 }}
      >
        <Stack direction="row" spacing={1} sx={{ alignItems: "center" }}>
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
          />
          <Typography variant="caption" color="text.secondary">
            {runtimeName} · /workspace
          </Typography>
        </Stack>
        <Button size="small" variant="outlined" onClick={() => setAttempt((value) => value + 1)}>
          {t("重新连接")}</Button>
      </Stack>
      {error ? (
        <Typography variant="body2" color="error" sx={{ mb: 1 }}>
          {error}
        </Typography>
      ) : null}
      <Box
        ref={containerRef}
        sx={{
          minHeight: 360,
          p: 1,
          borderRadius: 1,
          backgroundColor: "#14121a",
          overflow: "hidden",
          "& .xterm": { height: "100%" }
        }}
      />
      <Typography variant="caption" color="text.secondary" sx={{ display: "block", mt: 1 }}>
        {t("终端在 workspace 容器内运行，可直接创建")}{" "}<span className="mono">.venv</span>{t("、安装依赖和运行 CLI。")}</Typography>
      <Typography variant="caption" color="text.secondary" sx={{ display: "block", mt: 0.5 }}>
        {t("建议使用")}{" "}<span className="mono">python -m venv --system-site-packages .venv</span>{t("，否则需要先在 venv 中安装 SDK 依赖。")}</Typography>
    </Box>
  );
}
