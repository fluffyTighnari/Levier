import { Box, Stack, Typography } from "@mui/material";
import { colors } from "../../theme/tokens";
import { MonoLabel, Pill, PreviewEditor, StatusDot, TinyButton } from "./previewUtils";

const FILES = [
  { name: "runtime.py", active: true },
  { name: "tools.py", active: false },
  { name: "runtime.yaml", active: false },
  { name: "requirements.txt", active: false }
];

const REVISIONS = [
  {
    id: "rev_01M...",
    status: "active",
    note: "3 files · 2m ago",
    actions: ["Compare", "Test"]
  },
  {
    id: "rev_01L...",
    status: "draft",
    note: "2 files · 8m ago",
    actions: ["Compare", "Test", "Apply", "Apply and restart"]
  },
  {
    id: "rev_01J...",
    status: "superseded",
    note: "2 files · 1h ago",
    actions: ["Compare", "Test", "Roll back", "Roll back and restart"]
  }
];

const CODE_LINES = [
  "from levier import Context, Runtime",
  "",
  "async def run(ctx: Context) -> str:",
  "    tools = await ctx.toolbox()",
  "    reply = await ctx.chat(ctx.input, tools=tools)",
  "    await ctx.invoke_all(reply, toolbox=tools)",
  "    return \"completed\"",
  "",
  "Runtime.start(run)"
];

function FileTree() {
  return (
    <Box sx={{ p: 0.75, border: `1px solid ${colors.line}`, borderRadius: "7px", backgroundColor: colors.paper, minWidth: 0 }}>
      <MonoLabel sx={{ display: "block", px: 0.35, mb: 0.4 }}>Workspace</MonoLabel>
      {FILES.map((file) => (
        <Typography
          key={file.name}
          noWrap
          sx={{
            px: 0.45,
            py: 0.25,
            borderRadius: "3px",
            fontFamily: (theme) => theme.fonts.mono,
            fontSize: "0.6875rem",
            color: file.active ? colors.ink : colors.ink2,
            backgroundColor: file.active ? colors.accentSoft : "transparent",
            borderLeft: file.active ? `2px solid ${colors.accent}` : "2px solid transparent"
          }}
        >
          {file.name}
        </Typography>
      ))}
    </Box>
  );
}

function DockVersionRow({ revision }) {
  const statusTone = revision.status === "active" ? "success" : revision.status === "draft" ? "info" : "neutral";
  return (
    <Box
      sx={{
        display: "flex",
        alignItems: "center",
        gap: 0.6,
        flexWrap: "wrap",
        px: 0.8,
        py: 0.55,
        border: `1px solid ${colors.line}`,
        borderRadius: "6px",
        backgroundColor: colors.paper
      }}
    >
      <Typography sx={{ fontFamily: (theme) => theme.fonts.mono, fontSize: "0.6875rem", fontWeight: 600, color: colors.ink }}>
        {revision.id}
      </Typography>
      <Pill tone={statusTone}>{revision.status}</Pill>
      <Typography sx={{ fontSize: "0.6875rem", color: colors.muted }}>{revision.note}</Typography>
      <Stack direction="row" spacing={0.4} sx={{ ml: "auto", flexWrap: "wrap" }}>
        {revision.actions.map((action) => (
          <TinyButton key={action} primary={action === "Apply and restart"}>
            {action}
          </TinyButton>
        ))}
      </Stack>
    </Box>
  );
}

export function RuntimeWorkspacePreview() {
  return (
    <Stack spacing={0.75} sx={{ minWidth: 0 }}>
      <Stack direction="row" spacing={0.5} sx={{ alignItems: "center", flexWrap: "wrap" }}>
        <TinyButton>← Runtimes</TinyButton>
        <Typography noWrap sx={{ fontFamily: (theme) => theme.fonts.mono, fontSize: "0.6875rem", fontWeight: 600, color: colors.ink }}>
          react1 / runtime.py
        </Typography>
        <Pill tone="accent">container</Pill>
        <Pill>unsaved</Pill>
        <Stack direction="row" spacing={0.4} sx={{ ml: "auto", flexWrap: "wrap" }}>
          <TinyButton>AI assistant</TinyButton>
          <TinyButton>Save</TinyButton>
          <TinyButton>New file</TinyButton>
          <TinyButton>Create revision</TinyButton>
          <TinyButton>Initialize environment</TinyButton>
        </Stack>
      </Stack>

      <Box
        sx={{
          display: "grid",
          gridTemplateColumns: { xs: "minmax(0, 1fr)", sm: "128px minmax(0, 1fr)" },
          gap: 0.7,
          alignItems: "stretch"
        }}
      >
        <Box sx={{ display: { xs: "none", sm: "block" }, minWidth: 0 }}>
          <FileTree />
        </Box>
        <Box sx={{ minWidth: 0 }}>
          <PreviewEditor lines={CODE_LINES} />
        </Box>
      </Box>

      <Box sx={{ border: `1px solid ${colors.line}`, borderRadius: "7px", overflow: "hidden", backgroundColor: colors.canvas }}>
        <Stack direction="row" spacing={0} sx={{ borderBottom: `1px solid ${colors.line}`, backgroundColor: colors.paper, flexWrap: "wrap" }}>
          {["Terminal", "Versions 3", "Container"].map((tab) => {
            const active = tab.startsWith("Versions");
            return (
              <Typography
                key={tab}
                component="span"
                sx={{
                  px: 1,
                  py: 0.6,
                  fontFamily: (theme) => theme.fonts.mono,
                  fontSize: "0.6875rem",
                  fontWeight: active ? 600 : 400,
                  color: active ? colors.accent : colors.muted,
                  borderBottom: active ? `2px solid ${colors.accent}` : "2px solid transparent"
                }}
              >
                {tab}
              </Typography>
            );
          })}
          <Stack direction="row" spacing={0.4} sx={{ ml: "auto", alignItems: "center", px: 0.8 }}>
            <StatusDot tone="success" />
            <Typography sx={{ fontSize: "0.6875rem", color: colors.muted }}>Container running · workspace ready</Typography>
          </Stack>
        </Stack>
        <Stack spacing={0.5} sx={{ p: 0.75 }}>
          {REVISIONS.map((revision) => (
            <DockVersionRow key={revision.id} revision={revision} />
          ))}
        </Stack>
      </Box>
    </Stack>
  );
}
