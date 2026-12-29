CREATE EXTENSION IF NOT EXISTS postgis;
CREATE EXTENSION IF NOT EXISTS pg_trgm;

CREATE TABLE source (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    provider     text NOT NULL,
    record_id    text NOT NULL,
    url          text NOT NULL,
    retrieved_at timestamptz NOT NULL,
    license      text NOT NULL,
    attribution  text NOT NULL,
    UNIQUE (provider, record_id)
);

CREATE TABLE taxon (
    id            text PRIMARY KEY,           -- "worms:<AphiaID>"
    accepted_name text NOT NULL,
    authority     text,
    rank          text NOT NULL,
    parent_id     text REFERENCES taxon (id),
    status        text NOT NULL CHECK (status = 'accepted'),
    body_group    text,                       -- editorial browse group, species only
    marine        boolean,                    -- NULL means the source does not say
    brackish      boolean,
    freshwater    boolean,
    extinct       boolean,
    external_ids  jsonb NOT NULL DEFAULT '{}',
    prominence    integer NOT NULL DEFAULT 0, -- Wikidata sitelinks; ordering only
    source_id     bigint NOT NULL REFERENCES source (id)
);
CREATE INDEX taxon_parent ON taxon (parent_id);
CREATE INDEX taxon_browse ON taxon (prominence DESC, id) WHERE rank = 'Species';

CREATE TABLE taxon_name (
    taxon_id  text NOT NULL REFERENCES taxon (id) ON DELETE CASCADE,
    name      text NOT NULL,
    language  text NOT NULL DEFAULT '',
    type      text NOT NULL CHECK (type IN ('accepted', 'synonym', 'vernacular')),
    source_id bigint NOT NULL REFERENCES source (id),
    PRIMARY KEY (taxon_id, type, language, name)
);
CREATE INDEX taxon_name_trgm ON taxon_name USING gin (lower(name) gin_trgm_ops);

-- One row per claim per source, so disagreements between sources are kept.
CREATE TABLE assertion (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    taxon_id    text NOT NULL REFERENCES taxon (id) ON DELETE CASCADE,
    predicate   text NOT NULL,
    value       text NOT NULL,
    unit        text,
    qualifiers  jsonb NOT NULL DEFAULT '{}',
    uncertainty text,
    source_id   bigint NOT NULL REFERENCES source (id)
);
CREATE INDEX assertion_taxon ON assertion (taxon_id, predicate);

CREATE TABLE occurrence (
    taxon_id                 text NOT NULL REFERENCES taxon (id) ON DELETE CASCADE,
    record_id                text NOT NULL,
    location                 geography(Point, 4326) NOT NULL, -- rounded to 0.1 degree
    coordinate_uncertainty_m double precision,
    depth_m                  double precision,
    event_date               text,
    source_id                bigint NOT NULL REFERENCES source (id),
    PRIMARY KEY (taxon_id, record_id)
);

CREATE TABLE media (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    taxon_id     text NOT NULL REFERENCES taxon (id) ON DELETE CASCADE,
    title        text NOT NULL,
    sha1         text NOT NULL,               -- of the original file, published by the source
    sha256       text,                        -- of the thumbnail the worker used, set on first download
    uri          text NOT NULL,
    thumb_uri    text NOT NULL,
    width        integer NOT NULL,
    height       integer NOT NULL,
    bytes        bigint NOT NULL,
    mime         text NOT NULL,
    license      text NOT NULL,
    attribution  text NOT NULL,
    viewpoint    text,
    specimen_id  text,
    position     integer NOT NULL DEFAULT 0,
    withdrawn_at timestamptz,
    source_id    bigint NOT NULL REFERENCES source (id),
    UNIQUE (taxon_id, sha1)
);

CREATE TABLE asset (
    id               text PRIMARY KEY,
    taxon_id         text NOT NULL REFERENCES taxon (id),
    kind             text NOT NULL CHECK (kind IN ('verified_scan', 'human_authored', 'ai_reconstruction')),
    format           text NOT NULL CHECK (format = 'glb'),
    input_ids        bigint[] NOT NULL,
    provenance       jsonb NOT NULL,          -- license and source snapshot at creation
    model_version    text NOT NULL,
    pipeline_version text NOT NULL,
    cache_key        text NOT NULL,
    status           text NOT NULL CHECK (status IN ('ready', 'deleted')),
    uri              text NOT NULL,           -- path relative to ASSET_ROOT
    sha256           text NOT NULL,
    bytes            bigint NOT NULL,
    metrics          jsonb NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX asset_cache ON asset (cache_key) WHERE status = 'ready';
CREATE INDEX asset_taxon ON asset (taxon_id) WHERE status = 'ready';

CREATE TABLE job (
    id               text PRIMARY KEY,
    taxon_id         text NOT NULL REFERENCES taxon (id),
    media_id         bigint NOT NULL REFERENCES media (id),
    cache_key        text NOT NULL,
    model_version    text NOT NULL,
    pipeline_version text NOT NULL,
    idempotency_key  text UNIQUE,
    status           text NOT NULL DEFAULT 'queued'
                     CHECK (status IN ('queued', 'running', 'succeeded', 'failed', 'cancelled')),
    stage            text NOT NULL DEFAULT 'queued',
    attempts         integer NOT NULL DEFAULT 0,
    max_attempts     integer NOT NULL,
    run_after        timestamptz NOT NULL DEFAULT now(),
    lease_owner      text,
    lease_until      timestamptz,
    error_code       text,
    asset_id         text REFERENCES asset (id),
    created_at       timestamptz NOT NULL DEFAULT now(),
    started_at       timestamptz,
    finished_at      timestamptz,
    CHECK (status <> 'succeeded' OR (asset_id IS NOT NULL AND stage = 'complete')),
    CHECK (status <> 'failed' OR (error_code IS NOT NULL AND stage = 'failed'))
);
CREATE UNIQUE INDEX job_active_cache ON job (cache_key) WHERE status IN ('queued', 'running');
CREATE INDEX job_claim ON job (created_at) WHERE status IN ('queued', 'running');

CREATE TABLE worker (
    id               text PRIMARY KEY,
    model_version    text NOT NULL,
    pipeline_version text NOT NULL,
    device           text NOT NULL,
    last_seen        timestamptz NOT NULL DEFAULT now()
);
