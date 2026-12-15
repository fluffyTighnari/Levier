import { useEffect, useRef, useState } from "react";
import {
  Alert,
  Box,
  Button,
  Checkbox,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControlLabel,
  Stack,
  TextField,
  Typography
} from "@mui/material";

import { getJSON, postJSON } from "../api/client";
import type { RuntimeEnvTask } from "../api/types";
import { colors } from "../theme";
import { t } from "../i18n";


export default function RuntimeVenvDialog({
  open,
  runtimeName,
  onClose,
  onCompleted,
  autoStart = false,
  initialRequirements = "requirements.txt"
}: {
  open: boolean;
  runtimeName: string;
  onClose: () => void;
  onCompleted?: (task: RuntimeEnvTask) => void;
  autoStart?: boolean;
  initialRequirements?: string;
}) {
  const [requirements, setRequirements] = useState(initialRequirements);
  const [recreate, setRecreate] = useState(false);
  const [task, setTask] = useState<RuntimeEnvTask | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [starting, setStarting] = useState(false);
  const timerRef = useRef<number | undefined>(undefined);
  const completedRef = useRef<string>("");
  const autoStartedRef = useRef<string>("");
  const running = task?.status === "queued" || task?.status === "running";

  const stopPolling = () => {
    if (timerRef.current !== undefined) {
      window.clearInterval(timerRef.current);
      timerRef.current = undefined;
    }
  };

  const loadTask = async (taskID: string) => {
    try {
      const next = await getJSON<RuntimeEnvTask>(
        `/admin/runtime-env-tasks/${encodeURIComponent(taskID)}`
      );
      setTask(next);
      if (next.status === "completed" || next.status === "failed") {
        stopPolling();
        if (next.status === "completed" && completedRef.current !== next.task_id) {
          completedRef.current = next.task_id;
          onCompleted?.(next);
        }
      }
    } catch (loadError) {
      stopPolling();
      setError(loadError instanceof Error ? loadError.message : t("读取环境任务失败"));
    }
  };

  const start = async () => {
    autoStartedRef.current = runtimeName;
    setStarting(true);
    setError(null);
    setTask(null);
    completedRef.current = "";
    stopPolling();
    try {
      const created = await postJSON<RuntimeEnvTask>(
        `/admin/runtimes/${encodeURIComponent(runtimeName)}/workspace/venv`,
        { requirements_path: requirements.trim(), recreate }
      );
      setTask(created);
      void loadTask(created.task_id);
      timerRef.current = window.setInterval(() => void loadTask(created.task_id), 1000);
    } catch (startError) {
      setError(startError instanceof Error ? startError.message : t("创建环境任务失败"));
    } finally {
      setStarting(false);
    }
  };

  useEffect(() => {
    return () => stopPolling();
  }, []);

  useEffect(() => {
    if (!open) {
      return;
    }
    setError(null);
  }, [open]);

  useEffect(() => {
    setTask(null);
    setError(null);
    setRequirements(initialRequirements);
    setRecreate(false);
    completedRef.current = "";
    autoStartedRef.current = "";
    stopPolling();
  }, [runtimeName, initialRequirements]);

  useEffect(() => {
    if (!open || !autoStart || !runtimeName || autoStartedRef.current === runtimeName) {
      return;
    }
    void start();
    // start is intentionally not a dependency; it is recreated each render.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, autoStart, runtimeName]);

  return (
    <Dialog open={open} onClose={onClose} maxWidth="md" fullWidth>
      <DialogTitle>{t("初始化 Python 环境")}</DialogTitle>
      <DialogContent dividers>
        <Stack spacing={2}>
          <Alert severity="info">
            {t("Runtime 镜像已内置")}{" "}<span className="mono">levier</span> {t("和")}{" "}
            <span className="mono">levier_runtime</span>{t("。这里的")}{" "}
            <span className="mono">.venv</span> {t("只用于额外依赖；创建后需要重启 Runtime\n            容器，运行入口才会切换到")}{" "}<span className="mono">.venv/bin/python</span>.
          </Alert>
          <TextField
            fullWidth
            label={t("requirements 路径")}
            value={requirements}
            onChange={(event) => setRequirements(event.target.value)}
            disabled={running}
            helperText={t("相对于 workspace；文件不存在时只创建 .venv，不安装依赖。")}
          />
          <FormControlLabel
            control={
              <Checkbox
                checked={recreate}
                onChange={(event) => setRecreate(event.target.checked)}
                disabled={running}
              />
            }
            label={t("重建现有 .venv（--clear）")}
          />
          {error ? <Alert severity="error">{error}</Alert> : null}
          {task ? (
            <Alert
              severity={
                task.status === "completed" ? "success" : task.status === "failed" ? "error" : "info"
              }
            >
              <Typography variant="body2" component="div">
                {t("状态：")}{task.status}
                {task.error ? ` · ${task.error}` : ""}
              </Typography>
              {task.output ? (
                <Box
                  component="pre"
                  sx={{
                    mt: 1,
                    mb: 0,
                    p: 1.25,
                    maxHeight: 280,
                    overflow: "auto",
                    borderRadius: 1,
                    backgroundColor: colors.surfaceSunken,
                    fontFamily: (theme) => theme.fonts.mono,
                    fontSize: 11.5,
                    lineHeight: 1.6,
                    whiteSpace: "pre-wrap"
                  }}
                >
                  {task.output}
                </Box>
              ) : null}
            </Alert>
          ) : null}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>{t("关闭")}</Button>
        <Button variant="contained" disabled={starting || running} onClick={() => void start()}>
          {running ? t("初始化中…") : t("开始初始化")}
        </Button>
      </DialogActions>
    </Dialog>
  );
}
