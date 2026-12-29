"use client";
import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { useEffect, useMemo, useState } from "react";
import { atlasUrl } from "@/lib/paths";
import { type Index, search } from "@/lib/search";
import { FilterForm } from "./FilterForm";
import { Results } from "./Results";

const SIZE = 24;

/** The species list for the read-only export, searched in the browser. */
export function StaticBrowse() {
  const params = useSearchParams();
  const [index, setIndex] = useState<Index | null>(null);
  const [failed, setFailed] = useState(false);
  useEffect(() => {
    fetch(atlasUrl("index.json")).then((r) => (r.ok ? r.json() : Promise.reject())).then(setIndex).catch(() => setFailed(true));
  }, []);
  const found = useMemo(() => (index ? search(index.species, new URLSearchParams(params)) : []), [index, params]);
  if (failed) return <p role="alert">The species list did not load. Reload to try again.</p>;
  if (!index) return <p className="muted" role="status">Loading the species list…</p>;
  const page = Math.max(1, Number(params.get("page")) || 1);
  const to = (n: number) => { const p = new URLSearchParams(params); p.set("page", String(n)); return `/species?${p}`; };
  return (
    <>
      <FilterForm key={params.toString()} values={Object.fromEntries(params)} groups={index.groups} />
      {found.length ? (
        <>
          <p className="muted" role="status">{found.length.toLocaleString("en")} species</p>
          <Results items={found.slice((page - 1) * SIZE, page * SIZE)} query={(params.get("q") ?? "").trim().toLowerCase()} />
          <nav className="pager" aria-label="Result pages">
            {page > 1 ? <Link href={to(1)}>First page</Link> : null}
            {page * SIZE < found.length ? <Link href={to(page + 1)}>Next page</Link> : null}
          </nav>
        </>
      ) : (
        <p>No species match. The atlas holds a sample of aquatic life, so an animal may exist and not be here yet. <Link href="/species">Clear the search</Link></p>
      )}
    </>
  );
}
