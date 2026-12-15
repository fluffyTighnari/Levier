import {
  Alert,
  Box,
  Chip,
  Dialog,
  DialogContent,
  DialogTitle,
  DialogActions,
  Button,
  Stack,
  Typography
} from "@mui/material";

import type { AdminRuntimeRevisionDiffFile, AdminRuntimeRevisionDiffResponse } from "../api/types";
import { EmptyState, ErrorState, LoadingState } from "./AsyncState";
import { colors } from "../theme";
import { t } from "../i18n";


interface RevisionDiffDialogProps {
  open: boolean;
  title: string;
  loading: boolean;
  error: string | null;
  diff: AdminRuntimeRevisionDiffResponse | null;
  onClose: () => void;
}

function statusColor(status: AdminRuntimeRevisionDiffFile["status"]) {
  switch (status) {
    case "added":
      return colors.success;
    case "removed":
      return colors.error;
    default:
      return colors.info;
  }
}

function statusText(status: AdminRuntimeRevisionDiffFile["status"]) {
  switch (status) {
    case "added":
      return t("新增");
    case "removed":
      return t("删除");
    default:
      return t("修改");
  }
}

function PatchView({ patch }: { patch: string }) {
  return (
    <Box
      component="pre"
      sx={{
        m: 0,
        p: 1.5,
        borderRadius: 1,
        backgroundColor: colors.surfaceSunken,
        fontFamily: "monospace",
        fontSize: 12,
        lineHeight: 1.6,
        overflowX: "auto",
        whiteSpace: "pre"
      }}
    >
      {patch.split("\n").map((line, index) => {
        let color = "text.primary";
        let background = "transparent";
        if (line.startsWith("+++") || line.startsWith("---")) {
          color = "text.secondary";
        } else if (line.startsWith("+")) {
          color = "#1b7f3a";
          background = "rgba(0, 200, 83, 0.08)";
        } else if (line.startsWith("-")) {
          color = "#b0003a";
          background = "rgba(255, 2, 102, 0.08)";
        } else if (line.startsWith("@@")) {
          color = colors.primary;
        }
        return (
          <Box key={index} component="span" sx={{ display: "block", color, backgroundColor: background }}>
            {line || " "}
          </Box>
        );
      })}
    </Box>
  );
}

export default function RevisionDiffDialog({
  open,
  title,
  loading,
  error,
  diff,
  onClose
}: RevisionDiffDialogProps) {
  return (
    <Dialog open={open} onClose={onClose} maxWidth="lg" fullWidth>
      <DialogTitle>{title}</DialogTitle>
      <DialogContent dividers>
        {loading ? <LoadingState label={t("正在生成差异…")} /> : null}
        {!loading && error ? <ErrorState title={t("差异生成失败")} error={new Error(error)} /> : null}
        {!loading && !error && diff ? (
          diff.files.length === 0 ? (
            <EmptyState title={t("没有差异")} description={t("目标版本与对比对象内容一致。")} />
          ) : (
            <Stack spacing={2}>
              <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: "wrap" }}>
                <Chip size="small" label={t("文件 {0}", [diff.files.length])} />
                <Chip size="small" color="success" variant="outlined" label={`+${diff.additions}`} />
                <Chip size="small" color="error" variant="outlined" label={`-${diff.deletions}`} />
                {diff.from_revision_id ? (
                  <Chip size="small" variant="outlined" label={t("对比 {0}", [diff.from_revision_id])} />
                ) : (
                  <Chip size="small" variant="outlined" label={t("对比当前工作区")} />
                )}
              </Stack>
              {diff.truncated ? (
                <Alert severity="warning">{t("差异过大，尾部内容已截断。")}</Alert>
              ) : null}
              {diff.files.map((file) => (
                <Box key={file.path}>
                  <Stack
                    direction="row"
                    spacing={1}
                    sx={{ alignItems: "center", mb: 0.75, flexWrap: "wrap" }}
                  >
                    <Typography variant="body2" className="mono" sx={{ fontWeight: 500 }}>
                      {file.path}
                    </Typography>
                    <Chip
                      size="small"
                      label={statusText(file.status)}
                      sx={{ color: statusColor(file.status), borderColor: statusColor(file.status) }}
                      variant="outlined"
                    />
                    <Typography variant="caption" color="text.secondary">
                      +{file.additions} / -{file.deletions}
                    </Typography>
                    {file.truncated ? <Chip size="small" label={t("截断")} color="warning" /> : null}
                  </Stack>
                  {file.binary ? (
                    <Alert severity="info">{t("二进制或过大文件，未生成文本 diff。")}</Alert>
                  ) : (
                    <PatchView patch={file.patch ?? ""} />
                  )}
                </Box>
              ))}
            </Stack>
          )
        ) : null}
      </DialogContent>
      <DialogActions>
        <Button onClick={onClose}>{t("关闭")}</Button>
      </DialogActions>
    </Dialog>
  );
}
