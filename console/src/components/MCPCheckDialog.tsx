import {
  Alert,
  Box,
  Button,
  Chip,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  List,
  ListItem,
  Stack,
  Typography
} from "@mui/material";

import type { MCPCheckResult } from "../api/types";
import { t } from "../i18n";


interface MCPCheckDialogProps {
  open: boolean;
  title: string;
  loading: boolean;
  error: string | null;
  result: MCPCheckResult | null;
  onClose: () => void;
}

export default function MCPCheckDialog({
  open,
  title,
  loading,
  error,
  result,
  onClose
}: MCPCheckDialogProps) {
  return (
    <Dialog open={open} onClose={loading ? undefined : onClose} fullWidth maxWidth="sm">
      <DialogTitle>{title}</DialogTitle>
      <DialogContent dividers>
        {loading ? (
          <Stack direction="row" spacing={1.5} sx={{ alignItems: "center", py: 2 }}>
            <CircularProgress size={22} />
            <Typography variant="body2" color="text.secondary">
              {t("正在通过 MCP Runtime 打开临时会话并列出工具…")}</Typography>
          </Stack>
        ) : error ? (
          <Alert severity="error">{error}</Alert>
        ) : result ? (
          <Stack spacing={1.5}>
            <Alert severity={result.reachable ? "success" : "error"}>
              {result.reachable ? t("MCP Runtime 与 MCP Server 握手成功。") : t("检查失败。")}
            </Alert>
            {result.error ? <Alert severity="error">{result.error}</Alert> : null}
            {result.fix ? (
              <Typography variant="body2" color="text.secondary">
                {t("修复：")}{result.fix}
              </Typography>
            ) : null}
            {result.tools.length > 0 ? (
              <Box>
                <Typography variant="overline" color="text.secondary">
                  Tools
                </Typography>
                <List dense disablePadding>
                  {result.tools.map((tool) => (
                    <ListItem key={tool.namespaced_name ?? tool.name} disableGutters>
                      <Stack spacing={0.25} sx={{ minWidth: 0 }}>
                        <Typography variant="body2" className="mono">
                          {tool.name}
                        </Typography>
                        {tool.description ? (
                          <Typography variant="caption" color="text.secondary">
                            {tool.description}
                          </Typography>
                        ) : null}
                      </Stack>
                    </ListItem>
                  ))}
                </List>
              </Box>
            ) : null}
            <Stack direction="row" spacing={0.75} useFlexGap sx={{ flexWrap: "wrap" }}>
              <Chip size="small" color="success" variant="outlined" label={`allowed ${result.allowed.length}`} />
              <Chip
                size="small"
                color={result.rejected.length > 0 ? "warning" : "default"}
                variant="outlined"
                label={`rejected ${result.rejected.length}`}
              />
            </Stack>
            {result.rejected.length > 0 ? (
              <Typography variant="caption" color="text.secondary">
                rejected: {result.rejected.join(", ")}
              </Typography>
            ) : null}
            <Typography variant="caption" color="text.secondary">
              {t("未调用任何 MCP 工具。检查耗时")}{" "}{result.duration_ms} ms.
            </Typography>
          </Stack>
        ) : (
          <Typography variant="body2" color="text.secondary">
            {t("尚无检查结果。")}</Typography>
        )}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose} disabled={loading}>
          {t("关闭")}</Button>
      </DialogActions>
    </Dialog>
  );
}
