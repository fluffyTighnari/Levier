import { useState } from "react";
import { ExpandLess, ExpandMore } from "@mui/icons-material";
import { Box, Button } from "@mui/material";
import { t } from "../i18n";


interface JsonDisclosureProps {
  value: unknown;
  label?: string;
  defaultOpen?: boolean;
}

function isEmpty(value: unknown): boolean {
  if (value === undefined || value === null) {
    return true;
  }
  if (typeof value === "string") {
    return value.trim() === "";
  }
  if (Array.isArray(value)) {
    return value.length === 0;
  }
  if (typeof value === "object") {
    return Object.keys(value as Record<string, unknown>).length === 0;
  }
  return false;
}

export default function JsonDisclosure({ value, label = t("查看 payload"), defaultOpen = false }: JsonDisclosureProps) {
  const [open, setOpen] = useState(defaultOpen);
  if (isEmpty(value)) {
    return null;
  }
  return (
    <Box sx={{ mt: 1 }}>
      <Button
        size="small"
        onClick={() => setOpen((current) => !current)}
        endIcon={open ? <ExpandLess /> : <ExpandMore />}
        sx={{ minHeight: 0, py: 0.25, px: 0.5, fontSize: 12 }}
      >
        {open ? t("收起") : label}
      </Button>
      {open ? <pre className="event-payload">{JSON.stringify(value, null, 2)}</pre> : null}
    </Box>
  );
}
