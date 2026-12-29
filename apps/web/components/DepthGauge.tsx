"use client";
import { useEffect, useRef } from "react";
import { zoneAt } from "@/lib/water";

/** Shows the depth at the middle of the screen, read between neighbouring animals. */
export function DepthGauge() {
  const box = useRef<HTMLDivElement>(null);
  const num = useRef<HTMLElement>(null);
  const zone = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    // Held here because React clears the refs before a pending frame runs.
    const el = box.current!, numEl = num.current!, zoneEl = zone.current!;
    let live = true;
    const ocean = el.closest(".ocean") as HTMLElement;
    let marks: { y: number; d: number }[] = [];
    let frame = 0;
    const measure = () => {
      const top = ocean.getBoundingClientRect().top + scrollY;
      marks = [{ y: top, d: 0 }];
      ocean.querySelectorAll<HTMLElement>("[data-depth]").forEach((n) => {
        const r = n.getBoundingClientRect();
        const y = r.top + scrollY + r.height / 2;
        if (y > marks.at(-1)!.y) marks.push({ y, d: Number(n.dataset.depth) });
      });
      draw();
    };
    const draw = () => {
      frame = 0;
      if (!live) return;
      const y = scrollY + innerHeight / 2;
      const i = marks.findIndex((m) => m.y > y);
      const a = marks[i < 0 ? marks.length - 1 : Math.max(0, i - 1)]!;
      const b = marks[i < 0 ? marks.length - 1 : i]!;
      const d = b.y > a.y ? a.d + (b.d - a.d) * Math.max(0, (y - a.y) / (b.y - a.y)) : b.d;
      numEl.textContent = `${Math.round(d).toLocaleString("en")} m`;
      zoneEl.textContent = zoneAt(d);
      const r = ocean.getBoundingClientRect();
      el.dataset.on = String(r.top < innerHeight * 0.5 && r.bottom > innerHeight * 0.5);
    };
    const onScroll = () => { frame ||= requestAnimationFrame(draw); };
    const ro = new ResizeObserver(measure);
    ro.observe(ocean);
    addEventListener("scroll", onScroll, { passive: true });
    return () => { live = false; ro.disconnect(); removeEventListener("scroll", onScroll); cancelAnimationFrame(frame); };
  }, []);
  // Each animal's own depth is in its label, so this is only for sighted scrolling.
  return <div className="gauge" ref={box} aria-hidden="true"><b ref={num}>0 m</b><span ref={zone}>Sunlight zone</span></div>;
}
