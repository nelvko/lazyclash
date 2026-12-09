package sharelink

import (
	"encoding/json"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// legacyFields consumes supported options and makes it possible to reject, rather
// than silently drop, extensions that we do not know how to represent.
type legacyFields struct {
	values map[string]string
	bad    bool
}

func (f *legacyFields) take(keys ...string) string {
	var value string
	var seen bool
	for _, key := range keys {
		if v, ok := f.values[key]; ok {
			f.bad = f.bad || seen && v != value
			value, seen = v, true
			delete(f.values, key)
		}
	}
	return value
}

func (f *legacyFields) done() bool { return !f.bad && len(f.values) == 0 }

func legacyQuery(raw string) (legacyFields, bool) {
	q, err := url.ParseQuery(raw)
	if err != nil {
		return legacyFields{}, false
	}
	out := legacyFields{values: make(map[string]string, len(q))}
	for key, values := range q {
		if len(values) != 1 || !validName(key) || !legacyText(values[0]) {
			return legacyFields{}, false
		}
		out.values[key] = values[0]
	}
	return out, true
}

func legacyBody(raw string) string {
	_, body, _ := strings.Cut(raw, "://")
	return body
}

func legacyText(value string) bool {
	return utf8.ValidString(value) && !strings.ContainsFunc(value, unicode.IsControl)
}

func legacyHost(host string) bool {
	return host != "" && legacyText(host) && !strings.ContainsFunc(host, unicode.IsSpace) && !strings.ContainsAny(host, "/?#@[]") &&
		(!strings.Contains(host, ":") || net.ParseIP(host) != nil)
}

func legacyEndpoint(address string) (string, int, bool) {
	host, port, err := net.SplitHostPort(address)
	n, ok := validPort(port)
	return host, n, err == nil && ok && legacyHost(host)
}

func legacyName(name, host string, port int) (string, bool) {
	if name == "" {
		name = net.JoinHostPort(host, strconv.Itoa(port))
	}
	return name, validName(name) && utf8.ValidString(name)
}

func legacyBool(raw string) (bool, bool) {
	switch strings.ToLower(raw) {
	case "1", "true", "yes", "on":
		return true, true
	case "0", "false", "no", "off":
		return false, true
	}
	return false, false
}

func legacyFlag(f *legacyFields, m map[string]any, field string, aliases ...string) {
	keys := append([]string{field}, aliases...)
	for _, key := range keys {
		if _, ok := f.values[key]; ok {
			raw := f.take(keys...)
			value, ok := legacyBool(raw)
			if !ok && (raw != "" || field == "skip-cert-verify") {
				f.bad = true
			}
			m[field] = value || raw == ""
			return
		}
	}
}

func shadowsocksCipher(value string) string {
	cipher := strings.ToLower(value)
	if cipher == "chacha20-poly1305" {
		return "chacha20-ietf-poly1305"
	}
	return cipher
}

func legacyOptional(m map[string]any, key, value string) {
	if value != "" {
		m[key] = value
	}
}

// parseSS accepts SIP002 (plain or base64 userinfo) and the older fully packed
// base64 authority. Keep plugin options typed as the Mihomo schema expects.
func parseSS(raw string) (map[string]any, string) {
	body, fragment, _ := strings.Cut(legacyBody(raw), "#")
	authority, query, _ := strings.Cut(body, "?")
	authority = strings.TrimSuffix(authority, "/")
	name, err := url.PathUnescape(fragment)
	if err != nil {
		return nil, "invalid"
	}
	f, ok := legacyQuery(query)
	if !ok {
		return nil, "invalid"
	}
	packed := !strings.Contains(authority, "@")
	if packed {
		decoded, ok := decodeBase64(authority)
		if !ok {
			return nil, "invalid"
		}
		authority = string(decoded)
	}
	at := strings.LastIndex(authority, "@")
	if at < 0 {
		return nil, "invalid"
	}
	auth, addr := authority[:at], authority[at+1:]
	method, password, plain := strings.Cut(auth, ":")
	if !packed {
		if plain {
			method, err = url.PathUnescape(method)
			if err != nil {
				return nil, "invalid"
			}
			password, err = url.PathUnescape(password)
		} else {
			var decoded []byte
			auth, err = url.PathUnescape(auth)
			decoded, ok = decodeBase64(auth)
			if !ok {
				return nil, "invalid"
			}
			method, password, plain = strings.Cut(string(decoded), ":")
		}
	}
	host, port, endpoint := legacyEndpoint(addr)
	name, named := legacyName(name, host, port)
	if err != nil || !plain || !endpoint || !named || !validName(method) || password == "" || !legacyText(password) {
		return nil, "invalid"
	}
	node := map[string]any{"name": name, "type": "ss", "server": host, "port": port, "cipher": shadowsocksCipher(method), "password": password, "udp": true}
	if plugin := f.take("plugin"); plugin != "" {
		kind, options, ok := parseSSPlugin(plugin)
		if !ok {
			return nil, "option"
		}
		node["plugin"], node["plugin-opts"] = kind, options
	}
	if plugin := f.take("v2ray-plugin"); plugin != "" {
		if node["plugin"] != nil {
			return nil, "option"
		}
		decoded, ok := decodeBase64(plugin)
		if !ok {
			return nil, "invalid"
		}
		var options map[string]any
		if json.Unmarshal(decoded, &options) != nil || len(options) == 0 {
			return nil, "invalid"
		}
		for key, value := range options {
			switch key {
			case "mode", "host", "path", "fingerprint", "name-cert-verify":
				s, ok := value.(string)
				if !ok || !legacyText(s) || (key == "mode" && s != "websocket") {
					return nil, "option"
				}
			case "tls", "mux", "skip-cert-verify", "v2ray-http-upgrade":
				if _, ok := value.(bool); !ok {
					return nil, "option"
				}
			default:
				return nil, "option"
			}
		}
		if _, ok := options["mode"]; !ok {
			options["mode"] = "websocket"
		}
		node["plugin"], node["plugin-opts"] = "v2ray-plugin", options
	}
	legacyFlag(&f, node, "udp-over-tcp", "uot")
	legacyFlag(&f, node, "tfo")
	legacyFlag(&f, node, "udp")
	if version := f.take("udp-over-tcp-version", "uot-version"); version != "" {
		if version != "1" && version != "2" {
			return nil, "option"
		}
		node["udp-over-tcp-version"], _ = strconv.Atoi(version)
	}
	if !f.done() {
		return nil, "option"
	}
	return node, ""
}

// Semicolons split SIP003 options unless escaped. Split the key only at the
// first '=' so credentials and paths do not lose embedded equals signs.
func parseSSPlugin(raw string) (string, map[string]any, bool) {
	var items []string
	var part strings.Builder
	escaped := false
	for _, r := range raw {
		switch {
		case escaped:
			part.WriteRune(r)
			escaped = false
		case r == '\\':
			escaped = true
		case r == ';':
			items = append(items, part.String())
			part.Reset()
		default:
			part.WriteRune(r)
		}
	}
	items = append(items, part.String())
	f := legacyFields{values: map[string]string{}}
	for _, item := range items[1:] {
		key, val, _ := strings.Cut(item, "=")
		if !validName(key) || !legacyText(val) {
			return "", nil, false
		}
		if _, exists := f.values[key]; exists {
			return "", nil, false
		}
		f.values[key] = val
	}
	fields := map[string]any{}
	kind := items[0]
	switch kind {
	case "obfs", "obfs-local", "simple-obfs", "simple-obfs-local":
		kind = "obfs"
		mode := f.take("obfs", "mode")
		if mode != "http" && mode != "tls" {
			return "", nil, false
		}
		fields["mode"] = mode
		legacyOptional(fields, "host", f.take("obfs-host", "host"))
	case "v2ray-plugin", "gost-plugin":
		mode := f.take("mode")
		if mode != "" && mode != "websocket" {
			return "", nil, false
		}
		fields["mode"] = "websocket"
		legacyOptional(fields, "host", f.take("host", "obfs-host"))
		for _, key := range []string{"path", "fingerprint", "name-cert-verify"} {
			legacyOptional(fields, key, f.take(key))
		}
		for _, key := range []string{"tls", "mux", "skip-cert-verify", "v2ray-http-upgrade"} {
			legacyFlag(&f, fields, key)
		}
	default:
		return "", nil, false
	}
	return kind, fields, !escaped && f.done()
}

func parseSSR(raw string) (map[string]any, string) {
	decoded, ok := decodeBase64(legacyBody(raw))
	if !ok || !legacyText(string(decoded)) {
		return nil, "invalid"
	}
	line, query, _ := strings.Cut(string(decoded), "/?")
	line = strings.TrimSuffix(line, "/")
	parts := [5]string{} // port, protocol, cipher, obfs, password; host may contain colons.
	for i := len(parts) - 1; i >= 0; i-- {
		cut := strings.LastIndexByte(line, ':')
		if cut < 0 {
			return nil, "invalid"
		}
		parts[i], line = line[cut+1:], line[:cut]
	}
	host := strings.TrimSuffix(strings.TrimPrefix(line, "["), "]")
	port, ok := validPort(parts[0])
	password, decodedOK := decodeBase64(parts[4])
	if !ok || !legacyHost(host) || !validName(parts[1]) || !validName(parts[2]) || !validName(parts[3]) || !decodedOK || len(password) == 0 || !legacyText(string(password)) {
		return nil, "invalid"
	}
	f, ok := legacyQuery(query)
	if !ok {
		return nil, "invalid"
	}
	read := func(key string) string {
		raw := f.take(key)
		if raw == "" {
			return ""
		}
		value, ok := decodeBase64(raw)
		if !ok || !legacyText(string(value)) {
			f.bad = true
		}
		return string(value)
	}
	name, ok := legacyName(read("remarks"), host, port)
	node := map[string]any{"name": name, "type": "ssr", "server": host, "port": port, "protocol": parts[1], "cipher": shadowsocksCipher(parts[2]), "obfs": parts[3], "password": string(password), "udp": true}
	legacyOptional(node, "protocol-param", read("protoparam"))
	legacyOptional(node, "obfs-param", read("obfsparam"))
	read("group") // A client-side grouping label, not a node setting.
	legacyFlag(&f, node, "udp")
	if !ok || f.bad {
		return nil, "invalid"
	}
	if !f.done() {
		return nil, "option"
	}
	return node, ""
}

func readVMessJSON(raw string) (legacyFields, bool) {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	if token, err := decoder.Token(); err != nil || token != json.Delim('{') {
		return legacyFields{}, false
	}
	f := legacyFields{values: make(map[string]string)}
	for decoder.More() {
		key, err := decoder.Token()
		s, ok := key.(string)
		if err != nil || !ok {
			return legacyFields{}, false
		}
		if _, exists := f.values[s]; exists {
			return legacyFields{}, false
		}
		var field any
		if decoder.Decode(&field) != nil {
			return legacyFields{}, false
		}
		switch value := field.(type) {
		case string:
			if !legacyText(value) {
				return legacyFields{}, false
			}
			f.values[s] = value
		case json.Number:
			f.values[s] = value.String()
		case bool:
			f.values[s] = strconv.FormatBool(value)
		case nil:
			f.values[s] = ""
		default:
			return legacyFields{}, false
		}
	}
	if token, err := decoder.Token(); err != nil || token != json.Delim('}') {
		return legacyFields{}, false
	}
	_, err := decoder.Token()
	return f, err == io.EOF
}

func parseVMess(raw string) (map[string]any, string) {
	body, fragment, _ := strings.Cut(legacyBody(raw), "#")
	authority, query, _ := strings.Cut(body, "?")
	f, ok := legacyQuery(query)
	if !ok {
		return nil, "invalid"
	}
	auth, err := url.PathUnescape(authority)
	if err != nil {
		return nil, "invalid"
	}
	if decoded, ok := decodeBase64(auth); ok {
		auth = string(decoded)
	}
	if strings.HasPrefix(strings.TrimSpace(auth), "{") {
		if !f.done() || fragment != "" {
			return nil, "option"
		}
		if f, ok = readVMessJSON(auth); !ok {
			return nil, "invalid"
		}
	} else {
		// Some clients encode cipher:uuid@host:port instead of JSON.
		u, err := url.Parse("vmess://" + auth)
		if err != nil || u.User == nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
			return nil, "invalid"
		}
		cipher, uuid := "", u.User.Username()
		if secret, hasPassword := u.User.Password(); hasPassword {
			cipher, uuid = uuid, secret
		}
		name, err := url.PathUnescape(fragment)
		if err != nil {
			return nil, "invalid"
		}
		for k, v := range map[string]string{"ps": name, "add": u.Hostname(), "port": u.Port(), "id": uuid, "scy": cipher} {
			if v != "" {
				if _, exists := f.values[k]; exists {
					return nil, "option"
				}
				f.values[k] = v
			}
		}
	}
	return vmessNode(&f)
}

func vmessNode(f *legacyFields) (map[string]any, string) {
	version := f.take("v")
	if version != "" && version != "2" && version != "1" {
		return nil, "option"
	}
	host := strings.TrimSuffix(strings.TrimPrefix(f.take("add"), "["), "]")
	port, portOK := validPort(f.take("port"))
	name, named := legacyName(f.take("ps", "remarks", "remark"), host, port)
	uuid := f.take("id", "uuid")
	if !legacyHost(host) || !portOK || !named || !legacyUUID(uuid) {
		return nil, "invalid"
	}
	alter := 0
	if raw := f.take("aid", "alterId", "alter-id"); raw != "" {
		var err error
		alter, err = strconv.Atoi(raw)
		if err != nil || alter < 0 || alter > 65535 {
			return nil, "invalid"
		}
	}
	cipher := strings.ToLower(f.take("scy", "cipher"))
	switch cipher {
	case "":
		cipher = "auto"
	case "auto", "none", "zero", "aes-128-gcm", "chacha20-poly1305":
	default:
		return nil, "option"
	}
	node := map[string]any{"name": name, "type": "vmess", "server": host, "port": port, "uuid": uuid, "cipher": cipher, "alterId": alter, "udp": true}
	security := strings.ToLower(f.take("tls", "security"))
	if strings.EqualFold(f.values["obfs"], "wss") {
		if security != "" && security != "tls" && security != "wss" {
			return nil, "option"
		}
		security = "wss"
	}
	switch security {
	case "tls", "reality", "wss":
		node["tls"] = true
	case "", "none":
	default:
		tls, ok := legacyBool(security)
		if !ok {
			return nil, "option"
		}
		node["tls"] = tls
	}
	legacyOptional(node, "servername", f.take("sni", "servername"))
	legacyOptional(node, "client-fingerprint", f.take("fp", "client-fingerprint"))
	legacyOptional(node, "fingerprint", f.take("fingerprint"))
	switch packet := strings.ToLower(f.take("packetEncoding", "packet-encoding", "packet_encoding")); packet {
	case "", "none":
	case "packet", "packetaddr":
		node["packet-encoding"] = "packetaddr"
	case "xudp":
		node["packet-encoding"] = packet
	default:
		return nil, "option"
	}
	if alpn := f.take("alpn"); alpn != "" {
		node["alpn"] = legacyCSV(alpn)
	}
	for field, aliases := range map[string][]string{
		"skip-cert-verify": {"allowInsecure", "allow-insecure", "insecure"}, "tfo": {"fast-open"},
		"udp": {"udp-relay"}, "global-padding": {}, "authenticated-length": {},
	} {
		legacyFlag(f, node, field, aliases...)
	}
	if value := f.take("verify_cert", "tls-verification"); value != "" {
		verify, ok := legacyBool(value)
		if actual, specified := node["skip-cert-verify"]; !ok || specified && actual != !verify {
			return nil, "option"
		}
		node["skip-cert-verify"] = !verify
	}
	key, sid := f.take("pbk", "public-key"), f.take("sid", "short-id")
	if security == "reality" {
		if key == "" {
			return nil, "invalid"
		}
		options := map[string]any{"public-key": key}
		legacyOptional(options, "short-id", sid)
		legacyFlag(f, options, "support-x25519mlkem768")
		node["reality-opts"] = options
	} else if key != "" || sid != "" {
		return nil, "option"
	}
	if !vmessTransport(f, node) || !f.done() {
		return nil, "option"
	}
	return node, ""
}

func legacyUUID(raw string) bool {
	if len(raw) != 32 && len(raw) != 36 {
		return false
	}
	for i, c := range raw {
		if len(raw) == 36 && (i == 8 || i == 13 || i == 18 || i == 23) {
			if c != '-' {
				return false
			}
			continue
		}
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

func legacyCSV(raw string) []string {
	var values []string
	for part := range strings.SplitSeq(raw, ",") {
		if part = strings.TrimSpace(part); part != "" {
			values = append(values, part)
		}
	}
	return values
}

func vmessTransport(f *legacyFields, node map[string]any) bool {
	network := strings.ToLower(f.take("net", "network"))
	header := strings.ToLower(f.take("type", "headerType"))
	obfs := strings.ToLower(f.take("obfs"))
	if network == "" || network == "tcp" {
		switch {
		case header == "http" || obfs == "http":
			network, header, obfs = "http", "", ""
		case obfs == "websocket" || obfs == "ws" || obfs == "wss":
			network, obfs = "ws", ""
		case network == "" && (header == "ws" || header == "grpc" || header == "h2" || header == "httpupgrade"):
			network, header = header, ""
		case network == "":
			network = "tcp"
		}
	}
	if obfs != "" && obfs != "none" || header != "" && header != "none" && !(network == "grpc" && (header == "gun" || header == "multi")) {
		return false
	}
	host, path, service := f.take("host", "obfsParam"), f.take("path", "obfs-path"), f.take("serviceName", "service-name")
	switch network {
	case "tcp", "raw":
		if host != "" || path != "" || service != "" {
			return false
		}
		node["network"] = "tcp"
	case "ws", "websocket", "httpupgrade":
		if service != "" {
			return false
		}
		options := map[string]any{}
		legacyOptional(options, "path", path)
		if host != "" {
			options["headers"] = map[string]any{"Host": host}
		}
		if network == "httpupgrade" {
			options["v2ray-http-upgrade"] = true
		}
		node["network"], node["ws-opts"] = "ws", options
	case "http", "h2":
		if service != "" {
			return false
		}
		options := map[string]any{}
		if network == "http" {
			if path != "" {
				options["path"] = legacyCSV(path)
			}
			if host != "" {
				options["headers"] = map[string]any{"Host": legacyCSV(host)}
			}
		} else {
			legacyOptional(options, "path", path)
			if host != "" {
				options["host"] = legacyCSV(host)
			}
		}
		node["network"], node[network+"-opts"] = network, options
	case "grpc":
		if host != "" || service != "" && path != "" && service != path {
			return false
		}
		if service == "" {
			service = path
		}
		options := map[string]any{}
		legacyOptional(options, "grpc-service-name", service)
		if header == "multi" {
			return false // Mihomo does not expose a matching VMess option here.
		}
		node["network"], node["grpc-opts"] = network, options
	default:
		return false
	}
	return true
}
