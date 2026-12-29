import { geoEqualEarth } from "d3-geo";
import { BASE } from "@/lib/paths";
import type { Occurrences } from "@/lib/types";

const W = 960, H = 468;
// scripts/world.mjs draws the background with this projection.
const projection = geoEqualEarth().fitSize([W, H], { type: "Sphere" });

export function OccurrenceMap({ data, name }: { data: Occurrences; name: string }) {
  const seen = new Set<string>();
  const dots = data.points.flatMap((p) => {
    const xy = projection([p.lon, p.lat]);
    if (!xy) return [];
    const k = xy.map((n) => n.toFixed(1)).join(",");
    if (seen.has(k)) return [];
    seen.add(k);
    return [xy];
  });
  return (
    <svg className="map" viewBox={`0 0 ${W} ${H}`} role="img" aria-label={`World map with ${data.points.length} documented records of ${name}`}>
      <image href={`${BASE}/world.svg`} width={W} height={H} />
      {dots.map(([x, y], i) => <circle key={i} cx={x!.toFixed(1)} cy={y!.toFixed(1)} r="4.5" />)}
    </svg>
  );
}
