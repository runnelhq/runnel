import { expect, test } from "vitest";
import { servicesChip, startText, type ProjectService, type ServicesInfo } from "./services";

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
