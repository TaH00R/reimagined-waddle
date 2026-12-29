import type { Metadata } from "next";
import Link from "next/link";
import { FilterForm } from "@/components/FilterForm";
import { Results } from "@/components/Results";
import { getFacets, listSpecies } from "@/lib/api";

export const metadata: Metadata = { title: "Species" };

const KEYS = ["q", "habitat", "group", "conservation", "min_depth", "max_depth", "has_model", "cursor"] as const;

export default async function Page({ searchParams }: { searchParams: Promise<Record<string, string | string[] | undefined>> }) {
  const raw = await searchParams;
  const params = new URLSearchParams();
  for (const k of KEYS) {
    const v = raw[k];
    if (typeof v === "string" && v) params.set(k, v);
  }
  const [facets, list] = await Promise.all([getFacets(), listSpecies(params)]);
  const query = (params.get("q") ?? "").trim().toLowerCase();
  const next = new URLSearchParams(params);
  if (list?.next_cursor) next.set("cursor", list.next_cursor);
  const first = new URLSearchParams(params);
  first.delete("cursor");
  return (
    <div className="wide browse">
      <h1>Species</h1>
      <FilterForm key={params.toString()} values={Object.fromEntries(params)} groups={facets?.groups ?? []} />
      {!list ? (
        <p role="alert">That search isn’t valid. <Link href="/species">Start again</Link></p>
      ) : list.total === 0 ? (
        <p>No species match. The atlas holds a sample of aquatic life, so an animal may exist and not be here yet. <Link href="/species">Clear the search</Link></p>
      ) : (
        <>
          <p className="muted" role="status">{list.total.toLocaleString("en")} species</p>
          <Results items={list.items} query={query} />
          <nav className="pager" aria-label="Result pages">
            {params.has("cursor") ? <Link href={`/species?${first}`}>First page</Link> : null}
            {list.next_cursor ? <Link href={`/species?${next}`}>Next page</Link> : null}
          </nav>
        </>
      )}
    </div>
  );
}
