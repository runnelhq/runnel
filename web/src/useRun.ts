import { useEffect, useMemo, useState } from "react";
import { createRun, type RunIO, type RunView } from "./run";
import { fetchRun } from "./runs";

const io: RunIO = {
  openEvents: (url) => new EventSource(url),
  fetchRun,
  post: (url, body) =>
    fetch(url, { method: "POST", ...(body !== undefined && { headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) }) }),
};

/**
 * The run a file view shows; what happens to it is in run.ts (createRun). Only the active tab keeps
 * its stream open: further tabs with a run would block every other request.
 */
export function useRun(path: string, active: boolean) {
  const [run, setRun] = useState<RunView | null>(null);
  const runs = useMemo(() => createRun(path, io, setRun), [path]);
  useEffect(() => {
    runs.setActive(active);
    return runs.close;
  }, [runs, active]);
  const { start, cancel, show, hide } = runs;
  return { run, start, cancel, show, hide };
}
