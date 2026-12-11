import { useEffect, useState } from "react";
import { Link as RouterLink, useParams } from "react-router-dom";
import {
  AddOutlined,
  ArrowBack,
  ArticleOutlined,
  AutoAwesomeOutlined,
  FolderOpenOutlined,
  Refresh as RefreshIcon,
  SaveOutlined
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
  List,
  ListItemButton,
  ListItemIcon,
  Snackbar,
  Stack,
  TextField,
  Typography,
  useTheme
} from "@mui/material";

import { ApiError, getJSON, postJSON, putJSON } from "../api/client";
import type {
  AdminRuntimeProjectAssistResponse,
  AdminRuntimeProjectTree,
  RuntimeProjectFile,
  RuntimeProjectFileInfo
} from "../api/types";
import { EmptyState, ErrorState, LoadingState, StaleNotice } from "../components/AsyncState";
import PageHeader from "../components/PageHeader";
import Panel from "../components/Panel";
import { useApi } from "../hooks/useApi";
import { formatRelative } from "../lib/format";
import { colors } from "../theme";

function projectBase(name: string) {
  return `/admin/runtime-projects/${encodeURIComponent(name)}`;
}

function fileURL(name: string, path: string) {
  return `${projectBase(name)}/files/file?path=${encodeURIComponent(path)}`;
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

export default function RuntimeStudioPage() {
  const theme = useTheme();
  const { runtimeName = "" } = useParams();
  const tree = useApi<AdminRuntimeProjectTree>(
    (signal) => getJSON(`${projectBase(runtimeName)}/files`, signal),
    [runtimeName]
  );

  const [selectedPath, setSelectedPath] = useState("");
  const [content, setContent] = useState("");
  const [originalContent, setOriginalContent] = useState("");
  const [baseHash, setBaseHash] = useState("");
  const [fileLoading, setFileLoading] = useState(false);
  const [fileError, setFileError] = useState<string | null>(null);
  const [saveError, setSaveError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);

  const [newFileOpen, setNewFileOpen] = useState(false);
  const [newFilePath, setNewFilePath] = useState("");
  const [newFileError, setNewFileError] = useState<string | null>(null);

  const [instruction, setInstruction] = useState("");
  const [assistLoading, setAssistLoading] = useState(false);
  const [assistError, setAssistError] = useState<string | null>(null);
  const [proposal, setProposal] = useState<AdminRuntimeProjectAssistResponse | null>(null);
  const [proposalOpen, setProposalOpen] = useState(false);

  const [toast, setToast] = useState<{ severity: "success" | "warning" | "error"; message: string } | null>(null);

  const files = tree.data?.files ?? [];
  const Project = tree.data?.project;
  const dirty = content !== originalContent;

  const loadFile = async (path: string) => {
    if (dirty && !window.confirm("当前文件有未保存修改，继续会丢弃这些修改。")) {
      return;
    }
    setSelectedPath(path);
    setFileLoading(true);
    setFileError(null);
    setSaveError(null);
    try {
      const file = await getJSON<RuntimeProjectFile>(fileURL(runtimeName, path));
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
    // loadFile depends on dirty state; auto-select only when nothing is open.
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
      const file = await putJSON<RuntimeProjectFile>(fileURL(runtimeName, selectedPath), {
        content,
        base_hash: baseHash
      });
      setContent(file.content);
      setOriginalContent(file.content);
      setBaseHash(file.hash);
      tree.reload();
      setToast({ severity: "success", message: `已保存 ${file.path}` });
    } catch (error) {
      if (error instanceof ApiError && error.status === 409) {
        setSaveError("文件已经被其他编辑修改。请刷新后再应用你的改动。");
      } else {
        setSaveError(error instanceof Error ? error.message : "保存失败");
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
    try {
      const file = await putJSON<RuntimeProjectFile>(fileURL(runtimeName, path), {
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
      const result = await postJSON<AdminRuntimeProjectAssistResponse>(
        `${projectBase(runtimeName)}/assist`,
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
      const file = await putJSON<RuntimeProjectFile>(fileURL(runtimeName, proposal.path), {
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

  if (tree.error instanceof ApiError && tree.error.status === 501) {
    return (
      <Box>
        <PageHeader title={`Runtime · ${runtimeName}`} />
        <EmptyState
          icon={<FolderOpenOutlined />}
          title="Runtime 项目未配置"
          description="控制面没有启用虚拟 Runtime 存储。"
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
        <PageHeader title={`Runtime · ${runtimeName}`} />
        <ErrorState error={tree.error} onRetry={() => tree.reload()} />
      </Box>
    );
  }

  return (
    <Box>
      <PageHeader
        title={Project?.display_name || runtimeName}
        description={
          <span>
            <span className="mono">{runtimeName}</span>
            {Project?.description ? ` · ${Project.description}` : " · 虚拟 Runtime 项目"}
          </span>
        }
        actions={
          <Stack direction="row" spacing={1} useFlexGap sx={{ flexWrap: "wrap" }}>
            <Button component={RouterLink} to="/runtimes" size="small" startIcon={<ArrowBack />}>
              返回
            </Button>
            <Button size="small" variant="outlined" startIcon={<RefreshIcon />} onClick={() => tree.reload()}>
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
          </Stack>
        }
      />
      {tree.data ? <StaleNotice error={tree.error} onRetry={() => tree.reload()} /> : null}

      <Box
        sx={{
          display: "grid",
          gridTemplateColumns: { xs: "1fr", lg: "280px minmax(0, 1fr)" },
          gap: 2,
          alignItems: "start"
        }}
      >
        <Panel title="虚拟文件" subtitle={`${files.length} 个文件 · ${formatBytes(Project?.total_bytes ?? 0)}`} disablePadding>
          {tree.loading && !tree.data ? (
            <LoadingState />
          ) : files.length === 0 ? (
            <EmptyState icon={<ArticleOutlined />} title="没有文件" description="新建一个文件开始编辑。" />
          ) : (
            <List dense aria-label="虚拟文件" sx={{ py: 0.5 }}>
              {files.map((file: RuntimeProjectFileInfo) => {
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
                      <Typography variant="caption" color="text.secondary">
                        {formatBytes(file.size)} · {formatRelative(file.updated_at)}
                      </Typography>
                    </Box>
                  </ListItemButton>
                );
              })}
            </List>
          )}
        </Panel>

        <Stack spacing={2}>
          <Panel
            title={selectedPath || "编辑器"}
            subtitle={selectedPath ? `hash ${baseHash.slice(0, 10) || "—"}` : "从左侧选择文件"}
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
              <EmptyState icon={<FolderOpenOutlined />} title="选择文件" description="文件内容会在这里打开。" />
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
                  aria-label="Runtime 文件内容"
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
                    minHeight: 500,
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
                  Ctrl/Cmd + S 保存。文件完全存储在控制面数据库中。
                </Typography>
              </Box>
            )}
          </Panel>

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
                placeholder="例如：读取最后一条用户消息，调用 ctx.chat 让模型决定下一步，并执行工具调用后回复结果。"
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
        </Stack>
      </Box>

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

      <Dialog open={newFileOpen} onClose={() => setNewFileOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>新建文件</DialogTitle>
        <DialogContent>
          <TextField
            autoFocus
            fullWidth
            label="文件路径"
            placeholder="runtime.py 或 helpers/tools.py"
            value={newFilePath}
            onChange={(event) => setNewFilePath(event.target.value)}
            error={Boolean(newFileError)}
            helperText={newFileError ?? "路径相对于虚拟 Runtime 目录。"}
            sx={{ mt: 1 }}
          />
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setNewFileOpen(false)}>取消</Button>
          <Button variant="contained" onClick={() => void createFile()}>
            创建
          </Button>
        </DialogActions>
      </Dialog>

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
