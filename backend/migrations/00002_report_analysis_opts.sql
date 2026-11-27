-- +goose Up
-- Параметры анализа отчёта (фильтр выбросов, минимум результатов в день)
ALTER TABLE reports ADD COLUMN analysis_opts JSONB NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE reports DROP COLUMN IF EXISTS analysis_opts;
