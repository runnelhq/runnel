import { lazy, Suspense, type ComponentProps } from "react";

/*
 * Parts of the editor that are loaded on demand, so that the first page stays small: the
 * canvas (React Flow, dagre), the code editors (CodeMirror) and the Markdown view
 * (markdown-it) and the form of project.yaml. Each stand-in while loading is the empty container of the part, so that
 * nothing new appears and the layout does not move. See docs/dev/EDITOR.md.
 */

const loadCanvas = () => import("./Canvas");
const loadYamlEditor = () => import("./YamlEditor");
const loadMarkdownView = () => import("./MarkdownView");
const loadExpressionInput = () => import("./ExpressionInput");
const loadScriptInput = () => import("./ScriptInput");
const loadExpressionDialog = () => import("./ExpressionDialog");
const loadSettingsForm = () => import("./SettingsForm");

const LazyCanvas = lazy(() => loadCanvas().then((m) => ({ default: m.Canvas })));
const LazyYamlEditor = lazy(() => loadYamlEditor().then((m) => ({ default: m.YamlEditor })));
const LazyMarkdownView = lazy(() => loadMarkdownView().then((m) => ({ default: m.MarkdownView })));
const LazyExpressionInput = lazy(() => loadExpressionInput().then((m) => ({ default: m.ExpressionInput })));
const LazyScriptInput = lazy(() => loadScriptInput().then((m) => ({ default: m.ScriptInput })));
const LazyExpressionDialog = lazy(() => loadExpressionDialog().then((m) => ({ default: m.ExpressionDialog })));
const LazySettingsForm = lazy(() => loadSettingsForm().then((m) => ({ default: m.SettingsForm })));

/**
 * Starts loading the fields with expressions and scripts in the background, e.g. when a
 * file is opened, so that they are usually there before the properties panel shows them.
 */
export function preloadFields() {
  void loadExpressionInput();
  void loadScriptInput();
}

export function Canvas(props: ComponentProps<typeof LazyCanvas>) {
  return (
    <Suspense fallback={<div className="runnel-canvas flex-1" aria-busy="true" />}>
      <LazyCanvas {...props} />
    </Suspense>
  );
}

export function YamlEditor(props: ComponentProps<typeof LazyYamlEditor>) {
  return (
    <Suspense fallback={<div className="runnel-yaml min-h-0 flex-1 overflow-hidden" aria-busy="true" />}>
      <LazyYamlEditor {...props} />
    </Suspense>
  );
}

export function MarkdownView(props: ComponentProps<typeof LazyMarkdownView>) {
  return (
    <Suspense fallback={<div className="min-h-0 flex-1 overflow-auto bg-background px-10 pt-7 pb-12" aria-busy="true" />}>
      <LazyMarkdownView {...props} />
    </Suspense>
  );
}

/** The empty frame of a code field (classes as in ExpressionInput and ScriptInput). */
function FieldFrame(props: { className: string; invalid: boolean }) {
  return (
    <div data-invalid={props.invalid || undefined} className={props.className} aria-busy="true">
      <div className="cm-editor">
        <div className="cm-content" />
      </div>
    </div>
  );
}

export function ExpressionInput(props: ComponentProps<typeof LazyExpressionInput>) {
  const className =
    "runnel-expr" + (props.multiline ? " runnel-expr-area" : "") + (props.large ? " runnel-expr-large" : "") + (props.onExpand ? " runnel-expr-expandable" : "");
  return (
    <Suspense
      fallback={
        <div className="relative">
          <FieldFrame className={className} invalid={props.invalid} />
        </div>
      }
    >
      <LazyExpressionInput {...props} />
    </Suspense>
  );
}

export function ScriptInput(props: ComponentProps<typeof LazyScriptInput>) {
  return (
    <Suspense fallback={<FieldFrame className="runnel-expr runnel-script" invalid={props.invalid} />}>
      <LazyScriptInput {...props} />
    </Suspense>
  );
}

/** The larger editor of an expression, a dialog: nothing is shown until it is loaded. */
export function ExpressionDialog(props: ComponentProps<typeof LazyExpressionDialog>) {
  return (
    <Suspense fallback={null}>
      <LazyExpressionDialog {...props} />
    </Suspense>
  );
}

/** The form of project.yaml; the stand-in is the form's own loading state. */
export function SettingsForm(props: ComponentProps<typeof LazySettingsForm>) {
  return (
    <Suspense fallback={<div className="flex-1" aria-busy="true" />}>
      <LazySettingsForm {...props} />
    </Suspense>
  );
}
