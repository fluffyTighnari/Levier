import {
  CheckCircleOutlined,
  ErrorOutlined,
  InfoOutlined,
  WarningAmberOutlined
} from "@mui/icons-material";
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

import type { ProbeCheck, ProbeResponse } from "../api/types";
import { t } from "../i18n";


interface ProbeDialogProps {
  open: boolean;
  title: string;
  loading: boolean;
  error: string | null;
  result: ProbeResponse | null;
  onClose: () => void;
}

function severityIcon(check: ProbeCheck) {
  if (check.ok) {
    return <CheckCircleOutlined fontSize="small" color="success" />;
  }
  if (check.severity === "warning") {
    return <WarningAmberOutlined fontSize="small" color="warning" />;
  }
  if (check.severity === "info") {
    return <InfoOutlined fontSize="small" color="info" />;
  }
  return <ErrorOutlined fontSize="small" color="error" />;
}

function severityColor(check: ProbeCheck): "success" | "warning" | "error" | "info" {
  if (check.ok) {
    return "success";
  }
  return check.severity === "warning" ? "warning" : check.severity === "info" ? "info" : "error";
}

export default function ProbeDialog({
  open,
  title,
  loading,
  error,
  result,
  onClose
}: ProbeDialogProps) {
  return (
    <Dialog open={open} onClose={loading ? undefined : onClose} fullWidth maxWidth="sm">
      <DialogTitle>{title}</DialogTitle>
      <DialogContent dividers>
        {loading ? (
          <Stack direction="row" spacing={1.5} sx={{ alignItems: "center", py: 2 }}>
            <CircularProgress size={22} />
            <Typography variant="body2" color="text.secondary">
              {t("正在检查控制面持有的连接与配置…")}</Typography>
          </Stack>
        ) : error ? (
          <Alert severity="error">{error}</Alert>
        ) : result ? (
          <Stack spacing={1.5}>
            <Alert severity={result.ok ? "success" : "warning"}>
              {result.ok
                ? t("检查通过。")
                : t("存在未就绪项；按每项的修复提示处理后重试。")}
              {result.runtime_name
                ? t(" Runtime：{0}{1}。", [
                    result.runtime_name,
                    result.runtime_source === "app_binding" ? t("（来自 App 绑定）") : ""
                  ])
                : ""}
            </Alert>
            <List dense disablePadding>
              {result.checks.map((check) => (
                <ListItem
                  key={check.name}
                  disableGutters
                  sx={{ alignItems: "flex-start", py: 0.75, gap: 1 }}
                >
                  <Box sx={{ pt: 0.25 }}>{severityIcon(check)}</Box>
                  <Box sx={{ minWidth: 0, flexGrow: 1 }}>
                    <Stack direction="row" spacing={1} sx={{ alignItems: "center", flexWrap: "wrap" }}>
                      <Typography variant="body2" className="mono" sx={{ fontWeight: 500 }}>
                        {check.name}
                      </Typography>
                      <Chip
                        size="small"
                        label={check.ok ? "ok" : check.severity}
                        color={severityColor(check)}
                        variant={check.ok ? "outlined" : "filled"}
                      />
                    </Stack>
                    {check.detail ? (
                      <Typography variant="body2" color="text.secondary" sx={{ mt: 0.25 }}>
                        {check.detail}
                      </Typography>
                    ) : null}
                    {check.fix ? (
                      <Typography variant="caption" color="text.secondary" sx={{ mt: 0.5, display: "block" }}>
                        {t("修复：")}{check.fix}
                      </Typography>
                    ) : null}
                  </Box>
                </ListItem>
              ))}
            </List>
            <Typography variant="caption" color="text.secondary">
              {t("未执行工具、未调用模型、未创建 Run。检查耗时")}{" "}{result.duration_ms} ms.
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
