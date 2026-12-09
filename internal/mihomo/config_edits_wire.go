package mihomo

import (
	"slices"

	"gopkg.in/yaml.v3"
)

// Persist edits in one flat mapping; RuleEdits is only an in-memory grouping.
type configEditsWire struct {
	Prepend []string       `yaml:"prepend,omitempty"`
	Append  []string       `yaml:"append,omitempty"`
	Changes []RuleChange   `yaml:"changes,omitempty"`
	Remove  yaml.Node      `yaml:"remove,omitempty"`
	Proxies []OutboundEdit `yaml:"proxies,omitempty"`
	Groups  []OutboundEdit `yaml:"groups,omitempty"`
}

func newConfigEditsWire(edits ConfigEdits) (configEditsWire, error) {
	wire := configEditsWire{
		Prepend: edits.Rules.Prepend, Append: edits.Rules.Append, Changes: edits.Rules.Changes,
		Proxies: edits.Proxies, Groups: edits.Groups,
	}
	if _, err := indexRuleChanges(wire.Changes); err != nil {
		return configEditsWire{}, err
	}
	if _, err := ruleTextRemovals(edits.Rules.Remove); err != nil {
		return configEditsWire{}, err
	}
	if len(edits.Rules.Remove) > 0 {
		if err := wire.Remove.Encode(slices.Sorted(slices.Values(edits.Rules.Remove))); err != nil {
			return configEditsWire{}, invalidConfigEditsEncoding()
		}
	}
	return wire, nil
}

func (wire configEditsWire) configEdits() (ConfigEdits, error) {
	if _, err := indexRuleChanges(wire.Changes); err != nil {
		return ConfigEdits{}, err
	}
	remove, err := decodeRuleTextRemovals(&wire.Remove)
	if err != nil {
		return ConfigEdits{}, err
	}
	return ConfigEdits{
		Rules:   RuleEdits{Prepend: wire.Prepend, Append: wire.Append, Changes: wire.Changes, Remove: remove},
		Proxies: wire.Proxies, Groups: wire.Groups,
	}, nil
}

func decodeRuleTextRemovals(node *yaml.Node) ([]string, error) {
	if node.Kind == 0 {
		return nil, nil
	}
	if node.Kind == yaml.AliasNode {
		node = node.Alias
	}
	if node == nil || node.Kind != yaml.SequenceNode {
		return nil, invalidConfigEditsEncoding()
	}
	// Decode the nodes directly: YAML's []string decoder otherwise skips null
	// items and can coerce unquoted numbers or booleans into rule text.
	var texts []string
	for _, item := range node.Content {
		if item.Kind == yaml.AliasNode {
			item = item.Alias
		}
		if item == nil || item.Kind != yaml.ScalarNode || item.ShortTag() != "!!str" {
			return nil, invalidConfigEditsEncoding()
		}
		texts = append(texts, item.Value)
	}
	if _, err := ruleTextRemovals(texts); err != nil {
		return nil, err
	}
	return texts, nil
}
