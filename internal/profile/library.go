// Package profile stores profile metadata and snapshots independently of the
// core. Callers serialize mutations with the application lock.
package profile

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/store"
)

const MaxDocumentSize = 8 << 20
const LibraryVersion = 5

var idPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,47}$`)
var revisionPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func ValidID(id string) bool { return idPattern.MatchString(id) && id != "default" }

// Override stores one user-authored Mihomo YAML document and its switch.
type Override struct {
	Overrides         string `json:"overrides,omitempty"`
	OverridesDisabled bool   `json:"overrides_disabled,omitempty"`
}

func (o Override) Effective() string {
	if o.OverridesDisabled {
		return ""
	}
	return o.Overrides
}

func (o Override) ValidationStamp() string {
	if raw := o.Effective(); raw != "" {
		return Hash([]byte(raw))
	}
	return ""
}

// Customization stores the separate internal edit document and standard YAML
// override. The edit document is encoded by the core-specific builder.
type Customization struct {
	Override
	Edits string `json:"edits,omitempty"`
}

// Spec pins one downloaded or imported snapshot and its profile customization.
type Spec struct {
	Core     string `json:"core"`
	Revision string `json:"revision"`
	Customization
}

// ValidationFailure stores a catalog reason and its optional field and entry
// number. The library never needs a copy of the engine's diagnostic output.
type ValidationFailure struct {
	Code  string `json:"code"`
	Field string `json:"field,omitempty"`
	Entry int    `json:"entry,omitempty"`
}

type Record struct {
	Spec        Spec      `json:"spec"`
	Validated   bool      `json:"validated"` // engine validation, not network readiness
	Name        string    `json:"name"`
	NameSource  string    `json:"name_source"`
	NameBase    string    `json:"name_base"`
	Description string    `json:"description,omitempty"`
	Address     string    `json:"address"`
	UserAgent   string    `json:"user_agent,omitempty"`
	UpdatedAt   time.Time `json:"updated_at"`

	ValidationFailure ValidationFailure `json:"validation_failure,omitzero"`
	ValidatedGlobal   string            `json:"validated_global,omitempty"`
	EditNotices       int               `json:"edit_notices,omitempty"`
	Quota             Quota             `json:"quota,omitzero"`
}

// Library is an atomic index of profile metadata, sources and revisions.
// Blobs are written ahead of the index and can remain unreferenced after an
// interrupted write.
type Library struct {
	Version      int               `json:"version"`
	Profiles     map[string]Record `json:"profiles"`
	ProfileOrder []string          `json:"profile_order,omitempty"`
	Global       Override          `json:"global,omitzero"`
	Default      Customization     `json:"default,omitzero"`
}

type Repository struct{ Root string }

func Hash(raw []byte) string {
	h := sha256.Sum256(raw)
	return hex.EncodeToString(h[:])
}

// OrderedProfileIDs returns the saved order, followed by newly added IDs in
// ascending order. With no saved order the IDs are all in ascending order.
func (l Library) OrderedProfileIDs() []string {
	ids := make([]string, 0, len(l.Profiles))
	listed := make(map[string]bool, len(l.ProfileOrder))
	for _, id := range l.ProfileOrder {
		if _, exists := l.Profiles[id]; exists && !listed[id] {
			ids = append(ids, id)
			listed[id] = true
		}
	}
	sortedFrom := len(ids)
	for id := range l.Profiles {
		if !listed[id] {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids[sortedFrom:])
	return ids
}

// NewID uses an available explicit name when it fits the stable ID format.
func (l Library) NewID(preferred string) string {
	if _, exists := l.Profiles[preferred]; !exists && ValidID(preferred) {
		return preferred
	}
	for {
		var value [16]byte
		rand.Read(value[:])
		id := "p-" + hex.EncodeToString(value[:])
		if _, exists := l.Profiles[id]; !exists {
			return id
		}
	}
}

// ResolveID looks up an exact ID before matching a normalized display name.
func (l Library) ResolveID(reference string) (string, error) {
	if _, ok := l.Profiles[reference]; ok {
		return reference, nil
	}
	key := nameKey(reference)
	for id, entry := range l.Profiles {
		if nameKey(entry.Name) == key {
			return id, nil
		}
	}
	return "", diagnostic.New("diagnostic.profile.missing", "profile does not exist")
}

// SetName updates an existing record's label and provenance under its stable ID.
func (l *Library) SetName(id string, candidate NameCandidate) {
	entry := l.Profiles[id]
	entry.Name = uniqueName(candidate.Name, l.Profiles, id)
	entry.NameBase, entry.NameSource = candidate.Name, candidate.Source
	l.Profiles[id] = entry
}

func (r Repository) Load() (Library, []byte, error) {
	lib := Library{Version: LibraryVersion, Profiles: map[string]Record{}}
	info, err := os.Lstat(r.Root)
	if errors.Is(err, os.ErrNotExist) {
		return lib, nil, nil
	}
	if err != nil {
		return lib, nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return lib, nil, diagnostic.New("diagnostic.library.directory", "configuration library is not a real directory")
	}
	raw, err := store.Read(filepath.Join(r.Root, "library.json"))
	if errors.Is(err, os.ErrNotExist) {
		return lib, nil, nil
	}
	if err != nil {
		return lib, nil, err
	}
	var saved Library
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&saved) != nil || saved.validate() != nil || decoder.Decode(new(any)) != io.EOF {
		return Library{}, nil, diagnostic.New("diagnostic.library.invalidPreserved", "invalid configuration library; preserving it for inspection")
	}
	return saved, raw, nil
}

func (l Library) validate() error {
	invalid := diagnostic.New("diagnostic.library.invalid", "invalid configuration library")
	if l.Version != LibraryVersion || l.Profiles == nil {
		return invalid
	}
	if len(l.Global.Overrides) > MaxDocumentSize || !validCustomization(l.Default) {
		return invalid
	}
	if len(l.ProfileOrder) > 0 && !slices.Equal(l.ProfileOrder, l.OrderedProfileIDs()) {
		return invalid
	}
	used := make(map[string]bool)
	for name, record := range l.Profiles {
		p := record.Spec
		if !ValidID(name) || p.Core == "" || !revisionPattern.MatchString(p.Revision) || !validCustomization(p.Customization) {
			return invalid
		}
		if record.EditNotices < 0 || (record.ValidatedGlobal != "" && !revisionPattern.MatchString(record.ValidatedGlobal)) {
			return invalid
		}
		if record.Name == "" || record.NameBase == "" || record.Name != CleanName(record.Name) || record.NameBase != CleanName(record.NameBase) || record.Description != CleanDescription(record.Description) || used[nameKey(record.Name)] {
			return invalid
		}
		if !IsRemoteSource(record.Address) && !filepath.IsAbs(record.Address) {
			return invalid
		}
		if ua, err := SourceUserAgent(record.Address, record.UserAgent); err != nil || ua != record.UserAgent {
			return invalid
		}
		switch record.NameSource {
		case NameCustom, NameProvider, NameURL, NameFallback:
		default:
			return invalid
		}
		used[nameKey(record.Name)] = true
	}
	return nil
}

func validCustomization(c Customization) bool {
	return len(c.Overrides) <= MaxDocumentSize && len(c.Edits) <= MaxDocumentSize
}

// Save publishes an index after the caller has Put/Read its snapshots and
// validated affected profiles. It does not read every blob: unrelated corruption
// must not prevent removing a profile from the library.
func (r Repository) Save(lib Library, expected []byte) error {
	if len(lib.ProfileOrder) > 0 {
		// Imports and deletes publish their new order with the same index write.
		lib.ProfileOrder = lib.OrderedProfileIDs()
	}
	if err := lib.validate(); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(lib, "", "  ")
	if err != nil {
		return err
	}
	if len(raw) > 16<<20 {
		return diagnostic.New("diagnostic.library.size", "configuration library exceeds 16 MiB")
	}
	if err := store.Dir(r.Root); err != nil {
		return err
	}
	return store.Replace(filepath.Join(r.Root, "library.json"), raw, expected, 0600)
}

func (r Repository) Put(raw []byte) (string, error) {
	if len(raw) == 0 || len(raw) > MaxDocumentSize {
		return "", diagnostic.New("diagnostic.library.documentSize", "configuration must be nonempty and at most 8 MiB")
	}
	if err := store.Dir(r.Root); err != nil {
		return "", err
	}
	dir := filepath.Join(r.Root, "snapshots")
	if err := store.Dir(dir); err != nil {
		return "", err
	}
	revision := Hash(raw)
	path := filepath.Join(dir, revision+".yaml")
	old, err := store.Read(path)
	if err == nil {
		if Hash(old) != revision {
			return "", diagnostic.New("diagnostic.library.snapshotModified", "configuration snapshot was modified; preserving it")
		}
		return revision, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return revision, store.Replace(path, raw, nil, 0600)
}

func (r Repository) Read(revision string) ([]byte, error) {
	if !revisionPattern.MatchString(revision) {
		return nil, diagnostic.New("diagnostic.library.revision", "invalid configuration revision")
	}
	for _, path := range []string{r.Root, filepath.Join(r.Root, "snapshots")} {
		info, err := os.Lstat(path)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return nil, diagnostic.New("diagnostic.library.snapshotDirectory", "configuration snapshot directory is unsafe")
		}
	}
	raw, err := store.Read(filepath.Join(r.Root, "snapshots", revision+".yaml"))
	if err != nil {
		return nil, err
	}
	if len(raw) > MaxDocumentSize || Hash(raw) != revision {
		return nil, diagnostic.New("diagnostic.library.snapshotModified", "configuration snapshot was modified; preserving it")
	}
	return raw, nil
}
