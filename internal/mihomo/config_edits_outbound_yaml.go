package mihomo

import (
	"bytes"
	"maps"
	"slices"

	"gopkg.in/yaml.v3"
)

// This is the document for one outbound editor, not the persisted aggregate.
type outboundEditorYAML struct {
	Prepend []map[string]any `yaml:"prepend,omitempty"`
	Append  []map[string]any `yaml:"append,omitempty"`
	Remove  []string         `yaml:"remove,omitempty"`
}

// EncodeOutboundEditorYAML exposes native Mihomo mappings for additions, in
// reading order rather than storage order, and uses source names for removals.
func EncodeOutboundEditorYAML(edits []OutboundEdit) ([]byte, error) {
	var wire struct {
		Prepend []yaml.Node `yaml:"prepend"`
		Append  []yaml.Node `yaml:"append"`
		Remove  []string    `yaml:"remove"`
	}
	for _, edit := range edits {
		switch edit.Action {
		case OutboundAdd:
			definition, err := orderedOutboundEditorDefinition(edit)
			if err != nil {
				return nil, err
			}
			if edit.Prepend {
				wire.Prepend = append(wire.Prepend, definition)
			} else {
				wire.Append = append(wire.Append, definition)
			}
		case OutboundRemove:
			if edit.Prepend || len(edit.Fields) != 0 {
				return nil, invalidConfigEditsEncoding()
			}
			wire.Remove = append(wire.Remove, edit.Name)
		default:
			return nil, invalidConfigEditsEncoding()
		}
	}
	slices.Sort(wire.Remove)
	return encodeEditsYAML(wire)
}

var outboundEditorFieldOrder = [...]string{
	"name", "type", "server", "port",
	"proxies", "use",
	"username", "password", "uuid", "auth", "auth-str", "token", "cipher", "alterId", "flow",
	"tls", "servername", "sni", "skip-cert-verify", "client-fingerprint", "fingerprint", "alpn", "reality-opts",
	"network", "transport", "ws-opts", "http-opts", "h2-opts", "grpc-opts",
}

func orderedOutboundEditorDefinition(edit OutboundEdit) (yaml.Node, error) {
	fields := make(map[string]any, len(edit.Fields)+1)
	maps.Copy(fields, edit.Fields)
	fields["name"] = edit.Name
	var definition yaml.Node
	if err := definition.Encode(fields); err != nil {
		return yaml.Node{}, invalidConfigEditsEncoding()
	}

	// Reorder only this mapping's pairs. Leave the YAML encoder's rendering
	// of nested maps and the original order of all sequences intact.
	indices := make(map[string]int, len(fields))
	for i := 0; i < len(definition.Content); i += 2 {
		indices[definition.Content[i].Value] = i
	}
	content := make([]*yaml.Node, 0, len(definition.Content))
	appendPair := func(key string) {
		i := indices[key]
		content = append(content, definition.Content[i:i+2]...)
	}
	for _, key := range outboundEditorFieldOrder {
		if _, present := indices[key]; present {
			appendPair(key)
			delete(indices, key)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(indices)) {
		appendPair(key)
	}
	definition.Content = content
	return definition, nil
}

// DecodeOutboundEditorYAML reads this editor's native additions and exact names.
func DecodeOutboundEditorYAML(raw []byte) ([]OutboundEdit, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	var wire *outboundEditorYAML
	if err := decodeEditsYAML(raw, &wire); err != nil {
		return nil, err
	}
	if wire == nil || !validOutboundEditorSequences(raw) {
		return nil, invalidConfigEditsEncoding()
	}
	var edits []OutboundEdit
	for _, placement := range []struct {
		rows    []map[string]any
		prepend bool
	}{{wire.Prepend, true}, {wire.Append, false}} {
		for _, fields := range placement.rows {
			name, _ := fields["name"].(string)
			edits = append(edits, OutboundEdit{Name: name, Action: OutboundAdd, Prepend: placement.prepend, Fields: fields})
		}
	}
	for _, name := range wire.Remove {
		edits = append(edits, OutboundEdit{Name: name, Action: OutboundRemove})
	}
	// The runtime validator reports aggregate paths, not editor operations.
	if _, err := indexOutboundEdits("", edits); err != nil {
		return nil, invalidConfigEditsEncoding()
	}
	return edits, nil
}

func validOutboundEditorSequences(raw []byte) bool {
	// yaml.v3 can skip null sequence entries and coerce unquoted scalars into
	// []string. Check the source nodes before accepting the typed decode.
	var doc yaml.Node
	if yaml.Unmarshal(raw, &doc) != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i < len(doc.Content[0].Content); i += 2 {
		field, value := doc.Content[0].Content[i], doc.Content[0].Content[i+1]
		value = outboundYAMLValue(value)
		if value == nil || value.Kind != yaml.SequenceNode {
			return false
		}
		for _, row := range value.Content {
			row = outboundYAMLValue(row)
			if row == nil {
				return false
			}
			if field.Value == "remove" {
				if row.Kind != yaml.ScalarNode || row.ShortTag() != "!!str" {
					return false
				}
				continue
			}
			if row.Kind != yaml.MappingNode {
				return false
			}
			for j := 0; j < len(row.Content); j += 2 {
				if row.Content[j].Value == "name" {
					name := outboundYAMLValue(row.Content[j+1])
					if name == nil || name.Kind != yaml.ScalarNode || name.ShortTag() != "!!str" {
						return false
					}
				}
			}
		}
	}
	return true
}

func outboundYAMLValue(n *yaml.Node) *yaml.Node {
	if n.Kind == yaml.AliasNode {
		return n.Alias
	}
	return n
}
