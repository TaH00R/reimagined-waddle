-- Whether a photo is likely to make a usable model. NULL means not screened.
ALTER TABLE media ADD COLUMN suitability text
    CHECK (suitability IN ('ok', 'cropped', 'several', 'unclear', 'not_whole', 'drawing'));
ALTER TABLE media ADD COLUMN screening jsonb;
