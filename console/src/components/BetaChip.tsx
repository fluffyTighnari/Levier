import { Box } from "@mui/material";
import type { SxProps, Theme } from "@mui/material/styles";

import { colors } from "../theme";

/**
 * Small, consistent Beta marker for Runner-backed UI surfaces. It is rendered
 * as a visual badge and kept out of accessible names so existing controls keep
 * their labels.
 */
export default function BetaChip({
  sx,
  title = "Beta feature"
}: {
  sx?: SxProps<Theme>;
  title?: string;
}) {
  return (
    <Box
      component="span"
      aria-hidden="true"
      title={title}
      sx={{
        display: "inline-flex",
        alignItems: "center",
        justifyContent: "center",
        flexShrink: 0,
        ml: 0.5,
        px: 0.6,
        py: "1px",
        borderRadius: "4px",
        border: `1px solid ${colors.warning}`,
        backgroundColor: colors.warningSoft,
        color: colors.warning,
        fontSize: 8.5,
        fontWeight: 700,
        lineHeight: 1.35,
        letterSpacing: "0.04em",
        whiteSpace: "nowrap",
        verticalAlign: "middle",
        ...sx
      }}
    >
      Beta
    </Box>
  );
}
