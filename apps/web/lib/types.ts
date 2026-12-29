export type Photo = {
  id: number; title: string; url: string; thumb_url: string; page_url: string;
  width: number; height: number; license: string; attribution: string;
  suitability: "ok" | "cropped" | "several" | "unclear" | "not_whole" | "drawing" | null;
};

export type Species = {
  id: string; accepted_name: string; common_name: string | null; group: string;
  marine: boolean | null; brackish: boolean | null; freshwater: boolean | null;
  iucn_category: string | null; photo: Photo | null; has_model: boolean; matched_name: string | null;
};

export type SpeciesList = { items: Species[]; total: number; next_cursor: string | null };
export type Facets = { species: number; models: number; groups: { name: string; count: number }[] };

export type Source = {
  provider: string; record_id: string; url: string; license: string; attribution: string; retrieved_at: string;
};

export type Assertion = {
  predicate: "description" | "body_size" | "iucn_category" | "functional_group" | "feeding";
  value: string; unit: string | null; qualifiers: Record<string, string>; uncertainty: string | null; source: Source;
};

export type SpeciesDetail = {
  species: Species;
  detail: {
    authority: string | null; extinct: boolean | null; external_ids: Record<string, string>; source: Source;
    lineage: { id: string; name: string; rank: string }[];
    names: { name: string; language: string; type: "accepted" | "synonym" | "vernacular" }[];
    assertions: Assertion[]; photos: Photo[];
    recorded_depth: { min: number; max: number; records: number; unit: string } | null;
  };
};

export type Occurrences = {
  coordinate_precision_degrees: number; note: string;
  points: { lon: number; lat: number; depth_m: number | null; date: string | null; source_id: number }[];
  sources: Record<string, Source>;
};

export type Asset = {
  id: string; taxon_id: string; kind: "verified_scan" | "human_authored" | "ai_reconstruction"; format: "glb";
  model_version: string; pipeline_version: string; license: string;
  sources: { record_id: string; license: string; attribution: string; url?: string }[];
  metrics: { faces?: number; silhouette_iou?: number; mask_border_contact?: number; total_seconds?: number; device?: string };
  bytes: number; created_at: string; url: string;
};

export type Job = {
  id: string; taxon_id: string; status: "queued" | "running" | "succeeded" | "failed" | "cancelled";
  stage: "queued" | "retrieving" | "segmenting" | "reconstructing" | "texturing" | "exporting" | "validating" | "complete" | "failed" | "cancelled";
  asset_id?: string; error_code?: string;
};

export type Queue = { queued: number; running: number; workers_online: number; finished: { count: number; p50_seconds: number | null } };

export type OceanAnimal = {
  id: string; accepted_name: string; common_name: string | null; depth_m: number; records: number; length_m: number | null;
  image: string; width: number; height: number; illustration: boolean; license: string; attribution: string; page_url: string;
};
