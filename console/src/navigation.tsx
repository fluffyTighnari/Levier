import type { ReactNode } from "react";
import {
  AppsOutlined,
  ArticleOutlined,
  BuildOutlined,
  DashboardOutlined,
  DnsOutlined,
  ExtensionOutlined,
  FactCheckOutlined,
  HistoryOutlined,
  HubOutlined,
  InsightsOutlined,
  TerminalOutlined,
  TimelineOutlined,
  TuneOutlined
} from "@mui/icons-material";

import { t } from "./i18n";
import { moduleAccents, type ModuleAccent } from "./theme";

export interface NavItem {
  to: string;
  label: string;
  icon: ReactNode;
  description: string;
  badge?: "runs" | "runtimes";
}

export interface NavGroup {
  id: string;
  label: string;
  module?: ModuleAccent;
  items: NavItem[];
}

export interface ModuleDefinition {
  key: ModuleAccent;
  label: string;
  description: string;
  hint: string;
  items: NavItem[];
}

const overview: NavItem = {
  to: "/",
  label: "Overview",
  icon: <DashboardOutlined />,
  description: "控制面、队列与执行状态的实时总览"
};

const apps: NavItem = {
  to: "/apps",
  label: "Apps",
  icon: <AppsOutlined />,
  description: "注册、接入并管理宿主 App 与默认 Runtime"
};

const runtimes: NavItem = {
  to: "/runtimes",
  label: "Runtimes",
  icon: <DnsOutlined />,
  description: "托管、导入或初始化 Runtime 执行环境",
  badge: "runtimes"
};

const pairs: NavItem = {
  to: "/pairs",
  label: "Pairs",
  icon: <HubOutlined />,
  description: "用连接图编排 App 与 Runtime 的候选路由"
};

const runners: NavItem = {
  to: "/runners",
  label: "Runners",
  icon: <TerminalOutlined />,
  description: "宿主机 Runner、已批准 specs 与进程"
};

const models: NavItem = {
  to: "/models",
  label: "Models",
  icon: <TuneOutlined />,
  description: "模型 Provider、默认模型与 secret"
};

const tools: NavItem = {
  to: "/tools",
  label: "Tools",
  icon: <BuildOutlined />,
  description: "App 上报的本地工具与全局工具目录"
};

const mcp: NavItem = {
  to: "/mcp",
  label: "MCP",
  icon: <ExtensionOutlined />,
  description: "MCP Server 配置、允许工具与连通性"
};

const runs: NavItem = {
  to: "/runs",
  label: "Runs",
  icon: <HistoryOutlined />,
  description: "全部 Run、状态筛选与执行明细",
  badge: "runs"
};

const traces: NavItem = {
  to: "/traces",
  label: "Traces",
  icon: <TimelineOutlined />,
  description: "按 trace_id 聚合 Run 与日志"
};

const metrics: NavItem = {
  to: "/observability",
  label: "Metrics",
  icon: <InsightsOutlined />,
  description: "Prometheus 指标族与原始样本"
};

const logs: NavItem = {
  to: "/logs",
  label: "Logs",
  icon: <ArticleOutlined />,
  description: "控制面结构化日志环"
};

const audit: NavItem = {
  to: "/audit",
  label: "Audit",
  icon: <FactCheckOutlined />,
  description: "管理员操作审计记录"
};

const MODULE_DEFS: Record<ModuleAccent, ModuleDefinition> = {
  orchestrate: {
    key: "orchestrate",
    label: "Orchestration",
    description: "App、Runtime 与宿主机 Runner 的连接和调度",
    hint: "App 提供能力 · Runtime 执行 · Runner 承载",
    items: [apps, runtimes, pairs, runners]
  },
  capabilities: {
    key: "capabilities",
    label: "Capabilities",
    description: "模型、工具与 MCP 能力目录",
    hint: "能力目录由控制面持有，Runtime 只消费解析后的配置",
    items: [models, tools, mcp]
  },
  observe: {
    key: "observe",
    label: "Observability",
    description: "Run、Trace、指标、日志与审计",
    hint: "从一次 Run 追溯到指标、日志和审计记录",
    items: [runs, traces, metrics, logs, audit]
  }
};

const NAV_GROUP_DEFS: NavGroup[] = [
  {
    id: "workbench",
    label: "工作台",
    items: [overview]
  },
  {
    id: "orchestrate",
    label: "编排与执行",
    module: "orchestrate",
    items: MODULE_DEFS.orchestrate.items
  },
  {
    id: "capabilities",
    label: "能力目录",
    module: "capabilities",
    items: MODULE_DEFS.capabilities.items
  },
  {
    id: "observe",
    label: "可观测",
    module: "observe",
    items: MODULE_DEFS.observe.items
  }
];

const ROUTE_TITLES: Record<string, string> = {
  "/": "Overview",
  "/runs": "Runs",
  "/apps": "Apps",
  "/runtimes": "Runtimes",
  "/pairs": "Pairs",
  "/models": "Models",
  "/tools": "Tools",
  "/runners": "Runners",
  "/mcp": "MCP",
  "/observability": "Metrics",
  "/traces": "Traces",
  "/logs": "Logs",
  "/audit": "Audit"
};

function localizeItem(item: NavItem): NavItem {
  return { ...item, description: t(item.description) };
}

function localizeModule(module: ModuleDefinition): ModuleDefinition {
  return {
    ...module,
    description: t(module.description),
    hint: t(module.hint),
    items: module.items.map(localizeItem)
  };
}

export function modules(): Record<ModuleAccent, ModuleDefinition> {
  return {
    orchestrate: localizeModule(MODULE_DEFS.orchestrate),
    capabilities: localizeModule(MODULE_DEFS.capabilities),
    observe: localizeModule(MODULE_DEFS.observe)
  };
}

export function navGroups(): NavGroup[] {
  return NAV_GROUP_DEFS.map((group) => ({
    ...group,
    label: t(group.label),
    items: group.items.map(localizeItem)
  }));
}

export function routeTitle(pathname: string): string {
  if (pathname.startsWith("/runs/")) {
    return t("Run 详情");
  }
  if (pathname.startsWith("/runtimes/")) {
    return t("Runtime 工作区");
  }
  return ROUTE_TITLES[pathname] ?? "Console";
}

function isItemActive(item: NavItem, pathname: string): boolean {
  return item.to === "/" ? pathname === "/" : pathname === item.to || pathname.startsWith(`${item.to}/`);
}

export function moduleForPath(pathname: string): ModuleDefinition | null {
  for (const module of Object.values(modules())) {
    if (module.items.some((item) => isItemActive(item, pathname))) {
      return module;
    }
  }
  return null;
}

export function itemForPath(pathname: string): NavItem | null {
  for (const module of Object.values(modules())) {
    const item = module.items.find((candidate) => isItemActive(candidate, pathname));
    if (item) {
      return item;
    }
  }
  return localizeItem(overview);
}

export function moduleAccent(module: ModuleDefinition) {
  return moduleAccents[module.key];
}

export function navBadgeValue(
  item: NavItem,
  snapshot?: { runs: { active: number }; daemons: { connected: number } }
): number | null {
  if (!snapshot || !item.badge) {
    return null;
  }
  if (item.badge === "runs") {
    return snapshot.runs.active;
  }
  if (item.badge === "runtimes") {
    return snapshot.daemons.connected;
  }
  return null;
}
