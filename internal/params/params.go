// Package params parses the query parameters of incoming requests.
package params

import (
	"fmt"
	"net/url"
	"strconv"
)

// A Parser reads query parameters and remembers the first invalid one that it encounters.
// This allows reading all parameters of a request before checking once whether they are valid (see [Parser.Err]).
type Parser struct {
	query url.Values
	err   error
}

// New returns a Parser for the given query parameters.
func New(query url.Values) *Parser {
	return &Parser{query: query}
}

// Err returns an error describing the first invalid parameter that was read, or nil if all of them were valid.
func (p *Parser) Err() error {
	return p.err
}

func (p *Parser) fail(format string, args ...any) {
	if p.err == nil {
		p.err = fmt.Errorf(format, args...)
	}
}

func (p *Parser) invalid(name string) {
	p.fail("invalid value %q for parameter %q", p.query.Get(name), name)
}

// String returns the value of an optional parameter.
func (p *Parser) String(name string) string {
	return p.query.Get(name)
}

// OptString returns the value of an optional parameter, or nil if it is absent.
func (p *Parser) OptString(name string) *string {
	s := p.query.Get(name)
	if s == "" {
		return nil
	}
	return &s
}

// OptUint returns the value of an optional unsigned integer parameter, or nil if it is absent.
func (p *Parser) OptUint(name string) *uint64 {
	s := p.query.Get(name)
	if s == "" {
		return nil
	}

	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil {
		p.invalid(name)
		return nil
	}
	return &v
}

// Uint returns the value of an optional unsigned integer parameter, or def if it is absent.
func (p *Parser) Uint(name string, def uint64) uint64 {
	if v := p.OptUint(name); v != nil {
		return *v
	}
	return def
}

// Bool returns the value of an optional boolean parameter, which is false if it is absent.
func (p *Parser) Bool(name string) bool {
	switch p.query.Get(name) {
	case "true":
		return true
	case "", "false":
		return false
	default:
		p.invalid(name)
		return false
	}
}

// AllOrNone reports whether all the named parameters are present. They belong together,
// such as the parts of a pagination cursor, so providing only some of them is invalid.
func (p *Parser) AllOrNone(names ...string) bool {
	present := 0
	for _, name := range names {
		if p.query.Get(name) != "" {
			present++
		}
	}

	if present > 0 && present < len(names) {
		p.fail("provided some, but not all of the parameters %q", names)
	}
	return present == len(names)
}

// Enum returns the value that a required parameter selects from the given values.
func Enum[T any](p *Parser, name string, values map[string]T) T {
	v, ok := values[p.query.Get(name)]
	if !ok {
		p.invalid(name)
	}
	return v
}

// EnumOr returns the value that an optional parameter selects from the given values, or def if it is absent.
func EnumOr[T any](p *Parser, name string, def T, values map[string]T) T {
	if p.query.Get(name) == "" {
		return def
	}
	return Enum(p, name, values)
}
