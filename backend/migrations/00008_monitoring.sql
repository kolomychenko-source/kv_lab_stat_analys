-- +goose Up
-- Мониторинг PBRTQC (Patient-Based Real-Time Quality Control): конфигурации, суточная статистика,
-- тревоги EWMA/CUSUM/тренд и события (калибровка, новый лот, постановка контроля и т.д.).

CREATE TABLE monitoring_configs (
    id              SERIAL PRIMARY KEY,
    test_code       TEXT NOT NULL,
    sex             TEXT NOT NULL DEFAULT 'both' CHECK (sex IN ('M', 'F', 'both')),
    age_range_ids   BIGINT[],                        -- NULL/пусто = все возрастные группы
    ewma_lambda     NUMERIC(4,2) NOT NULL DEFAULT 0.20,
    cusum_k         NUMERIC(4,2) NOT NULL DEFAULT 0.50,
    cusum_h         NUMERIC(4,2) NOT NULL DEFAULT 5.00,
    min_n           INTEGER NOT NULL DEFAULT 20,     -- минимум результатов за сутки для надёжной статистики
    baseline_start  DATE,
    baseline_end    DATE,
    baseline_target NUMERIC,                         -- μ0 (целевая медиана)
    baseline_sigma  NUMERIC,                         -- σ суточных медиан
    active          BOOLEAN NOT NULL DEFAULT TRUE,
    equipment_id    BIGINT,                          -- необязательный фильтр по прибору (числовой id ЛИС)
    created_by      BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX monitoring_configs_test_idx ON monitoring_configs (test_code);

CREATE TABLE monitoring_daily_stats (
    id              BIGSERIAL PRIMARY KEY,
    config_id       INTEGER NOT NULL REFERENCES monitoring_configs(id) ON DELETE CASCADE,
    stat_date       DATE NOT NULL,
    sex             TEXT NOT NULL,
    age_range_id    BIGINT,             -- NULL = «все группы агрегированно»
    n               INTEGER NOT NULL,
    mean_val        NUMERIC,
    median_val      NUMERIC,
    trimmed_mean    NUMERIC,            -- усечённое среднее (отброс по 5% с каждого хвоста)
    sd_val          NUMERIC,
    iqr_val         NUMERIC,
    p10             NUMERIC,
    p25             NUMERIC,
    p75             NUMERIC,
    p90             NUMERIC,
    val_min         NUMERIC,
    val_max         NUMERIC,
    ewma            NUMERIC,
    cusum_pos       NUMERIC NOT NULL DEFAULT 0,
    cusum_neg       NUMERIC NOT NULL DEFAULT 0,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- Уникальность точки серии; NULL возрастной группы приравнивается к -1 (выражение в индексе,
-- т.к. в табличном UNIQUE выражения недопустимы).
CREATE UNIQUE INDEX monitoring_daily_stats_uniq
    ON monitoring_daily_stats (config_id, stat_date, sex, (COALESCE(age_range_id, -1)));
CREATE INDEX monitoring_daily_stats_cfg_date_idx ON monitoring_daily_stats (config_id, stat_date DESC);

CREATE TABLE monitoring_alerts (
    id              BIGSERIAL PRIMARY KEY,
    config_id       INTEGER NOT NULL REFERENCES monitoring_configs(id) ON DELETE CASCADE,
    stat_date       DATE NOT NULL,
    alert_type      TEXT NOT NULL CHECK (alert_type IN ('cusum_pos', 'cusum_neg', 'ewma_high', 'ewma_low', 'trend_up', 'trend_down', 'low_n')),
    sex             TEXT,
    age_range_id    BIGINT,
    value           NUMERIC,
    threshold_val   NUMERIC,
    message         TEXT,
    acknowledged    BOOLEAN NOT NULL DEFAULT FALSE,
    ack_by          BIGINT REFERENCES users(id) ON DELETE SET NULL,
    ack_at          TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX monitoring_alerts_cfg_idx ON monitoring_alerts (config_id, stat_date DESC, acknowledged);

-- События лаборатории. Привязка — либо к конфигурации (config_id), либо к паре «код теста + прибор»
-- (так приходят события из внешних систем: ЛИС, middleware анализатора, система управления качеством).
-- На графике конфигурации показываются её события и события с тем же кодом теста и прибором
-- (событие без прибора относится ко всем приборам).
CREATE TABLE monitoring_events (
    id              BIGSERIAL PRIMARY KEY,
    config_id       INTEGER REFERENCES monitoring_configs(id) ON DELETE CASCADE,
    test_code       TEXT,
    equipment_id    BIGINT,
    event_date      DATE NOT NULL,
    event_at        TIMESTAMPTZ,        -- точное время события, если известно
    event_type      TEXT NOT NULL CHECK (event_type IN ('calibration', 'reagent_lot', 'qc', 'maintenance', 'baseline_reset', 'other')),
    lot             TEXT,               -- номер лота (реагента/калибратора/контроля)
    description     TEXT,
    source          TEXT NOT NULL DEFAULT 'manual' CHECK (source IN ('manual', 'external', 'system')),
    external_system TEXT,               -- имя внешней системы-отправителя
    external_id     TEXT,               -- id события во внешней системе (для идемпотентности)
    created_by      BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (config_id IS NOT NULL OR test_code IS NOT NULL)
);
CREATE INDEX monitoring_events_cfg_idx ON monitoring_events (config_id, event_date);
CREATE INDEX monitoring_events_test_idx ON monitoring_events (test_code, equipment_id, event_date);
CREATE UNIQUE INDEX monitoring_events_ext_uniq ON monitoring_events (external_system, external_id)
    WHERE external_id IS NOT NULL;

-- Токен приёма событий из внешних систем (пусто = приём выключен).
INSERT INTO system_settings (key, value, is_secret) VALUES
    ('monitoring_events_token', '', TRUE),
    ('monitoring_collect_hour', '2', FALSE)
ON CONFLICT (key) DO NOTHING;

-- Виды событий статистики запросов: сбор мониторинга.
ALTER TABLE query_events DROP CONSTRAINT IF EXISTS query_events_kind_check;
ALTER TABLE query_events ADD CONSTRAINT query_events_kind_check
    CHECK (kind IN ('lis_stats', 'lis_tests', 'lis_equipment', 'report_build', 'report_rerun', 'compare', 'trend', 'schedule', 'ri_study', 'monitoring'));

-- +goose Down
DELETE FROM query_events WHERE kind = 'monitoring';
ALTER TABLE query_events DROP CONSTRAINT IF EXISTS query_events_kind_check;
ALTER TABLE query_events ADD CONSTRAINT query_events_kind_check
    CHECK (kind IN ('lis_stats', 'lis_tests', 'lis_equipment', 'report_build', 'report_rerun', 'compare', 'trend', 'schedule', 'ri_study'));
DELETE FROM system_settings WHERE key IN ('monitoring_events_token', 'monitoring_collect_hour');
DROP TABLE IF EXISTS monitoring_events;
DROP TABLE IF EXISTS monitoring_alerts;
DROP TABLE IF EXISTS monitoring_daily_stats;
DROP TABLE IF EXISTS monitoring_configs;
