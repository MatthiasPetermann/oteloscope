-- Type stubs for SQLite's built-in table-valued functions. sqlc reads this file next to schema.sql
-- so it can type-check queries that use them; it is never applied to a database.
CREATE TABLE pragma_page_count (page_count INTEGER NOT NULL);
CREATE TABLE pragma_page_size  (page_size  INTEGER NOT NULL);
