-- +goose Up
-- +goose StatementBegin
-- Бюджеты и траты принадлежат пользователю. Старые строки без владельца
-- относятся к демонстрационным данным и удаляются: назначить им случайного
-- пользователя нельзя.
ALTER TABLE budgets ADD COLUMN IF NOT EXISTS user_id BIGINT;
ALTER TABLE expenses ADD COLUMN IF NOT EXISTS user_id BIGINT;

DELETE FROM budgets WHERE user_id IS NULL;
DELETE FROM expenses WHERE user_id IS NULL;

ALTER TABLE budgets ALTER COLUMN user_id SET NOT NULL;
ALTER TABLE expenses ALTER COLUMN user_id SET NOT NULL;

ALTER TABLE budgets DROP CONSTRAINT IF EXISTS budgets_category_key;
ALTER TABLE budgets DROP CONSTRAINT IF EXISTS budgets_user_id_fkey;
ALTER TABLE budgets ADD CONSTRAINT budgets_user_id_fkey
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE budgets ADD CONSTRAINT budgets_user_category_key UNIQUE (user_id, category);

ALTER TABLE expenses DROP CONSTRAINT IF EXISTS expenses_user_id_fkey;
ALTER TABLE expenses ADD CONSTRAINT expenses_user_id_fkey
    FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE;

DROP INDEX IF EXISTS idx_budgets_category;
CREATE INDEX IF NOT EXISTS idx_budgets_user ON budgets(user_id);

DROP INDEX IF EXISTS idx_expenses_category_date;
DROP INDEX IF EXISTS idx_expenses_category;
DROP INDEX IF EXISTS idx_expenses_date;
CREATE INDEX IF NOT EXISTS idx_expenses_user_date ON expenses(user_id, date);
CREATE INDEX IF NOT EXISTS idx_expenses_user_category_date ON expenses(user_id, category, date);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP INDEX IF EXISTS idx_expenses_user_category_date;
DROP INDEX IF EXISTS idx_expenses_user_date;
CREATE INDEX IF NOT EXISTS idx_expenses_category_date ON expenses(category, date);
CREATE INDEX IF NOT EXISTS idx_expenses_category ON expenses(category);
CREATE INDEX IF NOT EXISTS idx_expenses_date ON expenses(date);

ALTER TABLE expenses DROP CONSTRAINT IF EXISTS expenses_user_id_fkey;
ALTER TABLE expenses DROP COLUMN IF EXISTS user_id;

ALTER TABLE budgets DROP CONSTRAINT IF EXISTS budgets_user_category_key;
ALTER TABLE budgets DROP CONSTRAINT IF EXISTS budgets_user_id_fkey;
ALTER TABLE budgets DROP COLUMN IF EXISTS user_id;
DROP INDEX IF EXISTS idx_budgets_user;
CREATE INDEX IF NOT EXISTS idx_budgets_category ON budgets(category);
ALTER TABLE budgets ADD CONSTRAINT budgets_category_key UNIQUE (category);
-- +goose StatementEnd
