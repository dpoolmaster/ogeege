-- Сессия фиксирует учебный год, выбранный по дате экзамена на момент старта,
-- чтобы продолжение не зависело от публикации нового года.
-- Исторические сессии остаются с NULL и используют последний опубликованный год.
ALTER TABLE learning.sessions
    ADD COLUMN exam_year_id uuid;

CREATE INDEX sessions_exam_year_idx ON learning.sessions (exam_year_id);
