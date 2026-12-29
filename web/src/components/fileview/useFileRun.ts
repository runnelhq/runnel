import { useCallback, useEffect, useMemo, useRef, useState, type RefObject } from "react";
import type { ProjectInfo } from "../../api";
import { deriveLinks, fetchLinks, type LinkResults } from "../../links";
import { mappingRunDetail } from "../../mapping";
import { loadRunSettings, StartError, structureSignature, type MappingOf, type RunSettings, type RunView } from "../../run";
import { useRun } from "../../useRun";
import { fetchRun } from "../../runs";
import { fetchSteps } from "../../stepdata";
import type { TrySource } from "../../tryit";
import type { GraphKind, Validation, Workflow } from "../../workflow";
import type { BottomTab } from "../BottomPanel";
import type { Selection } from "../Canvas";
import type { StepsState } from "../DataPanel";
import type { RunChanges } from "../RunInfoBar";
import type { Doc, Setter } from "./types";

export type FileRun = ReturnType<typeof useFileRun>;

/**
 * Running a workflow or pipeline (mockup E8) and what the editor shows of the run: its status on the canvas,
 * a run of the run history (S26e2), the data of each step (E23), the results of the links (E23d) and the
 * source of "Try it" (E25b).
 */
export function useFileRun(opts: {
  path: string;
  epoch: number;
  active: boolean;
  graph: Workflow | undefined;
  graphKind: GraphKind | null;
  project: ProjectInfo | null;
  schemas: Validation["schemas"];
  usesState: boolean;
  selection: Selection;
  setSelection: Setter<Selection>;
  showRun?: { id: string; seq: number; mapping?: MappingOf } | null;
  onRun: (run: RunView | null) => void;
  docRef: RefObject<Doc | null>;
  settle: () => Promise<boolean>;
  setBottomTab: Setter<BottomTab | null>;
  setEditError: Setter<string | null>;
  endPreview: () => void;
}) {
  const { path, epoch, active, graph, graphKind, project, schemas, usesState, selection, setSelection, showRun, onRun, docRef, settle, setBottomTab, setEditError, endPreview } = opts;
  // Running (mockup E8): Run uses the remembered values; the dialog opens on the first run of a
  // workflow with parameters or several environments, or via the arrow. Unsaved changes are asked about.
  const { run, start: startRun, cancel, show: showHistoryRun, hide: hideRun } = useRun(path, active);
  const cancelRun = useCallback(
    () => cancel().catch((err: unknown) => setEditError(`Could not cancel the run: ${err instanceof Error ? err.message : String(err)}`)),
    [cancel, setEditError],
  );
  const [runDialog, setRunDialog] = useState(false);
  const [unsavedAsk, setUnsavedAsk] = useState<null | { dialog: boolean }>(null);
  const running = run?.status === "running";
  const wfNow = graph;
  // The status belongs to the actions and links it ran with; it is hidden once they change.
  // A run opened from the run history (S26e2) stays; the line above the canvas names the
  // actions that differ, and the record counts of links are left out then (their order may differ).
  const changes = useMemo<RunChanges | null>(() => {
    if (!run?.history || !wfNow) return null;
    const ids = new Set((wfNow.actions ?? []).map((a) => a.id));
    const notInRun = (wfNow.actions ?? []).filter((a) => !run.actions[a.id]).map((a) => a.id);
    const gone = Object.entries(run.actions)
      .filter(([id]) => !ids.has(id))
      .map(([id, a]) => ({ id, status: a.status, durationMs: a.durationMs }));
    return { notInRun, gone };
  }, [run, wfNow]);
  const shownRun = useMemo(
    () =>
      run && wfNow && run.history
        ? changes && (changes.notInRun.length > 0 || changes.gone.length > 0)
          ? { ...run, linkRows: {} }
          : run
        : run && wfNow && run.signature === structureSignature(wfNow)
          ? run
          : null,
    [run, wfNow, changes],
  );
  // "Open on canvas" in the list of runs: once the graph is there, the stored run is loaded.
  const shownRequest = useRef(0);
  const openHistoryRun = useCallback(
    async (id: string, mapping?: MappingOf) => {
      if (!graph) return;
      try {
        const d = await fetchRun(id);
        // The run of a mapping (mockup S56b, state inner): the run of its pipeline, taken from the transform.
        const shown = mapping ? mappingRunDetail(d, mapping.action) : d;
        if (!shown) throw new Error(`transform ${mapping!.action} has no run of a pipeline`);
        showHistoryRun(shown, graph, mapping);
        setBottomTab("log");
        setEditError(null);
      } catch (err) {
        setEditError(`Could not open the run: ${err instanceof Error ? err.message : String(err)}`);
      }
    },
    [graph, showHistoryRun, setBottomTab, setEditError],
  );
  useEffect(() => {
    const req = showRun;
    if (!req || !graph || shownRequest.current === req.seq) return;
    shownRequest.current = req.seq;
    void openHistoryRun(req.id, req.mapping);
  }, [showRun, graph, openHistoryRun]);
  useEffect(() => {
    if (active) onRun(run);
  }, [active, run, onRun]);

  // The data of each step (mockup E23): which steps have data once a run of a workflow has ended,
  // and the step shown in the tab "Data" – the one selected, else the last selected, else the first failed.
  const [stepsOfRun, setSteps] = useState<StepsState | null>(null);
  const [dataStep, setDataStep] = useState<string | null>(null);
  const runId = run?.id;
  const runEnded = !!run && run.status !== "running";
  useEffect(() => {
    if (graphKind !== "workflow" || !runId || !runEnded) return setSteps(null);
    let live = true;
    // The results of the links come with the data (E23d): no event of their own, fetched once the run has ended.
    Promise.all([fetchSteps(runId), fetchLinks(runId).catch(() => null)]).then(
      ([s, links]) => live && setSteps({ runId, steps: s, links }),
      () => live && setSteps({ runId, steps: null, links: null }),
    );
    return () => {
      live = false;
    };
  }, [graphKind, runId, runEnded, epoch]);
  useEffect(() => {
    if (selection.actions.length === 1) setDataStep(selection.actions[0]);
  }, [selection]);
  const stepData = useMemo(
    () => (shownRun && stepsOfRun?.runId === shownRun.id && stepsOfRun.steps ? new Map(stepsOfRun.steps.filter((s) => s.status !== "skipped").map((s) => [s.actionId, s] as const)) : undefined),
    [shownRun, stepsOfRun],
  );
  // The results of the links (mockup E23d): from the server for the last run started in the editor, else derived from the status of the steps.
  const linkResults = useMemo<LinkResults | null>(() => {
    if (!shownRun || !graph || graphKind !== "workflow") return null;
    const kept = !shownRun.history && stepsOfRun?.runId === shownRun.id ? stepsOfRun.links : null;
    if (kept) return { runId: shownRun.id, derived: false, links: new Map(kept.map((l) => [l.index, l])) };
    return { runId: shownRun.id, derived: true, links: deriveLinks(graph, shownRun) };
  }, [shownRun, graph, graphKind, stepsOfRun]);
  const [cardRequest, setCardRequest] = useState<{ index: number; seq: number } | null>(null);
  const showLink = useCallback((index: number) => setCardRequest((r) => ({ index, seq: (r?.seq ?? 0) + 1 })), []);
  const dataAction =
    dataStep && graph?.actions?.some((a) => a.id === dataStep)
      ? dataStep
      : (Object.entries(shownRun?.actions ?? {}).find(([, a]) => a.status === "failed")?.[0] ?? stepsOfRun?.steps?.[0]?.actionId ?? null);
  const showData = useCallback(
    (id: string) => {
      setSelection({ actions: [id], links: [] });
      setDataStep(id);
      setBottomTab("data");
    },
    [setSelection, setBottomTab],
  );

  // From the click on Run until the run is shown: a second click or F5 meanwhile must not start another run.
  const starting = useRef(false);
  useEffect(() => {
    starting.current = false;
  }, [run]);
  const doRun = useCallback(
    async (settings: RunSettings) => {
      const wf = graph;
      if (!wf || starting.current) return;
      starting.current = true;
      try {
        await startRun(usesState ? settings : { ...settings, state: undefined }, wf);
        // A run ends the data preview: the canvas shows the counts of the run, not those
        // of the preview with its limit of 100 or 1000 records per input.
        endPreview();
        setBottomTab("log"); // the log opens when a run starts and follows it (mockup E8)
        setEditError(null);
      } catch (err) {
        starting.current = false;
        const msg = err instanceof Error ? err.message : String(err);
        setEditError(`Could not start the run: ${msg}`);
        if (err instanceof StartError && err.problems.length > 0) setBottomTab("problems");
      }
    },
    [graph, startRun, usesState, endPreview, setBottomTab, setEditError],
  );
  const proceedRun = useCallback(
    (dialog: boolean) => {
      const remembered = loadRunSettings(path);
      const params = graph?.parameters ?? [];
      const envs = project?.environments ?? [];
      if (dialog || (!remembered && (params.length > 0 || envs.length > 1))) setRunDialog(true);
      else void doRun(remembered ?? { environment: "", params: {} });
    },
    [path, graph, project, doRun],
  );
  const requestRun = useCallback(
    async (dialog: boolean) => {
      // Nothing to start before the server has checked the file, or while it has errors (mockup E39).
      if (running || !graph) return;
      const settled = await settle();
      if (!settled || (docRef.current && docRef.current.text !== docRef.current.saved)) setUnsavedAsk({ dialog });
      else proceedRun(dialog);
    },
    [running, graph, proceedRun, settle, docRef],
  );

  // "Try it" in the expression editor (E25b): the last run started in the editor with its data, own data with the environment of the run settings.
  const trySource = useMemo<TrySource | null>(
    () =>
      graph && graphKind
        ? {
            path,
            kind: graphKind,
            workflow: graph,
            schemas,
            run: run && !run.history ? run : null,
            steps: run && stepsOfRun?.runId === run.id ? stepsOfRun.steps : null,
            environment: loadRunSettings(path)?.environment ?? "",
            onRun: () => void requestRun(false),
          }
        : null,
    [graph, graphKind, path, schemas, run, stepsOfRun, requestRun],
  );

  return {
    /** What F5 does with the state of the project (mockup S104c1). */
    runState: (usesState && loadRunSettings(path)?.state) || "read",
    run,
    running,
    cancelRun,
    hideRun,
    changes,
    shownRun,
    openHistoryRun,
    stepsOfRun,
    stepData,
    linkResults,
    cardRequest,
    showLink,
    dataAction,
    showData,
    doRun,
    proceedRun,
    requestRun,
    runDialog,
    setRunDialog,
    unsavedAsk,
    setUnsavedAsk,
    trySource,
  };
}
