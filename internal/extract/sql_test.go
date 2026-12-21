package extract

import "testing"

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
