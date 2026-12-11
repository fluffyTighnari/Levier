import { useEffect, useMemo, useState } from "react";
import { Link as RouterLink, useParams } from "react-router-dom";
import {
  AddOutlined,
  ArrowBack,
  ArticleOutlined,
  AutoAwesomeOutlined,
  CheckCircleOutlined,
  DifferenceOutlined,
  FolderOpenOutlined,
  HistoryOutlined,
  LockOutlined,
  Refresh as RefreshIcon,
  SaveOutlined,
  ScienceOutlined,
  WarningAmberOutlined
} from "@mui/icons-material";
import {
  Alert,
  Box,
  Button,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Divider,
  List,
  ListItemButton,
  ListItemIcon,
  Snackbar,
  Stack,
  TextField,
  Tooltip,
  Typography,
  useTheme
} from "@mui/material";

import { ApiError, getJSON, postJSON, putJSON } from "../api/client";
import type {
  AdminRuntimeAssistResponse,
  AdminRuntimeRevisionActionResponse,
  AdminRuntimeRevisionDiffResponse,
  AdminRuntimeRevisionListResponse,
  AdminRuntimeRevisionView,
  AdminRuntimeWorkspaceFile,
  AdminRuntimeWorkspaceTree,
  Runtime,
  RuntimeContainerLogs,
  RuntimeContainerStatus
} from "../api/types";
import { EmptyState, ErrorState, LoadingState, StaleNotice } from "../components/AsyncState";
import PageHeader from "../components/PageHeader";
import Panel from "../components/Panel";
import RevisionDiffDialog from "../components/RevisionDiffDialog";
import RuntimeTerminal from "../components/RuntimeTerminal";
import SandboxTestDialog from "../components/SandboxTestDialog";
import { useApi } from "../hooks/useApi";
import { formatDate, formatRelative } from "../lib/format";
import { colors } from "../theme";

function runtimeBase(runtimeName: string) {
  return `/admin/runtimes/${encodeURIComponent(runtimeName)}`;
}

function fileURL(runtimeName: string, path: string) {
  return `${runtimeBase(runtimeName)}/workspace/file?path=${encodeURIComponent(path)}`;
}

function formatBytes(value: number) {
  if (value < 1024) {
    return `${value} B`;
  }
  if (value < 1024 * 1024) {
    return `${(value / 1024).toFixed(1)} KiB`;
  }
  return `${(value / (1024 * 1024)).toFixed(1)} MiB`;
}

function revisionStatus(revision: AdminRuntimeRevisionView) {
  switch (revision.status) {
    case "active":
      return <Chip size="small" color="success" label="当前版本" />;
    case "superseded":
      return <Chip size="small" variant="outlined" label="已有新版本" />;
    default:
      return <Chip size="small" color="info" variant="outlined" label="草稿" />;
  }
}

function DiffPreview({ patch }: { patch: string }) {
  return (
    <Box
      component="pre"
      sx={{
        m: 0,
        p: 1.5,
        maxHeight: 380,
        overflow: "auto",
        borderRadius: 1,
        backgroundColor: colors.surfaceSunken,
        fontFamily: "monospace",
        fontSize: 12,
        lineHeight: 1.6,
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

type Toast = { severity: "success" | "warning" | "error"; message: string };

function RuntimeContainerPanel({ runtimeName, onToast }: { runtimeName: string; onToast: (toast: Toast) => void }) {
  const theme = useTheme();
  const status = useApi<RuntimeContainerStatus>(
    (signal) => getJSON(`${runtimeBase(runtimeName)}/container`, signal),
    [runtimeName],
    { intervalMs: 10000 }
  );
  const [busy, setBusy] = useState("");
  const [logsOpen, setLogsOpen] = useState(false);
  const [logs, setLogs] = useState("");
  const [logsError, setLogsError] = useState<string | null>(null);

  const action = async (name: "start" | "stop" | "restart") => {
    setBusy(name);
    try {
      await postJSON(`${runtimeBase(runtimeName)}/container/${name}`);
      status.reload();
      onToast({ severity: "success", message: `容器已${name === "start" ? "启动" : name === "stop" ? "停止" : "重启"}` });
    } catch (error) {
      onToast({ severity: "error", message: error instanceof Error ? error.message : "容器操作失败" });
    } finally {
      setBusy("");
    }
  };

  const openLogs = async () => {
    setLogsOpen(true);
    setLogs("");
    setLogsError(null);
    try {
      const result = await getJSON<RuntimeContainerLogs>(
        `${runtimeBase(runtimeName)}/container/logs?tail=300`
      );
      setLogs(result.logs || "（没有日志）");
    } catch (error) {
      setLogsError(error instanceof Error ? error.message : "读取日志失败");
    }
  };

  return (
    <>
      <Panel
        title="容器"
        subtitle={status.data?.container_id ? `id ${status.data.container_id.slice(0, 12)}` : "托管 Runtime 容器"}
        action={
          <Stack direction="row" spacing={0.75} useFlexGap sx={{ flexWrap: "wrap" }}>
            <Chip
              size="small"
              color={status.data?.running ? "success" : "default"}
              label={status.data?.running ? "运行中" : status.data?.state || "未知"}
            />
            <Button
              size="small"
              variant="outlined"
              disabled={Boolean(busy) || status.data?.running}
              onClick={() => void action("start")}
            >
              启动
            </Button>
            <Button
              size="small"
              variant="outlined"
              disabled={Boolean(busy) || !status.data?.running}
              onClick={() => void action("stop")}
            >
              停止
            </Button>
            <Button
              size="small"
              variant="contained"
              disabled={Boolean(busy)}
              onClick={() => void action("restart")}
            >
              重启
            </Button>
            <Button size="small" variant="text" onClick={() => void openLogs()}>
              日志
            </Button>
          </Stack>
        }
      >
        <Stack direction="row" spacing={2} useFlexGap sx={{ flexWrap: "wrap" }}>
          <Typography variant="body2" color="text.secondary">
            revision <span className="mono">{status.data?.revision_id || "—"}</span>
          </Typography>
          <Typography variant="body2" color="text.secondary">
            state <span className="mono">{status.data?.state || "—"}</span>
          </Typography>
          {status.error ? <Typography variant="body2" color="error">{status.error.message}</Typography> : null}
        </Stack>
      </Panel>

      <Dialog open={logsOpen} onClose={() => setLogsOpen(false)} maxWidth="lg" fullWidth>
        <DialogTitle>容器日志 · {runtimeName}</DialogTitle>
        <DialogContent dividers>
          {logsError ? (
            <Alert severity="error">{logsError}</Alert>
          ) : (
            <Box
              component="pre"
              sx={{
                m: 0,
                p: 1.5,
                minHeight: 220,
                maxHeight: 520,
                overflow: "auto",
                borderRadius: 1,
                backgroundColor: colors.surfaceSunken,
                fontFamily: theme.fonts.mono,
                fontSize: 12,
                whiteSpace: "pre-wrap"
              }}
            >
              {logs || "正在读取…"}
            </Box>
          )}
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setLogsOpen(false)}>关闭</Button>
          <Button variant="outlined" onClick={() => void openLogs()}>
            刷新
          </Button>
        </DialogActions>
      </Dialog>
    </>
  );
}

export default function RuntimeWorkspacePage() {
  const theme = useTheme();
  const { runtimeName = "" } = useParams();

  const tree = useApi<AdminRuntimeWorkspaceTree>(
    (signal) => getJSON(`${runtimeBase(runtimeName)}/workspace`, signal),
    [runtimeName],
    { intervalMs: 15000 }
  );
  const revisions = useApi<AdminRuntimeRevisionListResponse>(
    (signal) => getJSON(`${runtimeBase(runtimeName)}/revisions`, signal),
    [runtimeName],
    { intervalMs: 15000 }
  );
  const runtimeInfo = useApi<Runtime>(
    (signal) => getJSON(runtimeBase(runtimeName), signal),
    [runtimeName],
    { intervalMs: 15000 }
  );
  const isContainer = runtimeInfo.data?.execution_kind === "container";

  const [selectedPath, setSelectedPath] = useState("");
  const [content, setContent] = useState("");
  const [originalContent, setOriginalContent] = useState("");
  const [baseHash, setBaseHash] = useState("");
  const [fileLoading, setFileLoading] = useState(false);
  const [fileError, setFileError] = useState<string | null>(null);
  const [saveError, setSaveError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [busyAction, setBusyAction] = useState("");

  const [newFileOpen, setNewFileOpen] = useState(false);
  const [newFilePath, setNewFilePath] = useState("");
  const [newFileError, setNewFileError] = useState<string | null>(null);

  const [revisionOpen, setRevisionOpen] = useState(false);
  const [revisionMessage, setRevisionMessage] = useState("");
  const [revisionError, setRevisionError] = useState<string | null>(null);
  const [creatingRevision, setCreatingRevision] = useState(false);

  const [diffOpen, setDiffOpen] = useState(false);
  const [diffTitle, setDiffTitle] = useState("");
  const [diffLoading, setDiffLoading] = useState(false);
  const [diffError, setDiffError] = useState<string | null>(null);
  const [diff, setDiff] = useState<AdminRuntimeRevisionDiffResponse | null>(null);
  const [testRevision, setTestRevision] = useState<AdminRuntimeRevisionView | null>(null);

  const [instruction, setInstruction] = useState("");
  const [assistLoading, setAssistLoading] = useState(false);
  const [assistError, setAssistError] = useState<string | null>(null);
  const [proposal, setProposal] = useState<AdminRuntimeAssistResponse | null>(null);
  const [proposalOpen, setProposalOpen] = useState(false);

  const [toast, setToast] = useState<{ severity: "success" | "warning" | "error"; message: string } | null>(null);

  const dirty = content !== originalContent;
  const unavailable = tree.error instanceof ApiError && tree.error.status === 501;
  const files = tree.data?.files ?? [];
  const selectedFile = useMemo(
    () => files.find((file) => file.path === selectedPath),
    [files, selectedPath]
  );

  const loadFile = async (path: string) => {
    if (dirty && !window.confirm("当前文件有未保存修改，继续会丢弃这些修改。")) {
      return;
    }
    setSelectedPath(path);
    setFileLoading(true);
    setFileError(null);
    setSaveError(null);
    try {
      const file = await getJSON<AdminRuntimeWorkspaceFile>(fileURL(runtimeName, path));
      setContent(file.content);
      setOriginalContent(file.content);
      setBaseHash(file.hash);
    } catch (error) {
      setFileError(error instanceof Error ? error.message : "读取文件失败");
      setContent("");
      setOriginalContent("");
      setBaseHash("");
    } finally {
      setFileLoading(false);
    }
  };

  useEffect(() => {
    if (!selectedPath && files.length > 0) {
      void loadFile(files[0].path);
    }
    // loadFile is intentionally not a dependency: it depends on dirty state and
    // would refetch on every keystroke.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [files.length, selectedPath]);

  useEffect(() => {
    setSelectedPath("");
    setContent("");
    setOriginalContent("");
    setBaseHash("");
  }, [runtimeName]);

  const save = async () => {
    if (!selectedPath || !dirty) {
      return;
    }
    setSaving(true);
    setSaveError(null);
    try {
      const file = await putJSON<AdminRuntimeWorkspaceFile>(fileURL(runtimeName, selectedPath), {
        content,
        base_hash: baseHash
      });
      setBaseHash(file.hash);
      setOriginalContent(file.content);
      setContent(file.content);
      tree.reload();
      setToast({ severity: "success", message: `已保存 ${file.path}` });
    } catch (error) {
      if (error instanceof ApiError && error.status === 409) {
        setSaveError("文件已经被其他编辑修改。请先刷新文件，再重新应用你的改动。");
      } else {
        setSaveError(error instanceof Error ? error.message : "保存失败");
      }
    } finally {
      setSaving(false);
    }
  };

  const assist = async () => {
    const goal = instruction.trim();
    if (!goal) {
      setAssistError("请先描述目标逻辑。");
      return;
    }
    if (!selectedPath) {
      setAssistError("请先选择要修改的文件。");
      return;
    }
    setAssistLoading(true);
    setAssistError(null);
    setProposal(null);
    setProposalOpen(false);
    try {
      const result = await postJSON<AdminRuntimeAssistResponse>(
        `${runtimeBase(runtimeName)}/assist`,
        { instruction: goal, path: selectedPath }
      );
      setProposal(result);
      setProposalOpen(true);
    } catch (error) {
      setAssistError(error instanceof Error ? error.message : "AI 请求失败");
    } finally {
      setAssistLoading(false);
    }
  };

  const closeProposal = () => {
    setProposalOpen(false);
  };

  const applyProposal = async (saveNow: boolean) => {
    if (!proposal) {
      return;
    }
    setAssistError(null);
    if (!saveNow) {
      setContent(proposal.content);
      closeProposal();
      return;
    }
    setSaving(true);
    try {
      const file = await putJSON<AdminRuntimeWorkspaceFile>(fileURL(runtimeName, proposal.path), {
        content: proposal.content,
        base_hash: baseHash
      });
      setContent(file.content);
      setOriginalContent(file.content);
      setBaseHash(file.hash);
      closeProposal();
      tree.reload();
      setToast({ severity: "success", message: "AI 修改已保存" });
    } catch (error) {
      if (error instanceof ApiError && error.status === 409) {
        setAssistError("文件已被其他编辑修改，请刷新后重试。");
      } else {
        setAssistError(error instanceof Error ? error.message : "保存 AI 修改失败");
      }
    } finally {
      setSaving(false);
    }
  };

  const createFile = async () => {
    const path = newFilePath.trim();
    if (!path) {
      setNewFileError("请输入文件路径。");
      return;
    }
    setSaving(true);
    setNewFileError(null);
    try {
      const file = await putJSON<AdminRuntimeWorkspaceFile>(fileURL(runtimeName, path), {
        content: "",
        base_hash: ""
      });
      setNewFileOpen(false);
      setNewFilePath("");
      setSelectedPath(file.path);
      setContent(file.content);
      setOriginalContent(file.content);
      setBaseHash(file.hash);
      tree.reload();
      setToast({ severity: "success", message: `已创建 ${file.path}` });
    } catch (error) {
      setNewFileError(error instanceof Error ? error.message : "创建文件失败");
    } finally {
      setSaving(false);
    }
  };

  const createRevision = async () => {
    setCreatingRevision(true);
    setRevisionError(null);
    try {
      const revision = await postJSON<AdminRuntimeRevisionView>(`${runtimeBase(runtimeName)}/revisions`, {
        message: revisionMessage.trim()
      });
      setRevisionOpen(false);
      setRevisionMessage("");
      revisions.reload();
      tree.reload();
      setToast({ severity: "success", message: `已创建版本 ${revision.revision_id}` });
    } catch (error) {
      setRevisionError(error instanceof Error ? error.message : "创建版本失败");
    } finally {
      setCreatingRevision(false);
    }
  };

  const activate = async (
    revision: AdminRuntimeRevisionView,
    action: "apply" | "rollback",
    restart: boolean
  ) => {
    const base =
      action === "apply"
        ? "应用只切换 active revision 标记，不会复制文件或重启 Runtime。"
        : "回滚只切换 active revision 标记，不会复制文件或重启 Runtime。";
    const question = restart
      ? `${base}\n\n${
          isContainer
            ? "会启动/重启托管 Runtime 容器。"
            : "应用并重启会把该快照写入 current 工作区，然后让 Runner 重启映射到该 Runtime 的进程。此操作需要本机批准。"
        }继续？`
      : `${base}继续？`;
    if (!window.confirm(question)) {
      return;
    }
    setBusyAction(`${revision.revision_id}:${action}:${restart ? "restart" : "mark"}`);
    try {
      const query = restart ? "?restart=true" : "";
      const result = await postJSON<AdminRuntimeRevisionActionResponse>(
        `${runtimeBase(runtimeName)}/revisions/${encodeURIComponent(revision.revision_id)}/${action}${query}`
      );
      const verb = action === "apply" ? "应用" : "回滚";
      const suffix = restart ? "并重启" : "";
      setToast({
        severity: result.warning ? "warning" : "success",
        message: `已${verb}${suffix} ${result.revision.revision_id}${result.warning ? `：${result.warning}` : ""}`
      });
      revisions.reload();
      tree.reload();
    } catch (error) {
      setToast({ severity: "error", message: error instanceof Error ? error.message : "操作失败" });
    } finally {
      setBusyAction("");
    }
  };

  const openDiff = async (revision: AdminRuntimeRevisionView, against?: string) => {
    setDiffOpen(true);
    setDiffLoading(true);
    setDiffError(null);
    setDiff(null);
    setDiffTitle(
      against
        ? `版本差异：${revision.revision_id} ← ${against}`
        : `版本差异：${revision.revision_id} ← 当前工作区`
    );
    try {
      const query = against ? `?against=${encodeURIComponent(against)}` : "";
      const result = await getJSON<AdminRuntimeRevisionDiffResponse>(
        `${runtimeBase(runtimeName)}/revisions/${encodeURIComponent(revision.revision_id)}/diff${query}`
      );
      setDiff(result);
    } catch (error) {
      setDiffError(error instanceof Error ? error.message : "生成差异失败");
    } finally {
      setDiffLoading(false);
    }
  };

  const refresh = () => {
    tree.reload();
    revisions.reload();
  };

  if (unavailable) {
    return (
      <Box>
        <PageHeader title={`Runtime 工作区 · ${runtimeName}`} />
        <EmptyState
          icon={<FolderOpenOutlined />}
          title="工作区未配置"
          description="控制面没有启用 workspace.root。配置后重启 levier serve，再打开此页面。"
          action={
            <Button component={RouterLink} to="/runtimes" startIcon={<ArrowBack />}>
              返回 Runtimes
            </Button>
          }
        />
      </Box>
    );
  }

  if (tree.error && !tree.data) {
    return (
      <Box>
        <PageHeader title={`Runtime 工作区 · ${runtimeName}`} />
        <ErrorState error={tree.error} onRetry={refresh} />
      </Box>
    );
  }

  return (
    <Box>
      <PageHeader
        title={`Runtime · ${runtimeName}`}
        description={
          isContainer
            ? "编辑 workspace、创建不可变版本并查看差异。应用并重启会重启托管 Runtime 容器。"
            : "编辑 workspace、创建不可变版本并查看差异。应用版本只切换 active 标记；应用并重启仍需要本机批准。"
        }
        actions={
          <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: "wrap" }}>
            <Button component={RouterLink} to="/runtimes" size="small" startIcon={<ArrowBack />}>
              返回
            </Button>
            <Button size="small" variant="outlined" startIcon={<RefreshIcon />} onClick={refresh}>
              刷新
            </Button>
            <Button
              size="small"
              variant="contained"
              startIcon={<AddOutlined />}
              onClick={() => {
                setNewFilePath("");
                setNewFileError(null);
                setNewFileOpen(true);
              }}
            >
              新建文件
            </Button>
            <Button
              size="small"
              variant="outlined"
              startIcon={<HistoryOutlined />}
              onClick={() => {
                setRevisionMessage("");
                setRevisionError(null);
                setRevisionOpen(true);
              }}
            >
              创建版本
            </Button>
          </Stack>
        }
      />

      {tree.data ? <StaleNotice error={tree.error} onRetry={tree.reload} /> : null}

      <Box
        sx={{
          display: "grid",
          gridTemplateColumns: { xs: "1fr", lg: "300px minmax(0, 1fr)" },
          gap: 2,
          alignItems: "start"
        }}
      >
        <Panel title="文件" subtitle={`${files.length} 个文件 · ${formatBytes(tree.data?.total_bytes ?? 0)}`} disablePadding>
          {tree.loading && !tree.data ? (
            <LoadingState />
          ) : files.length === 0 ? (
            <EmptyState
              icon={<ArticleOutlined />}
              title="工作区是空的"
              description="新建一个文件开始编辑。第一次写入会创建 data/workspaces 下的 Runtime 目录。"
            />
          ) : (
            <List dense aria-label="工作区文件" sx={{ py: 0.5 }}>
              {files.map((file) => {
                const active = file.path === selectedPath;
                return (
                  <ListItemButton
                    key={file.path}
                    selected={active}
                    onClick={() => void loadFile(file.path)}
                    sx={{ alignItems: "flex-start", py: 0.75 }}
                  >
                    <ListItemIcon sx={{ minWidth: 32, mt: 0.25 }}>
                      <ArticleOutlined fontSize="small" color={active ? "primary" : "disabled"} />
                    </ListItemIcon>
                    <Box sx={{ minWidth: 0 }}>
                      <Typography variant="body2" className="mono" sx={{ wordBreak: "break-all" }}>
                        {file.path}
                      </Typography>
                      <Stack direction="row" spacing={0.75} sx={{ alignItems: "center", mt: 0.25 }}>
                        <Typography variant="caption" color="text.secondary">
                          {formatBytes(file.size)}
                        </Typography>
                        {file.too_large ? <Chip size="small" color="warning" label="过大" /> : null}
                      </Stack>
                    </Box>
                  </ListItemButton>
                );
              })}
            </List>
          )}
          {tree.data?.truncated ? (
            <Alert severity="warning" sx={{ m: 1.5 }}>
              文件数量或总大小超过展示上限，列表已截断。
            </Alert>
          ) : null}
        </Panel>

        <Stack spacing={2}>
          <Panel
            title={selectedPath || "编辑器"}
            subtitle={
              selectedPath
                ? `${formatBytes(selectedFile?.size ?? content.length)} · hash ${baseHash.slice(0, 10) || "—"}`
                : "从左侧选择一个文件"
            }
            action={
              selectedPath ? (
                <Stack direction="row" spacing={1} sx={{ alignItems: "center" }}>
                  {dirty ? <Chip size="small" color="warning" label="未保存" /> : null}
                  <Button
                    size="small"
                    variant="contained"
                    startIcon={<SaveOutlined />}
                    disabled={!dirty || saving}
                    onClick={() => void save()}
                  >
                    {saving ? "保存中…" : "保存"}
                  </Button>
                </Stack>
              ) : undefined
            }
            disablePadding
          >
            {fileLoading ? (
              <LoadingState label="正在读取文件…" />
            ) : fileError ? (
              <Box sx={{ p: 2 }}>
                <ErrorState title="读取文件失败" error={new Error(fileError)} />
              </Box>
            ) : !selectedPath ? (
              <EmptyState icon={<FolderOpenOutlined />} title="选择文件" description="文件内容会在这里以纯文本方式打开。" />
            ) : (
              <Box sx={{ p: 2 }}>
                {saveError ? (
                  <Alert
                    severity="error"
                    sx={{ mb: 1.5 }}
                    action={
                      <Button color="inherit" size="small" onClick={() => void loadFile(selectedPath)}>
                        刷新文件
                      </Button>
                    }
                  >
                    {saveError}
                  </Alert>
                ) : null}
                <Box
                  component="textarea"
                  aria-label="文件内容"
                  value={content}
                  onChange={(event) => setContent(event.target.value)}
                  onKeyDown={(event) => {
                    if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "s") {
                      event.preventDefault();
                      void save();
                    }
                  }}
                  spellCheck={false}
                  sx={{
                    width: "100%",
                    minHeight: 480,
                    boxSizing: "border-box",
                    p: 2,
                    border: "1px solid",
                    borderColor: "divider",
                    borderRadius: 1,
                    backgroundColor: colors.surfaceSunken,
                    color: "text.primary",
                    fontFamily: theme.fonts.mono,
                    fontSize: 13,
                    lineHeight: 1.65,
                    resize: "vertical",
                    outline: "none",
                    "&:focus": { borderColor: "primary.main", boxShadow: `0 0 0 2px ${colors.primarySoft}` }
                  }}
                />
                <Typography variant="caption" color="text.secondary" sx={{ display: "block", mt: 1 }}>
                  Ctrl/Cmd + S 保存。保存会用内容哈希做乐观锁；冲突时请先刷新文件。
                </Typography>
              </Box>
            )}
          </Panel>

          {isContainer ? <RuntimeContainerPanel runtimeName={runtimeName} onToast={setToast} /> : null}

          {isContainer ? (
            <Panel
              title="终端"
              subtitle="在 workspace 容器内运行 shell；可创建 .venv、安装依赖和运行 CLI。"
            >
              <RuntimeTerminal runtimeName={runtimeName} />
            </Panel>
          ) : null}

          <Panel
            title="AI 生成 / 修改"
            subtitle="描述目标逻辑，AI 返回完整文件和建议 diff；确认后才会保存。"
          >
            <Stack spacing={1.5}>
              <TextField
                multiline
                minRows={3}
                fullWidth
                label="目标逻辑"
                placeholder="例如：把工具调用拆到 helpers/tools.py，保留现有回复行为。"
                value={instruction}
                onChange={(event) => setInstruction(event.target.value)}
                disabled={assistLoading}
                slotProps={{ htmlInput: { maxLength: 4000 } }}
              />
              {assistError ? <Alert severity="error">{assistError}</Alert> : null}
              <Stack direction="row" spacing={1} sx={{ alignItems: "center" }}>
                <Button
                  variant="contained"
                  startIcon={<AutoAwesomeOutlined />}
                  disabled={assistLoading || !selectedPath}
                  onClick={() => void assist()}
                >
                  {assistLoading ? "生成中…" : "AI 生成 / 修改"}
                </Button>
                <Typography variant="caption" color="text.secondary">
                  需要控制面配置默认模型 provider 和 secret。
                </Typography>
              </Stack>
            </Stack>
          </Panel>

          <Panel
            title="版本"
            subtitle={`${revisions.data?.revisions.length ?? 0} 个不可变快照${
              tree.data?.active_revision_id ? ` · active ${tree.data.active_revision_id}` : ""
            }`}
            action={
              <Button
                size="small"
                variant="outlined"
                startIcon={<HistoryOutlined />}
                onClick={() => {
                  setRevisionMessage("");
                  setRevisionError(null);
                  setRevisionOpen(true);
                }}
              >
                创建版本
              </Button>
            }
            disablePadding
          >
            {revisions.loading && !revisions.data ? (
              <LoadingState />
            ) : revisions.error && !revisions.data ? (
              <Box sx={{ p: 2 }}>
                <ErrorState error={revisions.error} onRetry={revisions.reload} />
              </Box>
            ) : (revisions.data?.revisions.length ?? 0) === 0 ? (
              <EmptyState
                icon={<HistoryOutlined />}
                title="还没有版本"
                description="保存当前草稿为一个不可变快照，之后可以查看差异、应用或回滚。"
              />
            ) : (
              <Stack divider={<Divider />} spacing={0}>
                {(revisions.data?.revisions ?? []).map((revision) => (
                  <Box key={revision.revision_id} sx={{ px: 2, py: 1.5 }}>
                    <Stack
                      direction={{ xs: "column", md: "row" }}
                      spacing={1.5}
                      sx={{ alignItems: { md: "center" }, justifyContent: "space-between" }}
                    >
                      <Box sx={{ minWidth: 0 }}>
                        <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: "wrap", alignItems: "center" }}>
                          <Typography variant="body2" className="mono" sx={{ fontWeight: 600 }}>
                            {revision.revision_id}
                          </Typography>
                          {revisionStatus(revision)}
                          {isContainer ? (
                            <Chip size="small" color="info" variant="outlined" label="容器 Runtime" />
                          ) : (
                            <Tooltip
                              title={
                                revision.approved
                                  ? `本机已于 ${formatDate(revision.approved_at ?? revision.created_at)} 批准${
                                      revision.approved_by ? `（${revision.approved_by}）` : ""
                                    }`
                                  : `在宿主机执行：levier runner approve ${revision.revision_id} --config runner.yaml`
                              }
                            >
                              <Chip
                                size="small"
                                variant="outlined"
                                color={revision.approved ? "success" : "default"}
                                icon={revision.approved ? <CheckCircleOutlined /> : <LockOutlined />}
                                label={revision.approved ? "本机已批准" : "待本机批准"}
                              />
                            </Tooltip>
                          )}
                          <Chip
                            size="small"
                            variant="outlined"
                            label={`${revision.file_count} 文件 · ${formatBytes(revision.total_bytes)}`}
                          />
                        </Stack>
                        <Typography variant="body2" color="text.secondary" sx={{ mt: 0.5 }}>
                          {revision.message || "（未填写说明）"}
                        </Typography>
                        <Typography variant="caption" color="text.secondary">
                          {revision.created_by ? `${revision.created_by} · ` : ""}
                          <Tooltip title={formatDate(revision.created_at)}>
                            <span>{formatRelative(revision.created_at)}</span>
                          </Tooltip>
                          {revision.applied_at
                            ? ` · 应用 ${formatRelative(revision.applied_at)}${revision.applied_by ? ` by ${revision.applied_by}` : ""}`
                            : ""}
                        </Typography>
                      </Box>
                      <Stack direction="row" spacing={0.75} useFlexGap sx={{ flexWrap: "wrap" }}>
                        <Button
                          size="small"
                          variant="outlined"
                          startIcon={<DifferenceOutlined />}
                          onClick={() => void openDiff(revision)}
                        >
                          对比当前
                        </Button>
                        <Button
                          size="small"
                          variant="outlined"
                          startIcon={<ScienceOutlined />}
                          onClick={() => setTestRevision(revision)}
                        >
                          测试
                        </Button>
                        {revision.parent_id ? (
                          <Button
                            size="small"
                            variant="text"
                            startIcon={<DifferenceOutlined />}
                            onClick={() => void openDiff(revision, revision.parent_id)}
                          >
                            对比父版本
                          </Button>
                        ) : null}
                        {revision.status === "active" ? (
                          <Chip size="small" color="success" icon={<CheckCircleOutlined />} label="已应用" />
                        ) : revision.status === "superseded" ? (
                          <>
                            <Button
                              size="small"
                              color="warning"
                              variant="outlined"
                              disabled={busyAction.startsWith(revision.revision_id)}
                              onClick={() => void activate(revision, "rollback", false)}
                            >
                              回滚
                            </Button>
                            <Tooltip
                              title={
                                isContainer
                                  ? "启动/重启托管容器并回滚到该 revision"
                                  : revision.approved
                                    ? "写入 current 工作区并让 Runner 重启对应进程"
                                    : `先在宿主机执行：levier runner approve ${revision.revision_id} --config runner.yaml`
                              }
                            >
                              <span>
                                <Button
                                  size="small"
                                  color="warning"
                                  variant="contained"
                                  disabled={busyAction.startsWith(revision.revision_id) || (!isContainer && !revision.approved)}
                                  onClick={() => void activate(revision, "rollback", true)}
                                >
                                  回滚并重启
                                </Button>
                              </span>
                            </Tooltip>
                          </>
                        ) : (
                          <>
                            <Button
                              size="small"
                              variant="outlined"
                              disabled={busyAction.startsWith(revision.revision_id)}
                              onClick={() => void activate(revision, "apply", false)}
                            >
                              应用
                            </Button>
                            <Tooltip
                              title={
                                isContainer
                                  ? "启动/重启托管容器并应用该 revision"
                                  : revision.approved
                                    ? "写入 current 工作区并让 Runner 重启对应进程"
                                    : `先在宿主机执行：levier runner approve ${revision.revision_id} --config runner.yaml`
                              }
                            >
                              <span>
                                <Button
                                  size="small"
                                  variant="contained"
                                  disabled={busyAction.startsWith(revision.revision_id) || (!isContainer && !revision.approved)}
                                  onClick={() => void activate(revision, "apply", true)}
                                >
                                  应用并重启
                                </Button>
                              </span>
                            </Tooltip>
                          </>
                        )}
                      </Stack>
                    </Stack>
                  </Box>
                ))}
              </Stack>
            )}
          </Panel>

          {tree.data?.active_revision_id ? (
            <Alert severity="info" icon={<WarningAmberOutlined />}>
              当前 active revision 是 <span className="mono">{tree.data.active_revision_id}</span>。
              {isContainer ? (
                <>
                  “应用并重启”会重启托管 Runtime 容器；容器只读挂载该 active revision 的快照，workspace 当前修改不会自动进入运行容器。
                </>
              ) : (
                <>
                  “应用并重启”需要宿主机先执行{" "}
                  <span className="mono">levier runner approve &lt;revision&gt; --config runner.yaml</span>；
                  该操作会把快照写入 current 工作区，并按 runner.yaml 的{" "}
                  <span className="mono">runtime_name</span> 重启对应进程。
                </>
              )}
            </Alert>
          ) : null}
        </Stack>
      </Box>

      <Dialog open={newFileOpen} onClose={() => setNewFileOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>新建文件</DialogTitle>
        <DialogContent>
          <TextField
            autoFocus
            fullWidth
            label="文件路径"
            placeholder="app.py 或 pkg/tool.py"
            value={newFilePath}
            onChange={(event) => setNewFilePath(event.target.value)}
            error={Boolean(newFileError)}
            helperText={newFileError ?? "路径相对于 Runtime 工作区，不能使用 ..、绝对路径或隐藏目录。"}
            sx={{ mt: 1 }}
          />
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setNewFileOpen(false)}>取消</Button>
          <Button variant="contained" disabled={saving} onClick={() => void createFile()}>
            创建
          </Button>
        </DialogActions>
      </Dialog>

      <Dialog open={revisionOpen} onClose={() => setRevisionOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>创建不可变版本</DialogTitle>
        <DialogContent>
          <TextField
            autoFocus
            fullWidth
            label="版本说明（可选）"
            placeholder="例如：调整 counter 的输出格式"
            value={revisionMessage}
            onChange={(event) => setRevisionMessage(event.target.value)}
            error={Boolean(revisionError)}
            helperText={revisionError ?? "版本会快照当前工作区；相同内容复用同一个 snapshot 目录。"}
            sx={{ mt: 1 }}
            slotProps={{ htmlInput: { maxLength: 500 } }}
          />
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setRevisionOpen(false)}>取消</Button>
          <Button variant="contained" disabled={creatingRevision} onClick={() => void createRevision()}>
            {creatingRevision ? "创建中…" : "创建"}
          </Button>
        </DialogActions>
      </Dialog>

      <Dialog
        open={proposalOpen}
        onClose={closeProposal}
        onTransitionExited={() => setProposal(null)}
        maxWidth="lg"
        fullWidth
      >
        <DialogTitle>
          AI 建议：<span className="mono">{proposal?.path}</span>
        </DialogTitle>
        <DialogContent dividers>
          <Stack spacing={2}>
            <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: "wrap" }}>
              {proposal?.provider ? <Chip size="small" label={proposal.provider} /> : null}
              {proposal?.model ? <Chip size="small" variant="outlined" label={proposal.model} /> : null}
            </Stack>
            {assistError ? <Alert severity="error">{assistError}</Alert> : null}
            <DiffPreview patch={proposal?.diff ?? ""} />
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button onClick={closeProposal} disabled={saving}>
            取消
          </Button>
          <Button onClick={() => void applyProposal(false)} disabled={saving}>
            填入编辑器
          </Button>
          <Button variant="contained" disabled={saving} onClick={() => void applyProposal(true)}>
            {saving ? "保存中…" : "应用并保存"}
          </Button>
        </DialogActions>
      </Dialog>

      <RevisionDiffDialog
        open={diffOpen}
        title={diffTitle}
        loading={diffLoading}
        error={diffError}
        diff={diff}
        onClose={() => setDiffOpen(false)}
      />

      <SandboxTestDialog
        open={Boolean(testRevision)}
        runtimeName={runtimeName}
        revision={testRevision}
        onClose={() => setTestRevision(null)}
      />

      <Snackbar
        open={Boolean(toast)}
        autoHideDuration={4000}
        onClose={() => setToast(null)}
        anchorOrigin={{ vertical: "bottom", horizontal: "center" }}
      >
        <Alert severity={toast?.severity ?? "success"} onClose={() => setToast(null)} variant="filled">
          {toast?.message}
        </Alert>
      </Snackbar>
    </Box>
  );
}
