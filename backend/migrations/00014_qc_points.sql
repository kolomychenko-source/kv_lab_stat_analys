-- +goose Up
-- Контроль качества по данным ЛИС (метод get_lis_qc_data): точки контроля по тестам мониторинга.
INSERT INTO system_settings (key, value, is_secret) VALUES
    ('lis_qc_method', 'get_lis_qc_data', FALSE)
ON CONFLICT (key) DO NOTHING;

CREATE TABLE qc_points (
    point_id       BIGINT PRIMARY KEY,                 -- QCPointId
    series_id      BIGINT NOT NULL DEFAULT 0,          -- QCTestSeriesId (серия/лот контрольного материала)
    series_name    TEXT NOT NULL DEFAULT '',
    series_start   TIMESTAMPTZ NULL,
    series_end     TIMESTAMPTZ NULL,
    point_index    INT NOT NULL DEFAULT 0,             -- номер точки в серии
    level_rank     INT NOT NULL DEFAULT 0,             -- уровень контроля (1, 2, ...)
    qc_method      TEXT NOT NULL DEFAULT '',           -- QCMethod как есть (предположительно число уровней)
    equipment_id   BIGINT NOT NULL DEFAULT 0,          -- числовой id прибора (как в мониторинге)
    equipment_name TEXT NOT NULL DEFAULT '',
    test_code      TEXT NOT NULL,
    test_id        BIGINT NULL,
    test_name      TEXT NOT NULL DEFAULT '',
    measure_date   TIMESTAMPTZ NOT NULL,               -- время измерения (UTC)
    measure_day    DATE NOT NULL,                      -- календарный день измерения в часовом поясе сервиса
    value          DOUBLE PRECISION NOT NULL,
    target_mean    DOUBLE PRECISION NULL,
    target_sd      DOUBLE PRECISION NULL,
    target_cv      DOUBLE PRECISION NULL,
    z_score        DOUBLE PRECISION NULL,              -- ZScore из ЛИС (для расчётов пересчитываем сами)
    deviation_pct  DOUBLE PRECISION NULL,
    removed        BOOLEAN NOT NULL DEFAULT FALSE,     -- IsRemoved: исключена оператором (показываем, в расчёты не берём)
    fetched_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX qc_points_test_eq_day_idx ON qc_points (test_code, equipment_id, measure_day);
CREATE INDEX qc_points_test_day_idx ON qc_points (test_code, measure_day);
CREATE INDEX qc_points_series_idx ON qc_points (series_id);

-- Вид события статистики запросов: загрузка данных контроля.
ALTER TABLE query_events DROP CONSTRAINT IF EXISTS query_events_kind_check;
ALTER TABLE query_events ADD CONSTRAINT query_events_kind_check
    CHECK (kind IN ('lis_stats', 'lis_tests', 'lis_equipment', 'report_build', 'report_rerun', 'compare', 'trend', 'schedule', 'ri_study', 'monitoring', 'qc_fetch'));

-- +goose Down
DELETE FROM query_events WHERE kind = 'qc_fetch';
ALTER TABLE query_events DROP CONSTRAINT IF EXISTS query_events_kind_check;
ALTER TABLE query_events ADD CONSTRAINT query_events_kind_check
    CHECK (kind IN ('lis_stats', 'lis_tests', 'lis_equipment', 'report_build', 'report_rerun', 'compare', 'trend', 'schedule', 'ri_study', 'monitoring'));
DROP TABLE IF EXISTS qc_points;
DELETE FROM system_settings WHERE key = 'lis_qc_method';
