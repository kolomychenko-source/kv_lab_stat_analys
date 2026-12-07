-- +goose Up
-- Признак активности серии контроля качества из ЛИС (Active: 1 — действующая, 0 — архивная;
-- NULL — старые записи, загруженные до появления поля в ответе get_lis_qc_data).
ALTER TABLE qc_points ADD COLUMN IF NOT EXISTS series_active BOOLEAN NULL;

-- +goose Down
ALTER TABLE qc_points DROP COLUMN IF EXISTS series_active;
