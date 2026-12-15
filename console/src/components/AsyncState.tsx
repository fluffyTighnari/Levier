import type { ReactNode } from "react";
import { Alert, AlertTitle, Box, Button, CircularProgress, Stack, Typography } from "@mui/material";

import { ApiError } from "../api/client";
import { colors } from "../theme";
import { t } from "../i18n";


export function LoadingState({ label = t("正在加载…") }: { label?: string }) {
  return (
    <Stack
      role="status"
      aria-live="polite"
      spacing={2}
      sx={{
        minHeight: 160,
        width: "100%",
        color: "text.secondary",
        alignItems: "center",
        justifyContent: "center"
      }}
    >
      <CircularProgress size={28} thickness={4} />
      <Typography variant="body2">{label}</Typography>
    </Stack>
  );
}

interface ErrorStateProps {
  title?: string;
  error?: Error;
  onRetry?: () => void;
}

export function ErrorState({ title = t("加载失败"), error, onRetry }: ErrorStateProps) {
  const detail = error instanceof ApiError ? `${error.message}${error.code ? `（${error.code}）` : ""}` : error?.message;
  return (
    <Alert
      severity="error"
      action={
        onRetry ? (
          <Button color="inherit" size="small" onClick={onRetry}>
            {t("重试")}</Button>
        ) : undefined
      }
    >
      <AlertTitle>{title}</AlertTitle>
      <Typography variant="body2" component="div">
        {detail ?? t("请求没有完成，请稍后重试。")}
      </Typography>
      {error instanceof ApiError && error.requestId ? (
        <Typography variant="caption" component="div" className="mono" sx={{ mt: 0.5, opacity: 0.8 }}>
          request_id: {error.requestId}
        </Typography>
      ) : null}
    </Alert>
  );
}

interface EmptyStateProps {
  icon?: ReactNode;
  title: string;
  description?: string;
  action?: ReactNode;
}

export function EmptyState({ icon, title, description, action }: EmptyStateProps) {
  return (
    <Box
      sx={{
        display: "flex",
        flexDirection: "column",
        alignItems: "center",
        justifyContent: "center",
        textAlign: "center",
        gap: 1.5,
        px: 3,
        py: 6,
        minHeight: 180
      }}
    >
      {icon ? (
        <Box
          aria-hidden="true"
          sx={{
            width: 56,
            height: 56,
            borderRadius: 1,
            display: "grid",
            placeItems: "center",
            backgroundColor: colors.primarySoft,
            color: colors.primary,
            "& svg": { fontSize: 28 }
          }}
        >
          {icon}
        </Box>
      ) : null}
      <Typography variant="h6" component="p" sx={{ fontWeight: 500 }}>
        {title}
      </Typography>
      {description ? (
        <Typography variant="body2" color="text.secondary" sx={{ maxWidth: 520 }}>
          {description}
        </Typography>
      ) : null}
      {action ? <Box sx={{ mt: 0.5 }}>{action}</Box> : null}
    </Box>
  );
}

interface StaleNoticeProps {
  error?: Error;
  onRetry?: () => void;
}

export function StaleNotice({ error, onRetry }: StaleNoticeProps) {
  if (!error) {
    return null;
  }
  return (
    <Alert
      severity="warning"
      sx={{ mb: 2 }}
      action={
        onRetry ? (
          <Button color="inherit" size="small" onClick={onRetry}>
            {t("重试")}</Button>
        ) : undefined
      }
    >
      {t("刷新失败，正在显示上次数据。")}{error instanceof ApiError ? `（${error.message}）` : ""}
    </Alert>
  );
}
