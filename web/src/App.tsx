import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import mark from "../../design/logo/runnel-mark.svg";
import { fetchProject, fetchVersion, useConnection, type ProjectInfo } from "./api";
import { Explorer } from "./components/Explorer";
import { Dialog } from "./components/Dialog";
import { ErrorBoundary, FileError, PanelError } from "./components/ErrorBoundary";
import { FileView } from "./components/FileView";
import type { FileHandle } from "./components/fileview/types";
import { Header } from "./components/Header";
import { ShortcutsDialog, useShortcutsKey } from "./components/ShortcutsDialog";
import { QuickOpen } from "./components/QuickOpen";
import { SearchBottomPanel } from "./components/BottomPanel";
import { SearchContext, loadRecent, rememberRecent, useSearchState, type SearchMatch } from "./search";
import { matches, matchesChord } from "./shortcuts";
import { RunsView } from "./components/RunsView";
import { ImageView } from "./components/ImageView";
import { Palette, type PaletteTarget } from "./components/Palette";
import { ReferencePanel, type ReferenceAction, type ReferenceTarget } from "./components/ReferencePanel";
import { reloadReference } from "./expressions";
import { missingIn, missingSecrets, openFileEvent, secretProblems, setSecretEvent, useSecrets, useTriggerTargets, useVariables } from "./reference";
import { useSecretActions } from "./components/SecretField";
import { RecipePanel } from "./components/templates/RecipePanel";
import { PipelineIcon, TemplateIcon, WorkflowIcon } from "./components/Icons";
import type { CreatedTemplate } from "./templates";
import { openCallEvent, type CallView } from "./calls";
import { ResizeHandle, Splitter, useExplorerHeight } from "./components/Splitter";
import { PanelsContext, PropertiesWidth, useLayoutWidths, usePanels } from "./panels";
import { LayoutSwitches } from "./components/LayoutSwitches";
import { StatusBar } from "./components/StatusBar";
import { Tabs } from "./components/Tabs";
import { blockKindOf, blockName, fetchTree, fullPath, kindOf, movedPath, setProjectFiles, type Entry } from "./files";
import type { RunView } from "./run";
import { runsTab, useRunningCount } from "./runs";
import { useTriggers } from "./forms";
import { loadTabs, moveTab, restoreTabs, saveTabs, withoutViews, type TabViews } from "./tabmemory";
import { useTheme } from "./theme";
import type { View } from "./components/fileview/types";

// Editor shell after the approved mockups E4–E6b (design/mockups/): header, explorer and
// palette, tabs with file views (workflows editable on the canvas), status bar.
// openFirst is the file to open at the start instead of the README.md (a new project, R10).
export function App(props: { openFirst?: string }) {
  const [theme, setTheme] = useTheme();
  const { state, epoch, runsTick } = useConnection();
  // The list of runs (S26e1) follows runs that start and end; after a reconnect it loads again.
  const runsKey = epoch * 1_000_000 + runsTick;
  const running = useRunningCount(runsKey);
  const [project, setProject] = useState<ProjectInfo | null>(null);
  // The project has been asked for once (it may fail): the remembered tabs depend on its folder.
  const [projectLoaded, setProjectLoaded] = useState(false);
  const [version, setVersion] = useState<string | null>(null);
  const [tree, setTree] = useState<Entry | null>(null);
  const [treeError, setTreeError] = useState<string | null>(null);
  const [tabs, setTabs] = useState<string[]>([]);
  const tabsRef = useRef(tabs);
  tabsRef.current = tabs;
  const [active, setActive] = useState<string | null>(null);
  // The view of each tab (canvas or YAML), remembered with the tabs (mockup E35).
  const [views, setViews] = useState<TabViews>({});
  const onView = useCallback((path: string, view: View) => setViews((v) => (v[path] === view ? v : { ...v, [path]: view })), []);
  // The project folder whose tabs are remembered, once they have been restored.
  const [memory, setMemory] = useState<string | null>(null);
  const [notReopened, setNotReopened] = useState<string[] | null>(null);
  const [dragging, setDragging] = useState(false);
  const [summary, setSummary] = useState<string | null>(null);
  const [paletteTarget, setPaletteTarget] = useState<PaletteTarget | null>(null);
  // The lower part of the sidebar follows the open file (mockup E18): the palette for
  // workflows and pipelines, the reference for project.yaml, environments and triggers.
  const [reference, setReference] = useState<ReferenceTarget | null>(null);
  const [request, setRequest] = useState<{ path: string; seq: number; action: ReferenceAction } | null>(null);
  // The variables of the project (E18a), loaded again after every save and file change.
  const [varsKey, setVarsKey] = useState(0);
  const variables = useVariables(varsKey);
  // Missing values of secrets: ⚠ with their number at project.yaml (mockup S39f).
  const secretsInfo = useSecrets(`${epoch}:${varsKey}`);
  const secretsMissing = missingSecrets(secretsInfo);
  // "Set secret…" in the problems of a file (E32c2) opens the dialog of the secret field.
  const secretActions = useSecretActions(secretsInfo);
  const setSecret = secretActions.set;
  useEffect(() => {
    const onSet = (e: Event) => {
      const { name, env } = (e as CustomEvent<{ name: string; env: string }>).detail;
      const secret = secretsInfo?.secrets.find((s) => s.name === name);
      if (secret) setSecret({ env, secret }, false);
    };
    window.addEventListener(setSecretEvent, onSet);
    return () => window.removeEventListener(setSecretEvent, onSet);
  }, [secretsInfo, setSecret]);
  // A template just created (E32c2): its recipe beside the canvas and a message.
  const [recipe, setRecipe] = useState<CreatedTemplate | null>(null);
  const [createdToast, setCreatedToast] = useState<CreatedTemplate | null>(null);
  useEffect(() => {
    if (!createdToast) return;
    const t = setTimeout(() => setCreatedToast(null), 8000);
    return () => clearTimeout(t);
  }, [createdToast]);
  // "New from template…", "New workflow" or "New pipeline" from the start of an empty project.
  const [createRequest, setCreateRequest] = useState<{ what: "template" | "workflow" | "pipeline"; seq: number } | null>(null);
  const requestCreate = (what: "template" | "workflow" | "pipeline") => setCreateRequest((r) => ({ what, seq: (r?.seq ?? 0) + 1 }));
  const [run, setRun] = useState<RunView | null>(null);
  const triggers = useTriggers(`${epoch}:${varsKey}`);
  // The secrets without a value per open file, for its tab "Problems" (E32c2).
  const triggerTargets = useTriggerTargets(secretsInfo);
  const secretProblemsOf = useMemo(
    () => new Map(tabs.map((path) => [path, secretProblems(secretsInfo, triggerTargets, path)])),
    [tabs, secretsInfo, triggerTargets],
  );
  // A run of the history to open on the canvas, and a filter for the list of runs (S26e2).
  const [showRun, setShowRun] = useState<{ path: string; id: string; seq: number } | null>(null);
  // A call of a composite action to show in its file, from the tab "Data" (mockup E44a, state inner).
  const [showCall, setShowCall] = useState<(CallView & { seq: number }) | null>(null);
  const [runsRequest, setRunsRequest] = useState<{ filter: { path?: string }; select?: string; seq: number } | null>(null);
  const [dirty, setDirty] = useState<Set<string>>(new Set());
  // Files with unsaved changes waiting for "Save changes?", one after the other (E21).
  const [closingQueue, setClosingQueue] = useState<string[]>([]);
  const closing = closingQueue[0] ?? null;
  const nextClosing = () => setClosingQueue((q) => q.slice(1));
  // "Reveal in explorer" (E21): the explorer opens the folders of the file and shows its row.
  const [shortcutsOpen, setShortcutsOpen] = useState(false);
  useShortcutsKey(useCallback(() => setShortcutsOpen(true), []));
  const [reveal, setReveal] = useState<{ path: string; seq: number } | null>(null);
  // Quick open (Ctrl+P) and the search in the project (Ctrl+Shift+F), mockup E28.
  const [quickOpen, setQuickOpen] = useState(false);
  const [recent, setRecent] = useState<string[]>([]);
  // Files changed outside their tab (references updated when moving, E12) load again.
  const [reloads, setReloads] = useState<Record<string, number>>({});
  const handles = useRef(new Map<string, FileHandle>());
  // The height of the explorer can be changed; the palette takes the rest.
  const [explorerHeight, setExplorerHeight] = useExplorerHeight();
  // Hidden panels and the maximized canvas (mockup E30).
  const panels = usePanels();
  const widths = useLayoutWidths(panels.sidebar);
  const sidebar = useRef<HTMLElement>(null);
  const explorer = useRef<HTMLDivElement>(null);

  // The project (its environments, the default environment) is loaded again whenever the
  // files of the project are: after creating, renaming or deleting files in the explorer and
  // after saving project.yaml or an environment. Otherwise the run dialog keeps the
  // environments of the start.
  const loadProject = useCallback(() => {
    fetchProject()
      .then(setProject, () => setProject(null))
      .finally(() => setProjectLoaded(true));
    setVarsKey((k) => k + 1);
    // The variables offered in ${…} and the expression editor come from the same files.
    reloadReference();
  }, []);
  const onDirty = useCallback((path: string, isDirty: boolean) => {
    if (!isDirty && (path === "project.yaml" || kindOf(path) === "environment")) loadProject();
    else if (!isDirty) setVarsKey((k) => k + 1);
    setDirty((d) => {
      if (d.has(path) === isDirty) return d;
      const next = new Set(d);
      if (isDirty) next.add(path);
      else next.delete(path);
      return next;
    });
  }, [loadProject]);
  const onRegister = useCallback((path: string, handle: FileHandle | null) => {
    if (handle) handles.current.set(path, handle);
    else handles.current.delete(path);
  }, []);

  // The browser asks before leaving the page while changes are unsaved.
  useEffect(() => {
    if (dirty.size === 0) return;
    const onBeforeUnload = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener("beforeunload", onBeforeUnload);
    return () => window.removeEventListener("beforeunload", onBeforeUnload);
  }, [dirty]);

  const loadTree = useCallback(() => {
    loadProject();
    fetchTree().then(
      (t) => {
        setTree(t);
        setTreeError(null);
      },
      (err: unknown) => setTreeError(`Could not load the project files: ${err instanceof Error ? err.message : err}`),
    );
  }, [loadProject]);

  // Load at start and again on every reconnect: the server may have been restarted and
  // files may have changed. Loading does not wait for the event stream.
  useEffect(() => {
    fetchVersion().then((v) => setVersion(v.version), () => setVersion(null));
    loadTree();
  }, [epoch, loadTree]);

  const open = useCallback((path: string) => {
    setTabs((t) => (t.includes(path) ? t : [...t, path]));
    setActive(path);
  }, []);
  // A match of the search opens its file in the YAML view with the match selected (mockup E28).
  const openMatch = useCallback(
    (m: SearchMatch) => {
      open(m.path);
      setRequest((r) => ({ path: m.path, seq: (r?.seq ?? 0) + 1, action: { op: "goto", path: m.path, line: m.line, from: m.from, to: m.to } }));
    },
    [open],
  );
  const search = useSearchState(openMatch);
  const { show: showSearch, step: stepSearch } = search;
  const { toggleSidebar, toggleBottom, toggleProperties, toggleMaximize } = panels;
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      // Not over a dialog, e.g. "Save changes?".
      if (document.querySelector('[aria-modal="true"]')) return;
      if (matches(e, "quickOpen")) setQuickOpen((o) => !o);
      else if (matches(e, "searchProject")) {
        setQuickOpen(false);
        showSearch();
      } else if (matchesChord(e, "F4")) stepSearch(1);
      else if (matchesChord(e, "Shift+F4")) stepSearch(-1);
      else if (matches(e, "toggleSidebar")) toggleSidebar();
      else if (matches(e, "toggleBottom")) toggleBottom();
      else if (matches(e, "toggleProperties")) toggleProperties();
      else if (matches(e, "maximize")) toggleMaximize();
      else return;
      // Ctrl+P would print the page.
      e.preventDefault();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [showSearch, stepSearch, toggleSidebar, toggleBottom, toggleProperties, toggleMaximize]);
  // Secret fields open files and the overview of the secrets by an event (mockup S39f).
  useEffect(() => {
    const onOpen = (e: Event) => open((e as CustomEvent<string>).detail);
    window.addEventListener(openFileEvent, onOpen);
    return () => window.removeEventListener(openFileEvent, onOpen);
  }, [open]);
  useEffect(() => {
    const onCall = (e: Event) => {
      const v = (e as CustomEvent<CallView>).detail;
      open(v.path);
      setShowCall((c) => ({ ...v, seq: (c?.seq ?? 0) + 1 }));
    };
    window.addEventListener(openCallEvent, onCall);
    return () => window.removeEventListener(openCallEvent, onCall);
  }, [open]);
  // Requests of the reference go to their file, which opens if needed.
  const onReferenceAction = useCallback(
    (action: ReferenceAction) => {
      open(action.path);
      setRequest((r) => ({ path: action.path, seq: (r?.seq ?? 0) + 1, action }));
    },
    [open],
  );
  // Variables used but not set: a badge in the file bar of environments and project.yaml.
  const variableWarning = (path: string) => {
    if (!variables) return null;
    const envs = path === "project.yaml" ? (variables.environments ?? []) : kindOf(path) === "environment" ? [blockName(path)] : [];
    const missing = variables.variables.filter((v) => envs.some((e) => missingIn(v, e)));
    // project.yaml also counts the missing values of secrets (mockup S39f).
    const secrets = path === "project.yaml" ? secretsMissing : 0;
    if (missing.length + secrets === 0) return null;
    const text = missing
      .map((v) => `⚠ ${v.name} is used, but not set for ${envs.filter((e) => missingIn(v, e)).join(", ")} (${v.uses.filter((u) => !u.parameter).map((u) => `${u.file}:${u.line}`).join(", ")})`)
      .concat(secrets > 0 ? [`⚠ ${secrets === 1 ? "1 value" : `${secrets} values`} of secrets missing (section Secrets)`] : [])
      .join("\n");
    return { count: missing.length + secrets, text };
  };
  // Without an open file the palette stays, with the hint to open a workflow or pipeline.
  const onRuns = active === runsTab;
  const sidePanel = !active || onRuns || paletteTarget ? "palette" : reference ? "reference" : null;
  // The files of the project, for the links of documents (E17).
  const files = useMemo(() => {
    const out = new Set<string>();
    const walk = (e: Entry) => {
      if (e.type === "file") out.add(e.path);
      e.children?.forEach(walk);
    };
    if (tree) walk(tree);
    return out;
  }, [tree]);
  const allFiles = useMemo(() => [...files].sort(), [files]);
  // Building blocks are found by name in the files of the project (ADR 0032), also where the tree is not at hand.
  useEffect(() => setProjectFiles(files), [files]);
  const runFiles = useMemo(() => [...files].filter((p) => blockKindOf(p) === "workflow" || blockKindOf(p) === "pipeline").sort(), [files]);
  // The editor starts with the remembered tabs (E35); without any, with the README.md of the
  // project (E17). A file given at the start comes as the active tab.
  const started = useRef(false);
  useEffect(() => {
    if (!tree || !projectLoaded || started.current) return;
    started.current = true;
    const dir = project?.dir ?? null;
    const stored = dir ? loadTabs(dir) : null;
    const restored = stored ? restoreTabs(stored, (p) => files.has(p)) : null;
    if (restored && restored.tabs.length > 0) {
      setTabs(restored.tabs);
      setActive(restored.active);
      setViews(restored.views);
    }
    if (restored && restored.missing.length > 0) setNotReopened(restored.missing);
    const readme = tree.children?.find((e) => e.type === "file" && e.name.toLowerCase() === "readme.md");
    const first = props.openFirst ?? (restored?.tabs.length || tabs.length > 0 ? undefined : readme?.path);
    if (first) open(first);
    setMemory(dir);
  }, [tree, projectLoaded, project, files, tabs.length, open, props.openFirst]);
  // The recently opened files of the project, for quick open with an empty field.
  useEffect(() => {
    if (memory) setRecent(loadRecent(memory));
  }, [memory]);
  useEffect(() => {
    if (memory && active && active !== runsTab) setRecent(rememberRecent(memory, active));
  }, [memory, active]);
  // Every change of the tabs, their views or the active tab is remembered.
  useEffect(() => {
    if (memory) saveTabs(memory, tabs, views, active);
  }, [memory, tabs, views, active]);
  // Closes tabs at once; the active one passes to its next neighbour that stays open.
  const closeNow = (paths: string[]) => {
    if (paths.length === 0) return;
    // The latest tabs, also after a save that finished later (Save in "Save changes?").
    const t = tabsRef.current;
    const gone = new Set(paths);
    setTabs((cur) => cur.filter((p) => !gone.has(p)));
    setViews((v) => withoutViews(v, (p) => gone.has(p)));
    setActive((a) => {
      if (!a || !gone.has(a)) return a;
      const i = t.indexOf(a);
      return t.slice(i + 1).find((p) => !gone.has(p)) ?? t.slice(0, i).reverse().find((p) => !gone.has(p)) ?? null;
    });
    paths.forEach((p) => onDirty(p, false));
  };
  // Closing a tab with unsaved changes asks first (decision for mockup E6a); with several
  // files, the saved ones close at once and the others ask one after the other (E21).
  const closeMany = (paths: string[]) => {
    closeNow(paths.filter((p) => !dirty.has(p)));
    const ask = paths.filter((p) => dirty.has(p));
    if (ask.length > 0) setClosingQueue((q) => [...q, ...ask.filter((p) => !q.includes(p))]);
  };
  const close = (path: string) => closeMany([path]);

  return (
    <SearchContext.Provider value={search}>
    <PanelsContext.Provider value={panels}>
    <div className="grid h-full grid-rows-[48px_1fr_24px]">
      <Header project={project} theme={theme} onTheme={setTheme} running={running} runsOpen={onRuns} onRuns={() => open(runsTab)} shortcutsOpen={shortcutsOpen} onShortcuts={() => setShortcutsOpen((o) => !o)} layout={<LayoutSwitches panels={panels} active={onRuns ? null : active} />} />
      {shortcutsOpen && <ShortcutsDialog onClose={() => setShortcutsOpen(false)} />}
      <div className="grid min-h-0" style={{ gridTemplateColumns: `${panels.sidebar ? widths.sidebar.value : 0}px 1fr` }}>
        {/* A hidden sidebar stays mounted: the explorer keeps its open folders. */}
        <aside ref={sidebar} className={(panels.sidebar ? "flex" : "hidden") + " relative min-h-0 flex-col border-r border-sidebar-border bg-sidebar text-sidebar-foreground"}>
          <ResizeHandle
            label="Resize sidebar"
            orientation="vertical"
            value={widths.sidebar.value}
            min={widths.sidebar.min}
            max={widths.sidebar.max}
            onSize={widths.sidebar.set}
            className="inset-y-0 -right-0.75 w-1.5"
          />
          <div
            ref={explorer}
            data-testid="explorer-pane"
            className="flex min-h-30 flex-col"
            style={sidePanel ? { flex: "0 1 auto", height: explorerHeight ?? undefined } : { flex: "1 1 auto" }}
          >
            <Explorer
              tree={tree}
              error={treeError}
              selected={onRuns ? null : active}
              onOpen={open}
              onReload={loadTree}
              search={{ quickOpen, searchOpen: search.open, onQuickOpen: () => setQuickOpen((o) => !o), onSearch: () => (search.open ? search.close() : search.show()) }}
              reveal={reveal}
              create={createRequest}
              marks={secretsMissing > 0 ? new Map([["project.yaml", { text: `⚠ ${secretsMissing}`, title: "Secrets missing for an environment" }]]) : undefined}
              changes={{
                projectDir: project?.dir ?? null,
                isDirty: (path) => dirty.has(path),
                onCreated: open,
                onTemplate: (created) => {
                  setRecipe(created);
                  setCreatedToast(created);
                },
                // Tabs of a renamed file or of the files of a renamed folder follow (E11).
                onRenamed: (from, to) => {
                  const moved = (p: string) => movedPath(p, from, to);
                  setTabs((t) => t.map(moved));
                  setActive((a) => (a ? moved(a) : a));
                  setViews((v) => Object.fromEntries(Object.entries(v).map(([p, view]) => [moved(p), view])));
                },
                onChanged: (paths) => setReloads((r) => Object.fromEntries([...Object.entries(r), ...paths.map((p) => [p, (r[p] ?? 0) + 1])])),
                onDeleted: (path) => {
                  const gone = tabs.filter((p) => p === path || p.startsWith(path + "/"));
                  const rest = tabs.filter((p) => !gone.includes(p));
                  gone.forEach((p) => onDirty(p, false));
                  setTabs(rest);
                  setViews((v) => withoutViews(v, (p) => gone.includes(p)));
                  if (active && gone.includes(active)) setActive(rest[0] ?? null);
                },
              }}
            />
          </div>
          {sidePanel && <Splitter container={sidebar} explorer={explorer} height={explorerHeight} onHeight={setExplorerHeight} />}
          {sidePanel && (
            <ErrorBoundary key={sidePanel} fallback={(error, retry) => <PanelError error={error} onRetry={retry} />}>
              {sidePanel === "palette" && <Palette target={active && !onRuns ? paletteTarget : null} />}
              {sidePanel === "reference" && reference && <ReferencePanel target={reference} variables={variables} onAction={onReferenceAction} />}
            </ErrorBoundary>
          )}
        </aside>
        <PropertiesWidth.Provider value={{ width: widths.properties, onOpen: widths.setPropertiesOpen }}>
        <main className="relative col-start-2 flex min-h-0 min-w-0 flex-col bg-background">
          {quickOpen && <QuickOpen files={allFiles} recent={recent} tabs={tabs} dirty={dirty} onOpen={open} onClose={() => setQuickOpen(false)} />}
          {state === "disconnected" && (
            <div
              role="alert"
              className="flex shrink-0 items-center gap-3 border-b border-border bg-warning-soft px-4 py-2 text-warning"
            >
              <strong>⚠ Connection to the Runnel server lost.</strong>
              <span className="text-muted-foreground">
                Reconnecting… Is <code>runnel serve</code> still running?
              </span>
            </div>
          )}
          <div className="flex min-h-0 flex-1">
          <div className="relative flex min-h-0 min-w-0 flex-1 flex-col">
          {active ? (
            <>
              <Tabs
                paths={tabs}
                active={active}
                dirty={dirty}
                onSelect={setActive}
                onClose={close}
                onCloseMany={closeMany}
                onCopyPath={(path) => void navigator.clipboard?.writeText(project?.dir ? fullPath(project.dir, path) : path)}
                onReveal={(path) => {
                  panels.showSidebar();
                  setReveal((r) => ({ path, seq: (r?.seq ?? 0) + 1 }));
                }}
                onMaximize={panels.toggleMaximize}
                onMove={(path, index) => setTabs((t) => moveTab(t, path, index))}
                onDragging={setDragging}
              />
              {tabs.includes(runsTab) && (
                <div className={onRuns ? "flex min-h-0 flex-1" : "hidden"}>
                  <ErrorBoundary fallback={(error, retry) => <PanelError error={error} onRetry={retry} />}>
                    <RunsView
                      active={onRuns}
                      tick={runsKey}
                      files={runFiles}
                      triggers={triggers?.triggers ?? []}
                      keepDays={project?.history?.keepDays}
                      maxRuns={project?.history?.maxRuns}
                      onOpenFile={open}
                      onOpenRun={(path, id) => {
                        open(path);
                        setShowRun((r) => ({ path, id, seq: (r?.seq ?? 0) + 1 }));
                      }}
                      request={runsRequest}
                      onSummary={setSummary}
                    />
                  </ErrorBoundary>
                </div>
              )}
              {tabs.filter((path) => path !== runsTab).map((path) => (
                // An error in a file stays in its tab; the message shows while the tab is active.
                <ErrorBoundary
                  key={`${path}#${reloads[path] ?? 0}`}
                  fallback={(error, retry) => (path === active ? <FileError path={path} error={error} onRetry={retry} /> : null)}
                >
                  {kindOf(path) === "image" ? (
                    <ImageView
                      path={path}
                      active={path === active}
                      epoch={epoch}
                      onSummary={setSummary}
                      onRun={setRun}
                      onPalette={setPaletteTarget}
                      onReference={setReference}
                      onReloadExplorer={loadTree}
                    />
                  ) : (
                    <FileView
                      path={path}
                      active={path === active}
                      projectDir={project?.dir ?? null}
                      project={project}
                      onRun={setRun}
                      epoch={epoch}
                      onSummary={setSummary}
                      onPalette={setPaletteTarget}
                      onReference={setReference}
                      request={request?.path === path ? request : null}
                      variableWarning={variableWarning(path)}
                      onDirty={onDirty}
                      onRegister={onRegister}
                      secretProblems={secretProblemsOf.get(path)}
                      onReloadExplorer={loadTree}
                      files={files}
                      onOpenFile={open}
                      showRun={showRun?.path === path ? showRun : null}
                      showCall={showCall?.path === path ? showCall : null}
                      initialView={views[path]}
                      onView={onView}
                      onRunsOf={(p) => {
                        open(runsTab);
                        setRunsRequest((r) => ({ filter: { path: p }, seq: (r?.seq ?? 0) + 1 }));
                      }}
                      onShowRun={(id) => {
                        open(runsTab);
                        setRunsRequest((r) => ({ filter: {}, select: id, seq: (r?.seq ?? 0) + 1 }));
                      }}
                    />
                  )}
                </ErrorBoundary>
              ))}
            </>
          ) : tree && runFiles.length === 0 ? (
            // An empty project (E32c2, mockup E32b, state entry): start from scratch or from a template.
            <div className="grid flex-1 place-items-center bg-canvas bg-[radial-gradient(circle,var(--canvas-grid)_1px,transparent_1.2px)] bg-size-[16px_16px] p-8">
              <div className="w-125 max-w-full rounded-xl border border-border bg-card px-6 py-5.5 text-xs shadow-sm">
                <h2 className="m-0 mb-1 text-md font-semibold">Start your project</h2>
                <p className="m-0 mb-3.5 text-muted-foreground">
                  Create a workflow or pipeline from scratch, or start from a template: ready-made solutions with their files, settings and a recipe.
                </p>
                <div className="flex flex-wrap gap-2">
                  <button type="button" className={startButton + " border-primary bg-primary text-primary-foreground"} onClick={() => requestCreate("template")}>
                    <TemplateIcon width={13} height={13} />
                    New from template…
                  </button>
                  <button type="button" className={startButton + " border-input bg-background hover:bg-muted"} onClick={() => requestCreate("workflow")}>
                    <WorkflowIcon width={13} height={13} />
                    New workflow
                  </button>
                  <button type="button" className={startButton + " border-input bg-background hover:bg-muted"} onClick={() => requestCreate("pipeline")}>
                    <PipelineIcon width={13} height={13} />
                    New pipeline
                  </button>
                </div>
              </div>
            </div>
          ) : (
            <div className="grid flex-1 place-items-center p-8">
              <div className="max-w-105 text-center">
                <img src={mark} alt="" width={48} height={48} className="mx-auto" />
                <h2 className="mt-4 mb-1 text-md font-semibold">No file open</h2>
                <p className="m-0 text-muted-foreground">Select a workflow or another file in the explorer to view it.</p>
              </div>
            </div>
          )}
          {createdToast && <CreatedToast created={createdToast} />}
          </div>
          {recipe && <RecipePanel created={recipe} onOpen={open} onClose={() => setRecipe(null)} />}
          </div>
          <SearchBottomPanel />
        </main>
        </PropertiesWidth.Provider>
      </div>
      <StatusBar
        connection={state}
        version={version}
        summary={active ? summary : null}
        dirty={active !== null && dirty.has(active)}
        run={active && !onRuns ? run : null}
        dragging={dragging}
        notReopened={notReopened}
        onDismissNote={() => setNotReopened(null)}
        onRestore={panels.maximized ? panels.toggleMaximize : null}
      />
      {secretActions.element}
      {closing && (
        <Dialog
          title="Save changes?"
          onCancel={() => setClosingQueue([])}
          actions={[
            // Cancel keeps this file and the ones still waiting open.
            { label: "Cancel", onClick: () => setClosingQueue([]) },
            {
              label: "Don’t save",
              onClick: () => {
                closeNow([closing]);
                nextClosing();
              },
            },
            {
              label: "Save",
              tone: "primary",
              onClick: async () => {
                const path = closing;
                nextClosing();
                if (await handles.current.get(path)?.save()) closeNow([path]);
              },
            },
          ]}
        >
          <p>
            <code className="text-xs">{closing}</code> has unsaved changes. They are lost if you close the file without
            saving.
          </p>
        </Dialog>
      )}
    </div>
    </PanelsContext.Provider>
    </SearchContext.Provider>
  );
}

const startButton = "inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border px-2.5 text-xs font-medium whitespace-nowrap";

/** The message after creating a template (E32c2, mockup E32b, state created). */
function CreatedToast(props: { created: CreatedTemplate }) {
  const { template, name, result } = props.created;
  const triggers = result.files.filter((f) => blockKindOf(f) === "trigger").length;
  return (
    <div role="status" className="absolute right-4 bottom-4 z-30 flex max-w-105 gap-2.5 rounded-md border border-border bg-popover px-3 py-2.5 text-xs text-popover-foreground shadow-md">
      <span className="font-bold text-success">✔</span>
      <div>
        Created <b>{name}</b> from {template.name}: {result.files.length === 1 ? "1 file" : `${result.files.length} files`}.
        <small className="mt-0.5 block text-2xs text-muted-foreground">
          Nothing was run{triggers === 0 ? "" : triggers === 1 ? "; the trigger is off" : "; the triggers are off"}. The recipe beside the canvas lists what to do next.
        </small>
      </div>
    </div>
  );
}
