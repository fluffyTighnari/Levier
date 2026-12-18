import { useEffect, useState } from "react";
import {
  GitHub,
  Menu as MenuIcon,
  MenuBookOutlined,
  Search as SearchIcon
} from "@mui/icons-material";
import {
  AppBar,
  Box,
  ButtonBase,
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
import { externalLinks } from "../externalLinks";
import { useApi } from "../hooks/useApi";
import { setLocale, t, useLocale } from "../i18n";
import { shortId } from "../lib/format";
import {
  moduleForPath,
  navBadgeValue,
  navGroups,
  routeTitle,
  type NavItem
} from "../navigation";
import { colors, moduleAccents } from "../theme";
import BetaChip from "./BetaChip";
import BrandMark from "./BrandMark";
import CommandPalette from "./CommandPalette";
import ModuleContextBar from "./ModuleContextBar";


const DRAWER_WIDTH = 252;
const COMMAND_KEY =
  typeof navigator !== "undefined" && /Mac|iPhone|iPad/i.test(navigator.platform) ? "⌘K" : "Ctrl K";

function isSelected(pathname: string, to: string) {
  return to === "/" ? pathname === "/" : pathname === to || pathname.startsWith(`${to}/`);
}

function LanguageToggle() {
  const locale = useLocale();
  const next = locale === "zh" ? "en" : "zh";
  return (
    <Tooltip title={t("切换界面语言")}>
      <ButtonBase
        onClick={() => setLocale(next)}
        aria-label={t("切换界面语言")}
        sx={{
          height: 28,
          minWidth: 36,
          px: 0.9,
          borderRadius: 1,
          border: `1px solid ${colors.line}`,
          backgroundColor: colors.surface,
          color: colors.inkMuted,
          transition: "border-color 150ms ease, color 150ms ease, background-color 150ms ease",
          "&:hover": {
            borderColor: colors.lineStrong,
            color: colors.ink,
            backgroundColor: colors.surfaceHover
          },
          "&:focus-visible": { outline: `2px solid ${colors.primary}`, outlineOffset: 1 }
        }}
      >
        <Typography variant="caption" className="mono" sx={{ fontSize: 10, letterSpacing: "0.04em" }}>
          {locale === "zh" ? "EN" : "中文"}
        </Typography>
      </ButtonBase>
    </Tooltip>
  );
}

function ControlPlaneStatus() {
  const snapshot = useApi<StatusSnapshot>((signal) => getJSON("/status", signal), [], {
    intervalMs: 15000
  });
  const readiness = snapshot.data?.health.readiness;
  const hasData = Boolean(snapshot.data);
  const unreachable = Boolean(snapshot.error) && !hasData;

  let color: string = colors.inkMuted;
  let background: string = colors.surfaceSunken;
  let label = t("连接中");
  let detail = t("正在读取控制面状态");
  if (unreachable) {
    color = colors.error;
    background = colors.errorSoft;
    label = t("控制面离线");
    detail = snapshot.error?.message ?? t("控制面没有响应");
  } else if (hasData) {
    if (snapshot.error || readiness !== "ok") {
      color = colors.warning;
      background = colors.warningSoft;
      label = t("控制面降级");
    } else {
      color = colors.success;
      background = colors.successSoft;
      label = t("控制面在线");
    }
    detail = `readiness=${readiness ?? "unknown"} · database=${
      snapshot.data?.health.database ?? "unknown"
    } · uptime ${snapshot.data?.uptime_seconds ?? 0}s`;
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
          fontSize: 10.5,
          fontWeight: 600,
          whiteSpace: "nowrap"
        }}
      >
        <Box
          component="span"
          aria-hidden="true"
          className={label === t("控制面在线") ? "status-dot-live" : undefined}
          sx={{ width: 6, height: 6, borderRadius: "50%", backgroundColor: "currentColor" }}
        />
        {label}
      </Box>
    </Tooltip>
  );
}

function VersionLabel() {
  const meta = useApi<MetaDocument>((signal) => getJSON("/meta", signal), [], { intervalMs: 60000 });
  const rawVersion = meta.data?.build.version?.trim();
  const version = rawVersion ? (rawVersion.startsWith("v") ? rawVersion : `v${rawVersion}`) : "—";
  const rawCommit = meta.data?.build.commit?.trim();
  const commit = rawCommit && rawCommit !== "unknown" ? shortId(rawCommit, 7) : "";
  return (
    <Stack spacing={0.35} sx={{ px: 2.5 }}>
      <Typography
        variant="overline"
        sx={{ color: colors.disabled, fontSize: 8.5, letterSpacing: "0.14em", lineHeight: 1.2 }}
      >
        Self-hosted
      </Typography>
      <Typography variant="caption" className="mono" color="text.secondary">
        {version}
        {commit ? ` · ${commit}` : ""}
      </Typography>
    </Stack>
  );
}

function NavRow({
  item,
  pathname,
  accent,
  badge,
  onNavigate
}: {
  item: NavItem;
  pathname: string;
  accent?: string;
  badge: number | null;
  onNavigate: () => void;
}) {
  const selected = isSelected(pathname, item.to);
  return (
    <ListItemButton
      component={Link}
      to={item.to}
      selected={selected}
      onClick={onNavigate}
      aria-current={selected ? "page" : undefined}
      sx={{
        "& .MuiListItemIcon-root": { color: selected ? accent ?? colors.primary : colors.disabled },
        "&.Mui-selected": {
          backgroundColor: colors.surface,
          boxShadow: "0 1px 2px rgba(29, 27, 23, 0.06)",
          "&:hover": { backgroundColor: colors.surface }
        },
        "&.Mui-selected::before": {
          content: '""',
          position: "absolute",
          left: 0,
          top: 5,
          bottom: 5,
          width: 2,
          borderRadius: 2,
          backgroundColor: accent ?? colors.primary
        }
      }}
    >
      <ListItemIcon sx={{ "& svg": { fontSize: 17 } }}>{item.icon}</ListItemIcon>
      <ListItemText primary={item.label} />
      {item.beta ? <BetaChip sx={{ ml: 0.75 }} /> : null}
      {badge !== null && badge > 0 ? (
        <Box
          component="span"
          sx={{
            minWidth: 20,
            height: 18,
            px: 0.6,
            borderRadius: 999,
            display: "grid",
            placeItems: "center",
            backgroundColor: selected ? accent ?? colors.primary : colors.surfaceSunken,
            color: selected ? colors.surface : colors.inkMuted,
            fontSize: 9.5,
            fontWeight: 600,
            fontVariantNumeric: "tabular-nums"
          }}
        >
          {badge}
        </Box>
      ) : null}
    </ListItemButton>
  );
}

export default function AppShell() {
  const theme = useTheme();
  const desktop = useMediaQuery(theme.breakpoints.up("md"));
  const [mobileOpen, setMobileOpen] = useState(false);
  const [paletteOpen, setPaletteOpen] = useState(false);
  const location = useLocation();
  const locale = useLocale();
  const groups = navGroups();
  const currentTitle = routeTitle(location.pathname);
  const currentModule = moduleForPath(location.pathname);
  const snapshot = useApi<StatusSnapshot>((signal) => getJSON("/status", signal), [], {
    intervalMs: 15000
  });

  useEffect(() => {
    document.documentElement.lang = locale === "zh" ? "zh-CN" : "en";
  }, [locale]);

  useEffect(() => {
    const handler = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        setPaletteOpen((current) => !current);
      }
    };
    window.addEventListener("keydown", handler);
    return () => window.removeEventListener("keydown", handler);
  }, []);

  useEffect(() => {
    setMobileOpen(false);
  }, [location.pathname]);

  const drawer = (
    <Box sx={{ display: "flex", flexDirection: "column", height: "100%" }}>
      <Stack direction="row" spacing={1.25} sx={{ alignItems: "center", px: 2.5, minHeight: 68 }}>
        <BrandMark size={36} />
        <Box sx={{ minWidth: 0 }}>
          <Typography
            component="div"
            sx={{
              fontFamily: theme.fonts.display,
              fontSize: 23,
              fontWeight: 500,
              lineHeight: 1,
              letterSpacing: "-0.02em",
              color: colors.ink
            }}
          >
            Levier<span style={{ color: colors.primary }}>.</span>
          </Typography>
          <Typography
            variant="overline"
            component="div"
            sx={{ mt: 0.4, color: colors.inkMuted, fontSize: 8.5, letterSpacing: "0.18em" }}
          >
            Console
          </Typography>
        </Box>
      </Stack>
      <Divider />
      <Box sx={{ flexGrow: 1, overflowY: "auto", py: 1.5 }}>
        {groups.map((group) => {
          const groupAccent = group.module ? moduleAccents[group.module].color : colors.primary;
          return (
            <Box key={group.id} sx={{ mb: 0.75 }}>
              <Stack
                direction="row"
                spacing={0.75}
                sx={{ alignItems: "center", px: 2.5, pb: 0.4, pt: 0.25 }}
              >
                <Box
                  aria-hidden="true"
                  sx={{ width: 4, height: 4, borderRadius: "50%", backgroundColor: groupAccent }}
                />
                <Typography
                  variant="overline"
                  component="div"
                  sx={{
                    color: colors.inkMuted,
                    fontSize: 8.5,
                    letterSpacing: "0.13em",
                    lineHeight: 1.4
                  }}
                >
                  {group.label}
                </Typography>
              </Stack>
              <List aria-label={group.label} sx={{ py: 0 }}>
                {group.items.map((item) => (
                  <NavRow
                    key={item.to}
                    item={item}
                    pathname={location.pathname}
                    accent={groupAccent}
                    badge={navBadgeValue(item, snapshot.data)}
                    onNavigate={() => setMobileOpen(false)}
                  />
                ))}
              </List>
            </Box>
          );
        })}
      </Box>
      <Divider />
      <Box sx={{ py: 1.25 }}>
        <VersionLabel />
      </Box>
    </Box>
  );

  return (
    <Box sx={{ display: "flex", minHeight: "100vh", backgroundColor: colors.canvas }}>
      <Box component="nav" aria-label={t("侧栏导航")} sx={{ width: { md: DRAWER_WIDTH }, flexShrink: { md: 0 } }}>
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
        <Toolbar sx={{ gap: 1.25 }}>
          {!desktop ? (
            <IconButton edge="start" onClick={() => setMobileOpen(true)} aria-label={t("打开导航")}>
              <MenuIcon />
            </IconButton>
          ) : null}
          <Stack direction="row" spacing={0.9} sx={{ alignItems: "center", minWidth: 0 }}>
            <Typography
              variant="caption"
              sx={{
                color: currentModule ? colors.inkMuted : colors.disabled,
                letterSpacing: "0.11em",
                textTransform: "uppercase",
                fontSize: 9,
                display: { xs: "none", sm: "block" }
              }}
            >
              {currentModule?.label ?? "Workspace"}
            </Typography>
            <Typography
              variant="caption"
              sx={{ color: colors.lineStrong, display: { xs: "none", sm: "block" } }}
            >
              /
            </Typography>
            <Typography
              variant="caption"
              sx={{ color: colors.ink, fontWeight: 600, letterSpacing: "0.01em", fontSize: 11.5 }}
            >
              {currentTitle}
            </Typography>
          </Stack>
          <Box sx={{ flexGrow: 1 }} />
          <ButtonBase
            onClick={() => setPaletteOpen(true)}
            aria-label={t("搜索或跳转")}
            aria-keyshortcuts="Control+K Meta+K"
            sx={{
              display: "inline-flex",
              alignItems: "center",
              gap: 0.75,
              height: 30,
              px: 1.1,
              borderRadius: 1.25,
              border: `1px solid ${colors.line}`,
              backgroundColor: colors.surface,
              color: colors.inkMuted,
              transition: "border-color 150ms ease, color 150ms ease, background-color 150ms ease",
              "&:hover": { borderColor: colors.lineStrong, color: colors.ink, backgroundColor: colors.surfaceHover },
              "&:focus-visible": { outline: `2px solid ${colors.primary}`, outlineOffset: 1 }
            }}
          >
            <SearchIcon sx={{ fontSize: 16 }} />
            <Typography
              variant="caption"
              sx={{ display: { xs: "none", sm: "block" }, fontSize: 10.5, whiteSpace: "nowrap" }}
            >
              {t("搜索或跳转")}</Typography>
            <Box
              component="kbd"
              sx={{
                display: { xs: "none", sm: "block" },
                px: 0.55,
                py: 0.1,
                borderRadius: 0.6,
                border: `1px solid ${colors.line}`,
                backgroundColor: colors.surfaceSunken,
                color: colors.inkMuted,
                fontFamily: theme.fonts.mono,
                fontSize: 9,
                lineHeight: 1.5
              }}
            >
              {COMMAND_KEY}
            </Box>
          </ButtonBase>
          <Tooltip title={t("文档站")}>
            <IconButton
              component="a"
              href={externalLinks.docs}
              target="_blank"
              rel="noopener noreferrer"
              aria-label={t("打开文档站（新标签页）")}
              sx={{ width: 30, height: 30 }}
            >
              <MenuBookOutlined sx={{ fontSize: 18 }} />
            </IconButton>
          </Tooltip>
          <Tooltip title="GitHub">
            <IconButton
              component="a"
              href={externalLinks.github}
              target="_blank"
              rel="noopener noreferrer"
              aria-label={t("打开 GitHub 仓库（新标签页）")}
              sx={{ width: 30, height: 30 }}
            >
              <GitHub sx={{ fontSize: 18 }} />
            </IconButton>
          </Tooltip>
          <LanguageToggle />
          <ControlPlaneStatus />
        </Toolbar>
      </AppBar>

      <Box
        component="main"
        sx={{
          flexGrow: 1,
          minWidth: 0,
          minHeight: "100vh",
          pt: "60px"
        }}
      >
        <ModuleContextBar />
        <Box
          sx={{
            maxWidth: 1560,
            mx: "auto",
            px: { xs: 2, sm: 3, md: 4 },
            py: { xs: 2.5, md: 3.5 }
          }}
        >
          <Outlet />
        </Box>
      </Box>

      <CommandPalette open={paletteOpen} onClose={() => setPaletteOpen(false)} />
    </Box>
  );
}
