import { useEffect, useMemo, useRef, useState } from "react";
import type { PointerEvent as ReactPointerEvent, ReactNode } from "react";
import { Link as RouterLink, useParams } from "react-router-dom";
import {
  AddOutlined,
  ArrowBack,
  ArticleOutlined,
  AutoAwesomeOutlined,
  CheckCircleOutlined,
  ChevronLeftOutlined,
  ChevronRightOutlined,
  DeleteOutlineOutlined,
  DifferenceOutlined,
  DnsOutlined,
  ExpandLess,
  ExpandMore,
  FolderOpenOutlined,
  FolderOutlined,
  HistoryOutlined,
  InsertDriveFileOutlined,
  LockOutlined,
  Refresh as RefreshIcon,
  SaveOutlined,
  ScienceOutlined,
  Search as SearchIcon,
  TerminalOutlined,
  WarningAmberOutlined
} from "@mui/icons-material";
import {
  Alert,
  Box,
  Button,
  ButtonBase,
  Chip,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Divider,
  IconButton,
  InputAdornment,
  ListItemButton,
  ListItemIcon,
  Paper,
  Snackbar,
  Stack,
  TextField,
  Tooltip,
  Typography,
  useMediaQuery,
  useTheme
} from "@mui/material";

import { ApiError, deleteJSON, getJSON, postJSON, putJSON } from "../api/client";
import type {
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
import CodeEditor from "../components/CodeEditor";
import MarkdownPreview from "../components/MarkdownPreview";
import RevisionDiffDialog from "../components/RevisionDiffDialog";
import RuntimeAiPanel from "../components/RuntimeAiPanel";
import RuntimeTerminal from "../components/RuntimeTerminal";
import RuntimeVenvDialog from "../components/RuntimeVenvDialog";
import SandboxTestDialog from "../components/SandboxTestDialog";
import { useApi } from "../hooks/useApi";
import { formatDate, formatRelative } from "../lib/format";
import { colors } from "../theme";
import { t } from "../i18n";


function runtimeBase(runtimeName: string) {
  return `/admin/runtimes/${encodeURIComponent(runtimeName)}`;
}

function fileURL(runtimeName: string, path: string) {
  return `${runtimeBase(runtimeName)}/workspace/file?path=${encodeURIComponent(path)}`;
}

const TERMINAL_HEIGHT_KEY = "levier-runtime-terminal-dock-height";
const TERMINAL_OPEN_KEY = "levier-runtime-terminal-dock-open";
const DOCK_TAB_KEY = "levier-runtime-dock-tab";
const AI_WIDTH_KEY = "levier-runtime-ai-width";
const AI_OPEN_KEY = "levier-runtime-ai-open";
const AI_DEFAULT_WIDTH = 420;
const AI_MIN_WIDTH = 340;
const AI_MAX_WIDTH = 680;
const EXPLORER_OPEN_KEY = "levier-runtime-explorer-open";
const EXPLORER_WIDTH_KEY = "levier-runtime-explorer-width";
const FILE_FILTER_KEY = "levier-runtime-file-filter";
const SELECTED_FILE_PREFIX = "levier-runtime-selected-file:";
const DEFAULT_DOCK_HEIGHT = 240;

type DockTab = "terminal" | "versions" | "container";
type Toast = { severity: "success" | "warning" | "error"; message: string };

function clamp(value: number, min: number, max: number) {
  return Math.min(max, Math.max(min, value));
}

function storedBoolean(key: string, fallback: boolean) {
  if (typeof window === "undefined") {
    return fallback;
  }
  try {
    const value = window.localStorage.getItem(key);
    if (value === "true") {
      return true;
    }
    if (value === "false") {
      return false;
    }
  } catch {
    // Local persistence is optional.
  }
  return fallback;
}

function persistBoolean(key: string, value: boolean) {
  try {
    window.localStorage.setItem(key, value ? "true" : "false");
  } catch {
    // Local persistence is optional.
  }
}

function storedNumber(key: string, fallback: number, min: number, max: number) {
  if (typeof window === "undefined") {
    return fallback;
  }
  try {
    const raw = window.localStorage.getItem(key);
    if (raw !== null) {
      const parsed = Number(raw);
      if (Number.isFinite(parsed)) {
        return clamp(parsed, min, max);
      }
    }
  } catch {
    // Local persistence is optional.
  }
  return fallback;
}

function persistNumber(key: string, value: number) {
  try {
    window.localStorage.setItem(key, String(Math.round(value)));
  } catch {
    // Local persistence is optional.
  }
}

function storedString(key: string, fallback: string) {
  if (typeof window === "undefined") {
    return fallback;
  }
  try {
    const value = window.localStorage.getItem(key);
    if (value !== null) {
      return value;
    }
  } catch {
    // Local persistence is optional.
  }
  return fallback;
}

function persistString(key: string, value: string) {
  try {
    window.localStorage.setItem(key, value);
  } catch {
    // Local persistence is optional.
  }
}

function selectedFileKey(runtimeName: string) {
  return `${SELECTED_FILE_PREFIX}${encodeURIComponent(runtimeName)}`;
}

function storedDockTab(): DockTab {
  const value = storedString(DOCK_TAB_KEY, "terminal");
  return value === "terminal" || value === "versions" || value === "container" ? value : "terminal";
}

function startHorizontalResize(
  event: ReactPointerEvent<HTMLElement>,
  startWidth: number,
  direction: 1 | -1,
  min: number,
  max: number,
  onChange: (width: number) => void
) {
  event.preventDefault();
  const startX = event.clientX;
  const onMove = (move: PointerEvent) => {
    onChange(clamp(startWidth + (move.clientX - startX) * direction, min, max));
  };
  const onUp = () => {
    window.removeEventListener("pointermove", onMove);
    window.removeEventListener("pointerup", onUp);
    document.body.style.cursor = "";
    document.body.style.userSelect = "";
  };
  document.body.style.cursor = "col-resize";
  document.body.style.userSelect = "none";
  window.addEventListener("pointermove", onMove);
  window.addEventListener("pointerup", onUp);
}

function startVerticalResize(
  event: ReactPointerEvent<HTMLElement>,
  startHeight: number,
  min: number,
  max: number,
  onChange: (height: number) => void
) {
  event.preventDefault();
  const startY = event.clientY;
  const onMove = (move: PointerEvent) => {
    onChange(clamp(startHeight + (startY - move.clientY), min, max));
  };
  const onUp = () => {
    window.removeEventListener("pointermove", onMove);
    window.removeEventListener("pointerup", onUp);
    document.body.style.cursor = "";
    document.body.style.userSelect = "";
  };
  document.body.style.cursor = "row-resize";
  document.body.style.userSelect = "none";
  window.addEventListener("pointermove", onMove);
  window.addEventListener("pointerup", onUp);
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

function revisionStatusChip(revision: AdminRuntimeRevisionView) {
  switch (revision.status) {
    case "active":
      return <Chip size="small" color="success" label={t("当前版本")} />;
    case "superseded":
      return <Chip size="small" variant="outlined" label={t("已有新版本")} />;
    default:
      return <Chip size="small" color="info" variant="outlined" label={t("草稿")} />;
  }
}

type WorkspaceFileEntry = AdminRuntimeWorkspaceTree["files"][number];

interface FileTreeNode {
  name: string;
  path: string;
  file?: WorkspaceFileEntry;
  children: FileTreeNode[];
}

interface MutableFileTreeNode {
  name: string;
  path: string;
  file?: WorkspaceFileEntry;
  children: Map<string, MutableFileTreeNode>;
}

function buildFileTree(files: WorkspaceFileEntry[]): FileTreeNode[] {
  const root = new Map<string, MutableFileTreeNode>();
  for (const file of files) {
    const parts = file.path.split("/").filter(Boolean);
    let current = root;
    let prefix = "";
    parts.forEach((part, index) => {
      prefix = prefix ? `${prefix}/${part}` : part;
      let node = current.get(part);
      if (!node) {
        node = { name: part, path: prefix, children: new Map() };
        current.set(part, node);
      }
      if (index === parts.length - 1) {
        node.file = file;
      }
      current = node.children;
    });
  }
  const toArray = (map: Map<string, MutableFileTreeNode>): FileTreeNode[] =>
    Array.from(map.values())
      .map((node) => ({
        name: node.name,
        path: node.path,
        file: node.file,
        children: toArray(node.children)
      }))
      .sort((left, right) => {
        const leftDir = !left.file || left.children.length > 0;
        const rightDir = !right.file || right.children.length > 0;
        if (leftDir !== rightDir) {
          return leftDir ? -1 : 1;
        }
        return left.name.localeCompare(right.name);
      });
  return toArray(root);
}

function RuntimeContainerPanel({
  runtimeName,
  onToast
}: {
  runtimeName: string;
  onToast: (toast: Toast) => void;
}) {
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
      onToast({
        severity: "success",
        message: t("容器已{0}", [
          name === "start" ? "启动" : name === "stop" ? "停止" : "重启"
        ])
      });
    } catch (error) {
      onToast({
        severity: "error",
        message: error instanceof Error ? error.message : t("容器操作失败")
      });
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
      setLogs(result.logs || t("（没有日志）"));
    } catch (error) {
      setLogsError(error instanceof Error ? error.message : t("读取日志失败"));
    }
  };

  return (
    <>
      <Stack spacing={1.25}>
        <Stack
          direction={{ xs: "column", sm: "row" }}
          spacing={1}
          sx={{ alignItems: { sm: "center" }, justifyContent: "space-between" }}
        >
          <Stack direction="row" spacing={1} sx={{ alignItems: "center", flexWrap: "wrap" }}>
            <Chip
              size="small"
              color={status.data?.running ? "success" : "default"}
              label={status.data?.running ? t("运行中") : status.data?.state || t("未知")}
            />
            <Typography variant="body2" color="text.secondary">
              {t("托管 Runtime 容器")}{" "}
              <span className="mono">
                {status.data?.container_id ? status.data.container_id.slice(0, 12) : "—"}
              </span>
            </Typography>
          </Stack>
          <Stack direction="row" spacing={0.75} useFlexGap sx={{ flexWrap: "wrap" }}>
            <Button
              size="small"
              variant="outlined"
              disabled={Boolean(busy) || status.data?.running}
              onClick={() => void action("start")}
            >
              {t("启动")}
            </Button>
            <Button
              size="small"
              variant="outlined"
              disabled={Boolean(busy) || !status.data?.running}
              onClick={() => void action("stop")}
            >
              {t("停止")}
            </Button>
            <Button
              size="small"
              variant="contained"
              disabled={Boolean(busy)}
              onClick={() => void action("restart")}
            >
              {t("重启")}
            </Button>
            <Button size="small" variant="text" onClick={() => void openLogs()}>
              {t("日志")}
            </Button>
          </Stack>
        </Stack>
        <Stack direction="row" spacing={2} useFlexGap sx={{ flexWrap: "wrap" }}>
          <Typography variant="caption" color="text.secondary">
            revision <span className="mono">{status.data?.revision_id || "—"}</span>
          </Typography>
          <Typography variant="caption" color="text.secondary">
            state <span className="mono">{status.data?.state || "—"}</span>
          </Typography>
          {status.error ? (
            <Typography variant="caption" color="error">
              {status.error.message}
            </Typography>
          ) : null}
        </Stack>
      </Stack>

      <Dialog open={logsOpen} onClose={() => setLogsOpen(false)} maxWidth="lg" fullWidth>
        <DialogTitle>
          {t("容器日志 ·")} {runtimeName}
        </DialogTitle>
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
              {logs || t("正在读取…")}
            </Box>
          )}
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setLogsOpen(false)}>{t("关闭")}</Button>
          <Button variant="outlined" onClick={() => void openLogs()}>
            {t("刷新")}
          </Button>
        </DialogActions>
      </Dialog>
    </>
  );
}

export default function RuntimeWorkspacePage() {
  const { runtimeName = "" } = useParams();
  return <RuntimeWorkspace key={runtimeName} runtimeName={runtimeName} />;
}

function RuntimeWorkspace({ runtimeName }: { runtimeName: string }) {
  const theme = useTheme();
  // Side-by-side from sm up; on narrow workspaces opening AI temporarily hides
  // the explorer so the editor keeps a usable column instead of being covered.
  const aiDocked = useMediaQuery(theme.breakpoints.up("sm"));
  const workspaceNarrow = useMediaQuery(theme.breakpoints.down("xl"));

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
  const isRunner = runtimeInfo.data?.execution_kind === "runner";

  const [selectedPath, setSelectedPath] = useState(() =>
    storedString(selectedFileKey(runtimeName), "")
  );
  const loadedPathRef = useRef("");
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

  // Persist panel open state, dock tab, explorer sizing/filter and selected file.
  const [terminalOpen, setTerminalOpen] = useState(() => storedBoolean(TERMINAL_OPEN_KEY, false));
  const [dockTab, setDockTab] = useState<DockTab>(storedDockTab);
  const [dockHeight, setDockHeight] = useState(() =>
    storedNumber(TERMINAL_HEIGHT_KEY, DEFAULT_DOCK_HEIGHT, 120, 520)
  );
  const [aiOpen, setAiOpen] = useState(() => storedBoolean(AI_OPEN_KEY, false));
  const hideExplorerForAi = aiOpen && aiDocked && workspaceNarrow;
  const [aiWidth, setAiWidth] = useState(() =>
    storedNumber(AI_WIDTH_KEY, AI_DEFAULT_WIDTH, AI_MIN_WIDTH, AI_MAX_WIDTH)
  );
  const [explorerOpen, setExplorerOpen] = useState(() => storedBoolean(EXPLORER_OPEN_KEY, true));
  const [explorerWidth, setExplorerWidth] = useState(() =>
    storedNumber(EXPLORER_WIDTH_KEY, 248, 180, 360)
  );
  const [fileFilter, setFileFilter] = useState(() => storedString(FILE_FILTER_KEY, ""));
  const [collapsedDirs, setCollapsedDirs] = useState<Set<string>>(new Set());
  const [deletingPath, setDeletingPath] = useState("");
  const [markdownView, setMarkdownView] = useState<"preview" | "source">("preview");

  const [toast, setToast] = useState<Toast | null>(null);
  const [venvOpen, setVenvOpen] = useState(false);

  useEffect(() => {
    persistNumber(TERMINAL_HEIGHT_KEY, dockHeight);
  }, [dockHeight]);
  useEffect(() => {
    persistBoolean(TERMINAL_OPEN_KEY, terminalOpen);
  }, [terminalOpen]);
  useEffect(() => {
    persistString(DOCK_TAB_KEY, dockTab);
  }, [dockTab]);
  useEffect(() => {
    persistNumber(AI_WIDTH_KEY, aiWidth);
  }, [aiWidth]);
  useEffect(() => {
    persistBoolean(AI_OPEN_KEY, aiOpen);
  }, [aiOpen]);
  useEffect(() => {
    persistBoolean(EXPLORER_OPEN_KEY, explorerOpen);
  }, [explorerOpen]);
  useEffect(() => {
    persistNumber(EXPLORER_WIDTH_KEY, explorerWidth);
  }, [explorerWidth]);
  useEffect(() => {
    persistString(FILE_FILTER_KEY, fileFilter);
  }, [fileFilter]);

  const selectPath = (path: string) => {
    setSelectedPath(path);
    persistString(selectedFileKey(runtimeName), path);
  };

  const effectiveDockTab: DockTab =
    !isContainer && (dockTab === "terminal" || dockTab === "container") ? "versions" : dockTab;
  const dockReserve = terminalOpen ? dockHeight + 40 : 40;

  const dirty = content !== originalContent;
  const unavailable = tree.error instanceof ApiError && tree.error.status === 501;
  const files = tree.data?.files ?? [];
  const selectedFile = useMemo(
    () => files.find((file) => file.path === selectedPath),
    [files, selectedPath]
  );
  const filteredFiles = useMemo(() => {
    const query = fileFilter.trim().toLowerCase();
    if (!query) {
      return files;
    }
    return files.filter((file) => file.path.toLowerCase().includes(query));
  }, [files, fileFilter]);
  const fileTree = useMemo(() => buildFileTree(filteredFiles), [filteredFiles]);
  const filterActive = fileFilter.trim().length > 0;
  const isMarkdown = useMemo(() => /\.(md|markdown)$/i.test(selectedPath), [selectedPath]);

  useEffect(() => {
    setMarkdownView("preview");
  }, [selectedPath]);

  const loadFile = async (path: string) => {
    if (dirty && !window.confirm(t("当前文件有未保存修改，继续会丢弃这些修改。"))) {
      return;
    }
    selectPath(path);
    loadedPathRef.current = path;
    setFileLoading(true);
    setFileError(null);
    setSaveError(null);
    try {
      const file = await getJSON<AdminRuntimeWorkspaceFile>(fileURL(runtimeName, path));
      setContent(file.content);
      setOriginalContent(file.content);
      setBaseHash(file.hash);
    } catch (error) {
      setFileError(error instanceof Error ? error.message : t("读取文件失败"));
      setContent("");
      setOriginalContent("");
      setBaseHash("");
    } finally {
      setFileLoading(false);
    }
  };

  useEffect(() => {
    if (files.length === 0) {
      return;
    }
    if (selectedPath) {
      if (!files.some((file) => file.path === selectedPath)) {
        if (loadedPathRef.current !== selectedPath) {
          selectPath("");
        }
        return;
      }
      if (loadedPathRef.current !== selectedPath) {
        void loadFile(selectedPath);
      }
      return;
    }
    const entrypoint = runtimeInfo.data?.entrypoint;
    const preferred =
      (entrypoint ? files.find((file) => file.path === entrypoint) : undefined) ??
      files.find((file) => file.size > 0) ??
      files[0];
    void loadFile(preferred.path);
    // loadFile is intentionally not a dependency: it depends on dirty state and
    // would refetch on every keystroke.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [files, selectedPath, runtimeInfo.data?.entrypoint]);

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
      setToast({ severity: "success", message: t("已保存 {0}", [file.path]) });
    } catch (error) {
      if (error instanceof ApiError && error.status === 409) {
        setSaveError(t("文件已经被其他编辑修改。请先刷新文件，再重新应用你的改动。"));
      } else {
        setSaveError(error instanceof Error ? error.message : t("保存失败"));
      }
    } finally {
      setSaving(false);
    }
  };

  const saveAssistantContent = async (path: string, nextContent: string) => {
    const file = await putJSON<AdminRuntimeWorkspaceFile>(fileURL(runtimeName, path), {
      content: nextContent,
      base_hash: baseHash
    });
    setContent(file.content);
    setOriginalContent(file.content);
    setBaseHash(file.hash);
    tree.reload();
    setToast({ severity: "success", message: t("AI 修改已保存") });
  };

  const createFile = async () => {
    const path = newFilePath.trim();
    if (!path) {
      setNewFileError(t("请输入文件路径。"));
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
      selectPath(file.path);
      loadedPathRef.current = file.path;
      setContent(file.content);
      setOriginalContent(file.content);
      setBaseHash(file.hash);
      tree.reload();
      setToast({ severity: "success", message: t("已创建 {0}", [file.path]) });
    } catch (error) {
      setNewFileError(error instanceof Error ? error.message : t("创建文件失败"));
    } finally {
      setSaving(false);
    }
  };

  const deletePath = async (path: string, isDirectory: boolean) => {
    const selectedInside =
      selectedPath === path || (isDirectory && selectedPath.startsWith(`${path}/`));
    const prompt = isDirectory
      ? t("删除目录 {0} 及其中的所有文件？", [path])
      : t("删除文件 {0}？", [path]);
    const question =
      selectedInside && dirty
        ? `${prompt}\n\n${t("当前文件有未保存修改，删除后这些修改也会丢失。")}`
        : prompt;
    if (!window.confirm(question)) {
      return;
    }
    setDeletingPath(path);
    try {
      const suffix = isDirectory ? "&recursive=true" : "";
      await deleteJSON<void>(`${fileURL(runtimeName, path)}${suffix}`);
      if (selectedInside) {
        selectPath("");
        loadedPathRef.current = "";
        setContent("");
        setOriginalContent("");
        setBaseHash("");
        setFileError(null);
        setSaveError(null);
      }
      if (isDirectory) {
        setCollapsedDirs((current) => {
          const next = new Set<string>();
          for (const directory of current) {
            if (directory !== path && !directory.startsWith(`${path}/`)) {
              next.add(directory);
            }
          }
          return next;
        });
      }
      tree.reload();
      setToast({
        severity: "success",
        message: isDirectory ? t("已删除目录 {0}", [path]) : t("已删除文件 {0}", [path])
      });
    } catch (error) {
      setToast({
        severity: "error",
        message: error instanceof Error ? error.message : t("删除失败")
      });
    } finally {
      setDeletingPath("");
    }
  };

  const deleteButton = (path: string, isDirectory: boolean) => (
    <Tooltip title={isDirectory ? t("删除目录") : t("删除文件")}>
      <IconButton
        size="small"
        className="row-delete"
        aria-label={isDirectory ? t("删除目录 {0}", [path]) : t("删除文件 {0}", [path])}
        disabled={deletingPath === path}
        onClick={(event) => {
          event.stopPropagation();
          void deletePath(path, isDirectory);
        }}
        sx={{
          width: 22,
          height: 22,
          flexShrink: 0,
          mr: 0.5,
          color: colors.disabled,
          opacity: { xs: 0.8, md: 0.35 },
          transition: "opacity 140ms ease, color 140ms ease, background-color 140ms ease",
          "&:hover": {
            opacity: 1,
            color: colors.error,
            backgroundColor: colors.errorSoft
          }
        }}
      >
        <DeleteOutlineOutlined sx={{ fontSize: 14 }} />
      </IconButton>
    </Tooltip>
  );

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
      setToast({ severity: "success", message: t("已创建版本 {0}", [revision.revision_id]) });
    } catch (error) {
      setRevisionError(error instanceof Error ? error.message : t("创建版本失败"));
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
        ? t("应用只切换 active revision 标记，不会复制文件或重启 Runtime。")
        : t("回滚只切换 active revision 标记，不会复制文件或重启 Runtime。");
    const question = restart
      ? t("{0}\n\n{1}继续？", [
          base,
          isContainer
            ? "会启动/重启托管 Runtime 容器。"
            : "应用并重启会把该快照写入 current 工作区，然后让 Runner 重启映射到该 Runtime 的进程。此操作需要本机批准。"
        ])
      : t("{0}继续？", [base]);
    if (!window.confirm(question)) {
      return;
    }
    setBusyAction(`${revision.revision_id}:${action}:${restart ? "restart" : "mark"}`);
    try {
      const query = restart ? "?restart=true" : "";
      const result = await postJSON<AdminRuntimeRevisionActionResponse>(
        `${runtimeBase(runtimeName)}/revisions/${encodeURIComponent(revision.revision_id)}/${action}${query}`
      );
      const verb =
        action === "apply"
          ? restart
            ? t("已应用并重启")
            : t("已应用")
          : restart
            ? t("已回滚并重启")
            : t("已回滚");
      const warning = result.warning ? `: ${result.warning}` : "";
      setToast({
        severity: result.warning ? "warning" : "success",
        message: `${verb} ${result.revision.revision_id}${warning}`
      });
      revisions.reload();
      tree.reload();
    } catch (error) {
      setToast({ severity: "error", message: error instanceof Error ? error.message : t("操作失败") });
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
        ? t("版本差异：{0} ← {1}", [revision.revision_id, against])
        : t("版本差异：{0} ← 当前工作区", [revision.revision_id])
    );
    try {
      const query = against ? `?against=${encodeURIComponent(against)}` : "";
      const result = await getJSON<AdminRuntimeRevisionDiffResponse>(
        `${runtimeBase(runtimeName)}/revisions/${encodeURIComponent(revision.revision_id)}/diff${query}`
      );
      setDiff(result);
    } catch (error) {
      setDiffError(error instanceof Error ? error.message : t("生成差异失败"));
    } finally {
      setDiffLoading(false);
    }
  };

  const refresh = () => {
    tree.reload();
    revisions.reload();
    runtimeInfo.reload();
  };

  const openNewFile = () => {
    setNewFilePath("");
    setNewFileError(null);
    setNewFileOpen(true);
  };

  const openCreateRevision = () => {
    setRevisionMessage("");
    setRevisionError(null);
    setRevisionOpen(true);
  };

  const selectDockTab = (tab: DockTab) => {
    setDockTab(tab === "terminal" && !isContainer ? "versions" : tab);
    setTerminalOpen(true);
  };

  const treeRowSx = {
    display: "flex",
    alignItems: "center",
    minWidth: 0,
    "&:hover .row-delete": { opacity: 0.95 }
  } as const;

  const renderTree = (nodes: FileTreeNode[], depth = 0): ReactNode =>
    nodes.map((node) => {
      const isFile = Boolean(node.file) && node.children.length === 0;
      if (isFile) {
        const active = node.path === selectedPath;
        return (
          <Box key={node.path} sx={treeRowSx}>
            <ListItemButton
              selected={active}
              onClick={() => {
                if (active && dirty) {
                  return;
                }
                void loadFile(node.path);
              }}
              title={node.path}
              sx={{
                flex: 1,
                minWidth: 0,
                minHeight: 28,
                py: 0.35,
                pl: 0.75 + depth * 1.6,
                pr: 0.75,
                "&.Mui-selected": { backgroundColor: colors.primarySoft },
                "&.Mui-selected:hover": { backgroundColor: colors.primarySoftStrong }
              }}
            >
              <ListItemIcon sx={{ minWidth: 22 }}>
                <InsertDriveFileOutlined
                  sx={{ fontSize: 15, color: active ? colors.primary : colors.disabled }}
                />
              </ListItemIcon>
              <Typography
                variant="body2"
                className="mono"
                noWrap
                sx={{
                  fontSize: 12,
                  color: active ? colors.ink : colors.inkSecondary,
                  fontWeight: active ? 600 : 400
                }}
              >
                {node.name}
              </Typography>
              {active && dirty ? (
                <Box
                  aria-label={t("未保存")}
                  sx={{
                    width: 6,
                    height: 6,
                    borderRadius: "50%",
                    backgroundColor: colors.warning,
                    ml: 0.75,
                    flexShrink: 0
                  }}
                />
              ) : null}
            </ListItemButton>
            {deleteButton(node.path, false)}
          </Box>
        );
      }
      const collapsed = collapsedDirs.has(node.path);
      return (
        <Box key={node.path}>
          <Box sx={treeRowSx}>
            <ListItemButton
              onClick={() =>
                setCollapsedDirs((current) => {
                  const next = new Set(current);
                  if (next.has(node.path)) {
                    next.delete(node.path);
                  } else {
                    next.add(node.path);
                  }
                  return next;
                })
              }
              title={node.path}
              sx={{ flex: 1, minWidth: 0, minHeight: 28, py: 0.35, pl: 0.4 + depth * 1.6, pr: 0.75 }}
            >
              <ListItemIcon sx={{ minWidth: 18 }}>
                {collapsed ? (
                  <ChevronRightOutlined sx={{ fontSize: 15, color: colors.disabled }} />
                ) : (
                  <ExpandMore sx={{ fontSize: 15, color: colors.disabled }} />
                )}
              </ListItemIcon>
              <ListItemIcon sx={{ minWidth: 22 }}>
                {collapsed ? (
                  <FolderOutlined sx={{ fontSize: 15, color: colors.inkMuted }} />
                ) : (
                  <FolderOpenOutlined sx={{ fontSize: 15, color: colors.inkMuted }} />
                )}
              </ListItemIcon>
              <Typography
                variant="body2"
                noWrap
                sx={{ fontSize: 12, fontWeight: 600, color: colors.inkSecondary }}
              >
                {node.name}
              </Typography>
            </ListItemButton>
            {deleteButton(node.path, true)}
          </Box>
          {!collapsed ? renderTree(node.children, depth + 1) : null}
        </Box>
      );
    });

  if (unavailable) {
    return (
      <Paper variant="outlined" sx={{ p: 3, borderColor: colors.line }}>
        <EmptyState
          icon={<FolderOpenOutlined />}
          title={t("工作区未配置")}
          description={t("控制面没有启用 workspace.root。配置后重启 levier serve，再打开此页面。")}
          action={
            <Button component={RouterLink} to="/runtimes" startIcon={<ArrowBack />}>
              {t("返回 Runtimes")}
            </Button>
          }
        />
      </Paper>
    );
  }

  if (tree.error && !tree.data) {
    return (
      <Box>
        <Button component={RouterLink} to="/runtimes" size="small" startIcon={<ArrowBack />}>
          {t("返回 Runtimes")}
        </Button>
        <Box sx={{ mt: 2 }}>
          <ErrorState error={tree.error} onRetry={refresh} />
        </Box>
      </Box>
    );
  }

  const compactButtonSx = {
    px: 1.1,
    py: 0.45,
    minWidth: 0,
    fontSize: 11.5,
    whiteSpace: "nowrap",
    flexShrink: 0
  } as const;
  const toolbarButtonSx = {
    ...compactButtonSx,
    px: { xs: 0.9, lg: 1.1 },
    "& .MuiButton-startIcon": {
      mr: { xs: 0, lg: 0.75 },
      ml: { xs: 0, lg: -0.25 }
    }
  } as const;
  const toolbarLabelSx = { display: { xs: "none", lg: "inline" } } as const;

  return (
    <Box sx={{ minWidth: 0 }}>
      <Box
        sx={{
          display: "flex",
          flexDirection: "column",
          height: {
            xs: "auto",
            sm: `calc(100dvh - 144px - ${dockReserve}px)`,
            md: `calc(100dvh - 160px - ${dockReserve}px)`
          },
          minHeight: { xs: 560, sm: 240 },
          mb: { xs: `${dockReserve}px`, sm: 0 },
          border: `1px solid ${colors.line}`,
          borderRadius: 2,
          backgroundColor: colors.surface,
          boxShadow: "0 1px 2px rgba(29, 27, 23, 0.03)",
          overflow: "hidden"
        }}
      >
        <Stack
          component="header"
          direction="row"
          spacing={0.75}
          sx={{
            minHeight: 46,
            px: 1.25,
            alignItems: "center",
            borderBottom: `1px solid ${colors.line}`,
            backgroundColor: colors.surface,
            flexShrink: 0,
            overflowX: "auto",
            scrollbarWidth: "none",
            "&::-webkit-scrollbar": { display: "none" }
          }}
        >
          <Button
            component={RouterLink}
            to="/runtimes"
            size="small"
            startIcon={<ArrowBack />}
            aria-label={t("返回")}
            title={t("返回")}
            sx={toolbarButtonSx}
          >
            <Box component="span" sx={toolbarLabelSx}>
              {t("返回")}
            </Box>
          </Button>
          <Divider orientation="vertical" flexItem sx={{ my: 1.25 }} />
          <Stack direction="row" spacing={0.75} sx={{ alignItems: "center", minWidth: 0, flexShrink: 0 }}>
            <Typography
              variant="body2"
              className="mono"
              noWrap
              sx={{ color: colors.ink, fontWeight: 600, fontSize: 13 }}
            >
              {runtimeName}
            </Typography>
            {isContainer ? (
              <Chip
                size="small"
                variant="outlined"
                label={t("容器 Runtime")}
                sx={{ height: 20, fontSize: 10.5 }}
              />
            ) : isRunner ? (
              <Chip
                size="small"
                variant="outlined"
                color="warning"
                label={t("Runner Runtime")}
                sx={{ height: 20, fontSize: 10.5 }}
              />
            ) : null}
            {dirty ? (
              <Chip
                size="small"
                color="warning"
                label={t("未保存")}
                sx={{ height: 20, fontSize: 10.5 }}
              />
            ) : null}
          </Stack>
          <Box sx={{ flexGrow: 1, minWidth: 8 }} />
          <Stack direction="row" spacing={0.6} sx={{ alignItems: "center", flexShrink: 0 }}>
            <Button
              size="small"
              variant={aiOpen ? "contained" : "outlined"}
              startIcon={<AutoAwesomeOutlined />}
              aria-label={t("AI 助手")}
              aria-pressed={aiOpen}
              title={t("AI 助手")}
              onClick={() => setAiOpen((open) => !open)}
              sx={toolbarButtonSx}
            >
              <Box component="span" sx={toolbarLabelSx}>
                {t("AI 助手")}
              </Box>
            </Button>
            <Button
              size="small"
              variant="contained"
              startIcon={<SaveOutlined />}
              aria-label={t("保存")}
              title={t("保存")}
              disabled={!dirty || saving || !selectedPath}
              onClick={() => void save()}
              sx={toolbarButtonSx}
            >
              <Box component="span" sx={toolbarLabelSx}>
                {saving ? t("保存中…") : t("保存")}
              </Box>
            </Button>
            <Button
              size="small"
              variant="outlined"
              startIcon={<AddOutlined />}
              aria-label={t("新建文件")}
              title={t("新建文件")}
              onClick={openNewFile}
              sx={toolbarButtonSx}
            >
              <Box component="span" sx={toolbarLabelSx}>
                {t("新建文件")}
              </Box>
            </Button>
            <Button
              size="small"
              variant="outlined"
              startIcon={<HistoryOutlined />}
              aria-label={t("创建版本")}
              title={t("创建版本")}
              onClick={openCreateRevision}
              sx={toolbarButtonSx}
            >
              <Box component="span" sx={toolbarLabelSx}>
                {t("创建版本")}
              </Box>
            </Button>
            {isContainer ? (
              <Button
                size="small"
                variant="outlined"
                startIcon={<TerminalOutlined />}
                aria-label={t("初始化环境")}
                title={t("初始化环境")}
                onClick={() => setVenvOpen(true)}
                sx={toolbarButtonSx}
              >
                <Box component="span" sx={toolbarLabelSx}>
                  {t("初始化环境")}
                </Box>
              </Button>
            ) : null}
            <Tooltip title={t("刷新")}>
              <IconButton size="small" aria-label={t("刷新")} onClick={refresh}>
                <RefreshIcon sx={{ fontSize: 17 }} />
              </IconButton>
            </Tooltip>
          </Stack>
        </Stack>

        {tree.data ? <StaleNotice error={tree.error} onRetry={tree.reload} /> : null}

        <Box sx={{ flex: 1, minHeight: 0, display: "flex", position: "relative", overflow: "hidden" }}>
          {hideExplorerForAi ? null : explorerOpen ? (
            <>
              <Box
                component="aside"
                aria-label={t("文件资源管理器")}
                sx={{
                  width: explorerWidth,
                  flexShrink: 0,
                  display: "flex",
                  flexDirection: "column",
                  minHeight: 0,
                  borderRight: `1px solid ${colors.line}`,
                  backgroundColor: colors.surface
                }}
              >
                <Stack
                  direction="row"
                  spacing={1}
                  sx={{
                    alignItems: "center",
                    justifyContent: "space-between",
                    px: 1.25,
                    height: 34,
                    borderBottom: `1px solid ${colors.lineSoft}`,
                    flexShrink: 0
                  }}
                >
                  <Stack direction="row" spacing={0.75} sx={{ alignItems: "center", minWidth: 0 }}>
                    <Typography
                      variant="overline"
                      noWrap
                      sx={{ color: colors.inkMuted, fontSize: 9, letterSpacing: "0.1em" }}
                    >
                      {t("资源管理器")}
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      {files.length}
                    </Typography>
                  </Stack>
                  <Tooltip title={t("收起文件侧栏")}>
                    <IconButton
                      size="small"
                      aria-label={t("收起文件侧栏")}
                      onClick={() => setExplorerOpen(false)}
                      sx={{ width: 24, height: 24 }}
                    >
                      <ChevronLeftOutlined sx={{ fontSize: 16 }} />
                    </IconButton>
                  </Tooltip>
                </Stack>
                <Box sx={{ p: 1, pb: 0.5, flexShrink: 0 }}>
                  <TextField
                    size="small"
                    fullWidth
                    placeholder={t("筛选文件…")}
                    value={fileFilter}
                    onChange={(event) => setFileFilter(event.target.value)}
                    slotProps={{
                      htmlInput: { "aria-label": t("筛选文件") },
                      input: {
                        startAdornment: (
                          <InputAdornment position="start">
                            <SearchIcon sx={{ fontSize: 15, color: colors.disabled }} />
                          </InputAdornment>
                        )
                      }
                    }}
                    sx={{
                      "& .MuiInputBase-root": { height: 30, fontSize: 12 },
                      "& .MuiInputBase-input": { py: 0.25 }
                    }}
                  />
                </Box>
                <Box sx={{ flex: 1, minHeight: 0, overflow: "auto", py: 0.5 }}>
                  {tree.loading && !tree.data ? (
                    <LoadingState />
                  ) : files.length === 0 ? (
                    <EmptyState
                      icon={<ArticleOutlined />}
                      title={t("工作区是空的")}
                      description={t("新建一个文件开始编辑。第一次写入会创建 data/workspaces 下的 Runtime 目录。")}
                    />
                  ) : filteredFiles.length === 0 ? (
                    <Typography
                      variant="caption"
                      color="text.secondary"
                      sx={{ display: "block", px: 1.5, py: 1.5 }}
                    >
                      {t("没有匹配的文件")}
                    </Typography>
                  ) : filterActive ? (
                    filteredFiles.map((file) => {
                      const active = file.path === selectedPath;
                      const isDirectory = false;
                      return (
                        <Box key={file.path} sx={treeRowSx}>
                          <ListItemButton
                            selected={active}
                            onClick={() => void loadFile(file.path)}
                            title={file.path}
                            sx={{
                              flex: 1,
                              minWidth: 0,
                              minHeight: 28,
                              py: 0.35,
                              px: 1,
                              "&.Mui-selected": { backgroundColor: colors.primarySoft }
                            }}
                          >
                            <ListItemIcon sx={{ minWidth: 22 }}>
                              <InsertDriveFileOutlined
                                sx={{ fontSize: 15, color: active ? colors.primary : colors.disabled }}
                              />
                            </ListItemIcon>
                            <Typography
                              variant="body2"
                              className="mono"
                              noWrap
                              sx={{ fontSize: 11.5, color: active ? colors.ink : colors.inkSecondary }}
                            >
                              {file.path}
                            </Typography>
                          </ListItemButton>
                          {deleteButton(file.path, isDirectory)}
                        </Box>
                      );
                    })
                  ) : (
                    renderTree(fileTree)
                  )}
                </Box>
                {tree.data?.truncated ? (
                  <Alert severity="warning" sx={{ m: 1, py: 0, fontSize: 11 }}>
                    {t("文件数量或总大小超过展示上限，列表已截断。")}
                  </Alert>
                ) : null}
              </Box>
              <Box
                role="separator"
                aria-orientation="vertical"
                aria-label={t("调整文件侧栏宽度")}
                onPointerDown={(event) =>
                  startHorizontalResize(event, explorerWidth, 1, 180, 360, setExplorerWidth)
                }
                onDoubleClick={() => setExplorerWidth(248)}
                sx={{
                  width: 5,
                  flexShrink: 0,
                  cursor: "col-resize",
                  backgroundColor: "transparent",
                  transition: "background-color 140ms ease",
                  "&:hover": { backgroundColor: colors.primarySoftStrong }
                }}
              />
            </>
          ) : (
            <Box
              component="aside"
              aria-label={t("文件资源管理器")}
              sx={{
                width: 34,
                flexShrink: 0,
                display: "flex",
                flexDirection: "column",
                alignItems: "center",
                py: 0.75,
                borderRight: `1px solid ${colors.line}`,
                backgroundColor: colors.surface
              }}
            >
              <Tooltip title={t("展开文件侧栏")} placement="right">
                <IconButton
                  size="small"
                  aria-label={t("展开文件侧栏")}
                  onClick={() => setExplorerOpen(true)}
                  sx={{ width: 26, height: 26 }}
                >
                  <ChevronRightOutlined sx={{ fontSize: 17 }} />
                </IconButton>
              </Tooltip>
            </Box>
          )}

          <Box
            component="section"
            aria-label={t("代码编辑器")}
            sx={{
              flex: 1,
              minWidth: 0,
              minHeight: 0,
              display: "flex",
              flexDirection: "column",
              backgroundColor: colors.surface,
              containerType: "inline-size"
            }}
          >
            <Stack
              direction="row"
              spacing={1}
              sx={{
                height: 34,
                px: 1.25,
                alignItems: "center",
                borderBottom: `1px solid ${colors.lineSoft}`,
                flexShrink: 0,
                minWidth: 0
              }}
            >
              {selectedPath ? (
                <Stack direction="row" spacing={0.75} sx={{ alignItems: "center", minWidth: 0 }}>
                  <InsertDriveFileOutlined sx={{ fontSize: 14, color: colors.primary }} />
                  <Typography
                    variant="caption"
                    className="mono"
                    noWrap
                    sx={{ color: colors.ink, fontWeight: 600, fontSize: 11.5 }}
                  >
                    {selectedPath}
                  </Typography>
                  {dirty ? (
                    <Box
                      aria-label={t("未保存")}
                      sx={{
                        width: 6,
                        height: 6,
                        borderRadius: "50%",
                        backgroundColor: colors.warning,
                        flexShrink: 0
                      }}
                    />
                  ) : null}
                </Stack>
              ) : (
                <Typography variant="caption" color="text.secondary">
                  {t("未打开文件")}
                </Typography>
              )}
              <Box sx={{ flexGrow: 1 }} />
              {isMarkdown ? (
                <Stack direction="row" spacing={0.25} sx={{ alignItems: "center", flexShrink: 0 }}>
                  {(
                    [
                      ["preview", t("预览")],
                      ["source", t("源码")]
                    ] as const
                  ).map(([mode, label]) => {
                    const active = markdownView === mode;
                    return (
                      <ButtonBase
                        key={mode}
                        aria-pressed={active}
                        onClick={() => setMarkdownView(mode)}
                        sx={{
                          px: 0.85,
                          py: 0.25,
                          borderRadius: 0.75,
                          border: `1px solid ${active ? colors.primarySoftStrong : "transparent"}`,
                          backgroundColor: active ? colors.primarySoft : "transparent",
                          color: active ? colors.primary : colors.inkMuted,
                          fontSize: 10.5,
                          fontWeight: active ? 600 : 500,
                          "&:hover": { color: colors.ink, backgroundColor: colors.surfaceHover }
                        }}
                      >
                        {label}
                      </ButtonBase>
                    );
                  })}
                </Stack>
              ) : null}
              {selectedPath ? (
                <Typography
                  variant="caption"
                  className="mono"
                  color="text.secondary"
                  noWrap
                  sx={{ display: { xs: "none", sm: "block" }, fontSize: 10.5 }}
                >
                  {formatBytes(selectedFile?.size ?? content.length)}
                </Typography>
              ) : null}
            </Stack>

            {saveError ? (
              <Alert
                severity="error"
                sx={{ m: 1, mb: 0, flexShrink: 0 }}
                action={
                  <Button color="inherit" size="small" onClick={() => void loadFile(selectedPath)}>
                    {t("刷新文件")}
                  </Button>
                }
              >
                {saveError}
              </Alert>
            ) : null}

            <Box sx={{ flex: 1, minHeight: 0, display: "flex", flexDirection: "column", p: 1 }}>
              {fileLoading ? (
                <LoadingState label={t("正在读取文件…")} />
              ) : fileError ? (
                <Box sx={{ p: 1 }}>
                  <ErrorState title={t("读取文件失败")} error={new Error(fileError)} />
                </Box>
              ) : !selectedPath ? (
                <EmptyState
                  icon={<FolderOpenOutlined />}
                  title={t("选择文件")}
                  description={t("文件内容会在这里以语法高亮方式打开，不做静态检查。")}
                />
              ) : isMarkdown && markdownView === "preview" ? (
                <MarkdownPreview content={content} ariaLabel={t("Markdown 预览")} />
              ) : (
                <CodeEditor
                  value={content}
                  onChange={setContent}
                  fileName={selectedPath}
                  ariaLabel={t("文件内容")}
                  onSave={() => void save()}
                  height="100%"
                  minHeight={80}
                />
              )}
            </Box>

            <Stack
              direction="row"
              spacing={1.5}
              sx={{
                height: 24,
                px: 1.5,
                alignItems: "center",
                borderTop: `1px solid ${colors.lineSoft}`,
                backgroundColor: colors.surfaceSunken,
                color: colors.inkMuted,
                flexShrink: 0,
                overflow: "hidden"
              }}
            >
              <Typography variant="caption" noWrap sx={{ fontSize: 10.5, minWidth: 0 }}>
                {selectedPath || t("从左侧选择一个文件")}
              </Typography>
              {selectedPath ? (
                <Typography
                  variant="caption"
                  className="mono"
                  noWrap
                  sx={{
                    fontSize: 10.5,
                    flexShrink: 0,
                    display: "none",
                    "@container (min-width: 320px)": { display: "block" }
                  }}
                >
                  hash {baseHash.slice(0, 10) || "—"}
                </Typography>
              ) : null}
              <Box sx={{ flexGrow: 1 }} />
              <Typography
                variant="caption"
                noWrap
                sx={{
                  display: "none",
                  "@container (min-width: 520px)": { display: "block" },
                  fontSize: 10.5
                }}
              >
                {isMarkdown
                  ? markdownView === "preview"
                    ? t("Markdown 预览模式 · 切换到源码可编辑")
                    : t("源码模式 · Ctrl/Cmd + S 保存")
                  : t("Ctrl/Cmd + S 保存 · 乐观锁冲突时请先刷新文件")}
              </Typography>
            </Stack>
          </Box>

          {aiOpen ? (
            <RuntimeAiPanel
              runtimeName={runtimeName}
              selectedPath={selectedPath}
              baseHash={baseHash}
              dirty={dirty}
              width={aiWidth}
              docked={aiDocked}
              onClose={() => setAiOpen(false)}
              onResizePointerDown={(event) =>
                startHorizontalResize(event, aiWidth, -1, AI_MIN_WIDTH, AI_MAX_WIDTH, setAiWidth)
              }
              onResetWidth={() => setAiWidth(AI_DEFAULT_WIDTH)}
              onFillContent={setContent}
              onSaveContent={saveAssistantContent}
            />
          ) : null}
        </Box>
      </Box>

      <Paper
        variant="outlined"
        sx={{
          position: "fixed",
          left: { xs: 0, md: 252 },
          right: 0,
          bottom: 0,
          zIndex: (themeValue) => themeValue.zIndex.appBar - 1,
          borderColor: colors.line,
          borderLeft: { md: 0 },
          borderRight: 0,
          borderBottom: 0,
          borderRadius: 0,
          backgroundColor: colors.surface,
          boxShadow: "0 -6px 20px rgba(29, 27, 23, 0.06)"
        }}
      >
        {terminalOpen ? (
          <Box
            role="separator"
            aria-orientation="horizontal"
            aria-label={t("调整底部面板高度")}
            onPointerDown={(event) =>
              startVerticalResize(
                event,
                dockHeight,
                120,
                Math.max(200, Math.min(520, window.innerHeight - 220)),
                setDockHeight
              )
            }
            onDoubleClick={() => setDockHeight(DEFAULT_DOCK_HEIGHT)}
            sx={{
              height: 6,
              cursor: "row-resize",
              display: "flex",
              alignItems: "center",
              justifyContent: "center",
              "&:hover .dock-grip": { backgroundColor: colors.primary }
            }}
          >
            <Box
              className="dock-grip"
              sx={{
                width: 44,
                height: 3,
                borderRadius: 2,
                backgroundColor: colors.lineStrong,
                transition: "background-color 140ms ease"
              }}
            />
          </Box>
        ) : null}
        <Stack
          direction="row"
          spacing={0.25}
          sx={{
            height: 40,
            px: 1,
            alignItems: "stretch",
            borderTop: terminalOpen ? `1px solid ${colors.lineSoft}` : 0
          }}
        >
          <Stack direction="row" role="tablist" aria-label={t("底部面板")} sx={{ alignItems: "stretch" }}>
            {isContainer ? (
              <ButtonBase
                role="tab"
                aria-label={t("终端")}
                aria-selected={effectiveDockTab === "terminal"}
                onClick={() => selectDockTab("terminal")}
                sx={{
                  px: 1.25,
                  gap: 0.6,
                  display: "inline-flex",
                  alignItems: "center",
                  fontSize: 11.5,
                  fontWeight: effectiveDockTab === "terminal" ? 600 : 500,
                  color: effectiveDockTab === "terminal" ? colors.ink : colors.inkMuted,
                  borderBottom: `2px solid ${
                    effectiveDockTab === "terminal" ? colors.primary : "transparent"
                  }`,
                  "&:hover": { color: colors.ink, backgroundColor: colors.surfaceHover }
                }}
              >
                <TerminalOutlined sx={{ fontSize: 15 }} />
                {t("终端")}
              </ButtonBase>
            ) : null}
            <ButtonBase
              role="tab"
              aria-label={t("版本")}
              aria-selected={effectiveDockTab === "versions"}
              onClick={() => selectDockTab("versions")}
              sx={{
                px: 1.25,
                gap: 0.6,
                display: "inline-flex",
                alignItems: "center",
                fontSize: 11.5,
                fontWeight: effectiveDockTab === "versions" ? 600 : 500,
                color: effectiveDockTab === "versions" ? colors.ink : colors.inkMuted,
                borderBottom: `2px solid ${
                  effectiveDockTab === "versions" ? colors.primary : "transparent"
                }`,
                "&:hover": { color: colors.ink, backgroundColor: colors.surfaceHover }
              }}
            >
              <HistoryOutlined sx={{ fontSize: 15 }} />
              {t("版本")}
              {revisions.data ? (
                <Typography variant="caption" color="text.secondary" sx={{ fontSize: 10 }}>
                  {revisions.data.revisions.length}
                </Typography>
              ) : null}
            </ButtonBase>
            {isContainer ? (
              <ButtonBase
                role="tab"
                aria-label={t("容器")}
                aria-selected={effectiveDockTab === "container"}
                onClick={() => selectDockTab("container")}
                sx={{
                  px: 1.25,
                  gap: 0.6,
                  display: "inline-flex",
                  alignItems: "center",
                  fontSize: 11.5,
                  fontWeight: effectiveDockTab === "container" ? 600 : 500,
                  color: effectiveDockTab === "container" ? colors.ink : colors.inkMuted,
                  borderBottom: `2px solid ${
                    effectiveDockTab === "container" ? colors.primary : "transparent"
                  }`,
                  "&:hover": { color: colors.ink, backgroundColor: colors.surfaceHover }
                }}
              >
                <DnsOutlined sx={{ fontSize: 15 }} />
                {t("容器")}
              </ButtonBase>
            ) : null}
          </Stack>
          <Box sx={{ flexGrow: 1 }} />
          {terminalOpen ? (
            <Typography
              variant="caption"
              color="text.secondary"
              noWrap
              sx={{ alignSelf: "center", mr: 1, display: { xs: "none", lg: "block" }, fontSize: 10.5 }}
            >
              {t("拖拽顶部边缘可调整面板高度")}
            </Typography>
          ) : null}
          <Tooltip
            title={
              terminalOpen
                ? effectiveDockTab === "terminal"
                  ? t("收起终端")
                  : t("收起面板")
                : effectiveDockTab === "terminal"
                  ? t("展开终端")
                  : t("展开面板")
            }
          >
            <IconButton
              size="small"
              aria-label={
                terminalOpen
                  ? effectiveDockTab === "terminal"
                    ? t("收起终端")
                    : t("收起面板")
                  : effectiveDockTab === "terminal"
                    ? t("展开终端")
                    : t("展开面板")
              }
              onClick={() => setTerminalOpen((open) => !open)}
              sx={{ alignSelf: "center" }}
            >
              {terminalOpen ? <ExpandMore fontSize="small" /> : <ExpandLess fontSize="small" />}
            </IconButton>
          </Tooltip>
        </Stack>
        <Box
          sx={{
            display: terminalOpen ? "block" : "none",
            height: dockHeight,
            borderTop: `1px solid ${colors.line}`,
            backgroundColor: colors.surface,
            overflow: "hidden"
          }}
        >
          {isContainer ? (
            <Box
              sx={{
                display: effectiveDockTab === "terminal" ? "block" : "none",
                height: "100%",
                p: 1,
                overflow: "hidden"
              }}
            >
              <RuntimeTerminal runtimeName={runtimeName} height="100%" />
            </Box>
          ) : null}
          <Box
            sx={{
              display: effectiveDockTab === "versions" ? "block" : "none",
              height: "100%",
              overflow: "auto",
              p: 1.5
            }}
          >
            <Stack spacing={1.25}>
              <Stack
                direction="row"
                spacing={1}
                sx={{ alignItems: "center", justifyContent: "space-between", flexWrap: "wrap" }}
              >
                <Stack direction="row" spacing={0.75} sx={{ alignItems: "center", flexWrap: "wrap" }}>
                  <Typography variant="h5" sx={{ color: colors.ink }}>
                    {t("版本")}
                  </Typography>
                  <Typography variant="caption" color="text.secondary">
                    {t("{0} 个不可变快照{1}", [
                      revisions.data?.revisions.length ?? 0,
                      tree.data?.active_revision_id
                        ? ` · active ${tree.data.active_revision_id}`
                        : ""
                    ])}
                  </Typography>
                </Stack>
                <Button
                  size="small"
                  variant="outlined"
                  startIcon={<HistoryOutlined />}
                  onClick={openCreateRevision}
                  sx={compactButtonSx}
                >
                  {t("创建版本")}
                </Button>
              </Stack>
              {isRunner ? (
                <Alert severity="warning" icon={<ScienceOutlined />} sx={{ py: 0.25, fontSize: 12 }}>
                  {t("Runner 版本应用、本机批准与重启流程仍处于 Beta 验证中。")}
                </Alert>
              ) : null}
              {tree.data?.active_revision_id ? (
                <Alert severity="info" icon={<WarningAmberOutlined />} sx={{ py: 0.25, fontSize: 12 }}>
                  {t("当前 active revision 是")}{" "}
                  <span className="mono">{tree.data.active_revision_id}</span>.{" "}
                  {isContainer ? (
                    <>
                      {t("“应用并重启”会重启托管 Runtime 容器；容器只读挂载该 active revision 的快照，workspace 当前修改不会自动进入运行容器。")}
                    </>
                  ) : (
                    <>
                      {t("“应用并重启”需要宿主机先执行")}{" "}
                      <span className="mono">
                        levier runner approve &lt;revision&gt; --config runner.yaml
                      </span>
                      {t("；该操作会把快照写入 current 工作区，并按 runner.yaml 的")}{" "}
                      <span className="mono">runtime_name</span> {t("重启对应进程。")}
                    </>
                  )}
                </Alert>
              ) : null}
              {revisions.loading && !revisions.data ? (
                <LoadingState />
              ) : revisions.error && !revisions.data ? (
                <ErrorState error={revisions.error} onRetry={revisions.reload} />
              ) : (revisions.data?.revisions.length ?? 0) === 0 ? (
                <EmptyState
                  icon={<HistoryOutlined />}
                  title={t("还没有版本")}
                  description={t("保存当前草稿为一个不可变快照，之后可以查看差异、应用或回滚。")}
                />
              ) : (
                <Stack divider={<Divider />} spacing={0}>
                  {(revisions.data?.revisions ?? []).map((revision) => (
                    <Box key={revision.revision_id} sx={{ py: 1.25 }}>
                      <Stack
                        direction={{ xs: "column", md: "row" }}
                        spacing={1}
                        sx={{ alignItems: { md: "center" }, justifyContent: "space-between" }}
                      >
                        <Box sx={{ minWidth: 0 }}>
                          <Stack
                            direction="row"
                            spacing={0.75}
                            useFlexGap
                            sx={{ flexWrap: "wrap", alignItems: "center" }}
                          >
                            <Typography variant="body2" className="mono" sx={{ fontWeight: 600 }}>
                              {revision.revision_id}
                            </Typography>
                            {revisionStatusChip(revision)}
                            {isContainer ? (
                              <Chip
                                size="small"
                                color="info"
                                variant="outlined"
                                label={t("容器 Runtime")}
                              />
                            ) : (
                              <Tooltip
                                title={
                                  revision.approved
                                    ? t("本机已于 {0} 批准{1}", [
                                        formatDate(revision.approved_at ?? revision.created_at),
                                        revision.approved_by ? `（${revision.approved_by}）` : ""
                                      ])
                                    : t("在宿主机执行：levier runner approve {0} --config runner.yaml", [
                                        revision.revision_id
                                      ])
                                }
                              >
                                <Stack direction="row" spacing={0} sx={{ alignItems: "center" }}>
                                  <Chip
                                    size="small"
                                    variant="outlined"
                                    color={revision.approved ? "success" : "default"}
                                    icon={
                                      revision.approved ? (
                                        <CheckCircleOutlined />
                                      ) : (
                                        <LockOutlined />
                                      )
                                    }
                                    label={revision.approved ? t("本机已批准") : t("待本机批准")}
                                  />
                                </Stack>
                              </Tooltip>
                            )}
                            <Chip
                              size="small"
                              variant="outlined"
                              label={t("{0} 文件 · {1}", [
                                revision.file_count,
                                formatBytes(revision.total_bytes)
                              ])}
                            />
                          </Stack>
                          <Typography variant="body2" color="text.secondary" sx={{ mt: 0.35 }}>
                            {revision.message || t("（未填写说明）")}
                          </Typography>
                          <Typography variant="caption" color="text.secondary">
                            {revision.created_by ? `${revision.created_by} · ` : ""}
                            <Tooltip title={formatDate(revision.created_at)}>
                              <span>{formatRelative(revision.created_at)}</span>
                            </Tooltip>
                            {revision.applied_at
                              ? t(" · 应用 {0}{1}", [
                                  formatRelative(revision.applied_at),
                                  revision.applied_by ? ` by ${revision.applied_by}` : ""
                                ])
                              : ""}
                          </Typography>
                        </Box>
                        <Stack direction="row" spacing={0.75} useFlexGap sx={{ flexWrap: "wrap" }}>
                          <Button
                            size="small"
                            variant="outlined"
                            startIcon={<DifferenceOutlined />}
                            onClick={() => void openDiff(revision)}
                            sx={compactButtonSx}
                          >
                            {t("对比当前")}
                          </Button>
                          <Button
                            size="small"
                            variant="outlined"
                            startIcon={<ScienceOutlined />}
                            onClick={() => setTestRevision(revision)}
                            sx={compactButtonSx}
                          >
                            {t("测试")}
                          </Button>
                          {revision.parent_id ? (
                            <Button
                              size="small"
                              variant="text"
                              startIcon={<DifferenceOutlined />}
                              onClick={() => void openDiff(revision, revision.parent_id)}
                              sx={compactButtonSx}
                            >
                              {t("对比父版本")}
                            </Button>
                          ) : null}
                          {revision.status === "active" ? (
                            <Chip
                              size="small"
                              color="success"
                              icon={<CheckCircleOutlined />}
                              label={t("已应用")}
                            />
                          ) : revision.status === "superseded" ? (
                            <>
                              <Button
                                size="small"
                                color="warning"
                                variant="outlined"
                                disabled={busyAction.startsWith(revision.revision_id)}
                                onClick={() => void activate(revision, "rollback", false)}
                                sx={compactButtonSx}
                              >
                                {t("回滚")}
                              </Button>
                              <Tooltip
                                title={
                                  isContainer
                                    ? t("启动/重启托管容器并回滚到该 revision")
                                    : revision.approved
                                      ? t("写入 current 工作区并让 Runner 重启对应进程")
                                      : t(
                                          "先在宿主机执行：levier runner approve {0} --config runner.yaml",
                                          [revision.revision_id]
                                        )
                                }
                              >
                                <span>
                                  <Button
                                    size="small"
                                    color="warning"
                                    variant="contained"
                                    disabled={
                                      busyAction.startsWith(revision.revision_id) ||
                                      (!isContainer && !revision.approved)
                                    }
                                    onClick={() => void activate(revision, "rollback", true)}
                                    sx={compactButtonSx}
                                  >
                                    {t("回滚并重启")}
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
                                sx={compactButtonSx}
                              >
                                {t("应用")}
                              </Button>
                              <Tooltip
                                title={
                                  isContainer
                                    ? t("启动/重启托管容器并应用该 revision")
                                    : revision.approved
                                      ? t("写入 current 工作区并让 Runner 重启对应进程")
                                      : t(
                                          "先在宿主机执行：levier runner approve {0} --config runner.yaml",
                                          [revision.revision_id]
                                        )
                                }
                              >
                                <span>
                                  <Button
                                    size="small"
                                    variant="contained"
                                    disabled={
                                      busyAction.startsWith(revision.revision_id) ||
                                      (!isContainer && !revision.approved)
                                    }
                                    onClick={() => void activate(revision, "apply", true)}
                                    sx={compactButtonSx}
                                  >
                                    {t("应用并重启")}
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
            </Stack>
          </Box>
          {isContainer ? (
            <Box
              sx={{
                display: effectiveDockTab === "container" ? "block" : "none",
                height: "100%",
                overflow: "auto",
                p: 1.5
              }}
            >
              <RuntimeContainerPanel runtimeName={runtimeName} onToast={setToast} />
            </Box>
          ) : null}
        </Box>
      </Paper>

      {!aiOpen ? (
        // Keep the fixed wrapper responsible for centering. The Button itself
        // must not carry a transform because MuiButton's :active style would
        // replace it on press and make the control jump away from the pointer.
        <Box
          sx={{
            position: "fixed",
            right: 0,
            top: "50%",
            transform: "translateY(-50%)",
            zIndex: theme.zIndex.appBar - 2
          }}
        >
          <Tooltip title={t("展开 AI 面板")} placement="left">
            <Button
              variant="contained"
              size="small"
              aria-label={t("展开 AI 面板")}
              aria-controls="runtime-ai-panel"
              onClick={() => setAiOpen(true)}
              sx={{
                px: 1.1,
                py: 1.25,
                minWidth: 0,
                minHeight: 0,
                borderRadius: "8px 0 0 8px",
                boxShadow: "0 4px 12px rgba(29, 27, 23, 0.18)",
                "&:active": { transform: "none" }
              }}
            >
              <AutoAwesomeOutlined sx={{ fontSize: 15 }} />
              <Box component="span" sx={{ ml: 0.4, fontSize: 11 }}>
                AI
              </Box>
            </Button>
          </Tooltip>
        </Box>
      ) : null}

      <Dialog open={newFileOpen} onClose={() => setNewFileOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>{t("新建文件")}</DialogTitle>
        <DialogContent>
          <TextField
            autoFocus
            fullWidth
            label={t("文件路径")}
            placeholder={t("app.py 或 pkg/tool.py")}
            value={newFilePath}
            onChange={(event) => setNewFilePath(event.target.value)}
            error={Boolean(newFileError)}
            helperText={
              newFileError ?? t("路径相对于 Runtime 工作区，不能使用 ..、绝对路径或隐藏目录。")
            }
            sx={{ mt: 1 }}
          />
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setNewFileOpen(false)}>{t("取消")}</Button>
          <Button variant="contained" disabled={saving} onClick={() => void createFile()}>
            {t("创建")}
          </Button>
        </DialogActions>
      </Dialog>

      <Dialog open={revisionOpen} onClose={() => setRevisionOpen(false)} maxWidth="sm" fullWidth>
        <DialogTitle>{t("创建不可变版本")}</DialogTitle>
        <DialogContent>
          <TextField
            autoFocus
            fullWidth
            label={t("版本说明（可选）")}
            placeholder={t("例如：调整 counter 的输出格式")}
            value={revisionMessage}
            onChange={(event) => setRevisionMessage(event.target.value)}
            error={Boolean(revisionError)}
            helperText={
              revisionError ??
              t("版本会快照当前工作区；相同内容复用同一个 snapshot 目录。")
            }
            sx={{ mt: 1 }}
            slotProps={{ htmlInput: { maxLength: 500 } }}
          />
        </DialogContent>
        <DialogActions>
          <Button onClick={() => setRevisionOpen(false)}>{t("取消")}</Button>
          <Button
            variant="contained"
            disabled={creatingRevision}
            onClick={() => void createRevision()}
          >
            {creatingRevision ? t("创建中…") : t("创建")}
          </Button>
        </DialogActions>
      </Dialog>

      <RuntimeVenvDialog
        open={venvOpen}
        runtimeName={runtimeName}
        onClose={() => setVenvOpen(false)}
        onCompleted={() => {
          tree.reload();
          setToast({
            severity: "success",
            message: t("Python 环境已初始化；重启 Runtime 容器后生效。")
          });
        }}
      />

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
        <Alert
          severity={toast?.severity ?? "success"}
          onClose={() => setToast(null)}
          variant="filled"
        >
          {toast?.message}
        </Alert>
      </Snackbar>
    </Box>
  );
}
