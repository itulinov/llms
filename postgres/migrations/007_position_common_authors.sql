ALTER TABLE position_commons ADD COLUMN created_by text, ADD COLUMN updated_by text;

CREATE TRIGGER set_card_authors BEFORE INSERT OR UPDATE ON position_commons
    FOR EACH ROW EXECUTE FUNCTION set_card_authors();
