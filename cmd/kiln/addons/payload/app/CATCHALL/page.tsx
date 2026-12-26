import config from "@/payload.config";
import { getPayload } from "payload";
import { notFound } from "@/generated/kiln/request";

export default async function Page({ params }: { params: { slug: string[] } }) {
  const { slug } = params;
  if (["admin", "api", "cms-api", "_kiln"].includes(slug[0])) notFound();
  const cms = await getPayload({ config });
  const { docs } = await cms.find({
    collection: "pages",
    where: { path: { equals: "/" + slug.join("/") } },
    draft: false,
    overrideAccess: false,
    limit: 1,
  });
  if (!docs.length) notFound();
  return (
    <main>
      <h1>{docs[0].title}</h1>
      <p style={{ whiteSpace: "pre-line" }}>{docs[0].body}</p>
    </main>
  );
}
