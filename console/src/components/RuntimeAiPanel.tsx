import type { PointerEvent as ReactPointerEvent } from "react";
import { useEffect, useRef, useState } from "react";
import { Link as RouterLink } from "react-router-dom";
import {
  AutoAwesomeOutlined,
  Close,
  DeleteSweepOutlined,
  InsertDriveFileOutlined,
  Refresh as RefreshIcon,
  SendOutlined,
  StopCircleOutlined,
  TuneOutlined
} from "@mui/icons-material";
import {
  Alert,
  Box,
  Button,
  Chip,
  CircularProgress,
  IconButton,
  LinearProgress,
  Stack,
  TextField,
  Tooltip,
  Typography
} from "@mui/material";

import { ApiError, isAbortError, postJSON } from "../api/client";
import type { AdminRuntimeAssistResponse } from "../api/types";
import { colors } from "../theme";
import { t } from "../i18n";

type QuickPrompt = {
  label: string;
  prompt: string;
};

const QUICK_PROMPTS: QuickPrompt[] = [
  {
    label: "补充注释",
    prompt: "在不改变外部行为的前提下，为当前文件补充清晰的类型注解和关键注释。"
  },
  {
    label: "提取函数",
    prompt: "重构当前文件：提取职责清晰的辅助函数，保持现有对外行为和入口签名不变。"
  },
  {
    label: "错误处理",
    prompt: "检查当前文件并补充必要的输入校验、错误处理和清晰的失败信息，不改变成功路径。"
  },
  {
    label: "SDK 实践",
    prompt: "按 Levier Runtime SDK 的推荐方式重构当前文件，确保 run(ctx) 的返回值和生命周期处理正确，并保留现有功能。"
  }
];

type UserMessage = {
  id: string;
  role: "user";
  text: string;
  path: string;
  at: number;
};

type ProposalMessage = {
  id: string;
  role: "assistant";
  kind: "proposal";
  proposal: AdminRuntimeAssistResponse;
  instruction: string;
  path: string;
  at: number;
  resolution?: "applied" | "filled" | "dismissed";
  saveError?: string;
};

type ErrorMessage = {
  id: string;
  role: "assistant";
  kind: "error";
  instruction: string;
  message: string;
  code?: string;
  at: number;
};

type AiMessage = UserMessage | ProposalMessage | ErrorMessage;

type RuntimeAiPanelProps = {
  runtimeName: string;
  selectedPath: string;
  baseHash: string;
  dirty: boolean;
  width: number;
  docked: boolean;
  onClose: () => void;
  onResizePointerDown: (event: ReactPointerEvent<HTMLElement>) => void;
  onResetWidth: () => void;
  onFillContent: (content: string) => void;
  onSaveContent: (path: string, content: string) => Promise<void>;
};

function diffStats(patch: string) {
  let added = 0;
  let removed = 0;
  for (const line of patch.split("\n")) {
    if (line.startsWith("+++") || line.startsWith("---")) {
      continue;
    }
    if (line.startsWith("+")) {
      added += 1;
    } else if (line.startsWith("-")) {
      removed += 1;
    }
  }
  return { added, removed };
}

function DiffPreview({ patch }: { patch: string }) {
  return (
    <Box
      component="pre"
      sx={{
        m: 0,
        p: 1.25,
        maxHeight: 300,
        overflow: "auto",
        borderRadius: 1,
        border: `1px solid ${colors.line}`,
        backgroundColor: colors.surface,
        fontFamily: (theme) => theme.fonts.mono,
        fontSize: 11.5,
        lineHeight: 1.55,
        whiteSpace: "pre"
      }}
    >
      {patch.split("\n").map((line, index) => {
        let color = "text.primary";
        let background = "transparent";
        if (line.startsWith("+++") || line.startsWith("---")) {
          color = "text.secondary";
        } else if (line.startsWith("+")) {
          color = colors.success;
          background = "rgba(47, 107, 80, 0.08)";
        } else if (line.startsWith("-")) {
          color = colors.error;
          background = "rgba(168, 48, 34, 0.08)";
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

function resolutionLabel(resolution: ProposalMessage["resolution"]) {
  switch (resolution) {
    case "applied":
      return t("已保存");
    case "filled":
      return t("已填入编辑器");
    case "dismissed":
      return t("已忽略");
    default:
      return "";
  }
}

export default function RuntimeAiPanel({
  runtimeName,
  selectedPath,
  baseHash,
  dirty,
  width,
  docked,
  onClose,
  onResizePointerDown,
  onResetWidth,
  onFillContent,
  onSaveContent
}: RuntimeAiPanelProps) {
  const [messages, setMessages] = useState<AiMessage[]>([]);
  const [instruction, setInstruction] = useState("");
  const [loading, setLoading] = useState(false);
  const [pendingPath, setPendingPath] = useState("");
  const [inputError, setInputError] = useState<string | null>(null);
  const [savingId, setSavingId] = useState("");

  const idRef = useRef(0);
  const runSeqRef = useRef(0);
  const abortRef = useRef<AbortController | null>(null);
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const inputRef = useRef<HTMLTextAreaElement | null>(null);

  const nextId = () => `ai-${++idRef.current}`;

  const updateMessage = (id: string, updater: (message: AiMessage) => AiMessage) => {
    setMessages((previous) => previous.map((message) => (message.id === id ? updater(message) : message)));
  };

  const messageCountRef = useRef(0);
  useEffect(() => {
    const node = scrollRef.current;
    const previousCount = messageCountRef.current;
    messageCountRef.current = messages.length;
    if (!node) {
      return;
    }
    if (messages.length === 0) {
      node.scrollTop = 0;
      return;
    }
    // Only follow the conversation when a message is added or generation
    // starts; re-rendering an unchanged empty state must keep it scrolled to top.
    if (messages.length !== previousCount || loading) {
      node.scrollTop = node.scrollHeight;
    }
  }, [messages, loading]);

  useEffect(() => {
    runSeqRef.current += 1;
    abortRef.current?.abort();
    abortRef.current = null;
    setMessages([]);
    setInstruction("");
    setInputError(null);
    setLoading(false);
    setPendingPath("");
    setSavingId("");
  }, [runtimeName]);

  useEffect(
    () => () => {
      runSeqRef.current += 1;
      abortRef.current?.abort();
    },
    []
  );

  const runAssist = async (rawInstruction: string) => {
    if (loading) {
      return;
    }
    const goal = rawInstruction.trim();
    if (!selectedPath) {
      setInputError(t("请先选择要修改的文件。"));
      return;
    }
    if (!goal) {
      setInputError(t("请先描述目标逻辑。"));
      return;
    }
    const path = selectedPath;
    setInputError(null);
    setInstruction("");
    setPendingPath(path);
    const seq = ++runSeqRef.current;
    const controller = new AbortController();
    abortRef.current = controller;
    setLoading(true);
    setMessages((previous) => [
      ...previous,
      { id: nextId(), role: "user", text: goal, path, at: Date.now() }
    ]);
    try {
      const result = await postJSON<AdminRuntimeAssistResponse>(
        `/admin/runtimes/${encodeURIComponent(runtimeName)}/assist`,
        { instruction: goal, path },
        controller.signal
      );
      if (seq !== runSeqRef.current) {
        return;
      }
      setMessages((previous) => [
        ...previous,
        {
          id: nextId(),
          role: "assistant",
          kind: "proposal",
          proposal: result,
          instruction: goal,
          path: result.path || path,
          at: Date.now()
        }
      ]);
    } catch (error) {
      if (seq !== runSeqRef.current) {
        return;
      }
      if (isAbortError(error)) {
        setMessages((previous) => [
          ...previous,
          {
            id: nextId(),
            role: "assistant",
            kind: "error",
            instruction: goal,
            message: t("已取消生成。"),
            code: "ABORTED",
            at: Date.now()
          }
        ]);
      } else {
        const code = error instanceof ApiError ? error.code : undefined;
        const message = error instanceof Error ? error.message : t("AI 请求失败");
        setMessages((previous) => [
          ...previous,
          {
            id: nextId(),
            role: "assistant",
            kind: "error",
            instruction: goal,
            message,
            code,
            at: Date.now()
          }
        ]);
      }
    } finally {
      if (seq === runSeqRef.current) {
        if (abortRef.current === controller) {
          abortRef.current = null;
        }
        setLoading(false);
        setPendingPath("");
      }
    }
  };

  const cancelAssist = () => {
    abortRef.current?.abort();
  };

  const clearConversation = () => {
    runSeqRef.current += 1;
    abortRef.current?.abort();
    abortRef.current = null;
    setMessages([]);
    setInputError(null);
    setLoading(false);
    setPendingPath("");
    setSavingId("");
  };

  const choosePrompt = (prompt: string) => {
    setInstruction(prompt);
    setInputError(null);
    inputRef.current?.focus();
  };

  const canApplyProposal = (message: ProposalMessage) =>
    !message.resolution && !savingId && message.path === selectedPath;

  const fillProposal = (message: ProposalMessage) => {
    if (!canApplyProposal(message)) {
      return;
    }
    if (dirty && !window.confirm(t("应用 AI 建议会覆盖当前编辑器中未保存的修改，继续？"))) {
      return;
    }
    onFillContent(message.proposal.content);
    updateMessage(message.id, (current) =>
      current.role === "assistant" && current.kind === "proposal"
        ? { ...current, resolution: "filled", saveError: undefined }
        : current
    );
  };

  const dismissProposal = (message: ProposalMessage) => {
    if (!canApplyProposal(message)) {
      return;
    }
    updateMessage(message.id, (current) =>
      current.role === "assistant" && current.kind === "proposal"
        ? { ...current, resolution: "dismissed", saveError: undefined }
        : current
    );
  };

  const applyAndSave = async (message: ProposalMessage) => {
    if (!canApplyProposal(message)) {
      return;
    }
    if (dirty && !window.confirm(t("应用 AI 建议会覆盖当前编辑器中未保存的修改，继续？"))) {
      return;
    }
    setSavingId(message.id);
    updateMessage(message.id, (current) =>
      current.role === "assistant" && current.kind === "proposal"
        ? { ...current, saveError: undefined }
        : current
    );
    try {
      await onSaveContent(message.proposal.path, message.proposal.content);
      updateMessage(message.id, (current) =>
        current.role === "assistant" && current.kind === "proposal"
          ? { ...current, resolution: "applied", saveError: undefined }
          : current
      );
    } catch (error) {
      const text =
        error instanceof ApiError && error.status === 409
          ? t("文件已被其他编辑修改，请刷新后重试。")
          : error instanceof Error
            ? error.message
            : t("保存 AI 修改失败");
      updateMessage(message.id, (current) =>
        current.role === "assistant" && current.kind === "proposal"
          ? { ...current, saveError: text }
          : current
      );
    } finally {
      setSavingId("");
    }
  };

  const renderProposal = (message: ProposalMessage) => {
    const stats = diffStats(message.proposal.diff ?? "");
    const pathMismatch = message.path !== selectedPath;
    return (
      <Stack
        key={message.id}
        spacing={1}
        sx={{
          p: 1.25,
          borderRadius: 1.5,
          border: `1px solid ${colors.line}`,
          backgroundColor: colors.surfaceSunken
        }}
      >
        <Stack direction="row" spacing={0.75} sx={{ alignItems: "center", flexWrap: "wrap" }}>
          <AutoAwesomeOutlined sx={{ fontSize: 15, color: colors.primary }} />
          <Typography variant="body2" sx={{ fontWeight: 600, minWidth: 0 }}>
            {t("AI 建议：")}
            <span className="mono">{message.proposal.path}</span>
          </Typography>
          <Box sx={{ flexGrow: 1 }} />
          {message.resolution ? (
            <Chip
              size="small"
              variant="outlined"
              color={message.resolution === "applied" ? "success" : message.resolution === "filled" ? "info" : "default"}
              label={resolutionLabel(message.resolution)}
              sx={{ height: 20, fontSize: 10.5 }}
            />
          ) : null}
        </Stack>
        <Stack direction="row" spacing={0.75} useFlexGap sx={{ alignItems: "center", flexWrap: "wrap" }}>
          {message.proposal.provider ? (
            <Chip size="small" label={message.proposal.provider} sx={{ height: 20, fontSize: 10.5 }} />
          ) : null}
          {message.proposal.model ? (
            <Chip
              size="small"
              variant="outlined"
              label={message.proposal.model}
              sx={{ height: 20, fontSize: 10.5 }}
            />
          ) : null}
          <Chip
            size="small"
            variant="outlined"
            label={stats.added === 0 && stats.removed === 0 ? t("无内容变化") : `+${stats.added} -${stats.removed}`}
            sx={{ height: 20, fontSize: 10.5 }}
          />
        </Stack>
        {message.proposal.diff ? (
          <DiffPreview patch={message.proposal.diff} />
        ) : (
          <Alert severity="info">{t("AI 返回的内容与当前文件相同。")}</Alert>
        )}
        {pathMismatch && !message.resolution ? (
          <Alert severity="info">
            {t("该建议针对 {0}，请先打开该文件再应用。", [message.path])}
          </Alert>
        ) : null}
        {message.saveError ? (
          <Alert
            severity="error"
            action={
              <Button color="inherit" size="small" onClick={() => void applyAndSave(message)}>
                {t("重试")}
              </Button>
            }
          >
            {message.saveError}
          </Alert>
        ) : null}
        {!message.resolution ? (
          <Stack direction="row" spacing={1} sx={{ justifyContent: "flex-end", flexWrap: "wrap" }}>
            <Button size="small" onClick={() => dismissProposal(message)} disabled={Boolean(savingId)}>
              {t("取消")}
            </Button>
            <Button
              size="small"
              variant="outlined"
              onClick={() => fillProposal(message)}
              disabled={!canApplyProposal(message) || pathMismatch}
            >
              {t("填入编辑器")}
            </Button>
            <Button
              size="small"
              variant="contained"
              onClick={() => void applyAndSave(message)}
              disabled={!canApplyProposal(message) || pathMismatch}
            >
              {savingId === message.id ? t("保存中…") : t("应用并保存")}
            </Button>
          </Stack>
        ) : null}
      </Stack>
    );
  };

  const renderMessage = (message: AiMessage) => {
    if (message.role === "user") {
      return (
        <Stack key={message.id} spacing={0.5} sx={{ alignItems: "flex-end" }}>
          <Typography variant="caption" color="text.secondary" sx={{ fontSize: 10.5 }}>
            {t("你")} · <span className="mono">{message.path}</span>
          </Typography>
          <Box
            sx={{
              maxWidth: "94%",
              px: 1.25,
              py: 0.9,
              borderRadius: "10px 10px 2px 10px",
              backgroundColor: colors.primarySoft,
              color: colors.ink
            }}
          >
            <Typography variant="body2" sx={{ whiteSpace: "pre-wrap", fontSize: 12.5 }}>
              {message.text}
            </Typography>
          </Box>
        </Stack>
      );
    }
    if (message.kind === "proposal") {
      return renderProposal(message);
    }
    const aborted = message.code === "ABORTED";
    return (
      <Alert
        key={message.id}
        severity={aborted ? "info" : "error"}
        action={
          aborted ? undefined : (
            <Stack direction="row" spacing={0.5}>
              {message.code === "ASSISTANT_NOT_CONFIGURED" ? (
                <Button color="inherit" size="small" component={RouterLink} to="/models">
                  {t("模型配置")}
                </Button>
              ) : null}
              <Button
                color="inherit"
                size="small"
                startIcon={<RefreshIcon sx={{ fontSize: 14 }} />}
                disabled={loading || !selectedPath}
                onClick={() => void runAssist(message.instruction)}
              >
                {t("重试")}
              </Button>
            </Stack>
          )
        }
      >
        <Typography variant="body2">{message.message}</Typography>
      </Alert>
    );
  };

  return (
    <Box
      component="aside"
      id="runtime-ai-panel"
      aria-label={t("AI 助手")}
      sx={{
        position: docked ? "relative" : "absolute",
        top: 0,
        right: 0,
        bottom: 0,
        // Leave the editor at least ~300px when docked beside it; the panel
        // stays usable down to 320px, and collapses to an overlay on xs.
        width: docked ? `clamp(320px, calc(100% - 300px), ${width}px)` : { xs: "100%", sm: width },
        maxWidth: "100%",
        flexShrink: 0,
        display: "flex",
        flexDirection: "column",
        minHeight: 0,
        zIndex: docked ? "auto" : 6,
        borderLeft: `1px solid ${colors.line}`,
        backgroundColor: colors.surface,
        boxShadow: docked ? "none" : "-12px 0 32px rgba(29, 27, 23, 0.14)"
      }}
    >
      <Box
        role="separator"
        aria-orientation="vertical"
        aria-label={t("调整 AI 面板宽度")}
        onPointerDown={onResizePointerDown}
        onDoubleClick={onResetWidth}
        sx={{
          position: "absolute",
          left: -3,
          top: 0,
          bottom: 0,
          width: 6,
          cursor: "col-resize",
          zIndex: 2,
          "&:hover": { backgroundColor: colors.primarySoftStrong }
        }}
      />

      <Stack
        direction="row"
        spacing={0.75}
        sx={{
          height: 42,
          px: 1.5,
          alignItems: "center",
          borderBottom: `1px solid ${colors.lineSoft}`,
          flexShrink: 0
        }}
      >
        <Box
          sx={{
            width: 26,
            height: 26,
            borderRadius: 1,
            display: "grid",
            placeItems: "center",
            flexShrink: 0,
            backgroundColor: colors.primarySoft,
            color: colors.primary
          }}
        >
          <AutoAwesomeOutlined sx={{ fontSize: 15 }} />
        </Box>
        <Typography variant="h5" sx={{ color: colors.ink, fontWeight: 600 }}>
          {t("AI 助手")}
        </Typography>
        {loading ? <Chip size="small" color="info" label={t("生成中")} sx={{ height: 20, fontSize: 10.5 }} /> : null}
        <Box sx={{ flexGrow: 1 }} />
        <Tooltip title={t("模型配置")}>
          <IconButton
            component={RouterLink}
            to="/models"
            size="small"
            aria-label={t("模型配置")}
            sx={{ width: 28, height: 28 }}
          >
            <TuneOutlined sx={{ fontSize: 17 }} />
          </IconButton>
        </Tooltip>
        <Tooltip title={t("清空对话")}>
          <span>
            <IconButton
              size="small"
              aria-label={t("清空对话")}
              disabled={loading || messages.length === 0}
              onClick={clearConversation}
              sx={{ width: 28, height: 28 }}
            >
              <DeleteSweepOutlined sx={{ fontSize: 17 }} />
            </IconButton>
          </span>
        </Tooltip>
        <Tooltip title={t("隐藏 AI 面板")}>
          <IconButton
            size="small"
            aria-label={t("隐藏 AI 面板")}
            onClick={onClose}
            sx={{ width: 28, height: 28 }}
          >
            <Close fontSize="small" />
          </IconButton>
        </Tooltip>
      </Stack>

      <Box
        component="section"
        aria-label={t("当前文件")}
        sx={{
          mx: 1.5,
          mt: 1,
          px: 1.25,
          height: 34,
          borderRadius: 1,
          border: `1px solid ${colors.line}`,
          backgroundColor: colors.surfaceSunken,
          display: "flex",
          alignItems: "center",
          gap: 0.75,
          minWidth: 0,
          flexShrink: 0
        }}
      >
        <InsertDriveFileOutlined
          sx={{ fontSize: 15, color: selectedPath ? colors.primary : colors.disabled, flexShrink: 0 }}
        />
        <Typography
          variant="caption"
          className="mono"
          noWrap
          sx={{ flex: 1, minWidth: 0, fontWeight: 500, fontSize: 11.5, color: selectedPath ? colors.ink : colors.inkMuted }}
        >
          {selectedPath || t("未选择文件")}
        </Typography>
        {dirty ? (
          <Chip size="small" color="warning" label={t("未保存")} sx={{ height: 20, fontSize: 10, flexShrink: 0 }} />
        ) : null}
        {selectedPath ? (
          <Typography
            variant="caption"
            color="text.secondary"
            className="mono"
            noWrap
            sx={{ fontSize: 10, flexShrink: 0 }}
          >
            hash {baseHash ? baseHash.slice(0, 8) : "—"}
          </Typography>
        ) : null}
      </Box>

      <Box
        ref={scrollRef}
        role="log"
        aria-label={t("AI 对话")}
        aria-live="polite"
        sx={{ flex: 1, minHeight: 0, overflow: "auto", px: 1.5, py: 1.25 }}
      >
        {messages.length === 0 && !loading ? (
          <Stack spacing={1.25} sx={{ py: 0.25 }}>
            <Stack spacing={0.25} sx={{ minWidth: 0 }}>
              <Stack direction="row" spacing={0.75} sx={{ alignItems: "center" }}>
                <Box
                  sx={{
                    width: 24,
                    height: 24,
                    borderRadius: 1,
                    display: "grid",
                    placeItems: "center",
                    flexShrink: 0,
                    backgroundColor: colors.primarySoft,
                    color: colors.primary
                  }}
                >
                  <AutoAwesomeOutlined sx={{ fontSize: 14 }} />
                </Box>
                <Typography variant="h6" sx={{ fontWeight: 600, color: colors.ink, fontSize: 12.5 }}>
                  {t("开始一段修改对话")}
                </Typography>
              </Stack>
              <Typography
                variant="body2"
                color="text.secondary"
                sx={{ fontSize: 11, lineHeight: 1.55, pl: 0.25 }}
              >
                {t("AI 会读取当前文件并返回完整替换文件，只有点击应用并保存才会写入工作区。")}
              </Typography>
            </Stack>
            <Box
              sx={{
                p: 1,
                borderRadius: 1.25,
                border: `1px solid ${colors.line}`,
                backgroundColor: colors.surfaceSunken
              }}
            >
              <Typography
                variant="caption"
                color="text.secondary"
                component="div"
                sx={{ mb: 0.75, fontSize: 10.5, fontWeight: 600, letterSpacing: "0.02em" }}
              >
                {t("快捷目标")}
              </Typography>
              <Box
                sx={{
                  display: "grid",
                  gridTemplateColumns: "repeat(2, minmax(0, 1fr))",
                  gap: 0.75
                }}
              >
                {QUICK_PROMPTS.map((item) => (
                  <Button
                    key={item.label}
                    size="small"
                    variant="outlined"
                    title={t(item.prompt)}
                    disabled={loading || !selectedPath}
                    onClick={() => choosePrompt(t(item.prompt))}
                    sx={{
                      justifyContent: "flex-start",
                      minWidth: 0,
                      minHeight: 28,
                      py: 0.25,
                      px: 0.9,
                      fontSize: 11,
                      fontWeight: 500,
                      color: colors.inkSecondary,
                      borderColor: colors.line,
                      backgroundColor: colors.surface,
                      whiteSpace: "nowrap",
                      overflow: "hidden",
                      "&:hover": {
                        backgroundColor: colors.surfaceHover,
                        borderColor: colors.lineStrong,
                        color: colors.ink
                      }
                    }}
                  >
                    <Box
                      component="span"
                      sx={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}
                    >
                      {t(item.label)}
                    </Box>
                  </Button>
                ))}
              </Box>
            </Box>
          </Stack>
        ) : (
          <Stack spacing={1.75}>
            {messages.map(renderMessage)}

            {loading ? (
              <Stack
                spacing={0.9}
                role="status"
                sx={{
                  p: 1.25,
                  borderRadius: 1.5,
                  border: `1px solid ${colors.line}`,
                  backgroundColor: colors.surfaceSunken
                }}
              >
                <Stack direction="row" spacing={1} sx={{ alignItems: "center" }}>
                  <CircularProgress size={14} thickness={5} />
                  <Typography variant="body2" sx={{ fontWeight: 600 }}>
                    {t("正在生成修改建议…")}
                  </Typography>
                </Stack>
                <LinearProgress sx={{ borderRadius: 99, height: 4 }} />
                <Typography variant="caption" color="text.secondary">
                  {t("正在读取 {0} 并请求默认模型 provider，通常需要几秒。", [pendingPath || selectedPath])}
                </Typography>
              </Stack>
            ) : null}

            {inputError ? <Alert severity="warning">{inputError}</Alert> : null}
          </Stack>
        )}
      </Box>

      <Box
        sx={{
          px: 1.5,
          pt: 1,
          pb: 1.25,
          borderTop: `1px solid ${colors.lineSoft}`,
          flexShrink: 0,
          backgroundColor: colors.surface
        }}
      >
        <TextField
          inputRef={inputRef}
          multiline
          minRows={2}
          maxRows={6}
          fullWidth
          size="small"
          label={t("目标逻辑")}
          placeholder={t("例如：把工具调用拆到 helpers/tools.py，保留现有回复行为。")}
          value={instruction}
          onChange={(event) => setInstruction(event.target.value)}
          disabled={loading}
          onKeyDown={(event) => {
            if (event.key === "Enter" && (event.metaKey || event.ctrlKey)) {
              event.preventDefault();
              void runAssist(instruction);
            }
          }}
          slotProps={{ htmlInput: { maxLength: 4000 } }}
        />
        <Stack direction="row" spacing={1} sx={{ mt: 1, alignItems: "center", minWidth: 0 }}>
          <Typography
            variant="caption"
            color="text.secondary"
            className="mono"
            sx={{ fontSize: 10.5, flexShrink: 0 }}
          >
            {instruction.length}/4000
          </Typography>
          <Typography
            variant="caption"
            color="text.secondary"
            noWrap
            sx={{ fontSize: 10.5, flex: 1, minWidth: 0, overflow: "hidden", textOverflow: "ellipsis" }}
          >
            {t("Ctrl/Cmd + Enter 发送")}
          </Typography>
          {loading ? (
            <Button
              size="small"
              variant="outlined"
              startIcon={<StopCircleOutlined sx={{ fontSize: 15 }} />}
              onClick={cancelAssist}
              sx={{
                flexShrink: 0,
                minHeight: 30,
                py: 0.25,
                px: 1,
                fontSize: 11,
                whiteSpace: "nowrap",
                "& .MuiButton-startIcon": { ml: 0, mr: 0.5 }
              }}
            >
              {t("停止")}
            </Button>
          ) : null}
          <Button
            variant="contained"
            size="small"
            startIcon={<SendOutlined sx={{ fontSize: 16 }} />}
            disabled={loading || !selectedPath}
            onClick={() => void runAssist(instruction)}
            sx={{
              flexShrink: 0,
              minHeight: 32,
              py: 0.5,
              px: 1.5,
              fontSize: 11.5,
              whiteSpace: "nowrap",
              "& .MuiButton-startIcon": { ml: 0, mr: 0.5 }
            }}
          >
            {loading ? t("生成中…") : t("AI 生成 / 修改")}
          </Button>
        </Stack>
      </Box>
    </Box>
  );
}
