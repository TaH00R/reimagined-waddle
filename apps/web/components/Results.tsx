import Link from "next/link";
import { displayName, habitats } from "@/lib/format";
import { speciesHref } from "@/lib/paths";
import type { Species } from "@/lib/types";

/** Names why a species matched, unless the visible names already show it. */
function alias(s: Species, query: string) {
  const shown = [s.common_name, s.accepted_name, s.group].map((n) => n?.toLowerCase());
  const hit = s.matched_name?.toLowerCase();
  return hit && !shown.some((n) => n?.includes(query) || n === hit) ? s.matched_name : null;
}

export function Results({ items, query }: { items: Species[]; query: string }) {
  return (
    <ul className="results">
      {items.map((s) => (
        <li key={s.id}>
          <Link href={speciesHref(s.id)} prefetch={false}>
            {s.photo ? <img src={s.photo.thumb_url} alt="" loading="lazy" decoding="async" /> : <span className="nophoto">No photo</span>}
            <span className="r-name">{displayName(s)}</span>
            <i>{s.accepted_name}</i>
            <span className="r-meta">
              {habitats(s)}
              {s.has_model ? <b>3D</b> : null}
            </span>
            {alias(s, query) ? <span className="r-meta">Also called {alias(s, query)}</span> : null}
          </Link>
        </li>
      ))}
    </ul>
  );
}
