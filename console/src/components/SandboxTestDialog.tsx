import { useEffect, useRef, useState } from "react";
import {
  Alert,
  Box,
  Button,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  FormControlLabel,
  Radio,
  RadioGroup,
  Stack,
  TextField,
  Typography
} from "@mui/material";

import { getJSON, postJSON } from "../api/client";
import type {
  AdminRuntimeRevisionView,
  AdminSandboxTaskView,
  SandboxTaskRequest
} from "../api/types";
import { ErrorState, LoadingState } from "./AsyncState";
import { colors } from "../theme";
import { t } from "../i18n";


interface SandboxTestDialogProps {
  open: boolean;
  runtimeName: string;
  revision: AdminRuntimeRevisionView | null;
  onClose: () => void;
}

type TestMode = "static" | "docker";

const DEFAULT_COMMAND =
  `python -c "import py_compile; py_compile.compile('app.py', cfile='/tmp/app.pyc', doraise=True)"`;

function splitCommand(value: string): string[] {
  const args: string[] = [];
  const pattern = /"([^"]*)"|'([^']*)'|(\S+)/g;
  let match: RegExpExecArray | null;
  while ((match = pattern.exec(value)) !== null) {
    args.push(match[1] ?? match[2] ?? match[3] ?? "");
  }
  return args;
}

function taskStatus(task: AdminSandboxTaskView | null) {
  switch (task?.status) {
    case "queued":
      return <Chip size="small" label={t("排队中")} color="info" variant="outlined" />;
    case "running":
      return <Chip size="small" label={t("执行中")} color="warning" />;
    case "completed":
      return <Chip size="small" label={t("已完成")} color="success" />;
    case "failed":
      return <Chip size="small" label={t("执行失败")} color="error" />;
    default:
      return null;
  }
}

function modeLabel(mode?: string) {
  switch (mode) {
    case "docker":
      return t("Docker 沙箱");
    case "static":
      return t("静态检查");
    case "unsupported":
      return t("不支持");
    default:
      return mode ?? "—";
  }
}

export default function SandboxTestDialog({
  open,
  runtimeName,
  revision,
  onClose
}: SandboxTestDialogProps) {
  const [mode, setMode] = useState<TestMode>("static");
  const [image, setImage] = useState("python:3.12-slim");
  const [command, setCommand] = useState(DEFAULT_COMMAND);
  const [timeoutSeconds, setTimeoutSeconds] = useState("30");
  const [memoryMB, setMemoryMB] = useState("256");
  const [cpus, setCpus] = useState("0.5");
  const [pids, setPids] = useState("128");
  const [task, setTask] = useState<AdminSandboxTaskView | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [waitingLong, setWaitingLong] = useState(false);
  const timerRef = useRef<number | undefined>(undefined);

  useEffect(() => {
    if (!open) {
      setTask(null);
      setError(null);
      setWaitingLong(false);
      setSubmitting(false);
    }
  }, [open]);

  useEffect(() => {
    if (!task || (task.status !== "queued" && task.status !== "running")) {
      if (timerRef.current !== undefined) {
        window.clearTimeout(timerRef.current);
        timerRef.current = undefined;
      }
      return;
    }
    let active = true;
    const poll = async () => {
      try {
        const next = await getJSON<AdminSandboxTaskView>(
          `/admin/sandbox-tasks/${encodeURIComponent(task.task_id)}`
        );
        if (!active) {
          return;
        }
        setTask(next);
        setError(null);
        setWaitingLong(false);
        if (next.status === "queued" || next.status === "running") {
          timerRef.current = window.setTimeout(() => void poll(), 1000);
        }
      } catch (caught) {
        if (!active) {
          return;
        }
        setError(caught instanceof Error ? caught.message : t("查询测试任务失败"));
        timerRef.current = window.setTimeout(() => void poll(), 2000);
      }
    };
    timerRef.current = window.setTimeout(() => void poll(), 800);
    window.setTimeout(() => {
      if (active) {
        setWaitingLong(true);
      }
    }, 10000);
    return () => {
      active = false;
      if (timerRef.current !== undefined) {
        window.clearTimeout(timerRef.current);
        timerRef.current = undefined;
      }
    };
  }, [task?.task_id, task?.status]);

  const submit = async () => {
    if (!revision) {
      return;
    }
    setSubmitting(true);
    setError(null);
    setTask(null);
    setWaitingLong(false);
    try {
      const timeoutMS = Math.max(1, Number(timeoutSeconds) || 30) * 1000;
      const request: SandboxTaskRequest = { mode, timeout_ms: timeoutMS };
      if (mode === "docker") {
        request.image = image.trim();
        request.command = splitCommand(command);
        request.memory_bytes = Math.max(16, Number(memoryMB) || 256) * 1024 * 1024;
        request.nano_cpus = Math.round((Number(cpus) || 0.5) * 1_000_000_000);
        request.pids_limit = Math.max(16, Number(pids) || 128);
      }
      const created = await postJSON<AdminSandboxTaskView>(
        `/admin/runtimes/${encodeURIComponent(runtimeName)}/revisions/${encodeURIComponent(revision.revision_id)}/test`,
        request
      );
      setTask(created);
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : t("创建测试任务失败"));
    } finally {
      setSubmitting(false);
    }
  };

  const running = task?.status === "queued" || task?.status === "running";
  const finished = task?.status === "completed" || task?.status === "failed";

  return (
    <Dialog open={open} onClose={onClose} maxWidth="md" fullWidth>
      <DialogTitle>
        {t("测试版本")}{" "}<span className="mono">{revision?.revision_id ?? ""}</span>
      </DialogTitle>
      <DialogContent dividers>
        <Stack spacing={2}>
          {!task ? (
            <>
              <Alert severity="info">
                {t("静态检查只编译 Python 文件，不执行代码。Docker 沙箱默认无网络、只读工作区、非 root，\n                并使用 CPU / 内存 / PID 限制。Docker 不可用时自动降级为静态检查。")}</Alert>
              <RadioGroup
                row
                value={mode}
                onChange={(event) => setMode(event.target.value as TestMode)}
              >
                <FormControlLabel value="static" control={<Radio />} label={t("静态检查")} />
                <FormControlLabel value="docker" control={<Radio />} label={t("Docker 沙箱")} />
              </RadioGroup>
              {mode === "docker" ? (
                <Stack spacing={2}>
                  <TextField
                    fullWidth
                    label={t("镜像")}
                    value={image}
                    onChange={(event) => setImage(event.target.value)}
                    helperText={t("例如 python:3.12-slim")}
                  />
                  <TextField
                    fullWidth
                    label={t("命令")}
                    value={command}
                    onChange={(event) => setCommand(event.target.value)}
                    helperText={t("空格分隔；支持双引号和单引号包裹参数。")}
                    slotProps={{ htmlInput: { spellCheck: false } }}
                  />
                  <Stack direction={{ xs: "column", sm: "row" }} spacing={2}>
                    <TextField
                      label={t("内存 (MiB)")}
                      type="number"
                      value={memoryMB}
                      onChange={(event) => setMemoryMB(event.target.value)}
                      fullWidth
                    />
                    <TextField
                      label="CPU"
                      type="number"
                      value={cpus}
                      onChange={(event) => setCpus(event.target.value)}
                      fullWidth
                      slotProps={{ htmlInput: { step: 0.1, min: 0.1, max: 8 } }}
                    />
                    <TextField
                      label={t("PID 上限")}
                      type="number"
                      value={pids}
                      onChange={(event) => setPids(event.target.value)}
                      fullWidth
                    />
                  </Stack>
                </Stack>
              ) : null}
              <TextField
                label={t("超时（秒）")}
                type="number"
                value={timeoutSeconds}
                onChange={(event) => setTimeoutSeconds(event.target.value)}
                sx={{ maxWidth: 220 }}
                slotProps={{ htmlInput: { min: 1, max: 300 } }}
              />
              {error ? <ErrorState title={t("测试任务失败")} error={new Error(error)} /> : null}
            </>
          ) : (
            <Stack spacing={2}>
              <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: "wrap", alignItems: "center" }}>
                {taskStatus(task)}
                <Chip size="small" variant="outlined" label={modeLabel(task.mode)} />
                {task.runner_id ? (
                  <Chip size="small" variant="outlined" label={`runner ${task.runner_id}`} />
                ) : null}
                {finished ? <Chip size="small" variant="outlined" label={`${task.duration_ms} ms`} /> : null}
                {finished && task.exit_code !== undefined && task.exit_code !== null ? (
                  <Chip
                    size="small"
                    color={task.exit_code === 0 ? "success" : "error"}
                    variant="outlined"
                    label={`exit ${task.exit_code}`}
                  />
                ) : null}
              </Stack>
              {running ? <LoadingState label={waitingLong ? t("仍在等待 Runner 领取任务…") : t("等待 Runner 执行…")} /> : null}
              {task.last_error ? <Alert severity="error">{task.last_error}</Alert> : null}
              {task.logs ? (
                <Box
                  component="pre"
                  sx={{
                    m: 0,
                    p: 1.5,
                    maxHeight: 360,
                    overflow: "auto",
                    borderRadius: 1,
                    backgroundColor: colors.surfaceSunken,
                    fontFamily: "monospace",
                    fontSize: 12,
                    lineHeight: 1.6,
                    whiteSpace: "pre-wrap"
                  }}
                >
                  {task.logs}
                </Box>
              ) : null}
              {task.status === "completed" && !task.logs ? (
                <Typography variant="body2" color="text.secondary">
                  {t("测试完成，没有输出。")}</Typography>
              ) : null}
              {error ? <ErrorState title={t("查询失败")} error={new Error(error)} /> : null}
            </Stack>
          )}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>{t("关闭")}</Button>
        {!task ? (
          <Button variant="contained" disabled={submitting || !revision} onClick={() => void submit()}>
            {submitting ? t("提交中…") : t("开始测试")}
          </Button>
        ) : task.status === "queued" || task.status === "running" ? (
          <Button disabled>{t("执行中…")}</Button>
        ) : (
          <Button
            variant="contained"
            onClick={() => {
              setTask(null);
              setError(null);
            }}
          >
            {t("重新测试")}</Button>
        )}
      </DialogActions>
    </Dialog>
  );
}
