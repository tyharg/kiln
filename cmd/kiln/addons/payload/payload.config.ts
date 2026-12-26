import { buildConfig } from "payload";
import { mongooseAdapter } from "@payloadcms/db-mongodb";
import path from "node:path";
import { fileURLToPath } from "node:url";
const root = path.dirname(fileURLToPath(import.meta.url));
const secret = process.env.PAYLOAD_SECRET;
if (!secret) throw new Error("Set PAYLOAD_SECRET before starting Kiln");
export default buildConfig({
  secret,
  admin: { user: "editors", importMap: { baseDir: root } },
  routes: { api: "/cms-api", admin: "/admin" },
  db: mongooseAdapter({
    url:
      process.env.PAYLOAD_DATABASE_URI ||
      "mongodb://127.0.0.1:27017/kiln_content",
  }),
  collections: [
    { slug: "editors", auth: true, fields: [] },
    {
      slug: "media",
      upload: true,
      access: { read: () => true },
      fields: [{ name: "alt", type: "text", required: true }],
    },
    {
      slug: "pages",
      versions: { drafts: true },
      access: {
        read: ({ req }) =>
          req.user ? true : { _status: { equals: "published" } },
      },
      fields: [
        {
          name: "path",
          type: "text",
          required: true,
          unique: true,
          validate: (v: string | null | undefined) =>
            v &&
            /^\/(?!api\/|admin(?:\/|$)|cms-api\/|_kiln\/)[a-z0-9/-]+$/.test(v)
              ? true
              : "Use a public path such as /about",
        },
        { name: "title", type: "text", required: true },
        { name: "body", type: "textarea", required: true },
      ],
    },
  ],
});
