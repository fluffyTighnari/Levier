import { useEffect, useRef, useState } from "react";
import {
  CheckCircleOutlined,
  ErrorOutlined,
  RadioButtonUncheckedOutlined,
  RocketLaunchOutlined,
  SyncOutlined
} from "@mui/icons-material";
import {
  Alert,
  Box,
  Button,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Stack,
  Typography
} from "@mui/material";

import { getJSON, postJSON } from "../api/client";
import type {
  AdminDaemonListResponse,
  AdminRuntimePair,
  ProbeResponse,
  Runtime,
  RuntimeContainerStatus
} from "../api/types";
import { t } from "../i18n";


type StepStatus = "pending" | "running" | "done" | "failed" | "skipped";

type LaunchStep = {
  id: string;
  label: string;
  status: StepStatus;
  detail?: string;
};

function initialSteps(runtime: Runtime | null): LaunchStep[] {
  return [
    {
      id: "runtime",
      label: runtime?.execution_kind === "container" ? t("启动 Runtime 容器") : t("检查 Runtime 类型"),
      status: "pending"
    },
    { id: "daemon", label: t("等待 Daemon 健康"), status: "pending" },
    { id: "probe", label: "Pair Probe", status: "pending" }
  ];
}

function StepIcon({ status }: { status: StepStatus }) {
  switch (status) {
    case "running":
      return <SyncOutlined fontSize="small" color="primary" />;
    case "done":
      return <CheckCircleOutlined fontSize="small" color="success" />;
    case "failed":
      return <ErrorOutlined fontSize="small" color="error" />;
    case "skipped":
      return <RadioButtonUncheckedOutlined fontSize="small" color="disabled" />;
    default:
      return <RadioButtonUncheckedOutlined fontSize="small" color="disabled" />;
  }
}

const sleep = (ms: number) => new Promise<void>((resolve) => window.setTimeout(resolve, ms));

interface PairLaunchDialogProps {
  open: boolean;
  pair: AdminRuntimePair | null;
  runtime: Runtime | null;
  onClose: () => void;
  onTestRun: (pair: AdminRuntimePair) => void;
}

export default function PairLaunchDialog({
  open,
  pair,
  runtime,
  onClose,
  onTestRun
}: PairLaunchDialogProps) {
  const [steps, setSteps] = useState<LaunchStep[]>([]);
  const [probe, setProbe] = useState<ProbeResponse | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const tokenRef = useRef(0);

  const setStep = (id: string, status: StepStatus, detail?: string) => {
    setSteps((current) =>
      current.map((step) => (step.id === id ? { ...step, status, detail } : step))
    );
  };

  const launch = async () => {
    if (!pair) {
      return;
    }
    const token = ++tokenRef.current;
    setSteps(initialSteps(runtime));
    setProbe(null);
    setError(null);
    setBusy(true);

    const cancelled = () => tokenRef.current !== token;
    const runtimePath = `/admin/runtimes/${encodeURIComponent(pair.runtime_name)}`;

    try {
      setStep("runtime", "running");
      if (runtime?.execution_kind === "container") {
        await postJSON<RuntimeContainerStatus>(`${runtimePath}/container/start`);
        let running = false;
        for (let attempt = 0; attempt < 30; attempt += 1) {
          if (cancelled()) {
            return;
          }
          const status = await getJSON<RuntimeContainerStatus>(`${runtimePath}/container`);
          if (status.running) {
            running = true;
            break;
          }
          await sleep(2000);
        }
        if (!running) {
          throw new Error(t("Runtime 容器启动超时"));
        }
        setStep("runtime", "done", t("容器 running"));
      } else {
        setStep(
          "runtime",
          "skipped",
          runtime ? `execution_kind=${runtime.execution_kind}` : t("Runtime 元数据不可用")
        );
      }

      setStep("daemon", "running");
      let healthy = false;
      for (let attempt = 0; attempt < 45; attempt += 1) {
        if (cancelled()) {
          return;
        }
        const list = await getJSON<AdminDaemonListResponse>("/admin/daemons");
        const daemon = (list.daemons ?? []).find(
          (item) =>
            item.runtime_name === pair.runtime_name &&
            item.healthy &&
            item.available > 0
        );
        if (daemon) {
          healthy = true;
          break;
        }
        await sleep(2000);
      }
      if (!healthy) {
        throw new Error(t("等待 Runtime Daemon 健康超时"));
      }
      setStep("daemon", "done", t("健康且有可用容量"));

      setStep("probe", "running");
      const result = await postJSON<ProbeResponse>(
        `/admin/pairs/${encodeURIComponent(pair.pair_id)}/probe`
      );
      if (cancelled()) {
        return;
      }
      setProbe(result);
      setStep("probe", result.ok ? "done" : "failed", result.ok ? t("连接检查通过") : t("连接检查未通过"));
      if (!result.ok) {
        setError(t("Pair Probe 未通过，请查看下方检查项。"));
      }
      setBusy(false);
    } catch (caught) {
      if (cancelled()) {
        return;
      }
      setError(caught instanceof Error ? caught.message : t("启动 Pair 失败"));
      setSteps((current) =>
        current.map((step) => (step.status === "running" ? { ...step, status: "failed" } : step))
      );
      setBusy(false);
    }
  };

  useEffect(() => {
    if (!open) {
      tokenRef.current += 1;
      return;
    }
    void launch();
    return () => {
      tokenRef.current += 1;
    };
    // launch is intentionally scoped to the opened pair.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, pair?.pair_id]);

  const close = () => {
    tokenRef.current += 1;
    onClose();
  };

  return (
    <Dialog open={open} onClose={close} maxWidth="sm" fullWidth>
      <DialogTitle>
        <Stack direction="row" spacing={1} sx={{ alignItems: "center" }}>
          <RocketLaunchOutlined color="primary" />
          <span>{t("启动 Pair ·")}{" "}{pair?.app_name} → {pair?.runtime_name}</span>
        </Stack>
      </DialogTitle>
      <DialogContent>
        <Stack spacing={2} sx={{ mt: 1 }}>
          <Typography variant="body2" color="text.secondary">
            {t("容器 Runtime 会先启动；其它 Runtime 只等待在线 daemon。健康后再执行 Pair Probe。")}</Typography>

          <Stack spacing={1}>
            {steps.map((step) => (
              <Stack key={step.id} direction="row" spacing={1} sx={{ alignItems: "flex-start" }}>
                <Box sx={{ pt: 0.25, display: "flex" }}>
                  <StepIcon status={step.status} />
                </Box>
                <Box sx={{ minWidth: 0 }}>
                  <Typography variant="body2" sx={{ fontWeight: 500 }}>
                    {step.label}
                  </Typography>
                  {step.detail ? (
                    <Typography variant="caption" color="text.secondary">
                      {step.detail}
                    </Typography>
                  ) : null}
                </Box>
              </Stack>
            ))}
          </Stack>

          {probe ? (
            <Box>
              <Typography variant="subtitle2" sx={{ mb: 1 }}>
                {t("Probe 检查项")}</Typography>
              <Stack spacing={0.75}>
                {probe.checks.map((check) => (
                  <Stack key={check.name} direction="row" spacing={1} sx={{ alignItems: "flex-start" }}>
                    <Chip
                      size="small"
                      label={check.ok ? "ok" : check.severity}
                      color={check.ok ? "success" : check.severity === "error" ? "error" : "warning"}
                      variant="outlined"
                    />
                    <Box sx={{ minWidth: 0 }}>
                      <Typography variant="body2" className="mono">{check.name}</Typography>
                      {check.detail ? (
                        <Typography variant="caption" color="text.secondary" component="div">
                          {check.detail}
                        </Typography>
                      ) : null}
                    </Box>
                  </Stack>
                ))}
              </Stack>
            </Box>
          ) : null}

          {error ? <Alert severity="error">{error}</Alert> : null}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button onClick={close}>{t("关闭")}</Button>
        <Button variant="outlined" disabled={busy} onClick={() => void launch()}>
          {busy ? t("启动中…") : t("重新启动")}
        </Button>
        <Button
          variant="contained"
          disabled={busy || !probe?.ok}
          onClick={() => {
            if (pair) {
              close();
              onTestRun(pair);
            }
          }}
        >
          {t("测试 Run")}</Button>
      </DialogActions>
    </Dialog>
  );
}
