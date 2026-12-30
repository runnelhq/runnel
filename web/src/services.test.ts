import { expect, test } from "vitest";
import { otherAccount, proposedSetup, servicesChip, setupCommands, setupProblems, startText, type ProjectService, type ServiceSetup, type ServicesInfo, type SetupChoice } from "./services";

const info = (states: string[], triggers?: ServicesInfo["triggers"]): ServicesInfo => ({
  supported: true,
  triggers,
  services: states.map((state) => ({ name: "runnel", state }) as ProjectService),
});

test("names the state of the services in the status bar", () => {
  expect(servicesChip(null)).toBeNull();
  expect(servicesChip(info([]))).toBeNull();
  expect(servicesChip(info(["running"]))).toEqual({ symbol: "●", text: "Service running", ok: true });
  expect(servicesChip(info(["stopped"], "none"))).toEqual({ symbol: "■", text: "Service stopped", ok: false });
  expect(servicesChip(info(["starting"]))?.text).toBe("Service starting");
  expect(servicesChip(info(["running", "stopped"]))).toEqual({ symbol: "■", text: "1 of 2 services running", ok: false });
  expect(servicesChip(info(["running", "running"]))?.ok).toBe(true);
  expect(servicesChip(info(["running"], "twice"))).toEqual({ symbol: "⚠", text: "Triggers run twice", ok: false });
});

test("names the start type", () => {
  expect(["auto", "delayed", "manual", "disabled"].map(startText)).toEqual(["automatic", "automatic, delayed", "manual", "disabled"]);
});

const setup: ServiceSetup = { dir: "D:\\flows\\orders", name: "runnel", port: 7300, listenerPort: 7301, httpTriggers: true };
const command = (choice: Partial<SetupChoice> = {}, s: Partial<ServiceSetup> = {}) => {
  const from = { ...setup, ...s };
  return setupCommands({ ...proposedSetup(from), ...choice }, from).install.replace("runnel service install ", "");
};

test("builds the command that sets up a service, without the defaults", () => {
  expect(command()).toBe("D:\\flows\\orders");
  expect(command({ environment: "prod" }, { dir: "D:\\my flows" })).toBe('--environment prod "D:\\my flows"');
  expect(command({}, { dir: "D:\\my flows\\" })).toBe('"D:\\my flows\\\\"');
  expect(command({ account: otherAccount, user: "CORP\\svc orders", start: "manual", editor: true })).toBe('--account "CORP\\svc orders" --start manual --editor D:\\flows\\orders');
  expect(command({ account: "NetworkService", http: "network" })).toBe("--account NetworkService --triggers 0.0.0.0:7301 --triggers-tls auto D:\\flows\\orders");
  expect(command({ http: "off" })).toBe("--triggers= D:\\flows\\orders");
  // Next to other services, with free values.
  const next = { name: "orders", port: 7310, listenerPort: 7311, environment: "test" };
  expect(command({}, next)).toBe("--name orders --port 7310 --environment test --triggers 127.0.0.1:7311 D:\\flows\\orders");
  expect(setupCommands(proposedSetup({ ...setup, ...next }), setup).start).toBe("runnel service start --name orders");
  // Without HTTP triggers the listener does not matter.
  expect(command({ http: "network" }, { ...next, httpTriggers: false })).toBe("--name orders --port 7310 --environment test D:\\flows\\orders");
});

test("finds wrong choices for a service", () => {
  const problems = (choice: Partial<SetupChoice>) => Object.keys(setupProblems({ ...proposedSetup(setup), ...choice }, setup));
  expect(problems({})).toEqual([]);
  expect(problems({ name: "1 a", port: "70000" })).toEqual(["name", "port"]);
  expect(problems({ port: "7301" })).toEqual(["port"]);
  expect(problems({ port: "7301", http: "off" })).toEqual([]);
  expect(problems({ account: otherAccount })).toEqual(["user"]);
  expect(problems({ account: otherAccount, user: 'a" & del' })).toEqual(["user"]);
});
