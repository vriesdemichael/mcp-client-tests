// The docs site on GitHub Pages (ADR-011). stage.mjs copies README.md and
// docs/ into src/ before each build; this file says how the site shows them.
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { defineConfig } from "vitepress";
import { github } from "../stage.mjs";

const repo = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");

// The decision records, in their order, each titled by its first heading.
const records = fs
  .readdirSync(path.join(repo, "docs/adr"))
  .filter((name) => name.endsWith(".md"))
  .sort()
  .map((name) => ({
    text: fs.readFileSync(path.join(repo, "docs/adr", name), "utf8").split("\n")[0].replace(/^# /, ""),
    link: "/adr/" + name.replace(/\.md$/, ""),
  }));

// The compatibility pages' rows, which `clienttests compat` lists when
// stage.mjs makes the pages (compat.go).
const compatibilityRows = JSON.parse(fs.readFileSync(path.join(repo, "site/src/compatibility/rows.json"), "utf8"));

export default defineConfig({
  title: "mcp-client-tests",
  description:
    "Tests MCP Apps views in real AI clients (VS Code, Claude Desktop, Codex, Claude Code, Goose) in containers, with a scripted model: no account, no subscription.",
  base: "/mcp-client-tests/",
  srcDir: "src",
  cleanUrls: true,
  lastUpdated: false,
  markdown: {
    config(md) {
      // A mermaid block becomes a diagram in the browser (theme/index.ts).
      const fence = md.renderer.rules.fence!;
      md.renderer.rules.fence = (tokens, index, options, env, self) => {
        const token = tokens[index];
        if (token.info.trim() === "mermaid") {
          return `<div class="mermaid" data-source="${encodeURIComponent(token.content)}"></div>\n`;
        }
        return fence(tokens, index, options, env, self);
      };
      // Inline code is shown as written: `${{ ... }}` is not Vue's.
      const inline = md.renderer.rules.code_inline!;
      md.renderer.rules.code_inline = (tokens, index, options, env, self) =>
        inline(tokens, index, options, env, self).replace(/^<code/, "<code v-pre");
    },
  },
  themeConfig: {
    nav: [
      { text: "Getting started", link: "/getting-started" },
      { text: "How it works", link: "/how-it-works" },
      { text: "View compatibility", link: "/compatibility/", activeMatch: "^/compatibility/" },
      { text: "Building views", link: "/building-views" },
      { text: "Reference", link: "/agents/" },
    ],
    sidebar: [
      {
        text: "Start here",
        items: [
          { text: "What it does", link: "/" },
          { text: "How it works", link: "/how-it-works" },
          { text: "Getting started", link: "/getting-started" },
          { text: "Building a server with views", link: "/building-views" },
        ],
      },
      {
        text: "View compatibility",
        items: [
          { text: "What each client lets a view do", link: "/compatibility/" },
          { text: "Check your own client", link: "/installing-the-probe" },
          { text: "The rows", collapsed: true, items: compatibilityRows },
        ],
      },
      {
        text: "Reference",
        items: [
          { text: "Overview", link: "/agents/" },
          { text: "The consumer folder", link: "/agents/consumer-folder" },
          { text: "Scenarios", link: "/agents/scenarios" },
          { text: "Running clients", link: "/agents/running" },
          { text: "An HTTP server", link: "/agents/http-servers" },
          { text: "The GitHub Action", link: "/agents/github-action" },
          { text: "Records and checks", link: "/agents/records" },
          { text: "The clients", link: "/agents/clients" },
          { text: "The vendors' terms", link: "/agents/terms" },
          { text: "Troubleshooting", link: "/agents/troubleshooting" },
          { text: "Releases", link: "/agents/releases" },
        ],
      },
      {
        text: "The project",
        items: [
          { text: "What the harness assumes", link: "/assumptions" },
          { text: "Adding a check", link: "/adding-a-check" },
          { text: "Decision records", collapsed: true, items: records },
        ],
      },
    ],
    socialLinks: [{ icon: "github", link: github }],
    search: { provider: "local" },
    outline: { level: [2, 3] },
    editLink: {
      // VitePress sends this function to the browser as its source text, so
      // it names nothing from outside itself. The home page is README.md, and
      // a folder's index.md is its README.md (stage.mjs).
      pattern: ({ filePath }) => {
        const source = filePath === "index.md" ? "README.md" : "docs/" + filePath.replace(/(^|\/)index\.md$/, "$1README.md");
        return "https://github.com/vriesdemichael/mcp-client-tests/edit/main/" + source;
      },
      text: "Edit this page on GitHub",
    },
  },
});
