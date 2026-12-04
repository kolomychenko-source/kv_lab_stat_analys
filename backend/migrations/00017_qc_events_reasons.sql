-- +goose Up
-- Этап 13.5: реестр событий лаборатории для карт Леви-Дженнингса и причины исключения точек контроля.

-- Новые виды событий (дата и время события — event_at).
ALTER TABLE monitoring_events DROP CONSTRAINT IF EXISTS monitoring_events_event_type_check;
ALTER TABLE monitoring_events ADD CONSTRAINT monitoring_events_event_type_check CHECK (event_type IN (
    'calibration', 'reagent_lot', 'calibrator_lot', 'control_lot', 'reagent_open', 'qc', 'maintenance', 'repair',
    'part_replace', 'software_update', 'environment', 'baseline_reset', 'other'));
-- Событие может относиться ко всему прибору (ремонт, ТО, обновление ПО) — без кода теста.
ALTER TABLE monitoring_events DROP CONSTRAINT IF EXISTS monitoring_events_check;
ALTER TABLE monitoring_events ADD CONSTRAINT monitoring_events_check
    CHECK (config_id IS NOT NULL OR test_code IS NOT NULL OR equipment_id IS NOT NULL);
CREATE INDEX IF NOT EXISTS monitoring_events_eq_idx ON monitoring_events (equipment_id, event_date) WHERE test_code IS NULL;

-- Причина исключения точки контроля (сама точка и флаг IsRemoved приходят из ЛИС и перезаписываются при загрузке,
-- поэтому причина хранится отдельно).
CREATE TABLE qc_point_reasons (
    point_id    BIGINT PRIMARY KEY,
    reason      TEXT NOT NULL,          -- машинный код причины
    comment     TEXT NOT NULL DEFAULT '',
    updated_by  BIGINT REFERENCES users(id) ON DELETE SET NULL,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE IF EXISTS qc_point_reasons;
DROP INDEX IF EXISTS monitoring_events_eq_idx;
DELETE FROM monitoring_events WHERE test_code IS NULL AND config_id IS NULL;
ALTER TABLE monitoring_events DROP CONSTRAINT IF EXISTS monitoring_events_check;
ALTER TABLE monitoring_events ADD CONSTRAINT monitoring_events_check CHECK (config_id IS NOT NULL OR test_code IS NOT NULL);
UPDATE monitoring_events SET event_type = 'reagent_lot' WHERE event_type IN ('calibrator_lot', 'control_lot', 'reagent_open');
UPDATE monitoring_events SET event_type = 'maintenance' WHERE event_type IN ('repair', 'part_replace', 'software_update');
UPDATE monitoring_events SET event_type = 'other' WHERE event_type = 'environment';
ALTER TABLE monitoring_events DROP CONSTRAINT IF EXISTS monitoring_events_event_type_check;
ALTER TABLE monitoring_events ADD CONSTRAINT monitoring_events_event_type_check
    CHECK (event_type IN ('calibration', 'reagent_lot', 'qc', 'maintenance', 'baseline_reset', 'other'));
