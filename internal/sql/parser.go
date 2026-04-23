package sql

import (
	"fmt"
	"strings"
	"unicode"
)

// Parse parses a single SQL statement.
//
// Supported grammar:
//
//	SELECT ( "*" | identList ) FROM identifier [ WHERE comparison ]
//	comparison ::= identifier "=" string
//	CREATE TABLE identifier "(" columnDefList ")" SETTINGS "(" settingList ")"
//	columnDef ::= identifier type (FIELD dottedPath | VALUE literal)
//	setting ::= identifier "=" (string | identifier)
//
// Identifiers are either bare ([A-Za-z_][A-Za-z0-9_-]*) or double-quoted.
// Bare identifiers may contain '-' so namespace names like kube-system work
// without quotes; double quotes are also supported for SQL-like escaping.
// String literals are single-quoted, e.g. 'Running'.
func Parse(query string) (Statement, error) {
	tokens, err := tokenize(query)
	if err != nil {
		return nil, err
	}
	p := &parser{tokens: tokens}
	stmt, err := p.parseStmt()
	if err != nil {
		return nil, err
	}
	if p.peek().typ == tokSemicolon {
		p.next()
	}
	if p.peek().typ != tokEOF {
		return nil, fmt.Errorf("unexpected token after statement: %q", p.peek().val)
	}
	return stmt, nil
}

type parser struct {
	tokens []token
	pos    int
}

func (p *parser) peek() token {
	return p.tokens[p.pos]
}

func (p *parser) next() token {
	t := p.tokens[p.pos]
	if t.typ != tokEOF {
		p.pos++
	}
	return t
}

func (p *parser) matchKeyword(kw string) bool {
	t := p.peek()
	return t.typ == tokIdent && strings.EqualFold(t.val, kw)
}

// tryConsumeKeyword advances past the next token and returns true if it
// matches the given keyword (case-insensitive, unquoted). Borrowed from the
// AfterShip clickhouse-sql-parser pattern — lets callers cleanly handle
// optional clauses.
func (p *parser) tryConsumeKeyword(kw string) bool {
	if p.matchKeyword(kw) {
		p.next()
		return true
	}
	return false
}

func (p *parser) expectKeyword(kw string) error {
	t := p.next()
	if t.typ != tokIdent || !strings.EqualFold(t.val, kw) {
		return fmt.Errorf("expected %s, got %q", kw, t.val)
	}
	return nil
}

func (p *parser) expectToken(typ tokType, label string) error {
	t := p.next()
	if t.typ != typ {
		return fmt.Errorf("expected %s, got %q", label, t.val)
	}
	return nil
}

func (p *parser) parseStmt() (Statement, error) {
	switch {
	case p.matchKeyword("SELECT"):
		return p.parseSelect()
	case p.matchKeyword("CREATE"):
		return p.parseCreateTable()
	default:
		return nil, fmt.Errorf("expected SELECT or CREATE, got %q", p.peek().val)
	}
}

func (p *parser) parseSelect() (*SelectStmt, error) {
	if err := p.expectKeyword("SELECT"); err != nil {
		return nil, err
	}

	stmt := &SelectStmt{}

	if p.peek().typ == tokStar {
		p.next()
	} else {
		cols, err := p.parseIdentList()
		if err != nil {
			return nil, err
		}
		stmt.Columns = cols
	}

	if err := p.expectKeyword("FROM"); err != nil {
		return nil, err
	}

	ns, err := p.parseIdentOrQuoted()
	if err != nil {
		return nil, fmt.Errorf("expected table or namespace after FROM: %w", err)
	}
	stmt.From = ns

	where, err := p.tryParseWhere()
	if err != nil {
		return nil, err
	}
	stmt.Where = where

	return stmt, nil
}

func (p *parser) parseCreateTable() (*CreateTableStmt, error) {
	if err := p.expectKeyword("CREATE"); err != nil {
		return nil, err
	}
	if err := p.expectKeyword("TABLE"); err != nil {
		return nil, err
	}

	name, err := p.parseIdentOrQuoted()
	if err != nil {
		return nil, fmt.Errorf("expected table name after CREATE TABLE: %w", err)
	}
	if err := p.expectToken(tokLParen, "("); err != nil {
		return nil, err
	}

	var columns []ColumnDef
	for {
		if p.peek().typ == tokRParen {
			break
		}
		col, err := p.parseColumnDef()
		if err != nil {
			return nil, err
		}
		columns = append(columns, col)
		if p.peek().typ != tokComma {
			break
		}
		p.next()
	}
	if len(columns) == 0 {
		return nil, fmt.Errorf("CREATE TABLE requires at least one column")
	}
	if err := p.expectToken(tokRParen, ")"); err != nil {
		return nil, err
	}
	if err := p.expectKeyword("SETTINGS"); err != nil {
		return nil, err
	}
	if err := p.expectToken(tokLParen, "("); err != nil {
		return nil, err
	}
	settings, err := p.parseSettings()
	if err != nil {
		return nil, err
	}
	if err := p.expectToken(tokRParen, ")"); err != nil {
		return nil, err
	}

	return &CreateTableStmt{
		Name:     name,
		Columns:  columns,
		Settings: settings,
	}, nil
}

func (p *parser) parseColumnDef() (ColumnDef, error) {
	name, err := p.parseIdentOrQuoted()
	if err != nil {
		return ColumnDef{}, fmt.Errorf("expected column name: %w", err)
	}
	typ, err := p.parseIdentOrQuoted()
	if err != nil {
		return ColumnDef{}, fmt.Errorf("expected type for column %q: %w", name, err)
	}

	switch {
	case p.tryConsumeKeyword("FIELD"):
		path, err := p.parseFieldPath()
		if err != nil {
			return ColumnDef{}, fmt.Errorf("expected FIELD path for column %q: %w", name, err)
		}
		return ColumnDef{Name: name, Type: strings.ToUpper(typ), FieldPath: path}, nil
	case p.tryConsumeKeyword("VALUE"):
		value, err := p.parseSettingValue()
		if err != nil {
			return ColumnDef{}, fmt.Errorf("expected VALUE for column %q: %w", name, err)
		}
		return ColumnDef{Name: name, Type: strings.ToUpper(typ), Value: value}, nil
	default:
		return ColumnDef{}, fmt.Errorf("expected FIELD or VALUE for column %q, got %q", name, p.peek().val)
	}
}

func (p *parser) parseFieldPath() ([]string, error) {
	first, err := p.parseIdentOrQuoted()
	if err != nil {
		return nil, err
	}
	path := []string{first}
	for p.peek().typ == tokDot {
		p.next()
		part, err := p.parseIdentOrQuoted()
		if err != nil {
			return nil, err
		}
		path = append(path, part)
	}
	return path, nil
}

func (p *parser) parseSettings() (map[string]string, error) {
	settings := make(map[string]string)
	for {
		if p.peek().typ == tokRParen {
			break
		}
		key, err := p.parseIdentOrQuoted()
		if err != nil {
			return nil, fmt.Errorf("expected setting name: %w", err)
		}
		if err := p.expectToken(tokEq, "="); err != nil {
			return nil, err
		}
		value, err := p.parseSettingValue()
		if err != nil {
			return nil, fmt.Errorf("expected value for setting %q: %w", key, err)
		}
		settings[strings.ToLower(key)] = value
		if p.peek().typ != tokComma {
			break
		}
		p.next()
	}
	if len(settings) == 0 {
		return nil, fmt.Errorf("SETTINGS requires at least one key")
	}
	return settings, nil
}

func (p *parser) parseSettingValue() (string, error) {
	t := p.next()
	switch t.typ {
	case tokIdent, tokQuoted, tokString:
		if t.val == "" {
			return "", fmt.Errorf("empty value")
		}
		return t.val, nil
	case tokNumber:
		return t.val, nil
	default:
		return "", fmt.Errorf("got %q", t.val)
	}
}

func (p *parser) parseIdentList() ([]string, error) {
	var out []string
	for {
		name, err := p.parseIdentOrQuoted()
		if err != nil {
			return nil, err
		}
		out = append(out, name)
		if p.peek().typ != tokComma {
			break
		}
		p.next()
	}
	return out, nil
}

func (p *parser) parseIdentOrQuoted() (string, error) {
	t := p.next()
	switch t.typ {
	case tokIdent, tokQuoted:
		if t.val == "" {
			return "", fmt.Errorf("empty identifier")
		}
		return t.val, nil
	default:
		return "", fmt.Errorf("expected identifier, got %q", t.val)
	}
}

// tryParseWhere returns nil, nil when the next token is not WHERE.
func (p *parser) tryParseWhere() (Expr, error) {
	if !p.tryConsumeKeyword("WHERE") {
		return nil, nil
	}
	return p.parseComparison()
}

// parseComparison parses a single `<ident> = '<string>'` predicate.
// Extending to !=/</>/AND/OR is a matter of growing this function.
func (p *parser) parseComparison() (Expr, error) {
	lhsTok := p.next()
	if lhsTok.typ != tokIdent && lhsTok.typ != tokQuoted {
		return nil, fmt.Errorf("expected column name in WHERE, got %q", lhsTok.val)
	}

	opTok := p.next()
	if opTok.typ != tokEq {
		return nil, fmt.Errorf("expected '=' in WHERE, got %q", opTok.val)
	}

	rhsTok := p.next()
	if rhsTok.typ != tokString {
		return nil, fmt.Errorf("expected string literal after '=' in WHERE, got %q", rhsTok.val)
	}

	return &BinaryExpr{
		Op: OpEq,
		L:  &ColumnRef{Name: lhsTok.val},
		R:  &StringLit{Value: rhsTok.val},
	}, nil
}

// --- tokenizer ---

type tokType int

const (
	tokEOF tokType = iota
	tokIdent
	tokNumber
	tokQuoted
	tokString
	tokStar
	tokComma
	tokEq
	tokDot
	tokLParen
	tokRParen
	tokSemicolon
)

type token struct {
	typ tokType
	val string
}

func tokenize(s string) ([]token, error) {
	var out []token
	r := []rune(s)
	i := 0
	for i < len(r) {
		c := r[i]
		switch {
		case unicode.IsSpace(c):
			i++
		case c == '*':
			out = append(out, token{tokStar, "*"})
			i++
		case c == ',':
			out = append(out, token{tokComma, ","})
			i++
		case c == '=':
			out = append(out, token{tokEq, "="})
			i++
		case c == '.':
			out = append(out, token{tokDot, "."})
			i++
		case c == '(':
			out = append(out, token{tokLParen, "("})
			i++
		case c == ')':
			out = append(out, token{tokRParen, ")"})
			i++
		case c == ';':
			out = append(out, token{tokSemicolon, ";"})
			i++
		case c == '"':
			i++
			start := i
			for i < len(r) && r[i] != '"' {
				i++
			}
			if i >= len(r) {
				return nil, fmt.Errorf("unclosed quoted identifier")
			}
			out = append(out, token{tokQuoted, string(r[start:i])})
			i++
		case c == '\'':
			i++
			start := i
			for i < len(r) && r[i] != '\'' {
				i++
			}
			if i >= len(r) {
				return nil, fmt.Errorf("unclosed string literal")
			}
			out = append(out, token{tokString, string(r[start:i])})
			i++
		case isIdentStart(c):
			start := i
			for i < len(r) && isIdentPart(r[i]) {
				i++
			}
			out = append(out, token{tokIdent, string(r[start:i])})
		case unicode.IsDigit(c):
			start := i
			for i < len(r) && unicode.IsDigit(r[i]) {
				i++
			}
			out = append(out, token{tokNumber, string(r[start:i])})
		default:
			out = append(out, token{tokIdent, string(c)})
			i++
		}
	}
	out = append(out, token{tokEOF, ""})
	return out, nil
}

func isIdentStart(c rune) bool {
	return unicode.IsLetter(c) || c == '_'
}

func isIdentPart(c rune) bool {
	return unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_' || c == '-'
}
