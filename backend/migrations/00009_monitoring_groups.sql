-- +goose Up

-- Название конфигурации (читаемое, отображается вместо кода теста).
ALTER TABLE monitoring_configs ADD COLUMN name TEXT NOT NULL DEFAULT '';

-- Виртуальные группы тестов.
CREATE TABLE monitoring_groups (
    id         SERIAL PRIMARY KEY,
    name       TEXT NOT NULL,
    sort_order INTEGER NOT NULL DEFAULT 0,
    created_by BIGINT REFERENCES users(id) ON DELETE SET NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX monitoring_groups_name_uniq ON monitoring_groups (name);

-- Привязка конфигурации к группе (одна конфигурация — одна группа, необязательно).
ALTER TABLE monitoring_configs ADD COLUMN group_id INTEGER REFERENCES monitoring_groups(id) ON DELETE SET NULL;

-- Суточные значения пациентов для scatter-графика и таблицы (хранятся отдельно от агрегированной статистики).
-- Одна запись = один результат пациента; берётся при CollectForDate.
CREATE TABLE monitoring_raw_values (
    id              BIGSERIAL PRIMARY KEY,
    config_id       INTEGER NOT NULL REFERENCES monitoring_configs(id) ON DELETE CASCADE,
    stat_date       DATE NOT NULL,
    sex             TEXT NOT NULL,          -- M или F (не 'both')
    age             INTEGER NOT NULL,
    age_range_id    BIGINT,                 -- NULL если не попал ни в одну группу
    value           NUMERIC NOT NULL,
    ref_low         NUMERIC,                -- нижний референс из ЛИС
    ref_high        NUMERIC,                -- верхний референс из ЛИС
    norm_status     TEXT,                   -- значение normStatus из ЛИС (если есть)
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX monitoring_raw_cfg_date_idx ON monitoring_raw_values (config_id, stat_date DESC);
CREATE INDEX monitoring_raw_cfg_date_sex_idx ON monitoring_raw_values (config_id, stat_date, sex);

-- +goose Down
DROP TABLE IF EXISTS monitoring_raw_values;
ALTER TABLE monitoring_configs DROP COLUMN IF EXISTS group_id;
DROP TABLE IF EXISTS monitoring_groups;
ALTER TABLE monitoring_configs DROP COLUMN IF EXISTS name;
