import { useState } from "react";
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
  Menu as MenuIcon,
  TerminalOutlined,
  TimelineOutlined,
  TuneOutlined
} from "@mui/icons-material";
import {
  AppBar,
  Box,
  Divider,
  Drawer,
  IconButton,
  List,
  ListItemButton,
  ListItemIcon,
  ListItemText,
  Stack,
  Toolbar,
  Tooltip,
  Typography,
  useMediaQuery
} from "@mui/material";
import { useTheme } from "@mui/material/styles";
import { Link, Outlet, useLocation } from "react-router-dom";

import { getJSON } from "../api/client";
import type { MetaDocument, StatusSnapshot } from "../api/types";
import { useApi } from "../hooks/useApi";
import { shortId } from "../lib/format";
import { colors } from "../theme";

const DRAWER_WIDTH = 240;

const NAV_ITEMS = [
  { to: "/", label: "总览", icon: <DashboardOutlined /> },
  { to: "/runs", label: "Runs", icon: <HistoryOutlined /> },
  { to: "/apps", label: "Apps", icon: <AppsOutlined /> },
  { to: "/runtimes", label: "Runtimes", icon: <DnsOutlined /> },
  { to: "/pairs", label: "Pairs", icon: <HubOutlined /> },
  { to: "/models", label: "Models", icon: <TuneOutlined /> },
  { to: "/tools", label: "Tools", icon: <BuildOutlined /> },
  { to: "/runners", label: "Runners", icon: <TerminalOutlined /> },
  { to: "/mcp", label: "MCP", icon: <ExtensionOutlined /> },
  { to: "/observability", label: "Metrics", icon: <InsightsOutlined /> },
  { to: "/traces", label: "Traces", icon: <TimelineOutlined /> },
  { to: "/logs", label: "Logs", icon: <ArticleOutlined /> },
  { to: "/audit", label: "Audit", icon: <FactCheckOutlined /> }
];

function ControlPlaneStatus() {
  const snapshot = useApi<StatusSnapshot>((signal) => getJSON("/status", signal), [], {
    intervalMs: 15000
  });
  const readiness = snapshot.data?.health.readiness;
  const hasData = Boolean(snapshot.data);
  const unreachable = Boolean(snapshot.error) && !hasData;

  let color = "#5f5a66";
  let background = "rgba(95, 90, 102, 0.08)";
  let label = "连接中…";
  let detail = "正在读取控制面状态";
  if (unreachable) {
    color = "#c51162";
    background = "rgba(255, 2, 102, 0.10)";
    label = "控制面不可达";
    detail = snapshot.error?.message ?? "控制面没有响应";
  } else if (hasData) {
    if (snapshot.error || readiness !== "ok") {
      color = "#8a6100";
      background = "rgba(255, 222, 3, 0.20)";
      label = "控制面降级";
    } else {
      color = "#1b7f3a";
      background = "rgba(0, 200, 83, 0.12)";
      label = "控制面正常";
    }
    detail = `readiness=${readiness ?? "unknown"} · database=${
      snapshot.data?.health.database ?? "unknown"
    }`;
  }

  return (
    <Tooltip title={detail}>
      <Box
        component="span"
        role="status"
        aria-live="polite"
        sx={{
          display: "inline-flex",
          alignItems: "center",
          gap: 0.75,
          height: 28,
          px: 1.25,
          borderRadius: 999,
          backgroundColor: background,
          color,
          fontSize: 12,
          fontWeight: 500,
          whiteSpace: "nowrap"
        }}
      >
        <Box
          component="span"
          aria-hidden="true"
          className={label === "控制面正常" ? "status-dot-live" : undefined}
          sx={{ width: 6, height: 6, borderRadius: "50%", backgroundColor: "currentColor" }}
        />
        {label}
      </Box>
    </Tooltip>
  );
}

function VersionLabel() {
  const meta = useApi<MetaDocument>((signal) => getJSON("/meta", signal), [], { intervalMs: 60000 });
  const version = meta.data?.build.version ?? "—";
  const commit = meta.data?.build.commit;
  return (
    <Stack spacing={0.25} sx={{ px: 1 }}>
      <Typography variant="overline" color="text.secondary" sx={{ lineHeight: 1.2 }}>
        版本
      </Typography>
      <Typography variant="caption" className="mono" color="text.secondary">
        {version}
        {commit ? ` · ${shortId(commit, 7)}` : ""}
      </Typography>
    </Stack>
  );
}

export default function AppShell() {
  const theme = useTheme();
  const desktop = useMediaQuery(theme.breakpoints.up("md"));
  const [mobileOpen, setMobileOpen] = useState(false);
  const location = useLocation();

  const isSelected = (to: string) =>
    to === "/" ? location.pathname === "/" : location.pathname === to || location.pathname.startsWith(`${to}/`);

  const drawer = (
    <Box sx={{ display: "flex", flexDirection: "column", height: "100%" }}>
      <Stack direction="row" spacing={1.5} sx={{ alignItems: "center", px: 3, minHeight: 64 }}>
        <Box
          aria-hidden="true"
          sx={{
            width: 36,
            height: 36,
            borderRadius: 1,
            backgroundColor: colors.primary,
            color: "#ffffff",
            display: "grid",
            placeItems: "center",
            fontSize: 18,
            fontWeight: 700,
            boxShadow: theme.shadows[2]
          }}
        >
          L
        </Box>
        <Box>
          <Typography sx={{ fontSize: 16, fontWeight: 500, lineHeight: 1.2 }}>Levier</Typography>
          <Typography variant="caption" color="text.secondary" component="div">
            Console
          </Typography>
        </Box>
      </Stack>
      <Divider />
      <List aria-label="主导航" sx={{ py: 1 }}>
        {NAV_ITEMS.map((item) => (
          <ListItemButton
            key={item.to}
            component={Link}
            to={item.to}
            selected={isSelected(item.to)}
            onClick={() => setMobileOpen(false)}
            aria-current={isSelected(item.to) ? "page" : undefined}
          >
            <ListItemIcon>{item.icon}</ListItemIcon>
            <ListItemText primary={item.label} />
          </ListItemButton>
        ))}
      </List>
      <Box sx={{ flexGrow: 1 }} />
      <Divider />
      <Box sx={{ py: 1.5 }}>
        <VersionLabel />
      </Box>
    </Box>
  );

  return (
    <Box sx={{ display: "flex", minHeight: "100vh", backgroundColor: colors.canvas }}>
      <Box component="nav" aria-label="侧栏导航" sx={{ width: { md: DRAWER_WIDTH }, flexShrink: { md: 0 } }}>
        <Drawer
          variant={desktop ? "permanent" : "temporary"}
          open={desktop || mobileOpen}
          onClose={() => setMobileOpen(false)}
          ModalProps={{ keepMounted: true }}
          sx={{
            "& .MuiDrawer-paper": {
              width: DRAWER_WIDTH,
              boxSizing: "border-box"
            }
          }}
        >
          {drawer}
        </Drawer>
      </Box>

      <AppBar
        position="fixed"
        sx={{
          width: { md: `calc(100% - ${DRAWER_WIDTH}px)` },
          ml: { md: `${DRAWER_WIDTH}px` }
        }}
      >
        <Toolbar sx={{ gap: 1 }}>
          {!desktop ? (
            <IconButton edge="start" onClick={() => setMobileOpen(true)} aria-label="打开导航">
              <MenuIcon />
            </IconButton>
          ) : null}
          <Typography
            variant="overline"
            color="text.secondary"
            sx={{ letterSpacing: "0.08em", display: { xs: "none", sm: "block" } }}
          >
            Levier Console
          </Typography>
          <Box sx={{ flexGrow: 1 }} />
          <ControlPlaneStatus />
        </Toolbar>
      </AppBar>

      <Box
        component="main"
        sx={{
          flexGrow: 1,
          minWidth: 0,
          minHeight: "100vh",
          pt: "64px"
        }}
      >
        <Box sx={{ maxWidth: 1200, mx: "auto", px: { xs: 2, sm: 3, md: 4 }, py: { xs: 3, md: 4 } }}>
          <Outlet />
        </Box>
      </Box>
    </Box>
  );
}
