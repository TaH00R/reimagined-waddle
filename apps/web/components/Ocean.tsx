import Link from "next/link";
import type { CSSProperties } from "react";
import { metres } from "@/lib/format";
import { atlasUrl, speciesHref } from "@/lib/paths";
import type { OceanAnimal } from "@/lib/types";
import { water } from "@/lib/water";
import { DepthGauge } from "./DepthGauge";

const ZONES = [
  { depth: 200, name: "Twilight zone", note: "Too dark for plants. The last blue light fades out on the way down." },
  { depth: 1000, name: "Midnight zone", note: "No sunlight reaches here." },
];

// Positions across the water, in percent of the free space. Neighbours sit apart.
const LANES = [12, 78, 40, 92, 4, 60, 26, 84, 50, 8, 70, 34];

type Row = { kind: "animal"; depth: number; a: OceanAnimal; i: number } | { kind: "zone"; depth: number; name: string; note: string };

/** Drawn width in rem. Real lengths span 1 cm to 25 m, so the scale is logarithmic. */
function size(a: OceanAnimal) {
  const len = Math.min(25, Math.max(0.02, a.length_m ?? 0.4));
  const long = 11 + (Math.log10(len) + 1.7) * 6.6;
  const ratio = a.width / a.height;
  return ratio >= 1 ? long : Math.max(8, long * ratio);
}

export function Ocean({ animals }: { animals: OceanAnimal[] }) {
  const rows: Row[] = [
    ...animals.map((a, i) => ({ kind: "animal" as const, depth: a.depth_m, a, i })),
    ...ZONES.map((z) => ({ kind: "zone" as const, ...z })),
  ].sort((x, y) => x.depth - y.depth || (x.kind === "zone" ? -1 : 1));
  // The gradient follows the rows, so the water matches the animals beside it.
  const stops = rows.map((r, i) => `${water(r.depth)} ${(((i + 0.5) / rows.length) * 100).toFixed(1)}%`).join(", ");
  return (
    <section className="ocean" aria-label="Animals by depth" style={{ "--sea": `linear-gradient(${water(0)}, ${stops}, var(--abyss))` } as CSSProperties}>
      <div className="snow" aria-hidden="true"><div /></div>
      <DepthGauge />
      <ol className="dive">
        {rows.map((r) => r.kind === "zone" ? (
          <li key={r.name} className="zone-mark" data-depth={r.depth}>
            <h2>{r.name}</h2>
            <p>Below {metres(r.depth)}. {r.note}</p>
          </li>
        ) : (
          <li key={r.a.id} className="animal" data-depth={r.depth} style={{
            "--x": LANES[r.i % LANES.length], "--w": `${size(r.a).toFixed(1)}rem`, "--ratio": r.a.width / r.a.height, "--water": water(r.depth),
            "--tint": Math.min(0.4, 0.14 + Math.log10(1 + r.depth) * 0.11).toFixed(2),
            "--light": (r.depth < 600 ? 1 : 1.25).toFixed(2),
            "--img": `url("${atlasUrl(r.a.image.replace("/v1/", ""))}")`, "--t": `${9 + (r.i * 5) % 7}s`, "--d": `${-(r.i * 3.7) % 9}s`,
          } as CSSProperties}>
            <Link href={speciesHref(r.a.id)}>
              <span className="body"><img src={atlasUrl(r.a.image.replace("/v1/", ""))} width={r.a.width} height={r.a.height} alt="" loading={r.i < 3 ? "eager" : "lazy"} decoding="async" /></span>
              <span className="tag">
                <b>{r.a.common_name ?? r.a.accepted_name}</b>
                {r.a.common_name ? <i>{r.a.accepted_name}</i> : null}
                <small>{metres(r.depth)}{r.a.illustration ? ", illustration" : ""}</small>
              </span>
            </Link>
          </li>
        ))}
      </ol>
    </section>
  );
}
