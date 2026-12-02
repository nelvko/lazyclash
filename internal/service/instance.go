package service

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"

	"github.com/nelvko/lazyclash/internal/store"
)

const (
	SystemdBackend = "systemd"
	BuiltinBackend = "builtin"
	InstanceFile   = "instance.json"
)

// InstanceRecord identifies the installation even while a configuration or core
// update has made the current generation temporarily unavailable.
type InstanceRecord struct {
	ID      string `json:"id"`
	Backend string `json:"backend"`
}

var instanceID = regexp.MustCompile(`^[a-f0-9]{24}$`)

func ReadInstance(installation string) (InstanceRecord, error) {
	var record InstanceRecord
	raw, err := store.Read(filepath.Join(installation, InstanceFile))
	if err != nil {
		return record, err
	}
	if err := json.Unmarshal(raw, &record); err != nil || !instanceID.MatchString(record.ID) ||
		(record.Backend != SystemdBackend && record.Backend != BuiltinBackend) {
		return InstanceRecord{}, errors.New("invalid installation identity or core manager")
	}
	return record, nil
}
