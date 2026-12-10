-- +goose Up
-- Локальный справочник анализаторов (редактируемый; может синхронизироваться с ЛИС по lis_equipment_id).
CREATE TABLE IF NOT EXISTS equipment_catalog (
    id SERIAL PRIMARY KEY,
    lis_equipment_id BIGINT NULL,            -- id прибора в ЛИС (если импортирован)
    code TEXT NOT NULL DEFAULT '',
    name TEXT NOT NULL,
    alias TEXT NOT NULL DEFAULT '',          -- локальный псевдоним / сокращение
    model TEXT NOT NULL DEFAULT '',
    producer TEXT NOT NULL DEFAULT '',
    is_active BOOL NOT NULL DEFAULT TRUE,
    notes TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE UNIQUE INDEX IF NOT EXISTS equipment_catalog_lis_id_uidx ON equipment_catalog (lis_equipment_id) WHERE lis_equipment_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS equipment_catalog_code_idx ON equipment_catalog (code);

-- +goose Down
DROP TABLE IF EXISTS equipment_catalog;
