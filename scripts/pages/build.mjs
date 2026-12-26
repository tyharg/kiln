import { readFileSync, writeFileSync, mkdirSync, rmSync, copyFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { marked } from "marked";
import assert from "node:assert/strict";

process.chdir(fileURLToPath(new URL("../../", import.meta.url)));
const source = "cmd/kiln/base/web/app/docs";
const out = ".kiln/pages";
const read = (path) => readFileSync(path, "utf8");
const esc = (s) => s.replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;").replaceAll('"', "&quot;");
const anchor = s => s.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");
const heading = (text, id) => `<h2 id="${id}"><a href="#${id}">${text}</a></h2>`;
const chapters = JSON.parse(read(source + "/chapters.json"));
const pages = chapters.map(({slug, title, summary, sections}) => {
  const jumps = slug === "quickstart" ? `<div class="kg-jump">
    <a href="#start-a-new-app">New app</a>
    <a href="#add-a-database-backed-route">Full stack</a>
    <a href="#run-the-example-instead">Storefront</a></div>` : "";
  const html = `<h1>${esc(title)}</h1><p class="kg-intro">${esc(summary)}</p>${jumps}` +
    sections.map(({title, body, code, note}) => `<section>
      ${heading(esc(title), anchor(title))}<p>${esc(body)}</p>
      ${code ? '<pre tabindex="0"><code>' + esc(code) + '</code></pre>' : ""}
      ${note ? "<p>" + esc(note) + "</p>" : ""}</section>`).join("\n");
  return {slug, title, summary, html, text: sections.flatMap(s => Object.values(s)).join(" ")};
});

// The reference articles are maintained as Markdown in the repository.
for (const [file, slug, title] of [
  ["tutorial", "tutorial", "Controller tutorial"],
  ["architecture", "architecture", "Architecture"],
  ["data", "storage", "Storage and jobs"],
  ["deployment", "deployment", "Deployment"],
]) {
  const text = read("docs/" + file + ".md");
  const summary = text.split("\n")[0].replace(/^# /, "");
  const html = marked.parse(text).replace(/<h2>(.*?)<\/h2>/g, (_, h) => heading(h, anchor(h)));
  pages.push({slug, title, summary, html, text});
}

function documentFor(page, root) {
  const index = pages.indexOf(page);
  const url = p => root + p.slug + "/";
  const menu = pages.map((p, i) =>
    (i === chapters.length ? '<div class="label">Reference</div>' : "") +
    `<a href="${url(p)}"${page === p ? ' aria-current="page"' : ""}>${esc(p.title)}</a>`
  ).join("\n");
  const prev = pages[index - 1], next = pages[index + 1];
  return `<!doctype html>
<html lang="en"><head>
<meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Kiln Docs · ${esc(page.title)}</title>
<meta name="description" content="${esc(page.summary)}">
<link rel="canonical" href="https://tyharg.com/kiln/${page.slug}/">
<link rel="icon" href="${root}jug.svg"><link rel="stylesheet" href="${root}guide.css">
<script src="${root}search.js" defer></script>
</head><body><main class="kiln-guide">
<nav class="kg-nav" aria-label="Kiln Docs">
<a class="kg-brand" href="${root}"><img src="${root}jug.svg" alt="" width="28" height="33">Kiln <span>Docs</span></a>
<form role="search" action="${root}" hidden>
<input type="search" name="q" placeholder="Search the guide" aria-label="Search documentation" maxlength="100">
<button aria-label="Search">→</button></form>
<div class="kg-topics">${menu}</div>
<details><summary>All chapters</summary>${menu}</details>
<a class="repo" href="https://github.com/tyharg/kiln">Kiln on GitHub ↗</a>
</nav>
<article class="kg-page">${page.html}
<div class="kg-steps">
${prev ? `<a href="${url(prev)}">← ${esc(prev.title)}</a>` : "<span></span>"}
${next ? `<a href="${url(next)}">${esc(next.title)} →</a>` : `<a href="${root}">Back to the start ↑</a>`}
</div></article></main></body></html>\n`;
}

rmSync(out, {recursive: true, force: true});
mkdirSync(out, {recursive: true});
copyFileSync("jug.svg", out + "/jug.svg");
writeFileSync(out + "/guide.css", read(source + "/guide.css") + "\n" + read("scripts/pages/site.css"));
const search = pages.map(({slug, title, summary, text}) => ({slug, title, summary, text}));
writeFileSync(out + "/search.js", "const pages = " + JSON.stringify(search) + ";\n" + read("scripts/pages/search.js"));
const slugs = new Set();
for (const p of pages) {
  assert.match(p.slug, /^[a-z0-9-]+$/);
  assert(!slugs.has(p.slug), "Duplicate chapter " + p.slug);
  slugs.add(p.slug);
  mkdirSync(out + "/" + p.slug);
  const html = documentFor(p, "../");
  for (const [, id] of html.matchAll(/href="#([^"]+)"/g)) {
    assert(html.includes('id="' + id + '"'), "Broken section #" + id);
  }
  writeFileSync(out + "/" + p.slug + "/index.html", html);
}
assert.equal(pages[0].slug, "quickstart");
writeFileSync(out + "/index.html", documentFor(pages[0], "./"));
writeFileSync(out + "/404.html", documentFor({
  slug: "quickstart", title: "Page not found", summary: "This page could not be found.",
  html: '<h1>Page not found</h1><p><a href="/kiln/">Open Kiln Docs</a></p>'
}, "/kiln/"));
console.log("Built", pages.length, "Kiln Docs articles in", out);
