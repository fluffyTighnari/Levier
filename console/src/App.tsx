import { Route, Routes } from "react-router-dom";

import AppShell from "./components/AppShell";
import { useLocale } from "./i18n";
import AppsPage from "./pages/AppsPage";
import AuditPage from "./pages/AuditPage";
import LogsPage from "./pages/LogsPage";
import McpPage from "./pages/McpPage";
import MetricsPage from "./pages/MetricsPage";
import TracesPage from "./pages/TracesPage";
import ModelsPage from "./pages/ModelsPage";
import ToolsPage from "./pages/ToolsPage";
import NotFoundPage from "./pages/NotFoundPage";
import OverviewPage from "./pages/OverviewPage";
import PairsPage from "./pages/PairsPage";
import RunDetailPage from "./pages/RunDetailPage";
import RunnersPage from "./pages/RunnersPage";
import RunsPage from "./pages/RunsPage";
import RuntimeWorkspacePage from "./pages/RuntimeWorkspacePage";
import RuntimesPage from "./pages/RuntimesPage";

export default function App() {
  useLocale();
  return (
    <Routes>
      <Route element={<AppShell />}>
        <Route index element={<OverviewPage />} />
        <Route path="runs" element={<RunsPage />} />
        <Route path="runs/:runId" element={<RunDetailPage />} />
        <Route path="apps" element={<AppsPage />} />
        <Route path="runtimes" element={<RuntimesPage />} />
        <Route path="runtimes/:runtimeName" element={<RuntimeWorkspacePage />} />
        <Route path="pairs" element={<PairsPage />} />
        <Route path="models" element={<ModelsPage />} />
        <Route path="tools" element={<ToolsPage />} />
        <Route path="runners" element={<RunnersPage />} />
        <Route path="mcp" element={<McpPage />} />
        <Route path="observability" element={<MetricsPage />} />
        <Route path="traces" element={<TracesPage />} />
        <Route path="logs" element={<LogsPage />} />
        <Route path="audit" element={<AuditPage />} />
        <Route path="*" element={<NotFoundPage />} />
      </Route>
    </Routes>
  );
}
