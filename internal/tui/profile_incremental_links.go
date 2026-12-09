package tui

import (
	"errors"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo/sharelink"
	"github.com/nelvko/lazyclash/internal/profile"
)

const incrementalPasteLimit = profile.MaxDocumentSize

func parseIncrementalLinks(raw string) ([]map[string]any, error) {
	if len(raw) > incrementalPasteLimit {
		return nil, diagnostic.New("customization.editor.paste_limit", "Paste up to 8 MiB at a time.")
	}
	nodes, err := sharelink.Parse(raw)
	if err == nil {
		return nodes, nil
	}
	var failure *sharelink.LineError
	if errors.As(err, &failure) {
		switch failure.Kind {
		case "empty":
			return nil, diagnostic.New("customization.editor.links_empty", "Paste at least one node URI.")
		case "scheme":
			return nil, diagnostic.New("customization.editor.link_scheme", "Unsupported node link protocol on line %d. You can paste configuration edits as YAML in Advanced.", failure.Line)
		case "option":
			return nil, diagnostic.New("customization.editor.link_option", "Unsupported node link option on line %d. Paste configuration edits as YAML in Advanced to preserve those settings.", failure.Line)
		default:
			if failure.Line > 0 {
				return nil, diagnostic.New("customization.editor.link_error", "Invalid or incomplete node link on line %d.", failure.Line)
			}
		}
	}
	// The converter should only return LineError; never show raw import errors.
	return nil, diagnostic.New("customization.editor.link_invalid", "Unable to parse the node links.")
}
