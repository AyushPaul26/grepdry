package extract

import (
	"sort"
	"strings"
	"testing"
)

func TestUnquoteIdentifiers(t *testing.T) {
	for in, want := range map[string]string{
		`"p_name" "text", "p_id" "uuid"`:                                               `p_name text, p_id uuid`,
		`"p_order" "public"."orders", "p_at" timestamp with time zone DEFAULT "now"()`: `p_order public.orders, p_at timestamp with time zone DEFAULT now()`,
		`"UserId" integer`:                       `"UserId" integer`,
		`"my col" text`:                          `"my col" text`,
		`p text DEFAULT '"quoted"'`:              `p text DEFAULT '"quoted"'`,
		`p text DEFAULT 'it''s "x"', "q" "text"`: `p text DEFAULT 'it''s "x"', q text`,
		`"unterminated`:                          `"unterminated`,
	} {
		if got := unquoteIdentifiers(in); got != want {
			t.Errorf("unquoteIdentifiers(%q) = %q, want %q", in, got, want)
		}
	}
}

// sqlIndex writes files to a temporary repo and returns "path · sig · doc" per entry,
// sorted.
func sqlIndex(t *testing.T, files map[string]string) []string {
	t.Helper()
	root := t.TempDir()
	var paths []string
	for name, src := range files {
		write(t, root, name, src)
		paths = append(paths, name)
	}
	sort.Strings(paths)
	entries, err := SQL(root, paths)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, e := range entries {
		lines = append(lines, e.Path+" · "+e.Sig+" · "+e.Doc)
	}
	sort.Strings(lines)
	return lines
}

func expectLines(t *testing.T, got []string, want ...string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

const fnBody = " AS $$ SELECT 1 $$ LANGUAGE sql;\n"

func TestMigrationsReplayInOrder(t *testing.T) {
	expectLines(t, sqlIndex(t, map[string]string{
		// V10 runs after V2, though it sorts before it as text.
		"db/migration/V2__add.sql":  "-- Old.\nCREATE FUNCTION total(a int) RETURNS int" + fnBody + "CREATE FUNCTION gone() RETURNS int" + fnBody,
		"db/migration/V10__new.sql": "-- New.\nCREATE OR REPLACE FUNCTION total(a int) RETURNS bigint" + fnBody,
		"db/migration/V11__drop.sql": "DROP FUNCTION IF EXISTS public.gone();\n" +
			"DROP FUNCTION IF EXISTS kept(int);\n",
		"db/migration/V12__overloads.sql": "CREATE FUNCTION kept(a int) RETURNS int" + fnBody +
			"CREATE FUNCTION kept(a int, b int) RETURNS int" + fnBody +
			"DROP FUNCTION kept(int, int), other;\n" +
			"-- DROP FUNCTION kept(int);\n",
		"db/migration/V13__comment.sql": "COMMENT ON FUNCTION total(int) IS 'Sums it.';\n",
	}),
		"db/migration/V10__new.sql · total(a int) → bigint · Sums it.",
		"db/migration/V12__overloads.sql · kept(a int) → int · ",
	)
}

func TestDownMigrationsAreSkipped(t *testing.T) {
	expectLines(t, sqlIndex(t, map[string]string{
		"migrations/000001_init.up.sql":    "CREATE FUNCTION a() RETURNS int" + fnBody,
		"migrations/000001_init.down.sql":  "CREATE FUNCTION a_down() RETURNS int" + fnBody,
		"migrations/2024-01-01_x/up.sql":   "CREATE FUNCTION b() RETURNS int" + fnBody,
		"migrations/2024-01-01_x/down.sql": "CREATE FUNCTION b_down() RETURNS int" + fnBody,
		"db/migration/U1__undo.sql":        "CREATE FUNCTION c_undo() RETURNS int" + fnBody,
		"db/migrate/20240101_dbmate.sql": "-- migrate:up\n-- Does D.\nCREATE FUNCTION d() RETURNS int" + fnBody +
			"\n-- migrate:down\nDROP FUNCTION d();\nCREATE FUNCTION d_down() RETURNS int" + fnBody,
		"migrations/00002_goose.sql": "-- +goose Up\nCREATE FUNCTION e() RETURNS int" + fnBody +
			"-- +goose Down\nDROP FUNCTION e();\n",
	}),
		"db/migrate/20240101_dbmate.sql · d() → int · Does D.",
		"migrations/000001_init.up.sql · a() → int · ",
		"migrations/00002_goose.sql · e() → int · ",
		"migrations/2024-01-01_x/up.sql · b() → int · ",
	)
}

// A schema folder holds the current definitions, so it wins over migrations, which
// still cover functions it leaves out.
func TestSchemaFilesWinOverMigrations(t *testing.T) {
	expectLines(t, sqlIndex(t, map[string]string{
		"supabase/migrations/20240101_a.sql": "CREATE FUNCTION f(a text) RETURNS text" + fnBody +
			"CREATE FUNCTION only_in_migrations() RETURNS int" + fnBody +
			"COMMENT ON FUNCTION f IS 'Old comment.';\n",
		"supabase/schemas/f.sql": "-- Formats it.\nCREATE OR REPLACE FUNCTION public.f(a text) RETURNS text" + fnBody,
	}),
		"supabase/migrations/20240101_a.sql · only_in_migrations() → int · ",
		"supabase/schemas/f.sql · f(a text) → text · Old comment.",
	)
}

func TestNaturalOrder(t *testing.T) {
	ordered := []string{"m/V1__a.sql", "m/V1.1__b.sql", "m/V2__c.sql", "m/V10__d.sql", "m/R__views.sql"}
	for i := 0; i+1 < len(ordered); i++ {
		if !migrationLess(ordered[i], ordered[i+1]) || migrationLess(ordered[i+1], ordered[i]) {
			t.Errorf("want %s before %s", ordered[i], ordered[i+1])
		}
	}
}

func TestSessionFunctionsAreSkipped(t *testing.T) {
	expectLines(t, sqlIndex(t, map[string]string{
		"scripts/check.sql": "CREATE FUNCTION pg_temp.check_refs() RETURNS int" + fnBody + "CREATE FUNCTION kept() RETURNS int" + fnBody,
	}),
		"scripts/check.sql · kept() → int · ",
	)
}
