import type { ComponentProps } from "react";
import { MarkdownBody } from "./MarkdownBody";

/** The formatted view of a Markdown document (E17, mockup design/mockups/e17-markdown.html, states open and links). */
export function MarkdownView(props: ComponentProps<typeof MarkdownBody>) {
  return (
    <div className="min-h-0 flex-1 overflow-auto bg-background px-10 pt-7 pb-12" data-testid="markdown">
      <MarkdownBody {...props} />
    </div>
  );
}
