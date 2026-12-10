-- +goose Up
-- Дата активации пробы из ЛИС (values[].activation_date, без часового пояса) — хранится как пришла.
ALTER TABLE monitoring_raw_values ADD COLUMN IF NOT EXISTS activation_date TEXT NULL;

-- +goose Down
ALTER TABLE monitoring_raw_values DROP COLUMN IF EXISTS activation_date;
