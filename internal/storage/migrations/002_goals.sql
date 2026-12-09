CREATE TABLE category_goals (
 category_id INTEGER PRIMARY KEY REFERENCES categories(id) ON DELETE RESTRICT,
 total TEXT NOT NULL CHECK (
  total NOT GLOB '*[^0-9.]*' AND total GLOB '[0-9]*' AND total GLOB '*[1-9]*'
  AND length(total) - length(replace(total, '.', '')) <= 1
  AND (
   (instr(total, '.') = 0 AND length(total) BETWEEN 1 AND 15)
   OR (instr(total, '.') BETWEEN 2 AND 16 AND length(total) - instr(total, '.') BETWEEN 1 AND 2)
  )
  AND (substr(total, 1, 1) <> '0' OR length(total) = 1 OR substr(total, 2, 1) = '.')
 ),
 currency TEXT NOT NULL CHECK(currency IN ('BRL', 'USD')),
 target_date TEXT CHECK (
  target_date IS NULL OR (
   length(target_date) = 10
   AND target_date GLOB '[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]'
   AND substr(target_date, 1, 4) <> '0000'
   AND date(target_date, '+0 days') IS NOT NULL
   AND date(target_date, '+0 days') = target_date
  )
 )
) STRICT;
