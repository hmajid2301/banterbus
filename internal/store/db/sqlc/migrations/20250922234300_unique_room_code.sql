-- +goose Up
-- +goose StatementBegin

-- Renumber any pre-existing duplicate room codes before enforcing uniqueness.
WITH ranked AS (
    SELECT
        id,
        row_number() OVER (
            PARTITION BY room_code
            ORDER BY (room_state IN ('Finished', 'Abandoned')) ASC, created_at DESC, id DESC
        ) AS rn
    FROM rooms
)

UPDATE rooms r
SET room_code = r.room_code || '-' || left(replace(r.id::text, '-', ''), 8)
FROM ranked
WHERE r.id = ranked.id AND ranked.rn > 1;

ALTER TABLE rooms ADD CONSTRAINT rooms_room_code_unique UNIQUE (room_code);

-- +goose StatementEnd

-- +goose Down
ALTER TABLE rooms DROP CONSTRAINT rooms_room_code_unique;
