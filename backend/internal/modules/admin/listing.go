package admin

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"tthoron/backend/internal/pkg/apperr"
	"tthoron/backend/internal/platform/db"
)

// Server-side tables for the console: sort, global search, per-column filters and keyset (cursor)
// pagination over any read model. A listing wraps its SELECT as a subquery `t`; column names and
// operators from the query string are checked against the listing's whitelist, so they never reach
// SQL text. Values are always bound.
//
// Query parameters:
//
//	sort=<column>&order=asc|desc
//	q=<text>                       global search (columns marked searchable, or the listing's own search)
//	filters=[{"field","op","value"}] JSON; ops: eq ne contains starts ends in nin gt gte lt lte between null notnull
//	cursor=<opaque>&limit=<1..200>
//
// Response: {items, next_cursor, total, sort, order}. total is counted on the first page only.

type colKind int

const (
	kText colKind = iota
	kNum
	kTime
	kBool
)

type col struct {
	name           string // API name (the row's JSON field)
	sql            string // output column of the SELECT, when it differs from name
	kind           colKind
	sort, filter   bool
	search, isNull bool
}

func txt(name string) col       { return col{name: name, kind: kText, sort: true, filter: true} }
func num(name string) col       { return col{name: name, kind: kNum, sort: true, filter: true} }
func tim(name string) col       { return col{name: name, kind: kTime, sort: true, filter: true} }
func boo(name string) col       { return col{name: name, kind: kBool, sort: true, filter: true} }
func (c col) as(sql string) col { c.sql = sql; return c }
func (c col) searchable() col   { c.search = true; return c }
func (c col) nullable() col     { c.isNull = true; return c }
func (c col) noFilter() col     { c.filter = false; return c }
func (c col) noSort() col       { c.sort = false; return c }

func (c col) ref() string {
	n := c.name
	if c.sql != "" {
		n = c.sql
	}
	return `t."` + n + `"`
}

// key is the sort expression: nullable columns sort as a sentinel so the keyset comparison stays total.
func (c col) key() string {
	if !c.isNull {
		return c.ref()
	}
	return "COALESCE(" + c.ref() + ", " + c.sentinelSQL() + ")"
}

func (c col) sentinelSQL() string {
	switch c.kind {
	case kNum:
		return "'-Infinity'::numeric"
	case kTime:
		return "'-infinity'::timestamptz"
	case kBool:
		return "false"
	}
	return "''"
}

func (c col) sentinel() string {
	switch c.kind {
	case kNum:
		return "-Infinity"
	case kTime:
		return "-infinity"
	case kBool:
		return "false"
	}
	return ""
}

func (c col) cast() string {
	switch c.kind {
	case kNum:
		return "numeric"
	case kTime:
		return "timestamptz"
	case kBool:
		return "boolean"
	}
	return "text"
}

type listing struct {
	from   string // SELECT whose output columns match cols; may hold ? placeholders (args)
	args   []any
	cols   []col
	id     string // unique tiebreak column (default "id")
	idText bool   // id is text rather than uuid
	sort   string // default sort column
	asc    bool   // default direction
	// search replaces the default ILIKE over searchable columns (used where PII allows exact match only).
	search func(q string) (string, []any)
	// unless adds a condition while the named field has no filter (e.g. hide deleted users by default).
	unless map[string]string
}

type filterIn struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value any    `json:"value"`
}

type pageOut[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"next_cursor"`
	Total      *int64 `json:"total,omitempty"`
	Sort       string `json:"sort"`
	Order      string `json:"order"`
}

type cursorIn struct {
	S string `json:"s"`
	O string `json:"o"`
	K string `json:"k"`
	I string `json:"i"`
}

func badQuery(msg string) error { return apperr.New(apperr.Validation, msg) }

func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// scalar converts one filter value for a column, as a bound argument with its SQL cast.
func scalar(c col, v any) (any, error) {
	s := strings.TrimSpace(fmt.Sprint(v))
	if v == nil || s == "" {
		return nil, badQuery("filter on " + c.name + " needs a value")
	}
	switch c.kind {
	case kNum:
		if _, err := strconv.ParseFloat(s, 64); err != nil {
			return nil, badQuery(c.name + " must be a number")
		}
		return s, nil
	case kTime:
		for _, f := range []string{time.RFC3339Nano, "2006-01-02T15:04", "2006-01-02"} {
			if t, err := time.Parse(f, s); err == nil {
				return t, nil
			}
		}
		return nil, badQuery(c.name + " must be a date (RFC 3339 or YYYY-MM-DD)")
	case kBool:
		b, err := strconv.ParseBool(s)
		if err != nil {
			return nil, badQuery(c.name + " must be true or false")
		}
		return b, nil
	}
	return s, nil
}

func list2(v any) ([]any, bool) {
	a, ok := v.([]any)
	return a, ok
}

// condition builds the SQL for one filter.
func condition(c col, f filterIn) (string, []any, error) {
	ref := c.ref()
	ph := "CAST(? AS " + c.cast() + ")"
	switch f.Op {
	case "null":
		return ref + " IS NULL", nil, nil
	case "notnull":
		return ref + " IS NOT NULL", nil, nil
	case "eq", "ne", "gt", "gte", "lt", "lte":
		if c.kind == kBool && f.Op != "eq" && f.Op != "ne" {
			break
		}
		if c.kind == kText && f.Op != "eq" && f.Op != "ne" {
			break
		}
		v, err := scalar(c, f.Value)
		if err != nil {
			return "", nil, err
		}
		op := map[string]string{"eq": "=", "ne": "IS DISTINCT FROM", "gt": ">", "gte": ">=", "lt": "<", "lte": "<="}[f.Op]
		if c.kind == kText && f.Op == "eq" {
			return "lower(" + ref + "::text) = lower(?)", []any{v}, nil
		}
		return ref + " " + op + " " + ph, []any{v}, nil
	case "contains", "starts", "ends":
		if c.kind != kText {
			break
		}
		v, err := scalar(c, f.Value)
		if err != nil {
			return "", nil, err
		}
		p := likeEscape(v.(string))
		switch f.Op {
		case "contains":
			p = "%" + p + "%"
		case "starts":
			p += "%"
		default:
			p = "%" + p
		}
		return ref + "::text ILIKE ?", []any{p}, nil
	case "in", "nin":
		vs, ok := list2(f.Value)
		if !ok || len(vs) == 0 || len(vs) > 100 {
			return "", nil, badQuery("filter " + f.Op + " on " + c.name + " needs a list of 1–100 values")
		}
		ss := make([]string, 0, len(vs))
		for _, x := range vs {
			v, err := scalar(c, x)
			if err != nil {
				return "", nil, err
			}
			if t, isT := v.(time.Time); isT {
				ss = append(ss, t.Format(time.RFC3339Nano))
			} else {
				ss = append(ss, fmt.Sprint(v))
			}
		}
		not := ""
		if f.Op == "nin" {
			not = "NOT "
		}
		return "(" + not + "COALESCE(" + ref + "::text IN ?, false))", []any{ss}, nil
	case "between":
		vs, ok := list2(f.Value)
		if !ok || len(vs) != 2 || c.kind == kText || c.kind == kBool {
			break
		}
		var conds []string
		var args []any
		for i, x := range vs {
			if x == nil || fmt.Sprint(x) == "" {
				continue // open-ended range
			}
			v, err := scalar(c, x)
			if err != nil {
				return "", nil, err
			}
			conds = append(conds, ref+[]string{" >= ", " <= "}[i]+ph)
			args = append(args, v)
		}
		if len(conds) == 0 {
			return "", nil, badQuery("between on " + c.name + " needs at least one bound")
		}
		return strings.Join(conds, " AND "), args, nil
	}
	return "", nil, badQuery(fmt.Sprintf("operator %q does not apply to %s", f.Op, c.name))
}

// runList executes l with the request's sort, search, filters and cursor and returns one page.
func runList[T any](c *gin.Context, d *db.DB, l listing) (pageOut[T], error) {
	var out pageOut[T]
	cols := map[string]col{}
	for _, x := range l.cols {
		cols[x.name] = x
	}
	idName := l.id
	if idName == "" {
		idName = "id"
	}
	idCol, ok := cols[idName]
	if !ok {
		idCol = txt(idName)
	}
	idRef, idCast := idCol.ref(), "uuid"
	if l.idText {
		idRef, idCast = idCol.ref()+"::text", "text"
	}

	// Sort
	sc, ok := cols[c.Query("sort")]
	if !ok || !sc.sort {
		sc = cols[l.sort]
	}
	order := strings.ToLower(c.Query("order"))
	if order != "asc" && order != "desc" {
		order = map[bool]string{true: "asc", false: "desc"}[l.asc]
		if c.Query("sort") != "" && sc.name == c.Query("sort") {
			order = "asc"
		}
	}
	out.Sort, out.Order = sc.name, order

	// Search and filters
	var where []string
	var args []any
	if q := strings.TrimSpace(c.Query("q")); q != "" {
		if len(q) > 200 {
			return out, badQuery("search is limited to 200 characters")
		}
		if l.search != nil {
			cond, a := l.search(q)
			where, args = append(where, "("+cond+")"), append(args, a...)
		} else {
			var ors []string
			for _, x := range l.cols {
				if x.search {
					ors = append(ors, x.ref()+"::text ILIKE ?")
					args = append(args, "%"+likeEscape(q)+"%")
				}
			}
			if len(ors) > 0 {
				where = append(where, "("+strings.Join(ors, " OR ")+")")
			}
		}
	}
	filtered := map[string]bool{}
	if raw := c.Query("filters"); raw != "" {
		dec := json.NewDecoder(strings.NewReader(raw))
		dec.UseNumber()
		var fs []filterIn
		if err := dec.Decode(&fs); err != nil {
			return out, badQuery("filters must be a JSON list of {field, op, value}")
		}
		if len(fs) > 20 {
			return out, badQuery("at most 20 filters")
		}
		for _, f := range fs {
			x, ok := cols[f.Field]
			if !ok || !x.filter {
				return out, badQuery("can't filter on " + f.Field)
			}
			cond, a, err := condition(x, f)
			if err != nil {
				return out, err
			}
			where, args = append(where, cond), append(args, a...)
			filtered[f.Field] = true
		}
	}
	for field, cond := range l.unless {
		if !filtered[field] {
			where = append(where, cond)
		}
	}

	base := "FROM (" + l.from + ") t"
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	ctx := c.Request.Context()

	// Cursor (only valid for the same sort)
	q, qargs := "SELECT t.* "+base+cond, append(append([]any{}, l.args...), args...)
	cur := c.Query("cursor")
	if cur != "" {
		var k cursorIn
		b, err := base64.RawURLEncoding.DecodeString(cur)
		if err != nil || json.Unmarshal(b, &k) != nil || k.S != sc.name || k.O != order {
			return out, badQuery("the cursor doesn't match this sort; start from the first page")
		}
		cmp := "<"
		if order == "asc" {
			cmp = ">"
		}
		kw := "(" + sc.key() + ", " + idRef + ") " + cmp + " (CAST(? AS " + sc.cast() + "), CAST(? AS " + idCast + "))"
		if cond == "" {
			q += " WHERE " + kw
		} else {
			q += " AND " + kw
		}
		qargs = append(qargs, k.K, k.I)
	} else {
		var n int64
		if err := d.Conn(ctx).Raw("SELECT count(*) "+base+cond, append(append([]any{}, l.args...), args...)...).Row().Scan(&n); err != nil {
			return out, err
		}
		out.Total = &n
	}
	dir := strings.ToUpper(order)
	lim := limitOf(c)
	q += " ORDER BY " + sc.key() + " " + dir + ", " + idRef + " " + dir + " LIMIT ?"
	qargs = append(qargs, lim+1)
	rows, err := list[T](ctx, d, q, qargs...)
	if err != nil {
		return out, err
	}
	if len(rows) > lim {
		rows = rows[:lim]
		last := reflect.ValueOf(rows[lim-1])
		kv, ok1 := jsonField(last, sc.name)
		iv, ok2 := jsonField(last, idName)
		if !ok1 || !ok2 {
			return out, fmt.Errorf("listing: row has no field %q or %q", sc.name, idName)
		}
		b, _ := json.Marshal(cursorIn{S: sc.name, O: order, K: keyString(kv, sc), I: fmt.Sprint(deref(iv).Interface())})
		out.NextCursor = base64.RawURLEncoding.EncodeToString(b)
	}
	out.Items = rows
	return out, nil
}

// jsonField finds a struct field by its JSON name, looking into embedded structs.
func jsonField(v reflect.Value, name string) (reflect.Value, bool) {
	v = deref(v)
	if v.Kind() != reflect.Struct {
		return reflect.Value{}, false
	}
	t := v.Type()
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if tag == name {
			return v.Field(i), true
		}
		if f.Anonymous && tag == "" {
			if fv, ok := jsonField(v.Field(i), name); ok {
				return fv, true
			}
		}
	}
	return reflect.Value{}, false
}

func deref(v reflect.Value) reflect.Value {
	for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
		if v.IsNil() {
			return v
		}
		v = v.Elem()
	}
	return v
}

func keyString(v reflect.Value, c col) string {
	v = deref(v)
	if (v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface) && v.IsNil() {
		return c.sentinel()
	}
	switch x := v.Interface().(type) {
	case time.Time:
		return x.UTC().Format(time.RFC3339Nano)
	case float32, float64:
		return strconv.FormatFloat(v.Float(), 'g', -1, 64)
	case json.RawMessage:
		return string(x)
	}
	return fmt.Sprint(v.Interface())
}
