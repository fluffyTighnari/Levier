import { Box } from "@mui/material";

import iconURL from "../assets/wrench-icon.png";

interface BrandMarkProps {
  size?: number;
  title?: string;
}

/**
 * The product mark is the transparent wrench artwork. The wordmark
 * next to it already supplies the accessible name; the image stays decorative.
 */
export default function BrandMark({ size = 34, title = "Levier" }: BrandMarkProps) {
  return (
    <Box
      component="img"
      src={iconURL}
      alt=""
      aria-hidden="true"
      title={title}
      sx={{
        width: size,
        height: size,
        display: "block",
        flexShrink: 0,
        objectFit: "contain",
        // The PNG is transparent; keep it from inheriting link/color effects.
        pointerEvents: "none",
        userSelect: "none"
      }}
    />
  );
}
