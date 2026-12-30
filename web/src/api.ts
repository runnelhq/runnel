import { useEffect, useState } from "react";
import { reload, shared } from "./load";
import { apiBase, request } from "./request";

export interface ProjectInfo {
  name: string;
  dir: string;
  /** Names of the environments, sorted. */
  environments?: string[];
  defaultEnvironment?: string;
  /** How long ended runs are kept (S26c), with the defaults. */
  history?: { keepDays: number; maxRuns: number };
  /** The error workflow of the project (settings.onError, ADR 0027), if set. */
  onError?: string;
  /** settings.defaultJoin of project.yaml (E26), if set: the join of actions without one. */
  defaultJoin?: string;
}

export interface VersionInfo {
  version: string;
  /** Operating system of the server (GOOS), e.g. windows. */
  os?: string;
}

export const fetchProject = () => request<ProjectInfo>("/projects/current");

/** Whether the server's folder has a project; without one, what a new project would get (R10). */
export interface ProjectStatus {
  exists: boolean;
  dir: string;
  name?: string;
  defaultName?: string;
  /** The folder has no files yet (apart from .git). */
  empty: boolean;
}

export const fetchProjectStatus = () => request<ProjectStatus>("/project");

/**
 * Creates the project in the server's folder, like "runnel init" (R10); the folder is the
 * server's, never one of the browser. force adds the files to a folder that is not empty
 * (existing files are kept). Returns the paths created.
 */
export const createProject = async (name: string, force: boolean): Promise<string[]> =>
  (await request<{ created?: string[] }>("/project", { json: { name, force } })).created ?? [];

export const fetchVersion = shared(() => request<VersionInfo>("/version"), "server");

export type Connection = "connecting" | "connected" | "disconnected";

/**
 * useConnection follows the server's event stream (server-sent events, ADR 0016).
 * The browser reconnects by itself; the state shows whether the server is reachable.
 * Every (re)connect reloads the source "server"; runs that start or end the source "runs", at most every half second.
 */
export function useConnection(): Connection {
  const [state, setState] = useState<Connection>("connecting");
  useEffect(() => {
    const es = new EventSource(apiBase + "/events");
    es.onopen = () => {
      setState("connected");
      reload("server");
    };
    es.onerror = () => setState("disconnected");
    let timer: ReturnType<typeof setTimeout> | undefined;
    const tick = () => {
      timer ??= setTimeout(() => {
        timer = undefined;
        reload("runs");
      }, 500);
    };
    for (const kind of ["run.started", "run.finished", "reset"]) es.addEventListener(kind, tick);
    return () => {
      es.close();
      clearTimeout(timer);
    };
  }, []);
  return state;
}
