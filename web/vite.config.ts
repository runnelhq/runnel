import { writeFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { defineConfig, type Plugin } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";

// The editor is embedded into runnel.exe: the build goes to internal/webui/dist (go:embed).
const outDir = fileURLToPath(new URL("../internal/webui/dist", import.meta.url));

/**
 * Matches the JavaScript of packages under node_modules (not their stylesheets, which
 * stay with the chunk that imports them). Each name is a regular expression for a package
 * or a scope (e.g. "@codemirror"); a path follows.
 */
function lib(...names: string[]) {
  return new RegExp(`[\\\\/]node_modules[\\\\/](?:${names.join("|")})[\\\\/].*\\.[cm]?js$`);
}

// Keeps the placeholder that makes go:embed work in checkouts without a frontend build.
const keepPlaceholder: Plugin = {
  name: "runnel-keep-placeholder",
  closeBundle() {
    writeFileSync(`${outDir}/.gitkeep`, "");
  },
};

export default defineConfig({
  plugins: [react(), tailwindcss(), keepPlaceholder],
  build: {
    outDir,
    emptyOutDir: true,
    assetsInlineLimit: 0, // fonts and icons as files, so that the CSP needs no data: URLs for them
    rolldownOptions: {
      // The editor, and the page of the Windows service without the editor (mockup E37).
      input: { index: fileURLToPath(new URL("index.html", import.meta.url)), service: fileURLToPath(new URL("service.html", import.meta.url)) },
      output: {
        // Libraries in chunks of their own: they change less often than the editor and stay cached
        // (assets are immutable). CodeMirror and React Flow are loaded on demand (src/components/lazy.tsx).
        codeSplitting: {
          groups: [
            { name: "react", test: lib("react", "react-dom", "scheduler") },
            // CodeMirror, and apart from it JavaScript for the code field of core.script (the group declared first
            // takes the modules that both would include).
            { name: "codemirror", test: lib("@codemirror[\\\\/](?!lang-javascript|lint)[^\\\\/]+", "@lezer[\\\\/](?!javascript|lr)[^\\\\/]+", "crelt", "style-mod", "w3c-keyname") },
            { name: "codemirror-javascript", test: lib("@codemirror", "@lezer") },
            { name: "react-flow", test: lib("@xyflow", "@dagrejs", "d3-[a-z]+", "zustand", "classcat") },
            { name: "markdown-it", test: lib("markdown-it", "mdurl", "uc\\.micro", "linkify-it", "entities", "punycode\\.js") },
          ],
        },
      },
    },
  },
  server: {
    // design/ (tokens, fonts, logos) lies outside web/.
    fs: { allow: [".."] },
    // "npm run dev" talks to a running "runnel serve" (port 7300).
    proxy: { "/api": "http://127.0.0.1:7300" },
  },
});
