import { useState } from "react";
import {
  AddOutlined,
  DeleteOutlineOutlined,
  KeyOutlined,
  NetworkCheckOutlined,
  Refresh as RefreshIcon
} from "@mui/icons-material";
import {
  Alert,
  Box,
  Button,
  Checkbox,
  Chip,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Divider,
  FormControl,
  FormControlLabel,
  IconButton,
  InputLabel,
  MenuItem,
  Select,
  Snackbar,
  Stack,
  TextField,
  Tooltip,
  Typography
} from "@mui/material";

import { ApiError, deleteJSON, getJSON, postJSON, putJSON } from "../api/client";
import { EmptyState, ErrorState, LoadingState, StaleNotice } from "../components/AsyncState";
import DataTable, { type Column } from "../components/DataTable";
import PageHeader from "../components/PageHeader";
import Panel from "../components/Panel";
import { useApi } from "../hooks/useApi";
import { t } from "../i18n";


type ModelProvider = {
  name: string;
  adapter: string;
  base_url: string;
  default_model: string;
  models: string[];
  params?: Record<string, string>;
  secret_ref: string;
  secret_configured: boolean;
  enabled: boolean;
  default: boolean;
};

type ModelProviderListResponse = { providers: ModelProvider[] };

type ModelProviderCheck = {
  provider: string;
  adapter: string;
  model: string;
  base_url?: string;
  latency_ms: number;
  reply?: string;
};

type ModelProviderCheckResponse = ModelProvider & {
  check?: ModelProviderCheck;
};

type CheckFeedback = {
  name: string;
  ok: boolean;
  model?: string;
  latencyMs?: number;
  reply?: string;
  message?: string;
};

type ProviderForm = {
  name: string;
  adapter: string;
  base_url: string;
  default_model: string;
  models: string;
  secret_ref: string;
  temperature: string;
  topP: string;
  maxTokens: string;
  enabled: boolean;
  default: boolean;
};

const emptyForm: ProviderForm = {
  name: "",
  adapter: "openai_compatible",
  base_url: "",
  default_model: "",
  models: "",
  secret_ref: "",
  temperature: "",
  topP: "",
  maxTokens: "",
  enabled: true,
  default: false
};

export default function ModelsPage() {
  const providers = useApi<ModelProviderListResponse>(
    (signal) => getJSON("/admin/model-providers", signal),
    [],
    { intervalMs: 15000 }
  );
  const [formOpen, setFormOpen] = useState(false);
  const [form, setForm] = useState<ProviderForm>(emptyForm);
  const [editing, setEditing] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [secretProvider, setSecretProvider] = useState<ModelProvider | null>(null);
  const [secretValue, setSecretValue] = useState("");
  const [secretError, setSecretError] = useState<string | null>(null);
  const [secretSaving, setSecretSaving] = useState(false);
  const [checking, setChecking] = useState("");
  const [lastCheck, setLastCheck] = useState<CheckFeedback | null>(null);
  const [toast, setToast] = useState<{ severity: "success" | "error"; message: string } | null>(null);

  const list = providers.data?.providers ?? [];
  const notConfigured = providers.error instanceof ApiError && providers.error.status === 501;

  const openCreate = () => {
    setForm(emptyForm);
    setEditing(false);
    setFormError(null);
    setFormOpen(true);
  };

  const openEdit = (provider: ModelProvider) => {
    setForm({
      name: provider.name,
      adapter: provider.adapter,
      base_url: provider.base_url,
      default_model: provider.default_model,
      models: (provider.models ?? []).join(", "),
      secret_ref: provider.secret_ref,
      temperature: provider.params?.temperature ?? "",
      topP: provider.params?.top_p ?? "",
      maxTokens: provider.params?.max_tokens ?? "",
      enabled: provider.enabled,
      default: provider.default
    });
    setEditing(true);
    setFormError(null);
    setFormOpen(true);
  };

  const save = async () => {
    if (!form.name.trim() || !form.adapter.trim() || !form.secret_ref.trim()) {
      setFormError(t("name、adapter、secret_ref 必填。"));
      return;
    }
    const params: Record<string, string> = {};
    const temperature = form.temperature.trim();
    if (temperature) {
      const value = Number(temperature);
      if (!Number.isFinite(value) || value < 0 || value > 2) {
        setFormError(t("temperature 必须在 0 到 2 之间。"));
        return;
      }
      params.temperature = temperature;
    }
    const topP = form.topP.trim();
    if (topP) {
      const value = Number(topP);
      if (!Number.isFinite(value) || value < 0 || value > 1) {
        setFormError(t("top_p 必须在 0 到 1 之间。"));
        return;
      }
      params.top_p = topP;
    }
    const maxTokens = form.maxTokens.trim();
    if (maxTokens) {
      const value = Number(maxTokens);
      if (!Number.isInteger(value) || value <= 0) {
        setFormError(t("max_tokens 必须是正整数。"));
        return;
      }
      params.max_tokens = maxTokens;
    }
    setSaving(true);
    setFormError(null);
    try {
      await postJSON<ModelProvider>("/admin/model-providers", {
        name: form.name.trim(),
        adapter: form.adapter,
        base_url: form.base_url.trim(),
        default_model: form.default_model.trim(),
        models: form.models.split(",").map((item) => item.trim()).filter(Boolean),
        params,
        secret_ref: form.secret_ref.trim(),
        enabled: form.enabled,
        default: form.default
      });
      setFormOpen(false);
      providers.reload();
      setToast({ severity: "success", message: t("Provider 已保存") });
    } catch (error) {
      setFormError(error instanceof Error ? error.message : t("保存 provider 失败"));
    } finally {
      setSaving(false);
    }
  };

  const saveSecret = async () => {
    if (!secretProvider || !secretValue.trim()) {
      setSecretError(t("请输入 API key。"));
      return;
    }
    setSecretSaving(true);
    setSecretError(null);
    try {
      await putJSON(`/admin/model-providers/${encodeURIComponent(secretProvider.name)}/secret`, {
        api_key: secretValue.trim()
      });
      setSecretProvider(null);
      setSecretValue("");
      providers.reload();
      setToast({ severity: "success", message: t("Secret 已保存") });
    } catch (error) {
      setSecretError(error instanceof Error ? error.message : t("保存 secret 失败"));
    } finally {
      setSecretSaving(false);
    }
  };

  const check = async (provider: ModelProvider) => {
    setChecking(provider.name);
    setLastCheck(null);
    try {
      const result = await postJSON<ModelProviderCheckResponse>(
        `/admin/model-providers/${encodeURIComponent(provider.name)}/check`
      );
      const checkInfo = result.check;
      setLastCheck({
        name: provider.name,
        ok: true,
        model: checkInfo?.model ?? result.default_model,
        latencyMs: checkInfo?.latency_ms,
        reply: checkInfo?.reply
      });
      setToast({
        severity: "success",
        message: checkInfo
          ? t("{0} 连接成功 · {1} · {2} ms", [provider.name, checkInfo.model, checkInfo.latency_ms])
          : t("{0} 连接成功", [provider.name])
      });
    } catch (error) {
      const message = error instanceof Error ? error.message : t("连接失败");
      setLastCheck({ name: provider.name, ok: false, message });
      setToast({ severity: "error", message });
    } finally {
      setChecking("");
    }
  };

  const remove = async (provider: ModelProvider) => {
    if (!window.confirm(t("删除 model provider {0}？", [provider.name]))) {
      return;
    }
    try {
      await deleteJSON(`/admin/model-providers/${encodeURIComponent(provider.name)}`);
      providers.reload();
    } catch (error) {
      window.alert(error instanceof Error ? error.message : t("删除 provider 失败"));
    }
  };

  const columns: Array<Column<ModelProvider>> = [
    {
      id: "name",
      label: "Provider",
      width: 180,
      render: (provider) => (
        <Stack spacing={0.25}>
          <Stack direction="row" spacing={0.75} sx={{ alignItems: "center" }}>
            <Typography variant="body2" className="mono" sx={{ fontWeight: 500 }}>{provider.name}</Typography>
            {provider.default ? <Chip size="small" color="primary" label={t("默认")} /> : null}
            {!provider.enabled ? <Chip size="small" variant="outlined" label={t("禁用")} /> : null}
          </Stack>
          <Typography variant="caption" color="text.secondary">{provider.adapter}</Typography>
        </Stack>
      )
    },
    {
      id: "model",
      label: t("默认模型"),
      width: 180,
      render: (provider) => <span className="mono">{provider.default_model || "—"}</span>
    },
    {
      id: "base",
      label: "Base URL",
      width: 220,
      hideOnSmall: true,
      render: (provider) => <Typography variant="caption" className="mono">{provider.base_url || "—"}</Typography>
    },
    {
      id: "params",
      label: t("响应策略"),
      width: 200,
      render: (provider) => {
        const params = provider.params ?? {};
        const chips = [
          params.temperature ? `temp ${params.temperature}` : "",
          params.top_p ? `top_p ${params.top_p}` : "",
          params.max_tokens ? `max ${params.max_tokens}` : ""
        ].filter(Boolean);
        if (chips.length === 0) {
          return <Typography variant="caption" color="text.secondary">{t("默认（0.2 / 4096）")}</Typography>;
        }
        return (
          <Stack direction="row" spacing={0.5} useFlexGap sx={{ flexWrap: "wrap" }}>
            {chips.map((chip) => (
              <Chip key={chip} size="small" variant="outlined" label={chip} sx={{ height: 20, fontSize: 10.5 }} />
            ))}
          </Stack>
        );
      }
    },
    {
      id: "secret",
      label: "Secret",
      width: 170,
      render: (provider) => (
        <Stack direction="row" spacing={0.75} sx={{ alignItems: "center" }}>
          <Chip
            size="small"
            color={provider.secret_configured ? "success" : "warning"}
            variant="outlined"
            label={provider.secret_configured ? t("已配置") : t("未配置")}
          />
          <Typography variant="caption" color="text.secondary">{provider.secret_ref}</Typography>
        </Stack>
      )
    },
    {
      id: "actions",
      label: t("操作"),
      width: 330,
      render: (provider) => (
        <Stack direction="row" spacing={0.5} useFlexGap sx={{ flexWrap: "wrap" }}>
          <Button size="small" variant="outlined" onClick={() => openEdit(provider)}>{t("编辑")}</Button>
          <Button
            size="small"
            variant="text"
            startIcon={<KeyOutlined />}
            onClick={() => {
              setSecretProvider(provider);
              setSecretValue("");
              setSecretError(null);
            }}
          >
            Secret
          </Button>
          <Button
            size="small"
            variant="text"
            startIcon={
              checking === provider.name ? (
                <CircularProgress size={12} color="inherit" />
              ) : (
                <NetworkCheckOutlined />
              )
            }
            disabled={checking === provider.name}
            onClick={() => void check(provider)}
            aria-label={t("测试连接 {0}", [provider.name])}
          >
            {checking === provider.name ? t("测试中…") : t("测试连接")}
          </Button>
          <Tooltip title={t("删除 provider")}>
            <span>
              <IconButton size="small" color="error" onClick={() => void remove(provider)} aria-label={t("删除 {0}", [provider.name])}>
                <DeleteOutlineOutlined fontSize="small" />
              </IconButton>
            </span>
          </Tooltip>
        </Stack>
      )
    }
  ];

  return (
    <Box>
      <PageHeader
        eyebrow="Provider catalog"
        title="Models"
        description={t("模型 provider、默认模型和 secret。Provider 目录由控制面持有，Runtime/App 只拿解析后的配置。")}
        actions={
          <Stack direction="row" spacing={1}>
            <Button variant="contained" size="small" startIcon={<AddOutlined />} onClick={openCreate}>
              {t("添加 Provider")}</Button>
            <Button
              size="small"
              variant="outlined"
              startIcon={<RefreshIcon />}
              onClick={providers.reload}
              disabled={providers.loading}
            >
              {t("刷新")}</Button>
          </Stack>
        }
      />

      {providers.data ? <StaleNotice error={providers.error} onRetry={providers.reload} /> : null}

      <Panel
        title={t("Provider 目录")}
        subtitle={providers.data ? t("{0} 个 provider", [list.length]) : t("正在读取")}
        disablePadding
      >
        {notConfigured ? (
          <EmptyState title={t("模型 provider 未配置")} description={t("控制面没有启用 provider 注册表。")} />
        ) : providers.loading && !providers.data ? (
          <LoadingState />
        ) : providers.error && !providers.data ? (
          <Box sx={{ p: 2 }}>
            <ErrorState error={providers.error} onRetry={providers.reload} />
          </Box>
        ) : list.length === 0 ? (
          <EmptyState
            title={t("还没有 provider")}
            description={t("添加一个 OpenAI-compatible 或 Anthropic provider，再设置 secret。")}
            action={<Button variant="contained" startIcon={<AddOutlined />} onClick={openCreate}>{t("添加 Provider")}</Button>}
          />
        ) : (
          <>
            {lastCheck ? (
              <Box sx={{ px: 2, pt: 1.5 }}>
                <Alert
                  severity={lastCheck.ok ? "success" : "error"}
                  onClose={() => setLastCheck(null)}
                >
                  {lastCheck.ok
                    ? `${t("连接测试通过")} · ${lastCheck.name} · ${lastCheck.model ?? ""} · ${lastCheck.latencyMs ?? 0} ms${
                        lastCheck.reply ? ` · ${t("回复：{0}", [lastCheck.reply])}` : ""
                      }`
                    : `${t("连接测试失败")} · ${lastCheck.name} · ${lastCheck.message ?? t("连接失败")}`}
                </Alert>
              </Box>
            ) : null}
            <DataTable
              columns={columns}
              rows={list}
              getRowKey={(provider) => provider.name}
              ariaLabel={t("Model provider 列表")}
              minWidth={1150}
            />
          </>
        )}
      </Panel>

      <Dialog open={formOpen} onClose={() => setFormOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>{editing ? t("编辑 Provider") : t("添加 Provider")}</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ mt: 1 }}>
            <TextField
              autoFocus
              fullWidth
              label={t("名称")}
              value={form.name}
              onChange={(event) => setForm({ ...form, name: event.target.value })}
              disabled={editing}
            />
            <FormControl fullWidth>
              <InputLabel id="provider-adapter-label">Adapter</InputLabel>
              <Select
                labelId="provider-adapter-label"
                label="Adapter"
                value={form.adapter}
                onChange={(event) => setForm({ ...form, adapter: event.target.value })}
              >
                <MenuItem value="openai_compatible">openai_compatible</MenuItem>
                <MenuItem value="anthropic">anthropic</MenuItem>
              </Select>
            </FormControl>
            <TextField
              fullWidth
              label="Base URL"
              value={form.base_url}
              onChange={(event) => setForm({ ...form, base_url: event.target.value })}
            />
            <TextField
              fullWidth
              label={t("默认模型")}
              value={form.default_model}
              onChange={(event) => setForm({ ...form, default_model: event.target.value })}
            />
            <TextField
              fullWidth
              label={t("模型列表")}
              helperText={t("逗号分隔")}
              value={form.models}
              onChange={(event) => setForm({ ...form, models: event.target.value })}
            />
            <TextField
              fullWidth
              label="Secret Ref"
              value={form.secret_ref}
              onChange={(event) => setForm({ ...form, secret_ref: event.target.value })}
            />
            <Divider />
            <Box>
              <Typography variant="body2" sx={{ fontWeight: 600 }}>{t("响应策略")}</Typography>
              <Typography variant="caption" color="text.secondary">
                {t("留空使用默认值：temperature 0.2、max_tokens 4096；用于 Runtime AI 助手和 Runtime 模型调用。")}
              </Typography>
            </Box>
            <Stack direction={{ xs: "column", sm: "row" }} spacing={1.5}>
              <TextField
                fullWidth
                label="temperature"
                placeholder="0.2"
                helperText={t("0 – 2，越高越发散")}
                value={form.temperature}
                onChange={(event) => setForm({ ...form, temperature: event.target.value })}
              />
              <TextField
                fullWidth
                label="top_p"
                placeholder={t("可选")}
                helperText={t("0 – 1，可选")}
                value={form.topP}
                onChange={(event) => setForm({ ...form, topP: event.target.value })}
              />
              <TextField
                fullWidth
                label="max_tokens"
                placeholder="4096"
                helperText={t("正整数，可选")}
                value={form.maxTokens}
                onChange={(event) => setForm({ ...form, maxTokens: event.target.value })}
              />
            </Stack>
            <Stack direction="row" spacing={2}>
              <FormControlLabel
                control={<Checkbox checked={form.enabled} onChange={(event) => setForm({ ...form, enabled: event.target.checked })} />}
                label={t("启用")}
              />
              <FormControlLabel
                control={<Checkbox checked={form.default} onChange={(event) => setForm({ ...form, default: event.target.checked })} />}
                label={t("设为默认")}
              />
            </Stack>
            {formError ? <Alert severity="error">{formError}</Alert> : null}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setFormOpen(false)}>{t("取消")}</Button>
          <Button variant="contained" disabled={saving} onClick={() => void save()}>
            {saving ? t("保存中…") : t("保存")}
          </Button>
        </DialogActions>
      </Dialog>

      <Dialog open={Boolean(secretProvider)} onClose={() => setSecretProvider(null)} maxWidth="sm" fullWidth>
        <DialogTitle>{t("设置 Secret ·")}{" "}{secretProvider?.name}</DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ mt: 1 }}>
            <Typography variant="body2" color="text.secondary">
              {t("secret 会写入控制面管理的 secret 文件，不会在列表里返回。")}</Typography>
            <TextField
              autoFocus
              fullWidth
              type="password"
              label="API Key"
              value={secretValue}
              onChange={(event) => setSecretValue(event.target.value)}
              error={Boolean(secretError)}
              helperText={secretError ?? `secret_ref: ${secretProvider?.secret_ref ?? ""}`}
            />
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setSecretProvider(null)}>{t("取消")}</Button>
          <Button variant="contained" disabled={secretSaving} onClick={() => void saveSecret()}>
            {secretSaving ? t("保存中…") : t("保存")}
          </Button>
        </DialogActions>
      </Dialog>

      <Snackbar
        open={Boolean(toast)}
        autoHideDuration={4000}
        onClose={() => setToast(null)}
        anchorOrigin={{ vertical: "bottom", horizontal: "center" }}
      >
        <Alert severity={toast?.severity ?? "success"} onClose={() => setToast(null)} variant="filled">
          {toast?.message}
        </Alert>
      </Snackbar>
    </Box>
  );
}
