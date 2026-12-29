import Link from "next/link";
import { connection } from "next/server";
import { Ocean } from "@/components/Ocean";
import { SearchForm } from "@/components/SearchForm";
import { getFacets, getOcean } from "@/lib/api";
import { metres } from "@/lib/format";
import { STATIC } from "@/lib/paths";

export default async function Home() {
  if (!STATIC) await connection();
  const [facets, ocean] = await Promise.all([getFacets(), getOcean()]);
  const animals = ocean?.animals ?? [];
  const deepest = animals.at(-1);
  return (
    <div className="home">
      <section className="hero">
        <div className="rays" aria-hidden="true" />
        <div className="hero-in">
          <h1>Dive into the ocean</h1>
          <p>Scroll down. Each animal waits at the depth where it is typically recorded.</p>
          <SearchForm large />
          <p className="hints">
            Or try <Link href="/species?q=octopus">octopus</Link>, <Link href="/species?q=Lamnidae">Lamnidae</Link> or{" "}
            <Link href="/species?habitat=freshwater">freshwater animals</Link>
          </p>
        </div>
      </section>
      {animals.length ? <Ocean animals={animals} /> : null}
      <section className="wide deep-end">
        {deepest ? <h2>You are {metres(deepest.depth_m)} down</h2> : null}
        <p>
          The deepest trench goes to nearly 11,000 m.{" "}
          <Link href="/species">Browse all {facets?.species.toLocaleString("en")} species</Link>
          {facets?.models ? <> or <Link href="/species?has_model=true">see the {facets.models} with a 3D model</Link></> : null}.
        </p>
        {animals.length ? (
          <>
            <p className="small muted">
              Depths are the median of each species’ sampled OBIS records, so an animal may live higher or lower. Sizes are not to scale.
              Descending does not speed up evenly: the gauge reads the depth between neighbouring animals.
            </p>
            <details className="small">
              <summary>Photo credits</summary>
              <p>Backgrounds were removed and colours tinted.</p>
              <ul>{animals.map((a) => <li key={a.id}><i>{a.accepted_name}</i>: <a href={a.page_url}>{a.attribution}</a>, {a.license}</li>)}</ul>
            </details>
          </>
        ) : null}
      </section>
    </div>
  );
}
