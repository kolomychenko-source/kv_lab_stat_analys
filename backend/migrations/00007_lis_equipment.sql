-- +goose Up
-- Справочник приборов ЛИС (get_lis_equipment) и фильтр по прибору (параметр EquipmentId KVAPI)

INSERT INTO system_settings (key, value, is_secret) VALUES
    ('lis_equipment_method', 'get_lis_equipment', FALSE),
    ('lis_equipment_param', 'id', FALSE)   -- что передавать в EquipmentId: id | code
ON CONFLICT (key) DO NOTHING;

-- Прибор, выбранный при создании отчёта (NULL = все приборы)
ALTER TABLE reports ADD COLUMN equipment_id   BIGINT NULL;
ALTER TABLE reports ADD COLUMN equipment_code TEXT NOT NULL DEFAULT '';
ALTER TABLE reports ADD COLUMN equipment_name TEXT NOT NULL DEFAULT '';
CREATE INDEX reports_equipment_idx ON reports (equipment_id) WHERE equipment_id IS NOT NULL;

-- Прибор исследования РИ (analyzer хранит его название; NULL = все, по каждому отдельно)
ALTER TABLE ri_studies ADD COLUMN equipment_id   BIGINT NULL;
ALTER TABLE ri_studies ADD COLUMN equipment_code TEXT NOT NULL DEFAULT '';
CREATE INDEX ri_studies_equipment_idx ON ri_studies (equipment_id) WHERE equipment_id IS NOT NULL;

-- Новый вид события в статистике запросов: справочник приборов ЛИС
ALTER TABLE query_events DROP CONSTRAINT IF EXISTS query_events_kind_check;
ALTER TABLE query_events ADD CONSTRAINT query_events_kind_check
    CHECK (kind IN ('lis_stats', 'lis_tests', 'lis_equipment', 'report_build', 'report_rerun', 'compare', 'trend', 'schedule', 'ri_study'));

-- +goose Down
DELETE FROM query_events WHERE kind = 'lis_equipment';
ALTER TABLE query_events DROP CONSTRAINT IF EXISTS query_events_kind_check;
ALTER TABLE query_events ADD CONSTRAINT query_events_kind_check
    CHECK (kind IN ('lis_stats', 'lis_tests', 'report_build', 'report_rerun', 'compare', 'trend', 'schedule', 'ri_study'));
DROP INDEX IF EXISTS ri_studies_equipment_idx;
ALTER TABLE ri_studies DROP COLUMN IF EXISTS equipment_code;
ALTER TABLE ri_studies DROP COLUMN IF EXISTS equipment_id;
DROP INDEX IF EXISTS reports_equipment_idx;
ALTER TABLE reports DROP COLUMN IF EXISTS equipment_name;
ALTER TABLE reports DROP COLUMN IF EXISTS equipment_code;
ALTER TABLE reports DROP COLUMN IF EXISTS equipment_id;
DELETE FROM system_settings WHERE key IN ('lis_equipment_method', 'lis_equipment_param');
