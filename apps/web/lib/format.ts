import type { Species } from "./types";

export const displayName = (s: Species) =>
  s.common_name ? s.common_name.charAt(0).toUpperCase() + s.common_name.slice(1) : s.accepted_name;

export function habitats(s: Species): string {
  const known = (["marine", "brackish", "freshwater"] as const).filter((h) => s[h]);
  return known.length ? known.join(", ") : "Unknown";
}

export const metres = (n: number) => `${Math.round(n).toLocaleString("en")} m`;

const UNITS: Record<string, number> = { mm: 0.001, cm: 0.01, m: 1 };

/** Largest sourced body length in metres, or null when no source gives one. */
export function maxLength(sizes: { value: string; unit: string | null; qualifiers: Record<string, string> }[]): number | null {
  const m = sizes
    .filter((s) => s.qualifiers.dimension === "length" && s.unit && UNITS[s.unit])
    .map((s) => Number(s.value) * UNITS[s.unit!]!)
    .filter((n) => n > 0);
  return m.length ? Math.max(...m) : null;
}
