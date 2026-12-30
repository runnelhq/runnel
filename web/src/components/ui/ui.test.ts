import { createElement, type ReactElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it, vi } from "vitest";
import { Button, IconButton } from "./Button";
import { Checkbox, FieldLabel, Switch, TextField } from "./fields";
import { matching, moveTo, typedTo, type Option } from "./options";
import { anchorOf, placeAt } from "./place";
import { Select } from "./Select";
import { Views } from "./Views";

const html = (e: ReactElement) => renderToStaticMarkup(e);
const list = (...labels: string[]): Option[] => labels.map((label) => ({ value: label.toLowerCase(), label }));

describe("options", () => {
  it("finds every word of the search in label, hint or group", () => {
    const o: Option[] = [
      { value: "a", label: "shop", hint: "connections/ · sqlite", group: "Connections" },
      { value: "b", label: "shop-api", hint: "connections/ · http" },
    ];
    expect(matching(o, "")).toEqual(o);
    expect(matching(o, "SHOP http").map((x) => x.value)).toEqual(["b"]);
    expect(matching(o, "connections sqlite").map((x) => x.value)).toEqual(["a"]);
    expect(matching(o, "nothing")).toEqual([]);
  });

  it("moves with the arrows, stops at the ends and leaves out disabled entries", () => {
    const o = list("A", "B", "C");
    o[1].disabled = true;
    expect(moveTo("ArrowDown", o, 0)).toBe(2);
    expect(moveTo("ArrowDown", o, 2)).toBe(2);
    expect(moveTo("ArrowUp", o, 2)).toBe(0);
    expect(moveTo("ArrowUp", o, 0)).toBe(0);
    expect(moveTo("ArrowUp", o, -1)).toBe(2);
    expect(moveTo("Home", o, 2)).toBe(0);
    expect(moveTo("End", o, 0)).toBe(2);
    expect(moveTo("x", o, 0)).toBeNull();
    expect(moveTo("ArrowDown", [], -1)).toBe(-1);
  });

  it("goes to the entry that starts with the typed text", () => {
    const o = list("Fixed", "Exponential", "First", "Exact");
    expect(typedTo(o, "f", -1)).toBe(0);
    expect(typedTo(o, "f", 0)).toBe(2); // the next one
    expect(typedTo(o, "ff", 2)).toBe(0); // the same letter again, round the end
    expect(typedTo(o, "exa", 1)).toBe(3);
    expect(typedTo(o, "ex", 1)).toBe(1); // still the entry it is on
    expect(typedTo(o, "z", 1)).toBe(-1);
    expect(typedTo([], "a", -1)).toBe(-1);
  });
});

describe("placeAt", () => {
  const view = { width: 800, height: 600 };
  const field = { left: 100, top: 100, width: 200, height: 30 };
  it("is below the field, above it at the end of the window", () => {
    expect(placeAt(field, { width: 200, height: 300 }, view, 4, "start")).toEqual({ left: 100, top: 134, up: false, maxHeight: 458 });
    expect(placeAt({ ...field, top: 500 }, { width: 200, height: 300 }, view, 4, "start")).toEqual({ left: 100, top: 196, up: true, maxHeight: 488 });
  });
  it("takes the side with more room if it fits on neither", () => {
    expect(placeAt({ ...field, top: 200 }, { width: 200, height: 900 }, view, 4, "start").top).toBe(234);
    expect(placeAt({ ...field, top: 400 }, { width: 200, height: 900 }, view, 4, "start")).toEqual({ left: 100, top: 8, up: true, maxHeight: 388 });
  });
  it("stays in the window", () => {
    expect(placeAt({ ...field, left: 700 }, { width: 200, height: 20 }, view, 6, "center").left).toBe(592);
    expect(placeAt({ ...field, left: 0, width: 20 }, { width: 200, height: 20 }, view, 6, "center").left).toBe(8);
  });
});

describe("anchorOf", () => {
  const line = { left: 280, top: 48, width: 6, height: 700 };
  it("takes the place of the pointer on a tall element, inside it", () => {
    expect(anchorOf(line, 300)).toEqual({ left: 280, top: 300, width: 6, height: 12 });
    expect(anchorOf(line, 10).top).toBe(48);
  });
  it("leaves other elements as they are", () => {
    const button = { left: 10, top: 10, width: 30, height: 30 };
    expect(anchorOf(button, 300)).toBe(button);
  });
});

describe("the states of the controls", () => {
  it("a blocked button keeps the focus and does nothing, a disabled one is disabled", () => {
    const onClick = vi.fn();
    const blocked = html(createElement(Button, { blocked: true, tooltip: "Why", onClick }, "Run"));
    expect(blocked).toContain('aria-disabled="true"');
    expect(blocked).toContain('data-tip="Why"');
    expect(blocked).not.toContain('disabled=""');
    // The element itself has no handler.
    expect((Button({ blocked: true, onClick, children: "Run" }) as ReactElement<{ onClick?: unknown }>).props.onClick).toBeUndefined();
    expect((Button({ busy: true, onClick, children: "Run" }) as ReactElement<{ onClick?: unknown }>).props.onClick).toBeUndefined();
    expect((Button({ onClick, children: "Run" }) as ReactElement<{ onClick?: unknown }>).props.onClick).toBe(onClick);
    expect(html(createElement(Button, { disabled: true }, "Save"))).toContain('disabled=""');
  });

  it("a symbol has a name and a tooltip", () => {
    const b = html(createElement(IconButton, { label: "Undo", keys: "Ctrl+Z", pressed: true }, "x"));
    for (const part of ['aria-label="Undo"', 'data-tip="Undo"', 'data-tip-keys="Ctrl+Z"', 'aria-pressed="true"', 'type="button"']) expect(b).toContain(part);
  });

  it("fields, checkbox, switch and views say what they are", () => {
    expect(html(createElement(TextField, { invalid: true, defaultValue: "" }))).toContain('aria-invalid="true"');
    expect(html(createElement(TextField, { defaultValue: "" }))).not.toContain("aria-invalid");
    expect(html(createElement(Checkbox, { checked: true, readOnly: true }))).toContain('type="checkbox"');
    expect(html(createElement(Switch, { label: "Enabled", checked: true, onChange: () => undefined }))).toMatch(/role="switch" aria-checked="true" aria-label="Enabled"/);
    const views = { label: "V", value: "a", options: [{ value: "a", label: "A" }, { value: "b", label: "B" }], onChange: () => undefined };
    expect(html(createElement(Views, views))).toMatch(/role="group".*aria-pressed="true".*aria-pressed="false"/);
    expect(html(createElement(Views, { ...views, radio: true }))).toMatch(/role="radiogroup".*role="radio" aria-checked="true"/);
    expect(html(FieldLabel({ htmlFor: "x", required: true, fieldKey: "with.path", children: "Path" }))).toMatch(/for="x".*Path.*\*.*with\.path/);
  });

  it("a closed select shows its value, also one that is no entry", () => {
    const select = (value: string) => html(createElement(Select, { label: "Backoff", value, placeholder: "Choose…", options: list("Fixed", "Linear"), onChange: () => undefined }));
    expect(select("fixed")).toMatch(/role="combobox".*aria-expanded="false".*Fixed/);
    expect(select("gone")).toContain(">gone<");
    expect(select("")).toContain(">Choose…<");
  });
});
