import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { type FileContent } from "../../files";
import { checkRetries, checkWithRetries, createDocument, docOf, historyLimit, isDirty, type DocumentView } from "./document";
import { APIError } from "../../request";

/** An answer the test gives when it wants to. */
function later<T>() {
  let resolve!: (v: T) => void;
  let reject!: (e: unknown) => void;
  const promise = new Promise<T>((a, b) => ([resolve, reject] = [a, b]));
  return { promise, resolve, reject };
}
/** Lets everything run that waits for no answer. */
const settled = async () => {
  for (let i = 0; i < 20; i++) await Promise.resolve();
};
const offline = () => new TypeError("Failed to fetch");
const file = (text: string, etag: string | null = '"1"') => ({ text, etag, encoding: "UTF-8" }) as FileContent;
const append = (s: string) => (text: string) => Promise.resolve(text + s);

/** A document with a server that has the file as text; the version goes up with each save. */
function open(text = "a") {
  const server = { text, version: 1 };
  const views: DocumentView[] = [];
  const io = {
    fetchFile: vi.fn((_path: string) => Promise.resolve(file(server.text, `"${server.version}"`))),
    saveFile: vi.fn((_path: string, next: string, etag: string, _encoding: string): Promise<string> => {
      if (etag !== "*" && etag !== `"${server.version}"`) return Promise.reject(new APIError("changed", 412));
      server.text = next;
      return Promise.resolve(`"${++server.version}"`);
    }),
    applyWaiting: vi.fn(),
  };
  const doc = createDocument("a.yaml", io, (v) => views.push(v));
  const now = () => ({ text: doc.docRef.current?.text, saved: doc.docRef.current?.saved, dirty: isDirty(doc.view()) });
  return { doc, io, server, views, now };
}
async function loaded(text = "a") {
  const o = open(text);
  o.doc.load();
  await settled();
  return o;
}

test("loads the text, or shows why it cannot", async () => {
  const { doc, io, views, now } = open("a");
  expect(doc.view().state.status).toBe("loading");
  doc.load();
  await settled();
  expect(now()).toEqual({ text: "a", saved: "a", dirty: false });
  expect(docOf(views.at(-1)!)?.etag).toBe('"1"');

  io.fetchFile.mockRejectedValueOnce(new APIError("no such file", 404));
  doc.load();
  await settled();
  expect(doc.view().state).toEqual({ status: "error", code: 404, message: "no such file" });
});

test("a cancelled load changes nothing", async () => {
  const { doc, io } = open();
  doc.load()();
  io.fetchFile.mockRejectedValueOnce(offline());
  doc.load()();
  await settled();
  expect(doc.view().state.status).toBe("loading");
});

test("a reload keeps what is not saved, also what is entered while it is on its way", async () => {
  for (const enter of [
    (d: ReturnType<typeof open>["doc"]) => d.setText("mine", "push"),
    (d: ReturnType<typeof open>["doc"]) => d.onPending(true), // typed, not handed over yet
  ]) {
    const { doc, io, now } = await loaded("a");
    const answer = later<FileContent>();
    io.fetchFile.mockReturnValueOnce(answer.promise);
    doc.load();
    enter(doc);
    const before = now();
    answer.resolve(file("theirs"));
    await settled();
    expect(now()).toEqual(before);
  }
});

test("a reload that fails keeps what was entered meanwhile", async () => {
  const { doc, io, now } = await loaded("a");
  const answer = later<FileContent>();
  io.fetchFile.mockReturnValueOnce(answer.promise);
  doc.load();
  doc.setText("mine", "push");
  answer.reject(offline());
  await settled();
  expect(now()).toEqual({ text: "mine", saved: "a", dirty: true });
});

test("a reload older than a save does not bring back the text before", async () => {
  const { doc, io, now } = await loaded("a");
  const answer = later<FileContent>();
  io.fetchFile.mockReturnValueOnce(answer.promise);
  doc.load();
  doc.setText("mine", "push");
  expect(await doc.save()).toBe(true);
  answer.resolve(file("a"));
  await settled();
  expect(now()).toEqual({ text: "mine", saved: "mine", dirty: false });
  expect(doc.docRef.current?.etag).toBe('"2"');
});

test("a reload during an edit does not mix the new version with the edited old text", async () => {
  const { doc, io, server } = await loaded("a");
  const slow = later<string>();
  const first = later<string>();
  void doc.runEdit(() => first.promise);
  const edit = doc.runEdit(() => slow.promise);
  server.text = "theirs";
  server.version = 9;
  doc.load();
  first.resolve("a"); // the second one starts
  await settled();
  slow.resolve("a!");
  await edit;
  expect(doc.docRef.current).toMatchObject({ text: "a!", etag: '"1"' });
  // The change made elsewhere is a conflict, not overwritten.
  expect(await doc.save()).toBe(false);
  expect(doc.view().conflict).toBe(true);
  expect(server.text).toBe("theirs");
  expect(io.saveFile).toHaveBeenCalledTimes(1);
});

test("a reload keeps a change the server did not get", async () => {
  const { doc, server, now } = await loaded("a");
  await doc.runEdit(() => Promise.reject(offline()), "name");
  expect(now()).toEqual({ text: "a", saved: "a", dirty: true });
  server.text = "theirs";
  doc.load();
  await settled();
  expect(now()).toEqual({ text: "a", saved: "a", dirty: true });
});

test("a forced reload discards everything", async () => {
  const { doc, server, now } = await loaded("a");
  await doc.runEdit(() => Promise.reject(offline()), "name");
  doc.setText("mine", "push");
  server.text = "theirs";
  doc.load(true);
  await settled();
  expect(now()).toEqual({ text: "theirs", saved: "theirs", dirty: false });
  expect(doc.view()).toMatchObject({ undo: [], redo: [] });
  expect(await doc.settle()).toBe(true); // nothing is done again
  expect(now().text).toBe("theirs");
});

test("edits run one after the other on the text of the one before", async () => {
  const { doc, now } = await loaded("a");
  const slow = later<void>();
  const first = doc.runEdit(async (t) => (await slow.promise, t + "1"));
  const second = vi.fn(append("2"));
  const done = doc.runEdit(second);
  await settled();
  expect(second).not.toHaveBeenCalled();
  slow.resolve();
  expect([await first, await done]).toEqual(["a1", "a12"]);
  expect(now().text).toBe("a12");
});

test("a change that did not reach the server is done before the next one", async () => {
  const { doc, now } = await loaded("a");
  const name = vi.fn(append("N")).mockRejectedValueOnce(offline());
  const label = vi.fn(append("L"));
  expect(await doc.runEdit(name, "name")).toBeNull();
  expect(doc.view().editError).toBe("Failed to fetch");
  // Still no connection: both stay, in their order.
  name.mockRejectedValueOnce(offline());
  await doc.runEdit(label, "label");
  expect(label).not.toHaveBeenCalled();
  expect(await doc.runEdit(append("!"))).toBe("aNL!");
  expect(doc.view()).toMatchObject({ hasFailed: false, editError: null });
  expect(now().text).toBe("aNL!");
});

test("a newer change of the same field replaces the one the server did not get", async () => {
  const { doc } = await loaded("a");
  const old = vi.fn(append("old")).mockRejectedValueOnce(offline());
  await doc.runEdit(old, "name");
  expect(await doc.runEdit(append("new"), "name")).toBe("anew");
  expect(old).toHaveBeenCalledTimes(1);

  await doc.runEdit(() => Promise.reject(offline()), "name");
  await doc.runEdit(() => Promise.reject(offline()), "name");
  expect(await doc.runEdit(append("X"), "name")).toBe("anewX");
});

test("the newer change also replaces it behind another one that still waits", async () => {
  const { doc } = await loaded("a");
  await doc.runEdit(vi.fn(append("1")).mockRejectedValueOnce(offline()).mockRejectedValueOnce(offline()).mockRejectedValueOnce(offline()), "first");
  await doc.runEdit(append("old"), "name");
  await doc.runEdit(append("new"), "name");
  expect(await doc.runEdit(append("!"))).toBe("a1new!");
});

test("an error of the server itself keeps the change like no connection", async () => {
  const { doc } = await loaded("a");
  await doc.runEdit(vi.fn(append("N")).mockRejectedValueOnce(new APIError("restarting", 503)), "name");
  expect(doc.view().hasFailed).toBe(true);
  expect(await doc.runEdit(append("!"))).toBe("aN!");
});

test("a change the server rejects is not kept", async () => {
  const { doc, now } = await loaded("a");
  const onError = vi.fn();
  const change = vi.fn(() => Promise.reject(new APIError("invalid name", 400)));
  expect(await doc.runEdit(change, "name", onError)).toBeNull();
  expect(onError).toHaveBeenCalledWith("invalid name");
  expect(doc.view().editError).toBeNull(); // the field shows it
  expect(await doc.save()).toBe(true);
  expect(change).toHaveBeenCalledTimes(1);
  expect(now().dirty).toBe(false);
});

test("a kept change that is rejected later gives its message, the rest goes on", async () => {
  const { doc } = await loaded("a");
  await doc.runEdit(vi.fn().mockRejectedValueOnce(offline()).mockRejectedValue(new APIError("invalid name", 400)), "name");
  expect(await doc.runEdit(append("!"))).toBe("a!");
  expect(doc.view()).toMatchObject({ editError: "invalid name", hasFailed: false });
});

test("saving takes in typed text, waiting fields and edits on their way", async () => {
  const { doc, io, server, now } = await loaded("a");
  doc.flushTyping.current = () => doc.setText("typed", "push");
  io.applyWaiting.mockImplementationOnce(() => void doc.runEdit(append(" field"), "name"));
  expect(await doc.save()).toBe(true);
  expect(server.text).toBe("typed field");
  expect(now().dirty).toBe(false);
});

test("nothing is saved without the changes the server did not get", async () => {
  const { doc, io, server } = await loaded("a");
  const change = vi.fn(append("N")).mockRejectedValueOnce(offline()).mockRejectedValueOnce(offline());
  await doc.runEdit(change, "name");
  expect(await doc.save()).toBe(false);
  expect(io.saveFile).not.toHaveBeenCalled();
  expect(await doc.save()).toBe(true);
  expect(server.text).toBe("aN");
});

test("an unchanged file is not saved", async () => {
  const { doc, io } = await loaded("a");
  expect(await doc.save()).toBe(true);
  expect(io.saveFile).not.toHaveBeenCalled();
});

test("two saves in a row: the second uses the ETag of the first", async () => {
  const { doc, io, server } = await loaded("a");
  const answer = later<string>();
  io.saveFile.mockReturnValueOnce(answer.promise);
  doc.setText("b", "push");
  const first = doc.save();
  await settled();
  doc.setText("c", "push");
  const second = doc.save();
  await settled();
  expect(io.saveFile).toHaveBeenCalledTimes(1);
  server.version = 2;
  answer.resolve('"2"');
  expect([await first, await second]).toEqual([true, true]);
  expect(io.saveFile.mock.calls.map((c) => [c[1], c[2]])).toEqual([["b", '"1"'], ["c", '"2"']]);
  expect(doc.view().conflict).toBe(false);
});

test("text entered while the file is saved stays unsaved", async () => {
  const { doc, io, now } = await loaded("a");
  const answer = later<string>();
  io.saveFile.mockReturnValueOnce(answer.promise);
  doc.setText("b", "push");
  const save = doc.save();
  await settled();
  doc.setText("bc", "push");
  answer.resolve('"2"');
  expect(await save).toBe(true);
  expect(now()).toEqual({ text: "bc", saved: "b", dirty: true });
});

test("a file changed elsewhere is a conflict; overwriting saves without the ETag", async () => {
  const { doc, io, server, now } = await loaded("a");
  server.version = 5;
  doc.setText("mine", "push");
  expect(await doc.save()).toBe(false);
  expect(doc.view()).toMatchObject({ conflict: true, editError: null });
  expect(now()).toEqual({ text: "mine", saved: "a", dirty: true });
  expect(await doc.save(true)).toBe(true);
  expect(io.saveFile.mock.lastCall?.[2]).toBe("*");
  expect(server.text).toBe("mine");
  expect(doc.view().conflict).toBe(false);
});

test("a save that fails otherwise says why", async () => {
  const { doc, io, now } = await loaded("a");
  io.saveFile.mockRejectedValueOnce(new APIError("disk full", 507));
  doc.setText("b", "push");
  expect(await doc.save()).toBe(false);
  expect(doc.view()).toMatchObject({ conflict: false, editError: "Could not save: disk full" });
  expect(now().dirty).toBe(true);
});

test("changes of one field in a row are one undo step", async () => {
  const { doc, now } = await loaded("a");
  for (const s of ["1", "2", "3"]) await doc.runEdit(append(s), "name");
  await doc.runEdit(append("L"), "label");
  await doc.runEdit(append("4"), "name");
  const texts = [now().text];
  while (doc.view().undo.length > 0) {
    doc.undo();
    texts.push(now().text);
  }
  expect(texts).toEqual(["a123L4", "a123L", "a123", "a"]);
  doc.redo();
  doc.redo();
  expect(now().text).toBe("a123L");
  // After an undo, the next change is a step of its own and ends redo.
  await doc.runEdit(append("5"), "name");
  expect(doc.view().redo).toEqual([]);
  doc.undo();
  expect(now().text).toBe("a123L");
});

test("a merged change also ends redo, the same text is no step", async () => {
  const { doc } = await loaded("a");
  doc.setText("b", "push");
  doc.setText("b", "push");
  expect(doc.view().undo).toEqual(["a"]);
  doc.undo();
  expect(doc.view().redo).toEqual(["b"]);
  doc.setText("c", "merge");
  expect(doc.view()).toMatchObject({ undo: [], redo: [] });
});

test("undo keeps a limited number of steps and does nothing without one", async () => {
  const { doc, now } = await loaded("0");
  doc.undo();
  doc.redo();
  expect(now().text).toBe("0");
  for (let i = 1; i <= historyLimit + 5; i++) doc.setText(String(i), "push");
  expect(doc.view().undo).toHaveLength(historyLimit);
  expect(doc.view().undo[0]).toBe("5");
});

test("before the file is loaded, nothing is changed or saved", async () => {
  const { doc, io } = open();
  const change = vi.fn(append("x"));
  doc.setText("x", "push");
  expect(await doc.runEdit(change)).toBeNull();
  expect(await doc.save()).toBe(false);
  expect(change).not.toHaveBeenCalled();
  expect(io.saveFile).not.toHaveBeenCalled();
});

test("the view is told only of real changes", async () => {
  const { doc, views } = await loaded("a");
  const before = views.length;
  doc.setEditError(null);
  doc.setConflict(false);
  doc.onPending(false);
  expect(views).toHaveLength(before);
  doc.setEditError((e) => e ?? "x");
  expect(views.at(-1)?.editError).toBe("x");
});

beforeEach(() => void vi.useFakeTimers());
afterEach(() => void vi.useRealTimers());

test("a check that fails is tried again with longer pauses, then given up", async () => {
  const check = vi.fn(() => Promise.reject(offline()));
  const onEnd = vi.fn();
  checkWithRetries(check, onEnd);
  const calls = [];
  for (const ms of [499, 1, 999, 1, 1999, 1]) {
    await vi.advanceTimersByTimeAsync(ms);
    calls.push(check.mock.calls.length);
  }
  expect(calls).toEqual([1, 2, 2, 3, 3, 4]);
  expect(calls.at(-1)).toBe(checkRetries + 1);
  expect(onEnd.mock.calls).toEqual([[undefined]]);
  await vi.advanceTimersByTimeAsync(60_000);
  expect(check).toHaveBeenCalledTimes(checkRetries + 1);
});

test("a check gives its answer, also after a failure; cancelled, it says nothing", async () => {
  const onEnd = vi.fn();
  checkWithRetries(vi.fn().mockRejectedValueOnce(offline()).mockResolvedValue("ok"), onEnd);
  await vi.advanceTimersByTimeAsync(500);
  expect(onEnd.mock.calls).toEqual([["ok"]]);

  const late = later<string>();
  const cancelLate = checkWithRetries(() => late.promise, onEnd);
  const failing = vi.fn(() => Promise.reject(offline()));
  const cancelRetry = checkWithRetries(failing, onEnd);
  await vi.advanceTimersByTimeAsync(0);
  cancelLate();
  cancelRetry();
  late.resolve("late");
  await vi.advanceTimersByTimeAsync(60_000);
  expect(onEnd).toHaveBeenCalledTimes(1);
  expect(failing).toHaveBeenCalledTimes(1);
});
