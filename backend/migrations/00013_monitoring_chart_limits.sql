-- +goose Up
-- Произвольные границы «мин–макс» для графиков мониторинга (сравнение анализаторов и карта медианы),
-- раздельно для мужчин и женщин: {"compare":{"M":{"min":..,"max":..},"F":{..}},"median":{..}}.
ALTER TABLE monitoring_configs ADD COLUMN IF NOT EXISTS chart_limits jsonb NOT NULL DEFAULT '{}'::jsonb;

-- +goose Down
ALTER TABLE monitoring_configs DROP COLUMN IF EXISTS chart_limits;
