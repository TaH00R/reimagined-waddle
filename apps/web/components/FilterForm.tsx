"use client";
import Form from "next/form";

const CONSERVATION = [
  ["critically-endangered", "Critically endangered"], ["endangered", "Endangered"], ["vulnerable", "Vulnerable"],
  ["near-threatened", "Near threatened"], ["least-concern", "Least concern"], ["data-deficient", "Data deficient"],
];
const DEPTHS = [["", "", "Any depth"], ["0", "200", "0 to 200 m"], ["200", "1000", "200 to 1,000 m"], ["1000", "11000", "Below 1,000 m"]];

type Props = { values: Record<string, string>; groups: { name: string; count: number }[] };

/** A plain GET form, so it works before (or without) JavaScript. */
export function FilterForm({ values, groups }: Props) {
  const submit = (e: React.ChangeEvent<HTMLSelectElement | HTMLInputElement>) => e.currentTarget.form?.requestSubmit();
  const depth = DEPTHS.findIndex(([a, b]) => a === (values.min_depth ?? "") && b === (values.max_depth ?? ""));
  return (
    <Form action="/species" className="filters" role="search">
      <div className="f-search">
        <label htmlFor="q">Search</label>
        <input id="q" name="q" type="search" defaultValue={values.q} maxLength={60} placeholder="Common name, scientific name or family" />
      </div>
      <div>
        <label htmlFor="group">Kind of animal</label>
        <select id="group" name="group" defaultValue={values.group ?? ""} onChange={submit}>
          <option value="">All kinds</option>
          {groups.map((g) => <option key={g.name} value={g.name}>{g.name} ({g.count})</option>)}
        </select>
      </div>
      <div>
        <label htmlFor="habitat">Water</label>
        <select id="habitat" name="habitat" defaultValue={values.habitat ?? ""} onChange={submit}>
          <option value="">Any water</option>
          <option value="marine">Marine</option>
          <option value="brackish">Brackish</option>
          <option value="freshwater">Freshwater</option>
        </select>
      </div>
      <div>
        <label htmlFor="depth">Recorded depth</label>
        <select id="depth" defaultValue={depth} onChange={(e) => {
          const [min = "", max = ""] = DEPTHS[Number(e.currentTarget.value)] ?? [];
          const f = e.currentTarget.form!;
          (f.elements.namedItem("min_depth") as HTMLInputElement).value = min;
          (f.elements.namedItem("max_depth") as HTMLInputElement).value = max;
          f.requestSubmit();
        }}>
          {DEPTHS.map((d, i) => <option key={i} value={i}>{d[2]}</option>)}
        </select>
        <input type="hidden" name="min_depth" defaultValue={values.min_depth} />
        <input type="hidden" name="max_depth" defaultValue={values.max_depth} />
      </div>
      <div>
        <label htmlFor="conservation">Red List category</label>
        <select id="conservation" name="conservation" defaultValue={values.conservation ?? ""} onChange={submit}>
          <option value="">Any category</option>
          {CONSERVATION.map(([v, l]) => <option key={v} value={v}>{l}</option>)}
        </select>
      </div>
      <label className="f-check">
        <input type="checkbox" name="has_model" value="true" defaultChecked={values.has_model === "true"} onChange={submit} /> Has a 3D model
      </label>
      <button>Search</button>
    </Form>
  );
}
