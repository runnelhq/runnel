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

/** Proposed values for a new service (S164): name and ports are free on the computer. */
export interface ServiceSetup {
  dir: string;
  name: string;
  port: number;
  listenerPort: number;
  /** That of the server, if it was started with one. */
  environment?: string;
  /** The project has HTTP triggers. */
  httpTriggers?: boolean;
}

export interface ServicesInfo {
  /** The computer of the server has Windows services. */
  supported: boolean;
  services: ProjectService[];
  /** What the commands that set up a service start from; only without one. */
  setup?: ServiceSetup;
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

/** The choices in the form that build the command to set up a service; nothing of it is saved. */
export interface SetupChoice {
  environment: string;
  /** "" for LocalService, the default; otherAccount: user names it. */
  account: string;
  user: string;
  /** "" for delayed, the default. */
  start: string;
  /** Who reaches the HTTP triggers. */
  http: "local" | "network" | "off";
  name: string;
  port: string;
  editor: boolean;
}

export const otherAccount = "other";

export const proposedSetup = (s: ServiceSetup): SetupChoice => ({
  environment: s.environment ?? "",
  account: "",
  user: "",
  start: "",
  http: "local",
  name: s.name,
  port: String(s.port),
  editor: false,
});

/** What is wrong with the choices, by field; the rules of runnel service install (winsvc.CheckName, --port). */
export function setupProblems(c: SetupChoice, s: ServiceSetup): { name?: string; port?: string; user?: string } {
  const port = Number(c.port);
  return {
    ...(!/^[A-Za-z][A-Za-z0-9_-]{0,63}$/.test(c.name) && { name: "A letter, then letters, digits, - or _; at most 64 characters" }),
    ...(!/^\d+$/.test(c.port) || port < 1 || port > 65535
      ? { port: "Enter a number from 1 to 65535" }
      : s.httpTriggers && c.http !== "off" && port === s.listenerPort && { port: `${port} is the port of the HTTP triggers` }),
    ...(c.account === otherAccount && !validUser(c.user) && { user: "Enter the account, e.g. CORP\\svc-orders" }),
  };
}

/** A quote or a line break would end the argument in the console. */
const validUser = (user: string) => user !== "" && !/["\r\n]/.test(user);

const defaults = { name: "runnel", port: "7300", listenerPort: 7301 };

const quoted = (arg: string) => (/\s/.test(arg) ? `"${arg}"` : arg);
/** An argument that ends with \ (a drive such as "D:\") would otherwise escape its closing quote. */
const folder = (dir: string) => quoted(/\s/.test(dir) && dir.endsWith("\\") ? dir + "\\" : dir);

/** The commands for the choices; options at their default are left out. */
export function setupCommands(c: SetupChoice, s: ServiceSetup): { install: string; start: string } {
  const args = ["runnel", "service", "install"];
  const option = (flag: string, value: string) => value && args.push(flag, quoted(value));
  if (c.name !== defaults.name) option("--name", c.name);
  if (c.port !== defaults.port) option("--port", c.port);
  option("--environment", c.environment);
  option("--account", c.account === otherAccount ? c.user : c.account);
  option("--start", c.start);
  if (s.httpTriggers) {
    // "--triggers=" for none: PowerShell drops an empty argument ("").
    if (c.http === "off") args.push("--triggers=");
    else if (c.http === "network") args.push("--triggers", `0.0.0.0:${s.listenerPort}`, "--triggers-tls", "auto");
    else if (s.listenerPort !== defaults.listenerPort) args.push("--triggers", `127.0.0.1:${s.listenerPort}`);
  }
  if (c.editor) args.push("--editor");
  args.push(folder(s.dir));
  return { install: args.join(" "), start: "runnel service start" + (c.name === defaults.name ? "" : ` --name ${c.name}`) };
}
