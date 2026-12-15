import { useEffect, useMemo, useRef, useState } from "react";
import type { ReactNode } from "react";
import { GitHub, MenuBookOutlined, Search as SearchIcon } from "@mui/icons-material";
import {
  Box,
  ButtonBase,
  Dialog,
  InputAdornment,
  Stack,
  TextField,
  Typography
} from "@mui/material";
import { useNavigate } from "react-router-dom";

import { externalLinks } from "../externalLinks";
import { t, useLocale } from "../i18n";
import { modules, navGroups } from "../navigation";
import { colors } from "../theme";


interface CommandPaletteProps {
  open: boolean;
  onClose: () => void;
}

interface PaletteItem {
  key: string;
  label: string;
  description: string;
  moduleLabel: string;
  moduleColor: string;
  icon: ReactNode;
  to?: string;
  href?: string;
  external?: boolean;
  keywords?: string;
}

function collectItems(): PaletteItem[] {
  const moduleDefs = modules();
  const internal = navGroups().flatMap((group) => {
    const module = group.module ? moduleDefs[group.module] : null;
    const moduleColor =
      group.module === "orchestrate"
        ? colors.primary
        : group.module === "capabilities"
          ? colors.navy
          : group.module === "observe"
            ? colors.info
            : colors.inkMuted;
    return group.items.map((item) => ({
      key: item.to,
      label: item.label,
      description: item.description,
      moduleLabel: module?.label ?? "Workbench",
      moduleColor,
      icon: item.icon,
      to: item.to
    }));
  });
  return [
    ...internal,
    {
      key: "external-docs",
      label: t("文档站"),
      description: t("Console、CLI、SDK 与 API 指南"),
      moduleLabel: "Resources",
      moduleColor: colors.info,
      icon: <MenuBookOutlined />,
      href: externalLinks.docs,
      external: true,
      keywords: t("docs documentation guide help 文档")
    },
    {
      key: "external-github",
      label: "GitHub",
      description: t("源码、Issue、Release 与示例"),
      moduleLabel: "Resources",
      moduleColor: colors.inkMuted,
      icon: <GitHub />,
      href: externalLinks.github,
      external: true,
      keywords: t("github source code issues release repo 仓库")
    }
  ];
}

export default function CommandPalette({ open, onClose }: CommandPaletteProps) {
  const navigate = useNavigate();
  const locale = useLocale();
  const items = useMemo(collectItems, [locale]);
  const [query, setQuery] = useState("");
  const [activeIndex, setActiveIndex] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);

  const filtered = useMemo(() => {
    const needle = query.trim().toLowerCase();
    if (!needle) {
      return items;
    }
    return items.filter((item) =>
      `${item.label} ${item.description} ${item.moduleLabel} ${item.to ?? ""} ${item.href ?? ""} ${
        item.keywords ?? ""
      }`
        .toLowerCase()
        .includes(needle)
    );
  }, [items, query]);

  useEffect(() => {
    if (open) {
      setQuery("");
      setActiveIndex(0);
      const timer = window.setTimeout(() => inputRef.current?.focus(), 30);
      return () => window.clearTimeout(timer);
    }
    return undefined;
  }, [open]);

  useEffect(() => {
    setActiveIndex(0);
  }, [query]);

  const go = (item: PaletteItem) => {
    if (item.href) {
      window.open(item.href, "_blank", "noopener,noreferrer");
    } else if (item.to) {
      navigate(item.to);
    }
    onClose();
  };

  return (
    <Dialog open={open} onClose={onClose} maxWidth="sm" fullWidth>
      <Box sx={{ p: 1.25, pb: 0.75 }}>
        <TextField
          inputRef={inputRef}
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          placeholder={t("搜索页面、文档、GitHub，或输入 /runs…")}
          fullWidth
          variant="outlined"
          slotProps={{
            input: {
              "aria-label": t("搜索页面或资源"),
              startAdornment: (
                <InputAdornment position="start">
                  <SearchIcon fontSize="small" />
                </InputAdornment>
              ),
              sx: {
                backgroundColor: colors.surfaceSunken,
                "& .MuiOutlinedInput-notchedOutline": { borderColor: "transparent" },
                "&:hover .MuiOutlinedInput-notchedOutline": { borderColor: colors.line },
                "&.Mui-focused .MuiOutlinedInput-notchedOutline": { borderColor: colors.primary }
              }
            }
          }}
          onKeyDown={(event) => {
            if (event.key === "ArrowDown") {
              event.preventDefault();
              setActiveIndex((current) => Math.min(filtered.length - 1, current + 1));
            } else if (event.key === "ArrowUp") {
              event.preventDefault();
              setActiveIndex((current) => Math.max(0, current - 1));
            } else if (event.key === "Enter" && filtered[activeIndex]) {
              event.preventDefault();
              go(filtered[activeIndex]);
            }
          }}
        />
      </Box>

      <Box
        role="listbox"
        aria-label={t("页面与资源")}
        sx={{
          maxHeight: 420,
          overflowY: "auto",
          p: 0.75,
          borderTop: `1px solid ${colors.line}`
        }}
      >
        {filtered.length === 0 ? (
          <Typography variant="body2" color="text.secondary" sx={{ p: 2.5, textAlign: "center" }}>
            {t("没有匹配的页面或资源")}</Typography>
        ) : (
          filtered.map((item, index) => (
            <ButtonBase
              key={item.key}
              role="option"
              aria-selected={index === activeIndex}
              onClick={() => go(item)}
              onMouseEnter={() => setActiveIndex(index)}
              sx={{
                display: "flex",
                width: "100%",
                textAlign: "left",
                alignItems: "center",
                gap: 1.25,
                px: 1.25,
                py: 1,
                borderRadius: 1.25,
                color: colors.ink,
                backgroundColor: index === activeIndex ? colors.surfaceSunken : "transparent",
                "&:focus-visible": { outline: `2px solid ${colors.primary}`, outlineOffset: -2 }
              }}
            >
              <Box
                sx={{
                  width: 30,
                  height: 30,
                  borderRadius: 1,
                  display: "grid",
                  placeItems: "center",
                  flexShrink: 0,
                  color: item.moduleColor,
                  backgroundColor: colors.surface,
                  border: `1px solid ${colors.line}`,
                  "& svg": { fontSize: 17 }
                }}
              >
                {item.icon}
              </Box>
              <Box sx={{ minWidth: 0, flexGrow: 1 }}>
                <Stack direction="row" spacing={0.75} sx={{ alignItems: "baseline" }}>
                  <Typography variant="body2" sx={{ fontWeight: 600 }}>
                    {item.label}
                  </Typography>
                  <Typography variant="caption" sx={{ color: item.moduleColor }}>
                    {item.moduleLabel}
                  </Typography>
                </Stack>
                <Typography variant="caption" color="text.secondary" noWrap component="div">
                  {item.description}
                </Typography>
              </Box>
              <Typography variant="caption" className="mono" color="text.disabled">
                {item.external ? "↗" : item.to}
              </Typography>
            </ButtonBase>
          ))
        )}
      </Box>
      <Stack
        direction="row"
        spacing={2}
        sx={{
          px: 2,
          py: 1,
          borderTop: `1px solid ${colors.line}`,
          color: colors.inkMuted,
          fontSize: 10.5
        }}
      >
        <span>{t("↑↓ 选择")}</span>
        <span>{t("↵ 打开")}</span>
        <span>{t("esc 关闭")}</span>
      </Stack>
    </Dialog>
  );
}

