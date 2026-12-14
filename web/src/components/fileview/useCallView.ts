import { useCallback, useEffect, useMemo, useState } from "react";
import type { CallView } from "../../calls";
import { deriveLinks, type LinkResults } from "../../links";
import type { RunView } from "../../run";
import type { ActionStatus, RunStatus } from "../../runtypes";
import { fetchSteps, type CallRef, type StepSummary } from "../../stepdata";
import type { Workflow } from "../../workflow";
import type { BottomTab } from "../BottomPanel";
import type { Selection } from "../Canvas";
import type { StepsState } from "../DataPanel";
import type { Setter } from "./types";

/** A call the picker offers: an execution of the step and, with forEach, an entry. */
export interface CallChoice {
  run: number;
  entry: number;
}

/**
 * The inner steps of a composite action in a run (mockup E44a, state inner): the call shown in the
 * file of the block, the calls to choose from, and the status and data of its steps for canvas and
 * the tab "Data".
 */
export function useCallView(opts: {
  request: (CallView & { seq: number }) | null | undefined;
  graph: Workflow | undefined;
  epoch: number;
  selection: Selection;
  setSelection: Setter<Selection>;
  setBottomTab: Setter<BottomTab | null>;
}) {
  const { request, graph, epoch, selection, setSelection, setBottomTab } = opts;
  const [view, setView] = useState<CallView | null>(null);
  const seq = request?.seq;
  useEffect(() => {
    if (!request) return;
    const { seq: _, ...v } = request;
    setView(v);
    setBottomTab("data");
  }, [seq]); // eslint-disable-line react-hooks/exhaustive-deps -- a new request has a new seq
  const key = view ? `${view.runId}|${JSON.stringify(view.chain)}` : "";
  const last = view?.chain.at(-1);

  // The step of the call one level up: its executions and entries for the picker, its status for the bar.
  const [outer, setOuter] = useState<{ key: string; step: StepSummary | null } | null>(null);
  const parentKey = view ? `${view.runId}|${JSON.stringify(view.chain.slice(0, -1))}|${last?.action}` : "";
  useEffect(() => {
    if (!view || !last) return setOuter(null);
    let live = true;
    fetchSteps(view.runId, view.chain.slice(0, -1)).then(
      (s) => live && setOuter({ key: parentKey, step: s?.find((x) => x.actionId === last.action) ?? null }),
      () => live && setOuter({ key: parentKey, step: null }),
    );
    return () => {
      live = false;
    };
  }, [parentKey, epoch]); // eslint-disable-line react-hooks/exhaustive-deps -- view and last are in parentKey

  // The steps inside the call.
  const [steps, setSteps] = useState<(StepsState & { key: string }) | null>(null);
  useEffect(() => {
    if (!view) return setSteps(null);
    let live = true;
    fetchSteps(view.runId, view.chain).then(
      (s) => live && setSteps({ key, runId: view.runId, steps: s, links: null }),
      () => live && setSteps({ key, runId: view.runId, steps: null, links: null }),
    );
    return () => {
      live = false;
    };
  }, [key, epoch]); // eslint-disable-line react-hooks/exhaustive-deps -- view is in key
  const current = steps?.key === key ? steps : null;

  const outerStep = outer?.key === parentKey ? outer.step : null;
  const choices = useMemo<CallChoice[]>(() => {
    if (!outerStep) return last ? [{ run: last.run, entry: last.entry }] : [];
    const out: CallChoice[] = [];
    for (let run = 1; run <= outerStep.runs; run++) {
      if (!outerStep.entries) out.push({ run, entry: 0 });
      for (let entry = 1; entry <= (outerStep.entries ?? 0); entry++) out.push({ run, entry });
    }
    return out;
  }, [outerStep, last]);

  // The run as the canvas and the tab "Data" show it: the status of each inner step.
  const run = useMemo<RunView | null>(() => {
    if (!view) return null;
    const actions = Object.fromEntries((current?.steps ?? []).map((s) => [s.actionId, { status: s.status as ActionStatus }]));
    return {
      id: view.runId,
      kind: "workflow",
      workflow: view.workflow,
      environment: view.environment,
      status: (["failed", "cancelled"].includes(outerStep?.status ?? "") ? outerStep!.status : "succeeded") as RunStatus,
      started: view.started,
      actions,
      linkRows: {},
      log: [],
      signature: "",
    };
  }, [view, current, outerStep]);
  const stepData = useMemo(
    () => (current?.steps ? new Map(current.steps.filter((s) => s.status !== "skipped").map((s) => [s.actionId, s] as const)) : undefined),
    [current],
  );
  const linkResults = useMemo<LinkResults | null>(
    () => (run && graph ? { runId: run.id, derived: true, links: deriveLinks(graph, run) } : null),
    [run, graph],
  );

  const [dataStep, setDataStep] = useState<string | null>(null);
  useEffect(() => {
    if (selection.actions.length === 1) setDataStep(selection.actions[0]);
  }, [selection]);
  const dataAction =
    dataStep && graph?.actions?.some((a) => a.id === dataStep)
      ? dataStep
      : (current?.steps?.find((s) => s.status === "failed")?.actionId ?? current?.steps?.[0]?.actionId ?? null);
  const showData = useCallback(
    (id: string) => {
      setSelection({ actions: [id], links: [] });
      setDataStep(id);
      setBottomTab("data");
    },
    [setSelection, setBottomTab],
  );

  const choose = useCallback((c: CallChoice) => setView((v) => v && { ...v, chain: [...v.chain.slice(0, -1), { ...v.chain[v.chain.length - 1], ...c }] }), []);
  const close = useCallback(() => setView(null), []);
  const chain: CallRef[] = view?.chain ?? [];

  return { view, chain, choices, choose, close, run, steps: current, stepData, linkResults, dataAction, showData, outerStatus: outerStep?.status };
}

export type CallViewState = ReturnType<typeof useCallView>;
