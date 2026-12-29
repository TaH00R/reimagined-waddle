// Draws public/world.svg, the background shared by every occurrence map.
// The projection must match components/OccurrenceMap.tsx.
import { readFileSync, writeFileSync } from "node:fs";
import { geoEqualEarth, geoGraticule10, geoPath } from "d3-geo";
import { feature } from "topojson-client";

const topo = JSON.parse(readFileSync(new URL("../node_modules/world-atlas/land-110m.json", import.meta.url)));
const path = geoPath(geoEqualEarth().fitSize([960, 468], { type: "Sphere" })).digits(1);
writeFileSync(new URL("../public/world.svg", import.meta.url), `<svg xmlns="http://www.w3.org/2000/svg" width="960" height="468" viewBox="0 0 960 468">
<path fill="#071d30" d="${path({ type: "Sphere" })}"/>
<path fill="none" stroke="#133a54" stroke-width=".6" d="${path(geoGraticule10())}"/>
<path fill="#2a5169" d="${path(feature(topo, topo.objects.land))}"/>
</svg>
`);
