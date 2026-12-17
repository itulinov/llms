-- Снимки логинов на момент операции. Для старых записей автор неизвестен.
ALTER TABLE orgs ADD COLUMN created_by text, ADD COLUMN updated_by text;
ALTER TABLE subdivisions ADD COLUMN created_by text, ADD COLUMN updated_by text;
ALTER TABLE collaborators ADD COLUMN created_by text, ADD COLUMN updated_by text;
ALTER TABLE positions ADD COLUMN created_by text, ADD COLUMN updated_by text;

CREATE FUNCTION set_card_authors() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    NEW.updated_by := NULLIF(current_setting('lms.actor_login', true), '');
    IF TG_OP = 'INSERT' THEN
        NEW.created_by := NEW.updated_by;
    ELSE
        NEW.created_by := OLD.created_by;
    END IF;
    RETURN NEW;
END;
$$;

CREATE TRIGGER set_card_authors BEFORE INSERT OR UPDATE ON orgs
    FOR EACH ROW EXECUTE FUNCTION set_card_authors();
CREATE TRIGGER set_card_authors BEFORE INSERT OR UPDATE ON subdivisions
    FOR EACH ROW EXECUTE FUNCTION set_card_authors();
CREATE TRIGGER set_card_authors BEFORE INSERT OR UPDATE ON collaborators
    FOR EACH ROW EXECUTE FUNCTION set_card_authors();
CREATE TRIGGER set_card_authors BEFORE INSERT OR UPDATE ON positions
    FOR EACH ROW EXECUTE FUNCTION set_card_authors();
