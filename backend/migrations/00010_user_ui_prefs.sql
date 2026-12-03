-- +goose Up
-- Персональные настройки интерфейса (колонки/сортировка/фильтры таблиц, флажки страниц).
CREATE TABLE user_ui_prefs (
    user_id    BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    key        TEXT NOT NULL,
    value      JSONB NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, key)
);

-- +goose Down
DROP TABLE IF EXISTS user_ui_prefs;
