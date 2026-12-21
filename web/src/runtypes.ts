/** Types of a run shared by the live run (run.ts) and the run history (runs.ts). */

/** Status of an action in a run (GET /runs/{id}, docs/dev/API.md). */
export type ActionStatus = "pending" | "waiting" | "running" | "succeeded" | "failed" | "skipped" | "cancelled";
export type RunStatus = "running" | "succeeded" | "failed" | "cancelled";

/** Records of a transform in a pipeline run (pipeline.Counts). */
export interface Counts {
  read: number;
  written: number;
  errors?: number;
  /** Records received over the info link (lookup data, S23b). */
  info?: number;
}

/** A transform of the pipeline of a mapping that has finished (transform.MappedTransform). */
export interface MappedTransform {
  id: string;
  type: string;
  status: ActionStatus;
  durationMs: number;
  error?: string;
  counts: Counts;
}

/** The run of the pipeline of a mapping (core.run-pipeline; S56c2, transform.MappingRun). */
export interface MappingRun {
  pipeline: string;
  runId: string;
  status: RunStatus;
  durationMs: number;
  /** In the order of the pipeline. */
  transforms: MappedTransform[];
  linkRows?: number[];
}

/** A line of the run log (mockup E8), worded like "runnel run -v". */
export interface LogLine {
  time: string;
  level: "debug" | "info" | "warn" | "error";
  actionId?: string;
  message: string;
}
