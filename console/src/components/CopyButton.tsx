import { useEffect, useRef, useState } from "react";
import { Check, ContentCopy } from "@mui/icons-material";
import { IconButton, Tooltip } from "@mui/material";

interface CopyButtonProps {
  value: string;
  label?: string;
  size?: "small" | "medium";
}

export default function CopyButton({ value, label = "复制", size = "small" }: CopyButtonProps) {
  const [copied, setCopied] = useState(false);
  const timer = useRef<number | undefined>(undefined);

  useEffect(() => {
    return () => {
      if (timer.current !== undefined) {
        window.clearTimeout(timer.current);
      }
    };
  }, []);

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(true);
      if (timer.current !== undefined) {
        window.clearTimeout(timer.current);
      }
      timer.current = window.setTimeout(() => setCopied(false), 1600);
    } catch {
      setCopied(false);
    }
  };

  return (
    <Tooltip title={copied ? "已复制" : label}>
      <IconButton
        size={size}
        onClick={(event) => {
          event.stopPropagation();
          void copy();
        }}
        aria-label={copied ? "已复制" : label}
        sx={{ p: 0.5 }}
      >
        {copied ? <Check fontSize="inherit" /> : <ContentCopy fontSize="inherit" />}
      </IconButton>
    </Tooltip>
  );
}
