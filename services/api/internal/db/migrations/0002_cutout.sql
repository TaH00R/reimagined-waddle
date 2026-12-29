-- Background-free versions of photos, shown in the ocean page.
CREATE TABLE cutout (
    media_id bigint PRIMARY KEY REFERENCES media (id) ON DELETE CASCADE,
    uri      text NOT NULL,   -- path relative to ASSET_ROOT
    width    integer NOT NULL,
    height   integer NOT NULL
);
