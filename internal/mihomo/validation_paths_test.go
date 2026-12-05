package mihomo

import (
	"bytes"
	"reflect"
	"testing"
)

func TestValidationConfigOnlyRebasesRuntimeAssets(t *testing.T) {
	raw := []byte(`tls: {certificate: /runtime/cert.pem, private-key: /runtime/key.pem}
proxies:
- {type: ssh, name: /runtime/id, username: /runtime/id, private-key: /runtime/id}
- {type: wireguard, private-key: /runtime/id}
- {type: ssh, PRIVATE_KEY: /runtime/alias}
- {type: tailscale, state-dir: /runtime/state}
- {type: zerotier, planet: /runtime/planet, state-dir: /runtime-extra/state}
- {type: hysteria2, realm-opts: {certificate: /runtime/client.pem, token: /runtime/id}}
- {type: vless, xhttp-opts: {download-settings: {private-key: /runtime/key.pem}}}
proxy-providers:
  local:
    type: inline
    payload: [{type: socks5, private-key: /runtime/embedded.pem, password: /runtime/id}]
rule-providers: {local: {type: file, path: /runtime/rules.yaml}}
geox-url: {geosite: "https://example.test/runtime/site.dat"}
`)
	out, err := ValidationConfig(raw, "/runtime")
	if err != nil {
		t.Fatal(err)
	}
	// Parse both YAML values: the candidate can reformat YAML, but only
	// filesystem references under the actual -d root change interpretation.
	expected := raw
	for _, v := range [][2]string{{"PRIVATE_KEY: /runtime/alias", "PRIVATE_KEY: alias"}, {"certificate: /runtime/", "certificate: "}, {"private-key: /runtime/key.pem", "private-key: key.pem"}, {"type: ssh, name: /runtime/id, username: /runtime/id, private-key: /runtime/id", "type: ssh, name: /runtime/id, username: /runtime/id, private-key: id"}, {"state-dir: /runtime/", "state-dir: "}, {"planet: /runtime/", "planet: "}, {"private-key: /runtime/embedded.pem", "private-key: embedded.pem"}, {"path: /runtime/", "path: "}} {
		expected = bytes.ReplaceAll(expected, []byte(v[0]), []byte(v[1]))
	}
	want, err := decodeConfig(expected)
	if err != nil {
		t.Fatal(err)
	}
	got, err := decodeConfig(out)
	if err != nil || !reflect.DeepEqual(want, got) {
		t.Fatal("changed a non-path field or failed to map a native asset path", err)
	}
	same, err := ValidationConfig(out, "/runtime")
	if err != nil || !bytes.Equal(out, same) {
		t.Fatalf("reprocessing a candidate changed it: %v", err)
	}
}
