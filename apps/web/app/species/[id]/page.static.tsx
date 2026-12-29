import { listSpecies } from "@/lib/api";

export { SpeciesPage as default, generateMetadata } from "@/components/SpeciesPage";
export const dynamicParams = false;

export async function generateStaticParams() {
  const out: { id: string }[] = [];
  for (let cursor: string | null | undefined = ""; cursor !== null; ) {
    const page = await listSpecies(new URLSearchParams({ limit: "100", ...(cursor ? { cursor } : {}) }));
    if (!page) throw new Error("The species list could not be read.");
    out.push(...page.items.map((s) => ({ id: s.id.replace(":", "-") })));
    cursor = page.next_cursor;
  }
  return out;
}
