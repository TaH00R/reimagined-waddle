import type { Metadata } from "next";
import Link from "next/link";
import { notFound } from "next/navigation";
import { cache } from "react";
import { OccurrenceMap } from "@/components/OccurrenceMap";
import { SizeBar, sizeLabel } from "@/components/SizeBar";
import { Stage } from "@/components/Stage";
import { getAssets, getOccurrences, getSpecies } from "@/lib/api";
import { displayName, habitats, maxLength, metres } from "@/lib/format";
import { speciesId } from "@/lib/paths";
import type { Assertion, Source } from "@/lib/types";

type Props = { params: Promise<{ id: string }> };
const load = cache(async (p: Props["params"]) => getSpecies(speciesId((await p).id)));

export async function generateMetadata({ params }: Props): Promise<Metadata> {
  const s = await load(params);
  return { title: s ? displayName(s.species) : "Not found" };
}

const Unknown = () => <span className="muted">Unknown</span>;

function Cite({ source, detail }: { source: Source; detail?: string }) {
  return <span className="cite"> <a href={source.url} title={source.attribution}>{source.provider}</a>{detail ? `, ${detail}` : ""}</span>;
}

export async function SpeciesPage({ params }: Props) {
  const found = await load(params);
  if (!found) notFound();
  const { species: s, detail: d } = found;
  const [occ, assets] = await Promise.all([getOccurrences(s.id), getAssets(s.id)]);
  const of = (p: Assertion["predicate"]) => d.assertions.filter((a) => a.predicate === p);
  const name = displayName(s);
  const description = of("description")[0];
  const sizes = of("body_size");
  const length = maxLength(sizes);
  const iucn = of("iucn_category").sort((a, b) => (b.qualifiers.year ?? "").localeCompare(a.qualifiers.year ?? ""));
  const life = of("functional_group"), feeding = of("feeding");
  const english = d.names.filter((n) => n.type === "vernacular" && n.language === "eng").map((n) => n.name);
  const synonyms = d.names.filter((n) => n.type === "synonym").map((n) => n.name);
  const others = d.names.filter((n) => n.type === "vernacular" && n.language !== "eng");
  const datasets = Object.values(occ?.sources ?? {});
  return (
    <article>
      <header className="wide title">
        <h1>{name}</h1>
        <p className="sci"><i>{s.accepted_name}</i> {d.authority}</p>
        <ol className="lineage" aria-label="Classification">
          {d.lineage.map((t) => <li key={t.id}><Link href={`/species?q=${encodeURIComponent(t.name)}`} title={t.rank}>{t.name}</Link></li>)}
        </ol>
      </header>
      <Stage key={s.id} taxonId={s.id} name={name} photos={d.photos} assets={assets?.items ?? []} />
      <div className="wide profile">
        <section className="prose" aria-labelledby="about">
          <h2 id="about">About</h2>
          {description ? (
            <>
              {description.value.split("\n").filter(Boolean).slice(0, 3).map((p, i) => <p key={i}>{p}</p>)}
              <p className="small muted">
                Text from <a href={description.source.url}>Wikipedia</a>, {description.source.license}. It has not been reviewed by the atlas.
              </p>
            </>
          ) : <p className="muted">No description is available from the atlas’s sources.</p>}
        </section>
        <section aria-labelledby="facts">
          <h2 id="facts">Facts</h2>
          <dl className="facts">
            <dt>Water</dt><dd>{habitats(s)}<Cite source={d.source} /></dd>
            <dt>Body size</dt>
            <dd>{sizes.length ? sizes.map((a, i) => <div key={i}>{sizeLabel(a)}<Cite source={a.source} detail={a.qualifiers.reference} /></div>) : <Unknown />}</dd>
            <dt>Red List</dt>
            <dd>{iucn.length ? iucn.map((a, i) => <div key={i}>{a.value}{a.qualifiers.year ? `, assessed ${a.qualifiers.year}` : ""}<Cite source={a.source} /></div>) : <Unknown />}</dd>
            <dt>Sampled depth</dt>
            <dd>{d.recorded_depth && d.recorded_depth.records < 5 ? <span className="muted">Too few records to say ({d.recorded_depth.records})</span> : d.recorded_depth ? <>{metres(d.recorded_depth.min)} to {metres(d.recorded_depth.max)} in {d.recorded_depth.records} records<span className="cite"> OBIS</span></> : <Unknown />}</dd>
            <dt>Way of life</dt><dd>{life.length ? life.map((a, i) => <div key={i}>{a.value}{a.qualifiers.stage ? ` (${a.qualifiers.stage})` : ""}<Cite source={a.source} /></div>) : <Unknown />}</dd>
            <dt>Diet</dt><dd>{feeding.length ? feeding.map((a, i) => <div key={i}>{a.value}<Cite source={a.source} /></div>) : <Unknown />}</dd>
            {d.extinct ? <><dt>Status</dt><dd>Extinct<Cite source={d.source} /></dd></> : null}
          </dl>
          {length ? <SizeBar length={length} name={name} /> : null}
        </section>
        <section className="full" aria-labelledby="where">
          <h2 id="where">Where it has been recorded</h2>
          {occ?.points.length ? (
            <>
              <OccurrenceMap data={occ} name={name} />
              <p className="small muted">
                {occ.points.length} sampled records, rounded to {occ.coordinate_precision_degrees}°. This is not a range map: empty water may simply be unsampled.
              </p>
              <details>
                <summary>{datasets.length} {datasets.length === 1 ? "dataset" : "datasets"}</summary>
                <ul className="small">{datasets.map((x) => <li key={x.record_id}><a href={x.url}>{x.attribution}</a>, {x.license}</li>)}</ul>
              </details>
            </>
          ) : <p className="muted">No openly licensed records were found.</p>}
        </section>
        <section className="full" aria-labelledby="names">
          <h2 id="names">Names</h2>
          <dl className="facts">
            <dt>English</dt><dd>{english.length ? english.join(", ") : <Unknown />}</dd>
            <dt>Synonyms</dt><dd>{synonyms.length ? <i>{synonyms.join(", ")}</i> : "None recorded"}</dd>
          </dl>
          {others.length ? (
            <details>
              <summary>{others.length} names in other languages</summary>
              <p className="small">{others.map((n) => `${n.name} (${n.language})`).join(", ")}</p>
            </details>
          ) : null}
          <p className="small muted">{d.source.attribution} <a href={d.source.url}>{d.source.provider} record</a>, {d.source.license}.</p>
        </section>
      </div>
    </article>
  );
}
