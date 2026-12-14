import type { CallRef } from "./stepdata";

/**
 * A call of a composite action in the last run started in the editor, opened in the file of the
 * block (mockup E44a, state inner): the canvas of the block shows the status and data of its steps.
 */
export interface CallView {
  /** The file of the block (<name>.action.yaml). */
  path: string;
  runId: string;
  /** The workflow that ran, for the bar above the canvas. */
  workflow: string;
  environment: string;
  started: number;
  /** The calls from the workflow down to this one; the last is the call shown. */
  chain: CallRef[];
}

/** The tab "Data" is deep in the file of the workflow, so it asks the editor by an event of the window. */
export const openCallEvent = "runnel:open-call";

export function openCall(view: CallView) {
  window.dispatchEvent(new CustomEvent(openCallEvent, { detail: view }));
}
