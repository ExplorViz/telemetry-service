package params

import (
	"net/url"
	"testing"
)

func parse(t *testing.T, rawQuery string) *Parser {
	t.Helper()
	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		t.Fatal(err)
	}
	return New(query)
}

func TestParserReadsValidParameters(t *testing.T) {
	p := parse(t, "name=abc&limit=25&deep=true&shallow=false&sortBy=oldest")

	if s := p.OptString("name"); s == nil || *s != "abc" {
		t.Errorf("got name %v, want abc", s)
	}
	if v := p.OptUint("limit"); v == nil || *v != 25 {
		t.Errorf("got limit %v, want 25", v)
	}
	if !p.Bool("deep") || p.Bool("shallow") {
		t.Error("got wrong boolean values")
	}
	if v := Enum(p, "sortBy", map[string]int{"newest": 1, "oldest": 2}); v != 2 {
		t.Errorf("got sorting %d, want 2", v)
	}
	if err := p.Err(); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestParserUsesDefaultsForAbsentParameters(t *testing.T) {
	p := parse(t, "")

	if p.OptString("name") != nil || p.OptUint("limit") != nil || p.Bool("deep") {
		t.Error("absent optional parameters should have no value")
	}
	if v := p.Uint("offset", 7); v != 7 {
		t.Errorf("got offset %d, want 7", v)
	}
	if v := EnumOr(p, "sortBy", 1, map[string]int{"oldest": 2}); v != 1 {
		t.Errorf("got sorting %d, want 1", v)
	}
	if p.AllOrNone("cursorId", "cursorTimestamp") {
		t.Error("absent parameters should not be reported as present")
	}
	if err := p.Err(); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestParserRejectsInvalidParameters(t *testing.T) {
	read := map[string]func(p *Parser){
		"limit=abc":      func(p *Parser) { p.OptUint("limit") },
		"limit=-1":       func(p *Parser) { p.OptUint("limit") },
		"limit=1.5":      func(p *Parser) { p.Uint("limit", 0) },
		"deep=yes":       func(p *Parser) { p.Bool("deep") },
		"sortBy=random":  func(p *Parser) { EnumOr(p, "sortBy", 1, map[string]int{"oldest": 2}) },
		"":               func(p *Parser) { Enum(p, "sortBy", map[string]int{"oldest": 2}) },
		"cursorId=abc":   func(p *Parser) { p.AllOrNone("cursorId", "cursorTimestamp") },
		"cursorId=&x=10": func(p *Parser) { p.AllOrNone("cursorId", "x") },
	}

	for rawQuery, readParam := range read {
		p := parse(t, rawQuery)
		readParam(p)
		if p.Err() == nil {
			t.Errorf("expected error for query %q", rawQuery)
		}
	}
}

func TestParserKeepsFirstError(t *testing.T) {
	p := parse(t, "from=abc&to=def")
	p.OptUint("from")
	first := p.Err()
	p.OptUint("to")

	if first == nil || p.Err() != first {
		t.Errorf("got error %v, want %v", p.Err(), first)
	}
}
