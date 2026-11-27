-- +goose Up
create table server_availability (id integer primary key check(id=1), payload text not null);
-- +goose Down
drop table server_availability;
