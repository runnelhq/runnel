// Rules of the editor for oxlint (E55f): controls come from src/components/ui, text sizes from
// the tokens. An exception gives its reason: oxlint-disable-next-line runnel/<rule> -- <reason>.

const controls = new Set(["button", "input", "select", "textarea"]);

/** Rows of a list or menu and cards to choose from draw themselves; so do radio buttons and the hidden button that submits a form. */
const ownRoles = new Set(["radio", "option", "menuitem", "menuitemradio", "listitem"]);

const isOwn = (element) =>
  element.attributes.some((a) => {
    if (a.type !== "JSXAttribute") return false;
    const value = a.value?.type === "Literal" ? a.value.value : undefined;
    return (a.name.name === "role" && ownRoles.has(value)) || (a.name.name === "type" && value === "radio") || a.name.name === "hidden";
  });

const rawControl = {
  create: (context) => ({
    JSXOpeningElement(node) {
      if (node.name.type !== "JSXIdentifier" || !controls.has(node.name.name) || isOwn(node)) return;
      context.report({ node, message: `Use a control of components/ui instead of <${node.name.name}>, or give the reason for an exception (docs/dev/EDITOR.md).` });
    },
  }),
};

// text-[8px], text-[0.7rem], sm:text-[11px]/4; not text-[var(--…)] or a color.
const fixedSize = /(?<![\w-])text-\[(?:length:)?[\d.]/;

const fixedTextSize = {
  create: (context) => {
    const check = (node, text) => {
      if (typeof text === "string" && fixedSize.test(text)) context.report({ node, message: "Use a text size of the tokens, at least text-2xs (11 px), instead of a fixed one." });
    };
    return {
      Literal: (node) => check(node, node.value),
      TemplateElement: (node) => check(node, node.value.raw),
      Property(node) {
        if ((node.key.name ?? node.key.value) === "fontSize") context.report({ node, message: "Use a class for the text size, e.g. text-2xs, instead of fontSize." });
      },
    };
  },
};

export default { meta: { name: "runnel" }, rules: { "raw-control": rawControl, "fixed-text-size": fixedTextSize } };
