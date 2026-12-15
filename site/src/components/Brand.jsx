import { Box, Link, Typography } from "@mui/material";

import iconURL from "../assets/wrench-icon.png";

export function Brand({ href = "/", sublabel, onClick, compact = false }) {
  return (
    <Link
      href={href}
      onClick={onClick}
      underline="none"
      sx={{
        display: "inline-flex",
        alignItems: "center",
        gap: 1.25,
        flex: "none",
        minWidth: 0,
        color: "text.primary",
        "&:hover": { color: "text.primary" }
      }}
    >
      <Box
        component="img"
        src={iconURL}
        alt=""
        aria-hidden="true"
        sx={{
          width: 32,
          height: 32,
          display: "block",
          flex: "none",
          objectFit: "contain",
          pointerEvents: "none",
          userSelect: "none"
        }}
      />
      <Box sx={{ display: "flex", alignItems: "baseline", gap: 1.25, minWidth: 0 }}>
        <Typography
          component="span"
          sx={{
            fontFamily: (theme) => theme.fonts.body,
            fontSize: "0.875rem",
            fontWeight: 600,
            letterSpacing: "0.15em",
            lineHeight: 1,
            whiteSpace: "nowrap"
          }}
        >
          LEVIER
          <Box component="span" sx={{ color: "primary.main" }}>.</Box>
        </Typography>
        {!compact && sublabel ? (
          <Typography
            component="span"
            sx={{
              display: { xs: "none", sm: "inline" },
              pl: 1.5,
              ml: 0.25,
              borderLeft: 1,
              borderColor: "divider",
              fontSize: "0.75rem",
              color: "text.secondary",
              lineHeight: 1.4,
              whiteSpace: "nowrap"
            }}
          >
            {sublabel}
          </Typography>
        ) : null}
      </Box>
    </Link>
  );
}
