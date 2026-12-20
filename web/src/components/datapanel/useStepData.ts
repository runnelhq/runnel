import { useEffect, useEffectEvent, useState } from "react";
import type { RunView } from "../../run";
import { callParam, fetchStep, type CallRef, type StepData } from "../../stepdata";
import type { StepsState } from "../DataPanel";

/**
 * The data of the step shown in the tab "Data": its summary, the execution and entry chosen (kept per run, call
 * and step) and their data; a failed entry of forEach is chosen at once.
 */
export function useStepData(run: RunView | null, steps: StepsState | null, actionId: string | null, chain?: CallRef[]) {
  const summary = steps?.steps?.find((s) => s.actionId === actionId);
  const [pos, setPos] = useState<{ key: string; run?: number; entry?: number }>({ key: "" });
  const posKey = `${run?.id}|${callParam(chain ?? [])}|${actionId}`;
  const at = pos.key === posKey ? pos : { key: posKey };
  const choose = (p: { run?: number; entry?: number }) => setPos({ ...at, ...p, key: posKey });
  // entry 0: "All entries" chosen; undefined: not chosen yet.
  const entryNo = at.entry || undefined;
  const base = useStep(summary && run ? run.id : null, actionId, at.run, undefined, chain);
  const entry = useStep(summary && run && entryNo ? run.id : null, actionId, at.run, entryNo, chain);
  // A failed entry of forEach is shown at once (mockup E23, state failed).
  const failedEntry = base?.entries?.find((e) => e.status === "failed")?.index;
  const showFailed = useEffectEvent(() => failedEntry && at.entry === undefined && base?.actionId === actionId && base.runId === run?.id && setPos({ ...at, entry: failedEntry }));
  useEffect(() => void showFailed(), [failedEntry, base, actionId]);
  return { summary, choose, entryNo, base, entry, failedEntry };
}

/** Loads the data of an execution or entry of a step; the last one stays while the next loads. */
function useStep(runId: string | null, action: string | null, run?: number, entry?: number, chain?: CallRef[]): StepData | null {
  const [data, setData] = useState<StepData | null>(null);
  // The chain as text: a new array with the same calls loads nothing again.
  const call = callParam(chain ?? []);
  const calls = useEffectEvent(() => chain);
  useEffect(() => {
    if (!runId || !action) return setData(null);
    let live = true;
    fetchStep(runId, action, run, entry, calls()).then(
      (d) => live && setData(d),
      () => live && setData(null),
    );
    return () => {
      live = false;
    };
  }, [runId, action, run, entry, call]);
  return data;
}
