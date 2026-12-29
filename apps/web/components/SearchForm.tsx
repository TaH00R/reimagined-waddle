import { BASE, STATIC } from "@/lib/paths";

export function SearchForm({ q = "", large = false }: { q?: string; large?: boolean }) {
  return (
    <form action={`${BASE}/species${STATIC ? "/" : ""}`} role="search" className={large ? "search large" : "search"}>
      <label htmlFor="q" className="sr">Search by common name, scientific name, synonym or group</label>
      <input id="q" name="q" type="search" defaultValue={q} maxLength={60} placeholder="Common name, scientific name or family" autoComplete="off" />
      <button>Search</button>
    </form>
  );
}
