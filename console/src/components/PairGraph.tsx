import {
  useCallback,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type PointerEvent as ReactPointerEvent
} from "react";
import { DragIndicator, LinkRounded } from "@mui/icons-material";
import { Avatar, Box, Chip, Stack, Typography } from "@mui/material";
import { alpha } from "@mui/material/styles";

import type { AdminRuntimePair, AppView, Runtime } from "../api/types";
import { t } from "../i18n";
import { colors } from "../theme";

export interface RuntimeGraphNode {
  runtime_name: string;
  runtime?: Runtime;
  healthy: number;
  connected: number;
  capacity: number;
  used: number;
}

interface PairGraphProps {
  app: AppView;
  runtimes: RuntimeGraphNode[];
  pairs: AdminRuntimePair[];
  defaultRuntime?: string;
  selectedPairID?: string | null;
  busyKey?: string;
  onSelectPair: (pair: AdminRuntimePair) => void;
  onConnect: (runtimeName: string) => void;
}

type Point = { x: number; y: number };

interface Edge {
  id: string;
  runtimeName: string;
  isDefault: boolean;
  pair?: AdminRuntimePair;
}

interface EdgeGeometry extends Edge {
  from: Point;
  to: Point;
}

interface GraphLayout {
  edges: EdgeGeometry[];
  app?: Point;
  runtimes: Record<string, Point>;
}

const EMPTY_LAYOUT: GraphLayout = { edges: [], runtimes: {} };

function curve(from: Point, to: Point) {
  const distance = Math.max(56, Math.abs(to.x - from.x) * 0.5);
  return `M ${from.x} ${from.y} C ${from.x + distance} ${from.y}, ${to.x - distance} ${to.y}, ${to.x} ${to.y}`;
}

export default function PairGraph({
  app,
  runtimes,
  pairs,
  defaultRuntime,
  selectedPairID,
  busyKey,
  onSelectPair,
  onConnect
}: PairGraphProps) {
  const canvasRef = useRef<HTMLDivElement>(null);
  const appRef = useRef<HTMLDivElement | null>(null);
  const runtimeRefs = useRef(new Map<string, HTMLDivElement>());
  const [layout, setLayout] = useState<GraphLayout>(EMPTY_LAYOUT);
  const [dragPoint, setDragPoint] = useState<Point | null>(null);
  const [hoveredEdgeID, setHoveredEdgeID] = useState<string | null>(null);
  const dragRef = useRef<{ pointerId: number } | null>(null);

  const pairByRuntime = useMemo(
    () => new Map(pairs.map((pair) => [pair.runtime_name, pair])),
    [pairs]
  );

  const edges = useMemo(() => {
    const byKey = new Map<string, Edge>();
    if (defaultRuntime) {
      byKey.set(`default:${defaultRuntime}`, {
        id: `default:${defaultRuntime}`,
        runtimeName: defaultRuntime,
        isDefault: true
      });
    }
    for (const pair of pairs) {
      const defaultKey = `default:${pair.runtime_name}`;
      const existing = byKey.get(defaultKey);
      if (existing) {
        existing.pair = pair;
        existing.id = `pair:${pair.pair_id}`;
        byKey.delete(defaultKey);
        byKey.set(existing.id, existing);
      } else {
        byKey.set(`pair:${pair.pair_id}`, {
          id: `pair:${pair.pair_id}`,
          runtimeName: pair.runtime_name,
          isDefault: false,
          pair
        });
      }
    }
    return Array.from(byKey.values());
  }, [defaultRuntime, pairs]);

  const bindAppRef = useCallback((node: HTMLDivElement | null) => {
    appRef.current = node;
  }, []);

  const bindRuntimeRef = useCallback(
    (id: string) => (node: HTMLDivElement | null) => {
      if (node) {
        runtimeRefs.current.set(id, node);
      } else {
        runtimeRefs.current.delete(id);
      }
    },
    []
  );

  const measure = useCallback(() => {
    const canvas = canvasRef.current;
    if (!canvas) {
      return;
    }
    const canvasRect = canvas.getBoundingClientRect();
    const runtimePoints: Record<string, Point> = {};
    let appPoint: Point | undefined;

    if (appRef.current) {
      const rect = appRef.current.getBoundingClientRect();
      appPoint = {
        x: rect.right - canvasRect.left,
        y: rect.top - canvasRect.top + rect.height / 2
      };
    }
    runtimeRefs.current.forEach((node, id) => {
      const rect = node.getBoundingClientRect();
      runtimePoints[id] = {
        x: rect.left - canvasRect.left,
        y: rect.top - canvasRect.top + rect.height / 2
      };
    });

    const nextEdges: EdgeGeometry[] = [];
    for (const edge of edges) {
      const to = runtimePoints[edge.runtimeName];
      if (appPoint && to) {
        nextEdges.push({ ...edge, from: appPoint, to });
      }
    }
    setLayout({ edges: nextEdges, app: appPoint, runtimes: runtimePoints });
  }, [edges]);

  useLayoutEffect(() => {
    measure();
    const observer = new ResizeObserver(() => measure());
    if (canvasRef.current) {
      observer.observe(canvasRef.current);
    }
    if (appRef.current) {
      observer.observe(appRef.current);
    }
    runtimeRefs.current.forEach((node) => observer.observe(node));
    window.addEventListener("resize", measure);
    return () => {
      observer.disconnect();
      window.removeEventListener("resize", measure);
    };
  }, [measure, runtimes, app.app_id]);

  const beginDrag = (event: ReactPointerEvent<HTMLElement>) => {
    if (event.button !== 0 || !layout.app) {
      return;
    }
    event.stopPropagation();
    event.preventDefault();
    event.currentTarget.setPointerCapture(event.pointerId);
    dragRef.current = { pointerId: event.pointerId };
    setDragPoint(layout.app);
  };

  const moveDrag = (event: ReactPointerEvent<HTMLElement>) => {
    const drag = dragRef.current;
    const canvas = canvasRef.current;
    if (!drag || !canvas) {
      return;
    }
    const rect = canvas.getBoundingClientRect();
    setDragPoint({ x: event.clientX - rect.left, y: event.clientY - rect.top });
  };

  const endDrag = (event: ReactPointerEvent<HTMLElement>) => {
    const drag = dragRef.current;
    dragRef.current = null;
    setDragPoint(null);
    if (!drag) {
      return;
    }
    if (event.currentTarget.hasPointerCapture(drag.pointerId)) {
      event.currentTarget.releasePointerCapture(drag.pointerId);
    }
    const target = document
      .elementFromPoint(event.clientX, event.clientY)
      ?.closest<HTMLElement>("[data-connection-anchor]");
    const runtimeName = target?.dataset.runtimeName;
    if (runtimeName) {
      onConnect(runtimeName);
    }
  };

  const preview = dragPoint && layout.app ? { from: layout.app, to: dragPoint } : null;
  const hasRoutes = pairs.length > 0;

  return (
    <Box
      ref={canvasRef}
      className="graph-paper"
      role="group"
      aria-label={t("App 与 Runtime 连接图")}
      sx={{
        position: "relative",
        minWidth: { xs: 560, lg: 0 },
        px: { xs: 1.5, md: 2 },
        py: 1.5,
        borderTop: `1px solid ${colors.line}`,
        borderBottom: `1px solid ${colors.line}`
      }}
    >
      <Box
        sx={{
          display: "grid",
          gridTemplateColumns: "minmax(200px, 0.95fr) minmax(90px, 0.3fr) minmax(220px, 1.15fr)",
          alignItems: "stretch",
          position: "relative",
          zIndex: 2
        }}
      >
        <Box
          sx={{
            display: "flex",
            flexDirection: "column",
            justifyContent: "center",
            minWidth: 0,
            pr: 1
          }}
        >
          <Stack direction="row" sx={{ alignItems: "baseline", justifyContent: "space-between", px: 0.5, mb: 1 }}>
            <Typography variant="overline" sx={{ color: colors.inkMuted, fontSize: 9, letterSpacing: "0.12em" }}>
              {t("App")}
            </Typography>
            <Typography variant="caption" className="mono" color="text.secondary">
              {hasRoutes ? t("{0} 条候选路由", [pairs.length]) : t("无候选路由")}
            </Typography>
          </Stack>
          <Box
            ref={bindAppRef}
            className="connection-node"
            aria-label={`App ${app.name}`}
            sx={{
              position: "relative",
              display: "flex",
              alignItems: "center",
              gap: 1,
              minHeight: 72,
              px: 1.35,
              py: 1.1,
              pr: 2.75,
              border: `1px solid ${colors.primary}`,
              borderRadius: 1.5,
              backgroundColor: colors.surface,
              boxShadow: `0 0 0 3px ${colors.primarySoft}, 0 1px 2px rgba(29, 27, 23, 0.04)`,
              opacity: app.status === "disabled" ? 0.62 : 1
            }}
          >
            <Avatar
              sx={{
                width: 34,
                height: 34,
                fontSize: 13,
                fontWeight: 600,
                flexShrink: 0,
                backgroundColor: colors.primarySoft,
                color: colors.primary
              }}
            >
              {app.name.slice(0, 1).toUpperCase()}
            </Avatar>
            <Box sx={{ minWidth: 0, flexGrow: 1 }}>
              <Typography variant="body2" sx={{ fontWeight: 600, color: colors.ink }} noWrap>
                {app.name}
              </Typography>
              <Stack direction="row" spacing={0.75} sx={{ alignItems: "center", mt: 0.15 }}>
                <Box
                  aria-hidden="true"
                  sx={{
                    width: 5,
                    height: 5,
                    borderRadius: "50%",
                    backgroundColor: (app.websocket_connections ?? 0) > 0 ? colors.success : colors.disabled
                  }}
                />
                <Typography variant="caption" color="text.secondary" noWrap>
                  {(app.websocket_connections ?? 0) > 0
                    ? t("{0} 连接", [app.websocket_connections ?? 0])
                    : t("未连接")}
                  {defaultRuntime ? t(" · 默认 {0}", [defaultRuntime]) : t(" · 无默认")}
                </Typography>
                {(app.websocket_connections ?? 0) > 1 ? (
                  <Typography variant="caption" color="warning.main" noWrap>
                    {t("重复连接")}
                  </Typography>
                ) : null}
              </Stack>
            </Box>
            <Box
              aria-hidden="true"
              className="connection-handle"
              onPointerDown={beginDrag}
              onPointerMove={moveDrag}
              onPointerUp={endDrag}
              onPointerCancel={endDrag}
              sx={{
                position: "absolute",
                right: -7,
                top: "50%",
                transform: "translateY(-50%)",
                width: 14,
                height: 14,
                borderRadius: "50%",
                border: `2px solid ${colors.surface}`,
                backgroundColor: colors.primary,
                cursor: "grab",
                display: "grid",
                placeItems: "center",
                boxShadow: "0 1px 3px rgba(29,27,23,.18)",
                "&:active": { cursor: "grabbing" }
              }}
            >
              <DragIndicator sx={{ fontSize: 9, color: colors.surface }} />
            </Box>
          </Box>
        </Box>

        <Box
          sx={{
            alignSelf: "stretch",
            py: 2,
            display: "flex",
            flexDirection: "column",
            alignItems: "center",
            gap: 1,
            color: colors.inkMuted,
            pointerEvents: "none"
          }}
        >
          <Typography variant="overline" sx={{ fontSize: 8.5, letterSpacing: "0.13em" }}>
            {t("路由")}
          </Typography>
          <Box sx={{ flexGrow: 1, width: 1, borderLeft: `1px dashed ${alpha(colors.ink, 0.12)}` }} />
          <Stack direction="row" spacing={0.5} sx={{ alignItems: "center" }}>
            <LinkRounded sx={{ fontSize: 13 }} />
            <Typography variant="caption" sx={{ fontSize: 9.5 }}>
              {t("点击或拖拽")}
            </Typography>
          </Stack>
        </Box>

        <Box sx={{ minWidth: 0, pl: 1 }}>
          <Stack direction="row" sx={{ alignItems: "baseline", justifyContent: "space-between", px: 0.5, mb: 1 }}>
            <Typography variant="overline" sx={{ color: colors.inkMuted, fontSize: 9, letterSpacing: "0.12em" }}>
              {t("目标 Runtime")}
            </Typography>
            <Typography variant="caption" className="mono" color="text.secondary">
              {runtimes.length}
            </Typography>
          </Stack>
          <Stack spacing={1} sx={{ maxHeight: 560, overflowY: "auto", overflowX: "hidden", pl: 1.25 }} onScroll={measure}>
            {runtimes.map((node) => {
              const pair = pairByRuntime.get(node.runtime_name);
              const selected = Boolean(pair && pair.pair_id === selectedPairID);
              const online = node.healthy > 0;
              const kind =
                node.runtime?.execution_kind === "container"
                  ? t("容器")
                  : node.runtime?.execution_kind === "builtin"
                    ? t("内置")
                    : t("宿主");
              const routeLabel = pair
                ? `w${pair.weight}`
                : node.runtime_name === defaultRuntime
                  ? t("默认绑定")
                  : t("点击添加");
              return (
                <Box
                  key={node.runtime_name}
                  ref={bindRuntimeRef(node.runtime_name)}
                  data-connection-anchor="runtime"
                  data-runtime-name={node.runtime_name}
                  role="button"
                  tabIndex={0}
                  aria-label={`Runtime ${node.runtime_name}`}
                  aria-pressed={selected}
                  onClick={() => {
                    if (pair) {
                      onSelectPair(pair);
                    } else {
                      onConnect(node.runtime_name);
                    }
                  }}
                  onKeyDown={(event) => {
                    if (event.key === "Enter" || event.key === " ") {
                      event.preventDefault();
                      if (pair) {
                        onSelectPair(pair);
                      } else {
                        onConnect(node.runtime_name);
                      }
                    }
                  }}
                  className="connection-node"
                  sx={{
                    position: "relative",
                    minHeight: 62,
                    px: 1.25,
                    py: 1,
                    pl: 2.5,
                    border: `1px ${node.runtime ? "solid" : "dashed"} ${
                      selected ? colors.primary : online ? colors.line : node.runtime ? colors.warning : colors.lineStrong
                    }`,
                    borderRadius: 1.5,
                    backgroundColor: selected ? colors.primarySoft : node.runtime ? colors.surface : colors.surfaceSunken,
                    boxShadow: selected ? `0 0 0 3px ${colors.primarySoft}` : "0 1px 2px rgba(29, 27, 23, 0.035)",
                    cursor: "pointer",
                    "&:focus-visible": { outline: `2px solid ${colors.primary}`, outlineOffset: 2 }
                  }}
                >
                  <Box
                    aria-hidden="true"
                    sx={{
                      position: "absolute",
                      left: -7,
                      top: "50%",
                      transform: "translateY(-50%)",
                      width: 12,
                      height: 12,
                      borderRadius: "50%",
                      border: `2px solid ${colors.surface}`,
                      backgroundColor: selected ? colors.primary : online ? colors.success : node.runtime ? colors.warning : colors.lineStrong,
                      boxShadow: "0 1px 3px rgba(29,27,23,.16)"
                    }}
                  />
                  <Stack direction="row" spacing={0.75} useFlexGap sx={{ alignItems: "center", flexWrap: "wrap" }}>
                    <Typography variant="body2" className="mono" sx={{ fontWeight: 600, color: colors.ink }} noWrap>
                      {node.runtime_name}
                    </Typography>
                    <Chip size="small" variant="outlined" label={node.runtime ? kind : t("未注册")} />
                    <Chip
                      size="small"
                      color={pair?.enabled ? "primary" : "default"}
                      variant={pair ? "filled" : "outlined"}
                      label={routeLabel}
                    />
                  </Stack>
                  <Stack
                    direction="row"
                    spacing={0.75}
                    useFlexGap
                    sx={{ alignItems: "center", flexWrap: "wrap", mt: 0.35 }}
                  >
                    <Typography
                      variant="caption"
                      color={online ? "success.main" : node.runtime ? "warning.main" : "text.secondary"}
                    >
                      {online ? t("{0} 个健康实例", [node.healthy]) : node.connected > 0 ? t("实例异常") : t("离线")}
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      {node.capacity > 0 ? t("容量 {0}/{1}", [node.used, node.capacity]) : node.runtime ? t("无在线容量") : t("等待注册")}
                    </Typography>
                  </Stack>
                </Box>
              );
            })}
          </Stack>
        </Box>
      </Box>

      <Box
        aria-hidden="true"
        component="svg"
        sx={{
          position: "absolute",
          inset: 0,
          width: "100%",
          height: "100%",
          overflow: "hidden",
          zIndex: 1,
          pointerEvents: "none"
        }}
      >
        {layout.edges.map((edge) => {
          const pair = edge.pair;
          const selected = Boolean(pair && pair.pair_id === selectedPairID);
          const hovered = edge.id === hoveredEdgeID;
          const disabled = Boolean(pair && !pair.enabled);
          const stroke = disabled ? colors.disabled : edge.isDefault ? colors.navy : colors.primary;
          const width = pair
            ? (disabled ? 1 : 1.2 + Math.min(4, pair.weight) * 0.4) + (hovered || selected ? 0.8 : 0)
            : 2;
          const path = curve(edge.from, edge.to);
          return (
            <g key={edge.id}>
              <title>
                {pair
                  ? t("{0} → {1} · 权重 {2}{3}", [app.name, pair.runtime_name, pair.weight, disabled ? t(" · 已停用") : ""])
                  : t("{0} → {1} · 默认绑定", [app.name, edge.runtimeName])}
              </title>
              {selected ? (
                <path
                  d={path}
                  fill="none"
                  stroke={alpha(colors.primary, 0.14)}
                  strokeWidth={10}
                  strokeLinecap="round"
                />
              ) : null}
              {pair ? (
                <path
                  d={path}
                  fill="none"
                  stroke="transparent"
                  strokeWidth={14}
                  style={{ pointerEvents: "stroke", cursor: "pointer" }}
                  onPointerDown={(event) => {
                    event.stopPropagation();
                    setDragPoint(null);
                    onSelectPair(pair);
                  }}
                  onMouseEnter={() => setHoveredEdgeID(edge.id)}
                  onMouseLeave={() => setHoveredEdgeID(null)}
                />
              ) : null}
              <path
                className="connection-path"
                d={path}
                fill="none"
                stroke={stroke}
                strokeWidth={width}
                strokeLinecap="round"
                strokeDasharray={edge.isDefault ? undefined : disabled ? "2 5" : "6 5"}
                opacity={disabled ? 0.55 : pair?.enabled ? 0.86 : 0.72}
              />
              <circle cx={edge.from.x} cy={edge.from.y} r={selected ? 3.5 : 2.6} fill={stroke} opacity={0.9} />
              <circle cx={edge.to.x} cy={edge.to.y} r={selected ? 3.5 : 2.6} fill={stroke} opacity={0.9} />
            </g>
          );
        })}

        {preview ? (
          <path
            d={curve(preview.from, preview.to)}
            fill="none"
            stroke={colors.primary}
            strokeWidth={1.8}
            strokeDasharray="5 5"
            strokeLinecap="round"
            opacity={0.85}
          />
        ) : null}
      </Box>

      {layout.edges.map((edge) => {
        const pair = edge.pair;
        const selected = Boolean(pair && pair.pair_id === selectedPairID);
        const disabled = Boolean(pair && !pair.enabled);
        const parts = [pair ? `w${pair.weight}` : t("默认")];
        if (edge.isDefault) {
          parts.push(t("默认"));
        }
        if (disabled) {
          parts.push(t("已停用"));
        }
        return (
          <Box
            key={`label:${edge.id}`}
            sx={{
              position: "absolute",
              left: (edge.from.x + edge.to.x) / 2,
              top: (edge.from.y + edge.to.y) / 2,
              transform: "translate(-50%, -50%)",
              zIndex: 3,
              px: 0.7,
              py: 0.28,
              borderRadius: 1,
              border: `1px solid ${selected ? colors.primary : colors.line}`,
              backgroundColor: colors.surface,
              boxShadow: "0 2px 8px rgba(29,27,23,.1)",
              pointerEvents: "none",
              opacity: disabled ? 0.65 : 1
            }}
          >
            <Typography variant="caption" className="mono" sx={{ fontSize: 9.5, color: selected ? colors.primary : colors.inkMuted, whiteSpace: "nowrap" }}>
              {parts.join(" · ")}
            </Typography>
          </Box>
        );
      })}

      {dragPoint ? (
        <Box
          role="status"
          aria-live="polite"
          sx={{
            position: "absolute",
            left: "50%",
            bottom: 10,
            transform: "translateX(-50%)",
            zIndex: 4,
            px: 1.25,
            py: 0.65,
            borderRadius: 999,
            backgroundColor: colors.ink,
            color: colors.terminalInk,
            boxShadow: "0 6px 18px rgba(29,27,23,.18)",
            pointerEvents: "none",
            whiteSpace: "nowrap"
          }}
        >
          <Typography variant="caption" sx={{ fontSize: 10.5 }}>
            {t("拖到目标 Runtime")}
          </Typography>
        </Box>
      ) : null}

      {busyKey ? (
        <Box
          sx={{
            position: "absolute",
            inset: 0,
            zIndex: 5,
            display: "grid",
            placeItems: "center",
            backgroundColor: alpha(colors.canvas, 0.35),
            pointerEvents: "none"
          }}
        >
          <Typography variant="caption" sx={{ color: colors.inkMuted }}>
            {t("正在更新连接…")}
          </Typography>
        </Box>
      ) : null}
    </Box>
  );
}
