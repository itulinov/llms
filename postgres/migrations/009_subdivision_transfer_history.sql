-- Снимки названий остаются неизменными при переименованиях и новых переносах.
CREATE TABLE subdivision_transfer_history (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    subdivision_id  uuid NOT NULL REFERENCES subdivisions,
    old_org_id      uuid NOT NULL,
    old_org_name    text NOT NULL,
    new_org_id      uuid NOT NULL,
    new_org_name    text NOT NULL,
    old_parent_id   uuid,
    old_parent_name text,
    new_parent_id   uuid,
    new_parent_name text,
    transferred_at  timestamptz NOT NULL DEFAULT statement_timestamp(),
    actor_login     text NOT NULL
);

CREATE INDEX ON subdivision_transfer_history (subdivision_id, id DESC);
