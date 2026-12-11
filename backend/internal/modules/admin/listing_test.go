package admin

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestConditionOperators(t *testing.T) {
	cases := []struct {
		c    col
		f    filterIn
		want string
		err  bool
	}{
		{txt("status"), filterIn{"status", "eq", "Active"}, `lower(t."status"::text) = lower(?)`, false},
		{txt("label"), filterIn{"label", "contains", "50%_"}, `t."label"::text ILIKE ?`, false},
		{txt("status"), filterIn{"status", "in", []any{"a", "b"}}, `(COALESCE(t."status"::text IN ?, false))`, false},
		{txt("status"), filterIn{"status", "nin", []any{"a"}}, `(NOT COALESCE(t."status"::text IN ?, false))`, false},
		{num("balance_mc"), filterIn{"balance_mc", "gte", json.Number("1000")}, `t."balance_mc" >= CAST(? AS numeric)`, false},
		{num("balance_mc"), filterIn{"balance_mc", "between", []any{json.Number("1"), nil}}, `t."balance_mc" >= CAST(? AS numeric)`, false},
		{tim("created_at"), filterIn{"created_at", "between", []any{"2026-01-01", "2026-02-01"}}, `t."created_at" >= CAST(? AS timestamptz) AND t."created_at" <= CAST(? AS timestamptz)`, false},
		{boo("active"), filterIn{"active", "eq", true}, `t."active" = CAST(? AS boolean)`, false},
		{num("sold_30d").as("sold30d"), filterIn{"sold_30d", "null", nil}, `t."sold30d" IS NULL`, false},
		{num("balance_mc"), filterIn{"balance_mc", "gt", "abc"}, "", true},
		{num("balance_mc"), filterIn{"balance_mc", "contains", "1"}, "", true},
		{txt("status"), filterIn{"status", "gt", "a"}, "", true},
		{boo("active"), filterIn{"active", "lt", true}, "", true},
		{txt("status"), filterIn{"status", "drop table", "x"}, "", true},
		{txt("status"), filterIn{"status", "in", []any{}}, "", true},
	}
	for _, tc := range cases {
		got, args, err := condition(tc.c, tc.f)
		if tc.err {
			if err == nil {
				t.Errorf("%s %s: expected an error, got %q", tc.f.Field, tc.f.Op, got)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("%s %s: got %q (%v), want %q", tc.f.Field, tc.f.Op, got, err, tc.want)
		}
		if tc.f.Op == "contains" && args[0] != `%50\%\_%` {
			t.Errorf("LIKE wildcards must be escaped, got %v", args[0])
		}
	}
}

func TestCursorKeys(t *testing.T) {
	type row struct {
		ID      uuid.UUID  `json:"id"`
		When    time.Time  `json:"created_at"`
		Maybe   *time.Time `json:"maybe"`
		Balance int64      `json:"balance_mc"`
	}
	type wrapped struct {
		row
		Extra float64 `json:"extra"`
	}
	id := uuid.New()
	ts := time.Date(2026, 3, 4, 5, 6, 7, 123456000, time.UTC)
	v := reflect.ValueOf(wrapped{row: row{ID: id, When: ts, Balance: -42}, Extra: 0.25})
	for name, want := range map[string]string{"created_at": "2026-03-04T05:06:07.123456Z", "balance_mc": "-42", "extra": "0.25", "maybe": "-infinity"} {
		f, ok := jsonField(v, name)
		if !ok {
			t.Fatalf("field %s not found", name)
		}
		c := tim(name).nullable()
		if got := keyString(f, c); got != want {
			t.Errorf("%s: got %q, want %q", name, got, want)
		}
	}
	if f, ok := jsonField(v, "id"); !ok || keyString(f, txt("id")) != id.String() {
		t.Errorf("id key mismatch")
	}
	if !strings.HasPrefix(tim("x").nullable().key(), "COALESCE(") || tim("x").key() != `t."x"` {
		t.Errorf("only nullable columns sort through a sentinel")
	}
}
