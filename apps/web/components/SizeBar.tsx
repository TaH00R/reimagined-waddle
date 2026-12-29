import type { Assertion } from "@/lib/types";

const DIVER = 1.7;

/** Sourced maximum length beside a 1.7 m person. */
export function SizeBar({ length, name }: { length: number; name: string }) {
  const max = Math.max(length, DIVER);
  const text = length >= 1 ? `${length.toFixed(1)} m` : `${(length * 100).toFixed(length < 0.1 ? 1 : 0)} cm`;
  return (
    <div className="size" role="img" aria-label={`${name}: up to ${text} long, compared with a person 1.7 metres tall`}>
      <div><span style={{ width: `${Math.max(0.4, (length / max) * 100)}%` }} /> <b>{text}</b> animal</div>
      <div><span className="ref" style={{ width: `${(DIVER / max) * 100}%` }} /> <b>1.7 m</b> person</div>
    </div>
  );
}

export function sizeLabel(a: Assertion) {
  const q = a.qualifiers;
  return [`${a.value} ${a.unit}`, [q.type, q.dimension].filter(Boolean).join(" "), q.sex, q.stage].filter(Boolean).join(", ");
}
