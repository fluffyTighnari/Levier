import { useEffect, useRef } from "react";
import { Box, Stack, Typography } from "@mui/material";
import { alpha } from "@mui/material/styles";
import { Link, useLocation } from "react-router-dom";

import { moduleAccent, moduleForPath } from "../navigation";
import { colors } from "../theme";
import { t } from "../i18n";
import BetaChip from "./BetaChip";


function activeItem(pathname: string, to: string) {
  return to === "/" ? pathname === "/" : pathname === to || pathname.startsWith(`${to}/`);
}

export default function ModuleContextBar() {
  const location = useLocation();
  const module = moduleForPath(location.pathname);
  const activeRef = useRef<HTMLElement | null>(null);

  useEffect(() => {
    activeRef.current?.scrollIntoView({ inline: "nearest", block: "nearest" });
  }, [location.pathname]);

  if (!module) {
    return null;
  }
  const accent = moduleAccent(module);

  return (
    <Box
      component="nav"
      aria-label={t("{0} 模块导航", [module.label])}
      sx={{
        position: "sticky",
        top: 60,
        zIndex: (theme) => theme.zIndex.appBar - 1,
        borderBottom: `1px solid ${colors.line}`,
        backgroundColor: alpha(colors.canvas, 0.9),
        backdropFilter: "blur(14px) saturate(1.1)"
      }}
    >
      <Box
        sx={{
          maxWidth: 1560,
          mx: "auto",
          px: { xs: 2, sm: 3, md: 4 },
          minHeight: 44,
          display: "flex",
          alignItems: "stretch",
          gap: { xs: 1, md: 2 }
        }}
      >
        <Stack
          direction="row"
          spacing={0.9}
          sx={{ alignItems: "center", flexShrink: 0, display: { xs: "none", sm: "flex" } }}
        >
          <Box
            aria-hidden="true"
            sx={{ width: 6, height: 6, borderRadius: "50%", backgroundColor: accent.color }}
          />
          <Typography
            variant="overline"
            sx={{ color: colors.ink, fontSize: 9.5, letterSpacing: "0.12em", whiteSpace: "nowrap" }}
          >
            {module.label}
          </Typography>
        </Stack>

        <Box
          aria-hidden="true"
          sx={{ width: "1px", my: 1.25, backgroundColor: colors.line, display: { xs: "none", sm: "block" }, flexShrink: 0 }}
        />

        <Stack
          direction="row"
          spacing={0.25}
          sx={{
            alignItems: "stretch",
            overflowX: "auto",
            flexGrow: 1,
            scrollbarWidth: "none",
            "&::-webkit-scrollbar": { display: "none" }
          }}
        >
          {module.items.map((item) => {
            const selected = activeItem(location.pathname, item.to);
            return (
              <Box
                key={item.to}
                ref={
                  selected
                    ? (node: HTMLElement | null) => {
                        activeRef.current = node;
                      }
                    : undefined
                }
                component={Link}
                to={item.to}
                aria-current={selected ? "page" : undefined}
                sx={{
                  position: "relative",
                  display: "inline-flex",
                  alignItems: "center",
                  gap: 0.75,
                  px: 1.25,
                  flexShrink: 0,
                  color: selected ? accent.color : colors.inkMuted,
                  fontWeight: selected ? 600 : 500,
                  fontSize: 12,
                  whiteSpace: "nowrap",
                  transition: "color 150ms ease",
                  "&:hover": { color: colors.ink },
                  "&:focus-visible": {
                    outline: `2px solid ${accent.color}`,
                    outlineOffset: -3,
                    borderRadius: 4
                  },
                  "&::after": selected
                    ? {
                        content: '""',
                        position: "absolute",
                        left: 8,
                        right: 8,
                        bottom: 0,
                        height: 2,
                        borderRadius: "2px 2px 0 0",
                        backgroundColor: accent.color
                      }
                    : undefined
                }}
              >
                <Box component="span" sx={{ display: "flex", "& svg": { fontSize: 15 } }}>
                  {item.icon}
                </Box>
                {item.label}
                {item.beta ? <BetaChip /> : null}
              </Box>
            );
          })}
        </Stack>

        <Typography
          variant="caption"
          sx={{
            alignSelf: "center",
            color: colors.inkMuted,
            whiteSpace: "nowrap",
            display: { xs: "none", lg: "block" },
            flexShrink: 0
          }}
        >
          {module.hint}
        </Typography>
      </Box>
    </Box>
  );
}
