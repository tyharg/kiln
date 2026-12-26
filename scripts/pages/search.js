// The build prepends the local index. Keep the articles readable without JS.
const form = document.querySelector('form[role="search"]');
const query = (new URLSearchParams(location.search).get("q") || "").trim().slice(0, 100);
form.hidden = false;
if (query) {
  form.elements.q.value = query;
  const words = query.toLowerCase().split(/\s+/);
  const results = pages.filter(({title, summary, text}) => {
    const content = [title, summary, text].join(" ").toLowerCase();
    return words.every(word => content.includes(word));
  });
  document.title = "Kiln Docs · Search";
  document.querySelectorAll("[aria-current]").forEach(a => a.removeAttribute("aria-current"));
  const article = document.querySelector("article");
  article.replaceChildren();
  function add(parent, tag, text) {
    const node = document.createElement(tag);
    node.textContent = text;
    parent.append(node);
    return node;
  }
  add(article, "h1", "Search results");
  add(article, "p", results.length + (results.length === 1 ? " result" : " results") + " for “" + query + "”");
  for (const p of results) {
    const section = add(article, "section", "");
    const h2 = add(section, "h2", "");
    add(h2, "a", p.title).href = new URL(p.slug + "/", form.action);
    add(section, "p", p.summary);
  }
  if (!results.length) add(article, "p", "Try a term like “Redis”, “routes” or “login”.");
  add(article, "a", "Back to the guide").href = form.action;
}
