package ghtest

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"text/scanner"
)

// object is a thing of the world: its fields, of which some take arguments.
type object map[string]any

type resolver func(args map[string]any) any

// field is one that a query selects.
type field struct {
	alias, name string
	args        map[string]any
	on          string // for an inline fragment, its type
	of          []field
}

// parser reads the part of GraphQL that the adapter uses. It panics on anything else, so that a
// query that GitHub would refuse fails here too.
type parser struct {
	scanner.Scanner
	token     rune
	variables map[string]any
}

func parse(query string, variables map[string]any) (kind string, of []field) {
	p := &parser{variables: variables}
	p.Init(strings.NewReader(query))
	p.Mode = scanner.ScanIdents | scanner.ScanInts | scanner.ScanStrings
	p.Error = func(_ *scanner.Scanner, message string) { panic("graphql: " + message) }
	p.next()
	kind = p.ident()
	if p.token == '(' {
		p.declared()
	}
	of = p.selection()
	if p.token != scanner.EOF {
		panic("graphql: more after the query")
	}
	return kind, of
}

func (p *parser) next() { p.token = p.Scan() }

func (p *parser) want(token rune) {
	if p.token != token {
		panic(fmt.Sprintf("graphql: %q instead of %q at %s", p.TokenText(), string(token), p.Pos()))
	}
	p.next()
}

func (p *parser) ident() string {
	if p.token != scanner.Ident {
		panic(fmt.Sprintf("graphql: %q is no name at %s", p.TokenText(), p.Pos()))
	}
	name := p.TokenText()
	p.next()
	return name
}

// declared reads the variables' types: each has to be given, unless it can be null.
func (p *parser) declared() {
	p.want('(')
	for p.token != ')' {
		p.want('$')
		name := p.ident()
		p.want(':')
		p.ident()
		required := p.token == '!'
		if required {
			p.next()
		}
		if value, ok := p.variables[name]; !ok || required && value == nil {
			panic("graphql: the variable " + name + " is not given")
		}
		if p.token == ',' {
			p.next()
		}
	}
	p.next()
}

func (p *parser) selection() (out []field) {
	p.want('{')
	for p.token != '}' {
		if p.token == '.' {
			p.want('.')
			p.want('.')
			p.want('.')
			if p.ident() != "on" {
				panic("graphql: only inline fragments are known")
			}
			out = append(out, field{on: p.ident(), of: p.selection()})
			continue
		}
		f := field{name: p.ident(), args: map[string]any{}}
		f.alias = f.name
		if p.token == ':' {
			p.next()
			f.name = p.ident()
		}
		if p.token == '(' {
			f.args = p.arguments('(', ')')
		}
		if p.token == '{' {
			f.of = p.selection()
		}
		out = append(out, f)
	}
	p.next()
	return out
}

func (p *parser) arguments(start, end rune) map[string]any {
	out := map[string]any{}
	p.want(start)
	for p.token != end {
		name := p.ident()
		p.want(':')
		out[name] = p.value()
		if p.token == ',' {
			p.next()
		}
	}
	p.next()
	return out
}

func (p *parser) value() any {
	switch p.token {
	case '$':
		p.next()
		name := p.ident()
		value, ok := p.variables[name]
		if !ok {
			panic("graphql: there is no variable " + name)
		}
		return value
	case '{':
		return p.arguments('{', '}')
	case '[':
		p.next()
		var out []any
		for p.token != ']' {
			out = append(out, p.value())
			if p.token == ',' {
				p.next()
			}
		}
		p.next()
		return out
	case scanner.Int:
		n, _ := strconv.Atoi(p.TokenText())
		p.next()
		return float64(n)
	}
	return p.ident()
}

// answer picks the selected fields of a value.
func answer(value any, of []field) any {
	switch v := value.(type) {
	case nil:
		return nil
	case []object:
		out := []any{}
		for _, one := range v {
			out = append(out, answer(one, of))
		}
		return out
	case object:
		if v == nil {
			return nil
		}
		if len(of) == 0 {
			panic("graphql: an object without a selection")
		}
		out := map[string]any{}
		v.pick(of, out)
		return out
	}
	if len(of) > 0 {
		panic("graphql: a selection of a plain value")
	}
	return value
}

func (o object) pick(of []field, out map[string]any) {
	for _, f := range of {
		if f.on != "" {
			if f.on == o["__typename"] {
				o.pick(f.of, out)
			}
			continue
		}
		value, ok := o[f.name]
		if !ok {
			panic(fmt.Sprintf("graphql: %v has no field %s", o["__typename"], f.name))
		}
		if call, ok := value.(resolver); ok {
			value = call(f.args)
		} else if len(f.args) > 0 {
			panic("graphql: " + f.name + " takes no arguments")
		}
		if f.of == nil {
			if _, whole := value.(object); whole {
				panic("graphql: " + f.name + " needs a selection")
			}
		}
		out[f.alias] = answer(value, f.of)
	}
}

// connection is a list as GitHub gives them. It wants to be told how many.
func connection(all []object) resolver {
	return func(args map[string]any) any {
		first, isFirst := args["first"].(float64)
		last, isLast := args["last"].(float64)
		n := int(first + last)
		if isFirst == isLast || n < 1 || n > 100 {
			panic("graphql: a list needs first or last, from 1 to 100")
		}
		from, to := 0, min(n, len(all))
		if isLast {
			from, to = max(0, len(all)-n), len(all)
		}
		if after, ok := args["after"].(string); ok {
			from, _ = strconv.Atoi(after)
			from = min(from, len(all))
			to = min(len(all), from+n)
		}
		return object{"totalCount": len(all), "nodes": append([]object{}, all[from:to]...),
			"pageInfo": object{"hasNextPage": to < len(all), "endCursor": strconv.Itoa(to)}}
	}
}

func text(value any) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}
