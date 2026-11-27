-- +goose Up
create table transport_key_verifier (id integer primary key, verifier text not null);
-- +goose Down
drop table transport_key_verifier;
