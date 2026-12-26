import { timingSafeEqual } from "node:crypto";
import config from "@/payload.config";
import { getPayload } from "payload";

type PageData = { path?: string; title?: string; body?: string };
function editor(message: string, page: PageData = {}) {
  return (
    <main style={{ margin: "3rem auto", maxWidth: 640 }}>
      <h1>Pages</h1>
      <p role="status">{message}</p>
      <form method="post" style={{ display: "grid", gap: 14 }}>
        <label>
          Editor token{" "}
          <input type="password" name="token" required autoComplete="off" />
        </label>
        <label>
          Path{" "}
          <input
            name="path"
            defaultValue={page.path}
            placeholder="/about"
            required
          />
        </label>
        <button name="mode" value="load">
          Load current draft
        </button>
        <label>
          Title <input name="title" defaultValue={page.title} />
        </label>
        <label>
          Body{" "}
          <textarea
            name="body"
            rows={14}
            style={{ width: "100%" }}
            defaultValue={page.body}
          />
        </label>
        <button name="mode" value="draft">
          Save draft
        </button>
        <button name="mode" value="publish">
          Publish
        </button>
      </form>
    </main>
  );
}
export default function Admin() {
  return editor("Enter a page path to create or edit a page.");
}
export async function action(form: URLSearchParams) {
  const secret = Buffer.from(process.env.PAYLOAD_EDITOR_TOKEN || "");
  const supplied = Buffer.from(form.get("token") || "");
  if (
    secret.length < 32 ||
    supplied.length !== secret.length ||
    !timingSafeEqual(secret, supplied)
  )
    return editor("Access denied.");
  const mode = form.get("mode"),
    path = form.get("path") || "";
  const cms = await getPayload({ config });
  const { docs } = await cms.find({
    collection: "pages",
    where: { path: { equals: path } },
    draft: true,
    limit: 1,
  });
  if (mode === "load")
    return editor(
      docs.length ? "Loaded." : "New page.",
      (docs[0] as PageData) || { path },
    );
  const title = form.get("title") || "",
    body = form.get("body") || "";
  const draft = mode !== "publish";
  const data = {
    title,
    body,
    path,
    _status: draft ? ("draft" as const) : ("published" as const),
  };
  if (!title || !body) return editor("Enter a title and body.", data);
  try {
    if (docs.length)
      await cms.update({ collection: "pages", id: docs[0].id, data, draft });
    else await cms.create({ collection: "pages", data, draft });
    return editor(draft ? "Draft saved." : "Published.", data);
  } catch {
    return editor("Save failed. Check the path and database connection.", data);
  }
}
