import "server-only";
import { STATIC } from "./paths";
import type { Asset, Facets, Occurrences, OceanAnimal, SpeciesDetail, SpeciesList } from "./types";

export const API = process.env.API_URL ?? "http://127.0.0.1:8080";

async function get<T>(path: string): Promise<T | null> {
  const res = await fetch(API + path, { cache: STATIC ? "force-cache" : "no-store", signal: AbortSignal.timeout(10_000) });
  if (res.status === 404 || res.status === 400) return null;
  if (!res.ok) throw new Error(`Atlas API ${res.status} for ${path}`);
  return res.json();
}

const enc = encodeURIComponent;

export const listSpecies = (q: URLSearchParams) => get<SpeciesList>(`/v1/species?${q}`);
export const getOcean = () => get<{ animals: OceanAnimal[] }>("/v1/ocean");
export const getFacets = () => get<Facets>("/v1/facets");
export const getSpecies = (id: string) => get<SpeciesDetail>(`/v1/species/${enc(id)}`);
export const getOccurrences = (id: string) => get<Occurrences>(`/v1/species/${enc(id)}/occurrences`);
export const getAssets = (id: string) => get<{ items: Asset[] }>(`/v1/species/${enc(id)}/assets`);
