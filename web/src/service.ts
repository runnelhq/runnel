// The page of the Windows service without the editor (mockup E37, state service).
// runnel.exe serves it on "/" to a browser and puts the data of the service into the
// element #runnel-service; the API under /api/v1 keeps answering 404 with editor_off.
import "./service.css";
import icon from "../../design/logo/runnel-icon.svg";
import wordmark from "../../design/logo/runnel-wordmark.svg";
import wordmarkInverse from "../../design/logo/runnel-wordmark-inverse.svg";

/** The data of the page (ServicePage and servicePageData in internal/server/servicepage.go). */
export interface ServiceData {
  name: string;
  dir: string;
  version: string;
  edit: string;
  uninstall: string;
  install: string;
}

const svg = "http://www.w3.org/2000/svg";

/** el creates an element with a class and children; strings become text, never HTML. */
function el(tag: string, cls: string, ...children: (Node | string)[]): HTMLElement {
  const e = document.createElement(tag);
  if (cls) e.className = cls;
  e.append(...children);
  return e;
}

function img(src: string, cls: string, alt: string, height: number): HTMLImageElement {
  const i = document.createElement("img");
  i.src = src;
  i.alt = alt;
  i.height = height;
  if (cls) i.className = cls;
  return i;
}

function copyIcon(): SVGSVGElement {
  const s = document.createElementNS(svg, "svg");
  s.setAttribute("viewBox", "0 0 24 24");
  s.setAttribute("aria-hidden", "true");
  const rect = document.createElementNS(svg, "rect");
  for (const [k, v] of Object.entries({ x: "8", y: "8", width: "12", height: "12", rx: "2" })) rect.setAttribute(k, v);
  const path = document.createElementNS(svg, "path");
  path.setAttribute("d", "M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2");
  s.append(rect, path);
  return s;
}

/** A command with a button that copies it. */
function command(text: string, testid: string): HTMLElement {
  const label = el("span", "", "Copy");
  const button = el("button", "btn", copyIcon(), label) as HTMLButtonElement;
  button.type = "button";
  button.addEventListener("click", () => {
    void navigator.clipboard?.writeText(text).then(() => {
      label.textContent = "Copied";
      setTimeout(() => (label.textContent = "Copy"), 1500);
    });
  });
  const row = el("div", "cmd", el("code", "", text), button);
  row.dataset.testid = testid;
  return row;
}

function link(href: string): HTMLAnchorElement {
  const a = document.createElement("a");
  a.href = href;
  a.textContent = href;
  return a;
}

/** renderService builds the page into root. */
export function renderService(root: HTMLElement, d: ServiceData) {
  const mono = (t: string) => el("span", "mono", t);
  const brand = el("div", "brand", img(icon, "", "", 22), img(wordmark, "on-light", "Runnel", 16), img(wordmarkInverse, "on-dark", "Runnel", 16));
  root.replaceChildren(
    el(
      "div",
      "svc",
      el(
        "main",
        "card",
        brand,
        el("h1", "", "The editor is off for this service"),
        el(
          "p",
          "",
          "The Windows service ",
          el("b", "", d.name),
          " runs the triggers of ",
          mono(d.dir),
          ". It has no editor, because the editor has no sign-in: anyone on this computer could change and start workflows with the rights of the service account.",
        ),
        el("h2", "", "Edit the project"),
        el("p", "", "Start the editor in your own account. It shows the triggers but leaves them to the service, which picks up saved changes without a restart."),
        command(d.edit, "edit-command"),
        el("h2", "", "Turn the editor on in the service"),
        el("p", "", "Only on a computer where nobody else signs in. Install the service again, in a console started as administrator:"),
        command(d.uninstall, "uninstall-command"),
        command(d.install, "install-command"),
        el(
          "p",
          "help",
          "The command keeps the options the service runs with, except ",
          mono("--account"),
          " and ",
          mono("--start"),
          ", which the service cannot read: add them if the service does not run as LocalService with a delayed start.",
        ),
        el(
          "div",
          "meta",
          el("span", "", "Service"),
          el("span", "", `${d.name} · Runnel ${d.version}`),
          el("span", "", "Health"),
          el("span", "", link("/api/v1/health"), " · ", link("/metrics")),
        ),
      ),
    ),
  );
}

/** The theme follows Windows (no choice on this page). */
function applyTheme() {
  const dark = window.matchMedia("(prefers-color-scheme: dark)");
  const set = () => (document.documentElement.dataset.theme = dark.matches ? "dark" : "light");
  set();
  dark.addEventListener("change", set);
}

const data = document.getElementById("runnel-service")?.textContent;
const root = document.getElementById("root");
if (data && root) {
  applyTheme();
  renderService(root, JSON.parse(data) as ServiceData);
}
