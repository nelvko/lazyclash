package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUserInstanceBindingPreventsChangingInstallationPaths(t *testing.T) {
	registry := t.TempDir()
	first := &App{Home: filepath.Join(t.TempDir(), "lazyclash"), userBinding: registry}
	second := &App{Home: filepath.Join(t.TempDir(), "lazyclash"), userBinding: registry}
	if err := first.bindUserInstance(); err != nil {
		t.Fatal(err)
	}
	if err := second.bindUserInstance(); err == nil || !strings.Contains(err.Error(), first.Home) {
		t.Fatalf("expected refusal for a different registered home, got %v", err)
	}
	if err := second.releaseUserInstance(); err == nil {
		t.Fatal("different home removed the active binding")
	}
	if err := first.releaseUserInstance(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(first.userBindingPath()); !os.IsNotExist(err) {
		t.Fatalf("binding survived uninstall: %v", err)
	}
	if err := second.bindUserInstance(); err != nil {
		t.Fatal(err)
	}
}
