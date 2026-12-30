import { useEffect } from "react";
import { useLoad } from "./load";
import { request } from "./request";

/** A Windows service that runs the open project (S161). */
export interface ProjectService {
  name: string;
  /** stopped, starting, running, stopping or paused. */
  state: string;
  /** auto, delayed, manual or disabled. */
  start: string;
  account: string;
  environment?: string;
  port: number;
  log: string;
  /** For a console opened as administrator. */
  startCommand: string;
  stopCommand: string;
}

export interface ServicesInfo {
  /** The computer of the server has Windows services. */
  supported: boolean;
  services: ProjectService[];
  /** The commands that set up a service; only without one. */
  install?: string;
  start?: string;
  /** none: the services are stopped and the triggers off here; twice: both run the triggers. */
  triggers?: "none" | "twice";
}

/** How often the state is read again while the window is visible: a service starts and stops outside the editor. */
const refreshEvery = 10_000;

/** The Windows services of the project; null while loading, on an error and on other systems. */
export function useServices(): ServicesInfo | null {
  const { data, reload } = useLoad("", () => request<ServicesInfo>("/services"), { on: ["server", "saved"], focus: true });
  const supported = data?.supported ?? false;
  useEffect(() => {
    if (!supported) return;
    const t = setInterval(() => document.visibilityState === "visible" && reload(), refreshEvery);
    return () => clearInterval(t);
  }, [supported, reload]);
  return supported ? data : null;
}

const starts: Record<string, string> = { auto: "automatic", delayed: "automatic, delayed" };

/** The start type as Windows calls it. */
export const startText = (start: string) => starts[start] ?? start;

/** The chip of the status bar: symbol, text and whether all is well; null without a service. */
export function servicesChip(info: ServicesInfo | null): { symbol: string; text: string; ok: boolean } | null {
  if (!info || info.services.length === 0) return null;
  if (info.triggers === "twice") return { symbol: "⚠", text: "Triggers run twice", ok: false };
  const running = info.services.filter((s) => s.state === "running").length;
  const ok = running === info.services.length;
  const symbol = ok ? "●" : "■";
  if (info.services.length === 1) return { symbol, text: `Service ${info.services[0]!.state}`, ok };
  return { symbol, text: `${running} of ${info.services.length} services running`, ok };
}
