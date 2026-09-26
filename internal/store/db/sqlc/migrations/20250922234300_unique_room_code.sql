-- +goose Up
ALTER TABLE rooms ADD CONSTRAINT rooms_room_code_unique UNIQUE (room_code);

-- +goose Down
ALTER TABLE rooms DROP CONSTRAINT rooms_room_code_unique;
