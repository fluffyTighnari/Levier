import { useEffect, useState } from "react";
import {
  Box,
  Button,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Stack,
  Typography
} from "@mui/material";

import { getJSON, queryString } from "../api/client";
import type { ManagedProcessLog, ManagedProcessLogsResponse } from "../api/types";
import { colors } from "../theme";
import { t } from "../i18n";


interface RunnerLogsDialogProps {
  open: boolean;
  runnerID: string;
  name: string;
  onClose: () => void;
}

function lineColor(line: ManagedProcessLog): string {
  if (line.stream === "stderr") {
    return colors.error;
  }
  return "text.primary";
}

export default function RunnerLogsDialog({ open, runnerID, name, onClose }: RunnerLogsDialogProps) {
  const [logs, setLogs] = useState<ManagedProcessLog[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    if (!open || !runnerID || !name) {
      return;
    }
    let active = true;
    const load = async () => {
      setLoading(true);
      try {
        const result = await getJSON<ManagedProcessLogsResponse>(
          `/admin/managed-processes/${encodeURIComponent(name)}/logs${queryString({
            runner_id: runnerID,
            limit: 800
          })}`
        );
        if (active) {
          setLogs(result.logs);
          setError(null);
        }
      } catch (err) {
        if (active) {
          setError(err instanceof Error ? err.message : t("读取进程日志失败"));
        }
      } finally {
        if (active) {
          setLoading(false);
        }
      }
    };
    void load();
    const timer = window.setInterval(() => void load(), 2500);
    return () => {
      active = false;
      window.clearInterval(timer);
    };
  }, [open, runnerID, name]);

  return (
    <Dialog open={open} onClose={onClose} fullWidth maxWidth="md">
      <DialogTitle>
        <Stack direction="row" spacing={0} sx={{ alignItems: "center" }}>
          <span>{t("进程日志：")}{name}</span>
        </Stack>
        <Typography component="div" variant="caption" color="text.secondary" className="mono">
          runner {runnerID}
        </Typography>
      </DialogTitle>
      <DialogContent dividers>
        {error ? (
          <Typography variant="body2" color="error">
            {error}
          </Typography>
        ) : null}
        {logs.length === 0 && !loading ? (
          <Typography variant="body2" color="text.secondary">
            {t("暂无日志。进程启动后 stdout/stderr 会出现在这里。")}</Typography>
        ) : (
          <Box
            component="pre"
            aria-label={t("进程日志")}
            sx={{
              m: 0,
              p: 1.5,
              maxHeight: 480,
              overflow: "auto",
              borderRadius: 1,
              backgroundColor: colors.canvas,
              fontFamily: '"Roboto Mono", monospace',
              fontSize: 12,
              lineHeight: 1.55
            }}
          >
            {logs.map((line) => (
              <Box
                component="span"
                key={line.seq}
                sx={{ display: "block", color: lineColor(line) }}
              >
                <Box component="span" sx={{ color: "text.disabled", mr: 1 }}>
                  {new Date(line.ts).toLocaleTimeString()}
                </Box>
                {line.line}
              </Box>
            ))}
          </Box>
        )}
        {loading ? (
          <Stack direction="row" spacing={1} sx={{ alignItems: "center", mt: 1 }}>
            <CircularProgress size={14} />
            <Typography variant="caption" color="text.secondary">
              {t("刷新中…")}</Typography>
          </Stack>
        ) : null}
        <Typography variant="caption" color="text.secondary" sx={{ display: "block", mt: 1 }}>
          {t("日志为脱敏后的有界尾部（最多保留最近 2000 行）；stderr 用红色显示。")}</Typography>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>{t("关闭")}</Button>
      </DialogActions>
    </Dialog>
  );
}
