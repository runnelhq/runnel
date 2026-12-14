import type { Dispatch, SetStateAction } from "react";

/** The two views of a file: the canvas (or form, overview, preview) and the text. */
export type View = "canvas" | "yaml";

/** A message at the bottom of the canvas (E6a, E16); with undo it offers to undo the last change. */
export interface Toast {
  text: string;
  detail?: string;
  status?: "ok" | "error";
  undo?: boolean;
  /** A file to open from the message, e.g. a new building block (E45). */
  open?: { label: string; path: string };
}

/** A loaded file: the text shown (possibly changed), the saved text and its ETag. */
export interface Doc {
  text: string;
  saved: string;
  etag: string;
  encoding: string;
}

/** Functions of a file view that the app calls, e.g. to save before closing a tab. */
export interface FileHandle {
  save: () => Promise<boolean>;
}

export type State = { status: "loading" } | { status: "loaded"; doc: Doc } | { status: "error"; code?: number; message: string };

/** How a change of the text enters the history: a new step, undone, redone or merged into the last step. */
export type History = "push" | "undo" | "redo" | "merge";

export type Setter<T> = Dispatch<SetStateAction<T>>;

export type Positions = Record<string, { x: number; y: number }>;

export const count = (n: number, noun: string) => `${n} ${noun}${n === 1 ? "" : "s"}`;

export const noFiles = new Set<string>();
