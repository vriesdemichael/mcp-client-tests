// Copies what the site publishes into src/, the site's source (ADR-011):
// README.md as the home page, and every file in docs/. A README.md becomes its folder's index.md. A link to a file that the
// site does not publish points at that file on GitHub, so every link on the
// site leads somewhere, and a link to a file that does not exist stops the
// build. A link to the site's own address, which is how a page links to a
// compatibility page that only the build makes, becomes a link within the
// site, so the build stops on one that leads to no page. Text between <!-- github-only --> and <!-- /github-only --> is left
// out, for what only a reader on GitHub needs. Then `clienttests compat`
// (compat.go) makes the compatibility pages from the probe's results: it
// fills the table into the staged docs/compatibility/README.md, and writes a
// page for each row beside it.
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const site = path.dirname(fileURLToPath(import.meta.url));
const repo = path.resolve(site, "..");
const out = path.join(site, "src");
export const github = "https://github.com/vriesdemichael/mcp-client-tests";
// Where the site is published. A page of the repository links to a page that
// only the build makes, such as a row of the compatibility pages, by its
// address here, so that the link also leads somewhere on GitHub.
export const siteAddress = "https://vriesdemichael.github.io/mcp-client-tests/";

// sitePath is where the site publishes a repository file, relative to src/,
// or null when the site does not publish it.
export function sitePath(repoPath) {
  let published;
  if (repoPath === "README.md") published = "index.md";
  else if (repoPath.startsWith("docs/")) published = repoPath.slice("docs/".length);
  else return null;
  return published.replace(/(^|\/)README\.md$/, "$1index.md");
}

// rewriteLink is a link of the repository file `from`, as the site's copy of
// that file writes it.
function rewriteLink(from, target) {
  if (target.startsWith(siteAddress) && !target.endsWith(".json")) {
    // VitePress checks a link within the site, and stops the build on one
    // that leads to no page.
    const [page, anchor] = target.slice(siteAddress.length).split("#");
    const relative = path.posix.relative(path.posix.dirname(sitePath(from)), page || ".") || ".";
    return (relative.startsWith(".") ? relative : "./" + relative) + (page === "" || page.endsWith("/") ? "/" : "") + (anchor === undefined ? "" : "#" + anchor);
  }
  if (/^([a-z][a-z0-9+.-]*:|#)/i.test(target)) return target;
  const [file, anchor] = target.split("#");
  const resolved = path.posix.normalize(path.posix.join(path.posix.dirname(from), decodeURIComponent(file)));
  const hash = anchor === undefined ? "" : "#" + anchor;
  if (resolved.startsWith("..") || !fs.existsSync(path.join(repo, resolved))) {
    throw new Error(`${from}: the link ${target} leads to ${resolved}, which does not exist`);
  }
  // A folder is its README.md, when it has one.
  const folder = fs.statSync(path.join(repo, resolved)).isDirectory();
  const readme = path.posix.join(resolved, "README.md");
  const page = folder && fs.existsSync(path.join(repo, readme)) ? readme : resolved;
  const published = folder && page === resolved ? null : sitePath(page);
  if (published === null) {
    return `${github}/${folder ? "tree" : "blob"}/main/${resolved}${hash}`;
  }
  const relative = path.posix.relative(path.posix.dirname(sitePath(from)), published);
  return (relative || path.posix.basename(published)) + hash;
}

// rewriteLinks rewrites the Markdown links and images of the repository file
// `from`, but not those in code.
export function rewriteLinks(from, text) {
  return text
    .split(/(^```[\s\S]*?^```)/m)
    .map((chunk, i) => {
      if (i % 2 === 1) return chunk;
      const code = [...chunk.matchAll(/`+[^`\n]*?`+/g)].map((m) => [m.index, m.index + m[0].length]);
      return chunk.replace(/(\]\()([^)\s]+)(\))/g, (whole, open, target, close, at) =>
        code.some(([start, end]) => at >= start && at < end) ? whole : open + rewriteLink(from, target) + close,
      );
    })
    .join("");
}

function stage(repoPath) {
  // A JSON Schema is served as it is, at the site's root, where editors
  // fetch it by the address that a file's $schema gives.
  const target = repoPath.endsWith(".schema.json")
    ? path.join(out, "public", path.basename(repoPath))
    : path.join(out, sitePath(repoPath));
  fs.mkdirSync(path.dirname(target), { recursive: true });
  if (!repoPath.endsWith(".md")) {
    fs.copyFileSync(path.join(repo, repoPath), target);
    return;
  }
  let text = fs
    .readFileSync(path.join(repo, repoPath), "utf8")
    .replace(/\r\n/g, "\n")
    .replace(/<!-- github-only -->[\s\S]*?<!-- \/github-only -->\n*/g, "");
  if (repoPath === "README.md") {
    // The page's title is the README's heading; the browser's tab says more.
    // Without the outline beside it, the run's table has the room it needs.
    text = "---\ntitleTemplate: tests MCP Apps views in real clients\naside: false\n---\n\n" + text;
  }
  fs.writeFileSync(target, rewriteLinks(repoPath, text));
}

function filesUnder(dir) {
  return fs.readdirSync(path.join(repo, dir), { withFileTypes: true }).flatMap((entry) => {
    const repoPath = path.posix.join(dir, entry.name);
    return entry.isDirectory() ? filesUnder(repoPath) : [repoPath];
  });
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  fs.rmSync(out, { recursive: true, force: true });
  const files = ["README.md", ...filesUnder("docs")];
  for (const file of files) stage(file);
  console.log(`staged ${files.length} files in ${path.relative(repo, out)}`);
  // The links into the probe's files name the commit that the site is built
  // from, when CI gives one, so the lines they point at are the page's.
  execFileSync(
    "go",
    ["run", ".", "compat", "-folder", "probe", "-out", path.join(out, "compatibility"), "-repo", github, "-ref", process.env.GITHUB_SHA || "main"],
    { cwd: repo, stdio: "inherit" },
  );
}
