-- +goose Up
-- Этап 14: алиасы контроля качества, время выполнения результатов (done_date), учёт реагентов, дашборд КК.

-- 14.1 Алиасы QC: коды тестов, данные контроля которых применяются к тесту конфигурации
-- (например, «глюкоза в плазме» использует контроль «глюкозы в сыворотке»).
ALTER TABLE monitoring_configs ADD COLUMN IF NOT EXISTS qc_aliases TEXT[] NOT NULL DEFAULT '{}';

-- 14.2 Дата и время выполнения результата (поле done_date в values ответа ЛИС). Нужно для отметки
-- результатов, не подтверждённых контролем качества.
ALTER TABLE monitoring_raw_values ADD COLUMN IF NOT EXISTS done_at TIMESTAMPTZ NULL;
CREATE INDEX IF NOT EXISTS monitoring_raw_values_done_idx ON monitoring_raw_values (config_id, done_at) WHERE done_at IS NOT NULL;

-- Максимальный интервал между постановками контроля, ч (результаты после него не подтверждены контролем).
INSERT INTO system_settings (key, value, is_secret) VALUES
    ('qc_max_gap_hours', '24', FALSE),
    ('reagent_stock_check_enabled', 'false', FALSE),
    ('reagent_stock_check_url', '', FALSE),
    ('reagent_stock_check_token', '', TRUE),
    ('reagent_photo_max_mb', '5', FALSE)
ON CONFLICT (key) DO NOTHING;

-- 14.3 Учёт реагентов: дополнительные (UDF) атрибуты.
CREATE TABLE reagent_udf_fields (
    id          SERIAL PRIMARY KEY,
    code        TEXT NOT NULL UNIQUE,                   -- машинный код (ключ в reagent_lots.udf)
    label       TEXT NOT NULL,                          -- подпись в форме
    field_type  TEXT NOT NULL DEFAULT 'text' CHECK (field_type IN ('text', 'number', 'date', 'bool', 'select')),
    options     JSONB NOT NULL DEFAULT '[]',            -- варианты для select
    required    BOOLEAN NOT NULL DEFAULT FALSE,
    sort_order  INT NOT NULL DEFAULT 0,
    active      BOOLEAN NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Вскрытие (постановка на прибор) упаковки реагента.
CREATE TABLE reagent_lots (
    id                BIGSERIAL PRIMARY KEY,
    equipment_id      BIGINT NOT NULL,                  -- числовой id прибора ЛИС
    equipment_name    TEXT NOT NULL DEFAULT '',
    test_code         TEXT NULL,                        -- NULL — реагент общий для прибора (все тесты)
    reagent_name      TEXT NOT NULL DEFAULT '',
    manufacturer_article TEXT NOT NULL DEFAULT '',      -- артикул (каталожный номер) производителя
    lot_no            TEXT NOT NULL,                    -- номер лота
    package_no        TEXT NOT NULL DEFAULT '',         -- складской номер упаковки
    expiry_date       DATE NULL,                        -- срок годности
    opened_at         TIMESTAMPTZ NOT NULL,             -- дата и время вскрытия / постановки на прибор
    notes             TEXT NOT NULL DEFAULT '',
    udf               JSONB NOT NULL DEFAULT '{}',      -- значения дополнительных атрибутов {code: value}
    prev_lot_no       TEXT NULL,                        -- предыдущий лот того же реагента на приборе
    lot_changed       BOOLEAN NOT NULL DEFAULT FALSE,   -- лот отличается от предыдущего
    stock_check       JSONB NULL,                       -- результат запроса склада о предыдущем лоте
    source            TEXT NOT NULL DEFAULT 'web' CHECK (source IN ('web', 'mobile', 'api')),
    event_id          BIGINT NULL REFERENCES monitoring_events(id) ON DELETE SET NULL,
    created_by        BIGINT NULL REFERENCES users(id) ON DELETE SET NULL,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX reagent_lots_eq_opened_idx ON reagent_lots (equipment_id, opened_at DESC);
CREATE INDEX reagent_lots_test_idx ON reagent_lots (lower(test_code), equipment_id, opened_at DESC);
CREATE INDEX reagent_lots_lot_idx ON reagent_lots (lower(lot_no));

-- Фото упаковки/этикетки (хранятся в БД — попадают в резервную копию вместе с данными).
CREATE TABLE reagent_lot_photos (
    id          BIGSERIAL PRIMARY KEY,
    lot_id      BIGINT NOT NULL REFERENCES reagent_lots(id) ON DELETE CASCADE,
    mime        TEXT NOT NULL,
    file_name   TEXT NOT NULL DEFAULT '',
    size_bytes  INT NOT NULL,
    data        BYTEA NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX reagent_lot_photos_lot_idx ON reagent_lot_photos (lot_id);

-- +goose Down
DROP TABLE IF EXISTS reagent_lot_photos;
DROP TABLE IF EXISTS reagent_lots;
DROP TABLE IF EXISTS reagent_udf_fields;
DELETE FROM system_settings WHERE key IN ('qc_max_gap_hours', 'reagent_stock_check_enabled', 'reagent_stock_check_url',
    'reagent_stock_check_token', 'reagent_photo_max_mb');
DROP INDEX IF EXISTS monitoring_raw_values_done_idx;
ALTER TABLE monitoring_raw_values DROP COLUMN IF EXISTS done_at;
ALTER TABLE monitoring_configs DROP COLUMN IF EXISTS qc_aliases;
