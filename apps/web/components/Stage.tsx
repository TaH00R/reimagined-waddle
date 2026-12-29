"use client";
import dynamic from "next/dynamic";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useRef, useState } from "react";
import { atlasUrl, REPO, STATIC } from "@/lib/paths";
import type { Asset, Job, Photo, Queue } from "@/lib/types";

const Viewer = dynamic(() => import("./Viewer"), { ssr: false, loading: () => <p className="stage-note">Loading the 3D viewer…</p> });

const STAGES: [Job["stage"], string][] = [
  ["queued", "Waiting for a worker"], ["retrieving", "Fetching the photo"], ["segmenting", "Finding the animal"],
  ["reconstructing", "Building the shape"], ["texturing", "Painting the surface"], ["exporting", "Packing the model"],
  ["validating", "Checking the model"],
];

const ERRORS: Record<string, string> = {
  subject_not_found: "No clear animal was found in this photo. Try another photo.",
  subject_not_separated: "The animal could not be separated from the background. Try another photo.",
  image_too_small: "This photo is too small to use.",
  image_too_large: "This photo is too large to process.",
  image_invalid: "This photo file could not be read.",
  source_unavailable: "Wikimedia Commons did not respond. Try again later.",
  source_changed: "This photo changed at its source since it was checked, so it was not used.",
  source_withdrawn: "This photo has been withdrawn.",
  gpu_out_of_memory: "The graphics card ran out of memory.",
  mesh_empty: "The model produced no shape from this photo. Try another photo.",
  mesh_invalid: "The result failed its quality checks and was discarded.",
  no_worker: "No reconstruction worker is set up.",
  generation_disabled: "Model generation is turned off on this site.",
  rate_limited: "Too many requests. Try again in a few seconds.",
  queue_full: "The queue is full. Try again later.",
};
const explain = (code?: string) => ERRORS[code ?? ""] ?? "The reconstruction failed. Try again later.";

const POOR: Partial<Record<NonNullable<Photo["suitability"]>, string>> = {
  cropped: "Part of the animal is cut off in this photo, so the model will probably be poor.",
  several: "This photo seems to show several animals or separate pieces, so the model will probably be poor.",
  unclear: "The animal is hard to pick out in this photo, so the model will probably be poor.",
  not_whole: "This photo doesn’t show one whole animal, so the model will probably be poor.",
  drawing: "This is a drawing, so the model will probably be poor.",
};

export const KINDS: Record<Asset["kind"], string> = {
  verified_scan: "Verified specimen scan", human_authored: "Human-authored model", ai_reconstruction: "AI reconstruction",
};

type Props = { taxonId: string; name: string; photos: Photo[]; assets: Asset[] };

export function Stage({ taxonId, name, photos, assets }: Props) {
  const router = useRouter();
  const [view, setView] = useState<"model" | "photo">(assets.length ? "model" : "photo");
  const [photo, setPhoto] = useState(photos[0]);
  const [assetId, setAssetId] = useState(assets[0]?.id);
  const [job, setJob] = useState<Job | null>(null);
  const [problem, setProblem] = useState<string | null>(null);
  const [queue, setQueue] = useState<Queue | null>(null);
  const [busy, setBusy] = useState(false);
  const events = useRef<EventSource | null>(null);
  const asset = assets.find((a) => a.id === assetId) ?? assets[0];
  const showModel = view === "model" && asset;
  const active = job && (job.status === "queued" || job.status === "running");

  const settle = useCallback((j: Job) => {
    setJob(j);
    if (j.status === "succeeded") {
      setAssetId(j.asset_id);
      setView("model");
      router.refresh();
    } else if (j.status === "failed") setProblem(explain(j.error_code));
  }, [router]);

  useEffect(() => () => events.current?.close(), []);

  async function start() {
    if (!photo) return;
    setProblem(null);
    setBusy(true);
    try {
      fetch("/atlas/queue").then((r) => (r.ok ? r.json() : null)).then(setQueue).catch(() => {});
      const res = await fetch(`/atlas/species/${encodeURIComponent(taxonId)}/reconstructions`, {
        method: "POST",
        headers: { "content-type": "application/json", "idempotency-key": crypto.randomUUID?.() ?? `${Date.now()}-${Math.random()}` },
        body: JSON.stringify({ media_ids: [photo.id] }),
      });
      const body = await res.json();
      if (!res.ok) return setProblem(ERRORS[body.error?.code] ?? body.error?.message ?? explain());
      const j = body as Job;
      settle(j);
      if (j.status !== "queued" && j.status !== "running") return;
      events.current?.close();
      const es = new EventSource(`/atlas/jobs/${j.id}/events`);
      events.current = es;
      es.addEventListener("job", (e) => {
        const next = JSON.parse(e.data) as Job;
        if (next.status !== "queued" && next.status !== "running") es.close();
        settle(next);
      });
      // Otherwise the browser reconnects by itself and gets the current state.
      es.onerror = () => { if (es.readyState === EventSource.CLOSED) setProblem("Lost contact with the atlas. Reload to see the result."); };
    } catch {
      setProblem("The atlas did not respond. Try again.");
    } finally {
      setBusy(false);
    }
  }

  async function cancel() {
    if (!job) return;
    const res = await fetch(`/atlas/jobs/${job.id}`, { method: "DELETE" }).catch(() => null);
    if (res?.ok) { events.current?.close(); setJob(await res.json()); }
  }

  const at = job ? STAGES.findIndex(([s]) => s === job.stage) : -1;
  return (
    <section className="stage" aria-label={`Images of ${name}`}>
      <div className="stage-view">
        {showModel ? (
          <Viewer key={asset.id} url={atlasUrl(`assets/${asset.id}/model.glb`)} name={name} onUnavailable={() => setView("photo")} />
        ) : photo ? (
          <img className="stage-photo" src={photo.thumb_url} alt={`Photograph of ${name}`} />
        ) : (
          <p className="stage-note">No openly licensed photo is available.</p>
        )}
      </div>
      <div className="stage-bar">
        <div className="tabs" role="group" aria-label="View">
          <button aria-pressed={!showModel} onClick={() => setView("photo")}>Photo</button>
          <button aria-pressed={!!showModel} disabled={!asset} onClick={() => setView("model")}>3D model</button>
        </div>
        {showModel ? (
          <p className="credit">
            <strong className="kind">{KINDS[asset.kind]}</strong>{" "}
            {asset.kind === "ai_reconstruction" ? "Made from one photo. Hidden sides are invented, so don’t use it to study anatomy. Not to scale. " : null}
            Based on{" "}
            {asset.sources.map((s) => <span key={s.record_id}><a href={s.url}>a photo by {s.attribution}</a>, {s.license}</span>)}.
          </p>
        ) : photo ? (
          <p className="credit"><strong className="kind">Photograph</strong> <a href={photo.page_url}>{photo.attribution}</a>, {photo.license}</p>
        ) : null}
      </div>

      {!showModel && photo ? (
        <div className="make">
          {photos.length > 1 ? (
            <div className="thumbs" role="group" aria-label="Choose a photo">
              {photos.map((p, i) => (
                <button key={p.id} aria-pressed={p.id === photo.id} disabled={!!active} onClick={() => { setPhoto(p); setProblem(null); }}>
                  <img src={p.thumb_url} alt={`Photo ${i + 1}`} loading="lazy" />
                </button>
              ))}
            </div>
          ) : null}
          {active ? (
            <div className="progress">
              <ol>
                {STAGES.map(([s, label], i) => (
                  <li key={s} data-state={i < at ? "done" : i === at ? "now" : "next"} aria-current={i === at ? "step" : undefined}>{label}</li>
                ))}
              </ol>
              {job.status === "queued" && queue && queue.workers_online === 0 ? <p>No worker is online. The job will start when one connects.</p> : null}
              <button onClick={cancel}>Cancel</button>
            </div>
          ) : STATIC ? (
            <p className="muted small">
              This is a read-only copy of the atlas. Building a model from a photo needs the full version, running on your own computer
              {REPO ? <>: <a href={REPO}>see how to run it</a></> : null}.
            </p>
          ) : (
            <div className="ask">
              <button className="primary" onClick={start} disabled={busy}>Build a 3D model from this photo</button>
              <p className="muted small">{POOR[photo.suitability ?? "ok"] ?? "Works best when the whole animal is visible from the side."}</p>
            </div>
          )}
        </div>
      ) : null}
      <p role="status" className="sr">{active ? STAGES[at]?.[1] : job?.status === "succeeded" ? "The 3D model is ready." : job?.status === "cancelled" ? "Cancelled." : ""}</p>
      {problem ? <p role="alert" className="problem">{problem}</p> : null}
    </section>
  );
}
