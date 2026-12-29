// Colour of the water by depth. Red light goes first, then everything.
const STOPS: [number, [number, number, number]][] = [
  [0, [34, 124, 152]], [20, [22, 102, 137]], [60, [14, 78, 116]], [200, [8, 48, 82]], [500, [5, 28, 52]], [1000, [3, 15, 30]], [4000, [2, 8, 17]],
];

export function water(depth: number): string {
  const i = Math.max(1, STOPS.findIndex(([d]) => d >= depth));
  const [d0, a] = STOPS[depth >= 4000 ? STOPS.length - 2 : i - 1]!;
  const [d1, b] = STOPS[depth >= 4000 ? STOPS.length - 1 : i]!;
  const t = Math.min(1, Math.max(0, (depth - d0) / (d1 - d0)));
  return `rgb(${a.map((c, k) => Math.round(c + (b[k]! - c) * t)).join(" ")})`;
}

export const zoneAt = (d: number) => (d < 200 ? "Sunlight zone" : d < 1000 ? "Twilight zone" : "Midnight zone");
