-- Whether the caller has the staff role.
CREATE OR REPLACE FUNCTION public.is_staff() RETURNS boolean LANGUAGE sql STABLE AS $$ SELECT true $$;

create function auth.round_amount(
  amount numeric(10,2) default 0.00, -- the amount (raw)
  label text default 'a)b'
)
returns numeric(10,2)
language plpgsql as $$ begin return amount; end $$;
COMMENT ON FUNCTION auth.round_amount(numeric, text) IS 'Rounds an amount to the customer''s '
  'currency precision. Extra.';

CREATE FUNCTION list_members(org uuid) RETURNS TABLE (
  id uuid,
  joined timestamptz
) AS $$ SELECT 1 $$ LANGUAGE sql;

CREATE FUNCTION overloaded(a int) RETURNS int AS $$ SELECT 1 $$ LANGUAGE sql;
CREATE FUNCTION overloaded(a int, b int) RETURNS SETOF int AS $$ SELECT 1 $$ LANGUAGE sql;
COMMENT ON FUNCTION overloaded(int) IS 'Doubles one number.';
