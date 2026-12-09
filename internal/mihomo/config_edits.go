package mihomo

import (
	"bytes"
	"fmt"
	"io"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/diagnostic"
)

// ConfigEdits describes the edits saved separately from Mihomo YAML overrides.
// Names and rule occurrences are resolved against the post-override configuration.
type ConfigEdits struct {
	Rules   RuleEdits
	Proxies []OutboundEdit
	Groups  []OutboundEdit
}

type RuleEdits struct {
	Prepend []string
	Append  []string
	Changes []RuleChange
	Remove  []string // Suppress all source rows with the exact text.
}

type RuleKey struct {
	Text       string `yaml:"text"`
	Occurrence int    `yaml:"occurrence"` // One-based among rules with the same exact text.
}

type RuleChange struct {
	Target      RuleKey  `yaml:"target"`
	Replacement *string  `yaml:"replacement,omitempty"`
	Before      []string `yaml:"before,omitempty"`
	After       []string `yaml:"after,omitempty"`
}

type OutboundAction string

const (
	OutboundAdd    OutboundAction = "add"
	OutboundUpdate OutboundAction = "update"
	OutboundRemove OutboundAction = "remove" // Suppress the source row; any saved patch stays dormant.
)

type OutboundEdit struct {
	Name      string         `yaml:"name"`
	Action    OutboundAction `yaml:"action"`
	Prepend   bool           `yaml:"prepend,omitempty"`
	Fields    map[string]any `yaml:"fields,omitempty"`
	Members   ListEdits      `yaml:"members,omitempty"`
	Providers ListEdits      `yaml:"providers,omitempty"`
}

// ListEdits removes, adds, and then reorders references by name. Order replaces
// the slots occupied by its listed names and leaves unlisted members where they are.
type ListEdits struct {
	Add    []string `yaml:"add,omitempty"`
	Remove []string `yaml:"remove,omitempty"`
	Order  []string `yaml:"order,omitempty"`
}

type EditSource string

const (
	EditSourceBase          EditSource = "base"
	EditSourceOverlay       EditSource = "profile-override"
	EditSourceGlobalOverlay EditSource = "global-override"
	EditSourceCustom        EditSource = "custom"
	EditSourceModified      EditSource = "modified"
)

type RulePosition string

const (
	RulePrepend RulePosition = "prepend"
	RuleAppend  RulePosition = "append"
	RuleBefore  RulePosition = "before"
	RuleAfter   RulePosition = "after"
)

type RuleRow struct {
	Text     string
	Source   EditSource
	Target   RuleKey // Anchor in the post-override rules, if applicable.
	Position RulePosition
	Index    int  // Zero-based within Position for custom rules.
	Removed  bool // Only set on editor rows for suppressed source rules.
}

type OutboundRow struct {
	Name    string
	Target  string // Identity before editing, including before a rename.
	Fields  map[string]any
	Source  EditSource
	Prepend bool // Only set on custom rows placed before the source rows.
	Removed bool // Only set on editor rows for suppressed source outbounds.
}

type EditNotice struct {
	Path    string
	Code    string
	Message string
}

// ConfigEditView records the editable route definitions before and after edits.
// Fields may contain private configuration values and are only for inspection on demand.
type ConfigEditView struct {
	BaseRules        []RuleRow
	Rules            []RuleRow
	RuleEditorRows   []RuleRow // Effective order including suppressed source rows at their anchors.
	BaseProxies      []OutboundRow
	Proxies          []OutboundRow
	ProxyEditorRows  []OutboundRow // Effective order with suppressed source anchors retained.
	BaseGroups       []OutboundRow
	Groups           []OutboundRow
	GroupEditorRows  []OutboundRow // Effective order with suppressed source anchors retained.
	ProxyProviders   []string
	GroupMemberNames []string
	Notices          []EditNotice
	Managed          []string

	overlay map[string]EditSource
}

func (e ConfigEdits) Empty() bool {
	return e.Rules.Count()+len(e.Proxies)+len(e.Groups) == 0
}

func (e RuleEdits) Count() int {
	return len(e.Prepend) + len(e.Append) + len(e.Changes) + len(e.Remove)
}

func (e ListEdits) empty() bool {
	return len(e.Add)+len(e.Remove)+len(e.Order) == 0
}

func EncodeConfigEdits(edits ConfigEdits) ([]byte, error) {
	if edits.Empty() {
		return nil, nil
	}
	wire, err := newConfigEditsWire(edits)
	if err != nil {
		return nil, err
	}
	raw, err := yaml.Marshal(wire)
	if err != nil {
		return nil, invalidConfigEditsEncoding()
	}
	if len(raw) > MaxConfigSize {
		return nil, configEditsSize()
	}
	return raw, nil
}

func DecodeConfigEdits(raw []byte) (ConfigEdits, error) {
	if len(raw) == 0 {
		return ConfigEdits{}, nil
	}
	if len(raw) > MaxConfigSize {
		return ConfigEdits{}, configEditsSize()
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	decoder.KnownFields(true)
	var wire *configEditsWire
	if err := decoder.Decode(&wire); err != nil || wire == nil {
		return ConfigEdits{}, invalidConfigEditsEncoding()
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return ConfigEdits{}, invalidConfigEditsEncoding()
	}
	return wire.configEdits()
}

func invalidConfigEditsEncoding() error {
	return diagnostic.New("diagnostic.edits.encoding", "invalid configuration edits: expected one YAML mapping with known fields and unique keys")
}

func configEditsSize() error {
	return diagnostic.New("diagnostic.edits.size", "saved configuration edits exceed 8 MiB")
}

func (v *ConfigEditView) source(key string) EditSource {
	if v != nil && v.overlay[key] != "" {
		return v.overlay[key]
	}
	return EditSourceBase
}

func (v *ConfigEditView) notice(path, code, message string) {
	if v != nil {
		v.Notices = append(v.Notices, EditNotice{Path: path, Code: code, Message: message})
	}
}

func editPath(field string, index int) string {
	return fmt.Sprintf("%s[%d]", field, index+1)
}
