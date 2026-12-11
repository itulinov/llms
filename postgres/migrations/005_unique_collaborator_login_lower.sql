-- Сохраняем исходное написание кадрового логина, сравниваем без учёта регистра.
-- При существующих дублях создание индекса остановит миграцию.
CREATE UNIQUE INDEX collaborators_login_lower_idx ON collaborators (lower(login COLLATE pg_catalog.pg_c_utf8));
ALTER TABLE collaborators DROP CONSTRAINT collaborators_login_key;
