-- +goose Up
-- Номер пробы и единица измерения результата пациента (для списка «Результаты без подтверждения» на дашборде).
-- KVAPI пока не передаёт номер пробы: колонка заполняется, когда в values появится одно из полей
-- sampleNo / sampleNumber / barcode / requestNo / requestNumber / folderNo / sample_no.
ALTER TABLE monitoring_raw_values ADD COLUMN IF NOT EXISTS sample_no TEXT NULL;
ALTER TABLE monitoring_raw_values ADD COLUMN IF NOT EXISTS unit TEXT NULL;

-- +goose Down
ALTER TABLE monitoring_raw_values DROP COLUMN IF EXISTS unit;
ALTER TABLE monitoring_raw_values DROP COLUMN IF EXISTS sample_no;
