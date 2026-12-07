package tui

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/goccy/go-yaml/lexer"
	"github.com/goccy/go-yaml/token"

	"github.com/nelvko/lazyclash/internal/tui/theme"
)

var (
	yamlKey     = ansi.NewStyle().ForegroundColor(lipgloss.Color(theme.Accent)).String()
	yamlString  = ansi.NewStyle().ForegroundColor(lipgloss.Color(theme.Success)).String()
	yamlLiteral = ansi.NewStyle().ForegroundColor(lipgloss.Color(theme.Warning)).String()
	yamlComment = ansi.NewStyle().ForegroundColor(lipgloss.Color(theme.Muted)).String()
)

func yamlTokenStyle(t *token.Token) string {
	if t.NextType() == token.MappingValueType {
		return yamlKey
	}
	switch t.Type {
	case token.StringType, token.SingleQuoteType, token.DoubleQuoteType, token.FoldedType, token.LiteralType:
		return yamlString
	case token.BoolType, token.NullType, token.IntegerType, token.BinaryIntegerType, token.OctetIntegerType,
		token.HexIntegerType, token.FloatType, token.InfinityType, token.NanType:
		return yamlLiteral
	case token.CommentType:
		return yamlComment
	}
	return ""
}

// Color the original, terminal-safe source without reserializing YAML.
func highlightRuntimeYAML(source string) string {
	var out strings.Builder
	out.Grow(len(source))
	rest := source
	for _, t := range lexer.Tokenize(source) {
		tail, ok := strings.CutPrefix(rest, t.Origin)
		if !ok || t.Type == token.InvalidType {
			return source
		}
		rest = tail
		style := yamlTokenStyle(t)
		if style == "" {
			out.WriteString(t.Origin)
			continue
		}
		// The viewport can start partway through a multiline scalar. Each
		// line must carry its own style and leave the following line clean.
		for part := range strings.Lines(t.Origin) {
			line, newline := strings.CutSuffix(part, "\n")
			if line != "" {
				out.WriteString(style)
				out.WriteString(line)
				out.WriteString(ansi.ResetStyle)
			}
			if newline {
				out.WriteByte('\n')
			}
		}
	}
	out.WriteString(rest) // The last token can leave trailing whitespace.
	return out.String()
}
