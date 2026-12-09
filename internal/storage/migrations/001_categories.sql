CREATE TABLE categories (
 id INTEGER PRIMARY KEY,
 code TEXT NOT NULL UNIQUE CHECK(length(trim(code)) > 0),
 name TEXT NOT NULL CHECK(length(trim(name)) > 0),
 archived INTEGER NOT NULL CHECK(archived IN (0, 1))
) STRICT;
