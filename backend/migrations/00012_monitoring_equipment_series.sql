-- +goose Up
-- Серии мониторинга по анализаторам: при «все анализаторы» результаты разных приборов не смешиваются —
-- каждая серия (пол × возрастная группа × прибор) считается отдельно. equipment_id = NULL —
-- сводная строка по всем приборам (справочно; тревоги только если приборы в данных ЛИС не указаны).

ALTER TABLE monitoring_daily_stats ADD COLUMN equipment_id BIGINT;
ALTER TABLE monitoring_daily_stats ADD COLUMN equipment_name TEXT NOT NULL DEFAULT '';
ALTER TABLE monitoring_alerts ADD COLUMN equipment_id BIGINT;
ALTER TABLE monitoring_alerts ADD COLUMN equipment_name TEXT NOT NULL DEFAULT '';
ALTER TABLE monitoring_raw_values ADD COLUMN equipment_id BIGINT;
ALTER TABLE monitoring_raw_values ADD COLUMN equipment_name TEXT NOT NULL DEFAULT '';

-- Конфигурации с фиксированным прибором: прежние строки относятся к этому прибору.
UPDATE monitoring_daily_stats d SET equipment_id = c.equipment_id
    FROM monitoring_configs c WHERE c.id = d.config_id AND c.equipment_id IS NOT NULL;
UPDATE monitoring_alerts a SET equipment_id = c.equipment_id
    FROM monitoring_configs c WHERE c.id = a.config_id AND c.equipment_id IS NOT NULL;
UPDATE monitoring_raw_values r SET equipment_id = c.equipment_id
    FROM monitoring_configs c WHERE c.id = r.config_id AND c.equipment_id IS NOT NULL;

DROP INDEX IF EXISTS monitoring_daily_stats_uniq;
CREATE UNIQUE INDEX monitoring_daily_stats_uniq
    ON monitoring_daily_stats (config_id, stat_date, sex, (COALESCE(age_range_id, -1)), (COALESCE(equipment_id, -1)));
CREATE INDEX monitoring_daily_stats_cfg_eq_idx ON monitoring_daily_stats (config_id, equipment_id, stat_date);
CREATE INDEX monitoring_alerts_cfg_eq_idx ON monitoring_alerts (config_id, equipment_id, stat_date DESC);
CREATE INDEX monitoring_raw_cfg_eq_idx ON monitoring_raw_values (config_id, equipment_id, stat_date);

-- Базовая линия (μ0/σ) на серию: у каждого прибора, пола и возрастной группы своя.
CREATE TABLE monitoring_baselines (
    id             BIGSERIAL PRIMARY KEY,
    config_id      INTEGER NOT NULL REFERENCES monitoring_configs(id) ON DELETE CASCADE,
    sex            TEXT NOT NULL,           -- M или F
    age_range_id   BIGINT,                  -- NULL = все выбранные возрастные группы
    equipment_id   BIGINT,                  -- NULL = сводно по всем приборам
    equipment_name TEXT NOT NULL DEFAULT '',
    baseline_start DATE NOT NULL,
    baseline_end   DATE NOT NULL,
    target         NUMERIC NOT NULL,        -- μ0
    sigma          NUMERIC NOT NULL,        -- σ суточных медиан
    days           INTEGER NOT NULL DEFAULT 0,
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX monitoring_baselines_uniq
    ON monitoring_baselines (config_id, sex, (COALESCE(age_range_id, -1)), (COALESCE(equipment_id, -1)));

-- Перенос прежней базовой линии конфигурации (сводной) в серии по полу.
INSERT INTO monitoring_baselines (config_id, sex, age_range_id, equipment_id, baseline_start, baseline_end, target, sigma)
SELECT c.id, s.sex, NULL, c.equipment_id, c.baseline_start, c.baseline_end, c.baseline_target, c.baseline_sigma
FROM monitoring_configs c
CROSS JOIN (VALUES ('M'), ('F')) AS s(sex)
WHERE c.baseline_target IS NOT NULL AND c.baseline_sigma > 0 AND c.baseline_start IS NOT NULL AND c.baseline_end IS NOT NULL
  AND (c.sex = 'both' OR c.sex = s.sex);

-- +goose Down
DROP TABLE IF EXISTS monitoring_baselines;
DROP INDEX IF EXISTS monitoring_raw_cfg_eq_idx;
DROP INDEX IF EXISTS monitoring_alerts_cfg_eq_idx;
DROP INDEX IF EXISTS monitoring_daily_stats_cfg_eq_idx;
DROP INDEX IF EXISTS monitoring_daily_stats_uniq;
-- Строки отдельных приборов при «все анализаторы» не имеют аналога в прежней схеме — удаляются.
DELETE FROM monitoring_daily_stats d USING monitoring_configs c
    WHERE c.id = d.config_id AND d.equipment_id IS NOT NULL AND c.equipment_id IS NULL;
DELETE FROM monitoring_alerts a USING monitoring_configs c
    WHERE c.id = a.config_id AND a.equipment_id IS NOT NULL AND c.equipment_id IS NULL;
DELETE FROM monitoring_raw_values r USING monitoring_configs c
    WHERE c.id = r.config_id AND r.equipment_id IS NOT NULL AND c.equipment_id IS NULL;
CREATE UNIQUE INDEX monitoring_daily_stats_uniq
    ON monitoring_daily_stats (config_id, stat_date, sex, (COALESCE(age_range_id, -1)));
ALTER TABLE monitoring_raw_values DROP COLUMN IF EXISTS equipment_name;
ALTER TABLE monitoring_raw_values DROP COLUMN IF EXISTS equipment_id;
ALTER TABLE monitoring_alerts DROP COLUMN IF EXISTS equipment_name;
ALTER TABLE monitoring_alerts DROP COLUMN IF EXISTS equipment_id;
ALTER TABLE monitoring_daily_stats DROP COLUMN IF EXISTS equipment_name;
ALTER TABLE monitoring_daily_stats DROP COLUMN IF EXISTS equipment_id;
