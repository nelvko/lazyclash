package app

import (
	"crypto/x509"
	"encoding/pem"
	"net"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestCopySavedControllerAddressAndSecret(t *testing.T) {
	a, _ := installedApp(t)
	ctx := t.Context()
	current, err := a.GetRuntimeSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, https := range []bool{false, true} {
		if value, err := a.GetControllerAddress(ctx, current, https); err == nil || value != "" {
			t.Fatal("disabled controller returned a client address")
		}
	}

	server := httptest.NewTLSServer(nil)
	t.Cleanup(server.Close)
	cert := server.TLS.Certificates[0]
	key, err := x509.MarshalPKCS8PrivateKey(cert.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	ports := availableSettings(t)
	next := current
	next.MixedPort = 0
	next.ControllerHost, next.ControllerPort = "0.0.0.0", ports.ControllerPort
	next.HTTPSAddress = net.JoinHostPort("127.0.0.1", strconv.Itoa(ports.MixedPort))
	dir := t.TempDir()
	next.CertificatePath, next.PrivateKeyPath = filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	write(t, next.CertificatePath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]}))
	write(t, next.PrivateKeyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}))
	next.NewSecret = "synthetic-controller-access-key"
	plan, err := a.PrepareRuntimeSettingsEdit(ctx, current, next)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ApplyRuntimeSettings(ctx, plan); err != nil {
		t.Fatal(err)
	}
	saved, err := a.GetRuntimeSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for https, want := range map[bool]string{false: "http://127.0.0.1:" + strconv.Itoa(next.ControllerPort), true: "https://" + next.HTTPSAddress} {
		address, err := a.GetControllerAddress(ctx, saved, https)
		if err != nil || address != want {
			t.Fatal("wrong saved controller address", err)
		}
	}
	if secret, err := a.GetControllerSecret(ctx, saved); err != nil || secret != next.NewSecret {
		t.Fatal("could not explicitly copy the stored controller secret")
	}
	draft := saved
	draft.NewSecret = "unsaved-replacement"
	for _, stale := range []RuntimeSettings{current, draft} {
		if address, err := a.GetControllerAddress(ctx, stale, false); err == nil || address != "" {
			t.Fatal("superseded settings or a draft returned an address")
		}
		if secret, err := a.GetControllerSecret(ctx, stale); err == nil || secret != "" || strings.Contains(err.Error(), next.NewSecret) || strings.Contains(err.Error(), draft.NewSecret) {
			t.Fatal("superseded settings or a draft exposed a credential")
		}
	}
	plan, err = a.PrepareRuntimeSettingsEdit(ctx, saved, draft)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ApplyRuntimeSettings(ctx, plan); err != nil {
		t.Fatal(err)
	}
	if secret, err := a.GetControllerSecret(ctx, saved); err == nil || secret != "" {
		t.Fatal("the old editor received a key rotated without changing any listener")
	}
}

func TestCopyControllerSecretRejectsReinstalledInstance(t *testing.T) {
	a, _ := installedApp(t)
	ctx := t.Context()
	first, err := a.GetRuntimeSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	unbound := first
	unbound.installationID = ""
	if secret, err := a.GetControllerSecret(ctx, unbound); err == nil || secret != "" {
		t.Fatal("settings without a saved installation identity exposed a credential")
	}
	if err := a.RemoveCore(ctx); err != nil {
		t.Fatal(err)
	}
	if err := a.Install(ctx, "", nil); err != nil {
		t.Fatal(err)
	}
	if secret, err := a.GetControllerSecret(ctx, first); err == nil || secret != "" {
		t.Fatal("a stale editor received the new installation's secret")
	}
}
