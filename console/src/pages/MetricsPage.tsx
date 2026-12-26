import { useEffect, useMemo, useState } from "react";
import { Refresh as RefreshIcon, Search as SearchIcon } from "@mui/icons-material";
import {
  Alert,
  Box,
  Button,
  InputAdornment,
  Stack,
  TextField,
  Typography
} from "@mui/material";

import { getText } from "../api/client";
import { EmptyState, ErrorState, LoadingState } from "../components/AsyncState";
import KpiCard from "../components/KpiCard";
import PageHeader from "../components/PageHeader";
import Panel from "../components/Panel";
import { usePersistedState } from "../hooks/usePersistedState";
import { formatRelative } from "../lib/format";
import { t } from "../i18n";


type Sample = {
  name: string;
  labels: Record<string, string>;
  value: number;
};

function parseMetrics(text: string): Sample[] {
  const samples: Sample[] = [];
  for (const line of text.split("\n")) {
    const trimmed = line.trim();
    if (!trimmed || trimmed.startsWith("#")) {
      continue;
    }
    const match = trimmed.match(/^([a-zA-Z_:][a-zA-Z0-9_:]*)(\{.*\})?\s+(\S+)$/);
    if (!match) {
      continue;
    }
    const labels: Record<string, string> = {};
    const rawLabels = match[2] ?? "";
    const labelPattern = /([a-zA-Z_][a-zA-Z0-9_]*)="([^"]*)"/g;
    let labelMatch: RegExpExecArray | null;
    while ((labelMatch = labelPattern.exec(rawLabels)) !== null) {
      labels[labelMatch[1]] = labelMatch[2];
    }
    const value = Number(match[3]);
    if (!Number.isFinite(value)) {
      continue;
    }
    samples.push({ name: match[1], labels, value });
  }
  return samples;
}

function sumMetric(samples: Sample[], name: string, labels?: Record<string, string>) {
  return samples
    .filter((sample) => sample.name === name)
    .filter((sample) =>
      labels
        ? Object.entries(labels).every(([key, value]) => sample.labels[key] === value)
        : true
    )
    .reduce((total, sample) => total + sample.value, 0);
}

function formatNumber(value: number) {
  if (!Number.isFinite(value)) {
    return "—";
  }
  if (Math.abs(value) >= 1_000_000) {
    return `${(value / 1_000_000).toFixed(2)}M`;
  }
  if (Math.abs(value) >= 1_000) {
    return `${(value / 1_000).toFixed(1)}k`;
  }
  return Number.isInteger(value) ? String(value) : value.toFixed(3);
}

export default function MetricsPage() {
  const [text, setText] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [updatedAt, setUpdatedAt] = useState<Date | null>(null);
  const [search, setSearch] = usePersistedState("metrics.search", "");

  const load = async (signal?: AbortSignal) => {
    setLoading(true);
    setError(null);
    try {
      const body = await getText("/metrics", signal);
      setText(body);
      setUpdatedAt(new Date());
    } catch (loadError) {
      if (!(loadError instanceof DOMException && loadError.name === "AbortError")) {
        setError(loadError instanceof Error ? loadError.message : t("读取 metrics 失败"));
      }
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    const controller = new AbortController();
    void load(controller.signal);
    const timer = window.setInterval(() => void load(), 10000);
    return () => {
      controller.abort();
      window.clearInterval(timer);
    };
  }, []);

  const samples = useMemo(() => parseMetrics(text), [text]);
  const families = useMemo(() => {
    const grouped = new Map<string, { count: number; sum: number }>();
    for (const sample of samples) {
      const current = grouped.get(sample.name) ?? { count: 0, sum: 0 };
      current.count += 1;
      current.sum += sample.value;
      grouped.set(sample.name, current);
    }
    return Array.from(grouped.entries())
      .map(([name, value]) => ({ name, ...value }))
      .sort((left, right) => left.name.localeCompare(right.name));
  }, [samples]);

  const needle = search.trim().toLowerCase();
  const filteredFamilies = needle
    ? families.filter((family) => family.name.toLowerCase().includes(needle))
    : families;
  const filteredSamples = needle
    ? samples.filter((sample) =>
        `${sample.name} ${JSON.stringify(sample.labels)}`.toLowerCase().includes(needle)
      )
    : samples;

  const completed = sumMetric(samples, "levier_runs_total", { status: "completed" });
  const failed = sumMetric(samples, "levier_runs_total", { status: "failed" });
  const tools = sumMetric(samples, "levier_tool_invocations_total");
  const tokens = sumMetric(samples, "levier_token_usage_total");
  const ws = sumMetric(samples, "levier_ws_connections");
  const gateways = sumMetric(samples, "levier_gateway_instances");
  const capacity = sumMetric(samples, "levier_daemon_capacity");

  return (
    <Box>
      <PageHeader
        eyebrow="Prometheus"
        title="Metrics"
        description={t("控制面 Prometheus 指标。每 10 秒刷新；原始样本保留在下方。")}
        actions={
          <Stack direction="row" spacing={1} sx={{ alignItems: "center" }}>
            <Typography variant="caption" color="text.secondary">
              {updatedAt ? t("更新于 {0}", [formatRelative(updatedAt.toISOString())]) : t("尚未读取")}
            </Typography>
            <Button
              variant="outlined"
              size="small"
              startIcon={<RefreshIcon />}
              onClick={() => void load()}
              disabled={loading}
            >
              {t("刷新")}</Button>
          </Stack>
        }
      />

      {error ? (
        <Alert severity="error" sx={{ mb: 2 }}>{error}</Alert>
      ) : null}

      <Box
        sx={{
          display: "grid",
          gridTemplateColumns: { xs: "1fr", sm: "repeat(2, minmax(0, 1fr))", lg: "repeat(4, minmax(0, 1fr))" },
          gap: 2,
          mb: 2
        }}
      >
        <KpiCard label="Runs completed" value={formatNumber(completed)} tone="success" />
        <KpiCard label="Runs failed" value={formatNumber(failed)} tone="warning" />
        <KpiCard label="Tool invocations" value={formatNumber(tools)} tone="primary" />
        <KpiCard label="Tokens" value={formatNumber(tokens)} tone="info" />
        <KpiCard label="WS connections" value={formatNumber(ws)} tone="neutral" />
        <KpiCard label="Gateway instances" value={formatNumber(gateways)} tone="primary" />
        <KpiCard label="Daemon capacity" value={formatNumber(capacity)} tone="info" />
        <KpiCard label="Metric families" value={families.length} tone="neutral" />
      </Box>

      <Panel
        title={t("指标族")}
        subtitle={`${filteredFamilies.length} / ${families.length}`}
        action={
          <TextField
            size="small"
            placeholder={t("搜索 metric")}
            value={search}
            onChange={(event) => setSearch(event.target.value)}
            sx={{ width: { xs: "100%", sm: 260 } }}
            slotProps={{
              input: {
                startAdornment: (
                  <InputAdornment position="start">
                    <SearchIcon fontSize="small" />
                  </InputAdornment>
                )
              }
            }}
          />
        }
        disablePadding
        sx={{ mb: 2 }}
      >
        {loading && !text ? (
          <LoadingState />
        ) : error && !text ? (
          <Box sx={{ p: 2 }}>
            <ErrorState title={t("读取 metrics 失败")} error={new Error(error)} onRetry={() => void load()} />
          </Box>
        ) : filteredFamilies.length === 0 ? (
          <EmptyState title={t("没有匹配的指标")} description={t("调整搜索条件或刷新。")} />
        ) : (
          <Box component="table" sx={{ width: "100%", borderCollapse: "collapse", "& th, & td": { px: 2, py: 1, borderBottom: "1px solid", borderColor: "divider" } }}>
            <thead>
              <tr>
                <th align="left"><Typography variant="caption" color="text.secondary">Metric</Typography></th>
                <th align="right"><Typography variant="caption" color="text.secondary">Samples</Typography></th>
                <th align="right"><Typography variant="caption" color="text.secondary">Sum</Typography></th>
              </tr>
            </thead>
            <tbody>
              {filteredFamilies.map((family) => (
                <tr key={family.name}>
                  <td><Typography variant="body2" className="mono">{family.name}</Typography></td>
                  <td align="right">{family.count}</td>
                  <td align="right" className="mono">{formatNumber(family.sum)}</td>
                </tr>
              ))}
            </tbody>
          </Box>
        )}
      </Panel>

      <Panel title={t("原始样本")} subtitle={t("{0} 条", [filteredSamples.length])} disablePadding>
        {filteredSamples.length === 0 ? (
          <EmptyState title={t("没有样本")} description={t("控制面可能还没有产生指标。")} />
        ) : (
          <Box sx={{ maxHeight: 520, overflow: "auto" }}>
            <Box component="table" sx={{ width: "100%", borderCollapse: "collapse", "& th, & td": { px: 2, py: 0.75, borderBottom: "1px solid", borderColor: "divider" } }}>
              <thead>
                <tr>
                  <th align="left"><Typography variant="caption" color="text.secondary">Metric / labels</Typography></th>
                  <th align="right"><Typography variant="caption" color="text.secondary">Value</Typography></th>
                </tr>
              </thead>
              <tbody>
                {filteredSamples.slice(0, 500).map((sample, index) => (
                  <tr key={`${sample.name}-${index}`}>
                    <td>
                      <Typography variant="caption" className="mono">
                        {sample.name}
                        {Object.keys(sample.labels).length > 0 ? ` ${JSON.stringify(sample.labels)}` : ""}
                      </Typography>
                    </td>
                    <td align="right" className="mono">{formatNumber(sample.value)}</td>
                  </tr>
                ))}
              </tbody>
            </Box>
          </Box>
        )}
      </Panel>
    </Box>
  );
}
