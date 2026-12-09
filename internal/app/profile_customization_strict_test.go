package app

import (
	"bytes"
	"path/filepath"
	"testing"
)

func TestObsoleteCustomizationSyntaxDoesNotRewriteStoredEdits(t *testing.T) {
	for _, tc := range []struct{ name, stored, code string }{
		{"relative rule", "changes: [{target: {text: 'MATCH,ROUTE', occurrence: 1}, before: ['DOMAIN,fixture.invalid,DIRECT']}]\n", "diagnostic.edits.encoding"},
		{"node patch", "proxies: [{name: Original, action: update, fields: {udp: true}}]\n", "diagnostic.edits.outboundAction"},
		{"group member patch", "groups: [{name: ROUTE, action: update, members: {add: [DIRECT]}}]\n", "diagnostic.edits.encoding"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, _, _ := customRulesApp(t, false)
			lib, raw, err := a.library().Load()
			if err != nil {
				t.Fatal(err)
			}
			record := lib.Profiles["saved"]
			record.Spec.Edits = tc.stored
			lib.Profiles["saved"] = record
			if err := a.library().Save(lib, raw); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(a.Home, "configuration", "library.json")
			before := read(t, path)
			_, err = a.GetProfileCustomization(t.Context(), "saved")
			customRulesDiagnostic(t, err, tc.code)
			if got := read(t, path); !bytes.Equal(got, before) {
				t.Fatal("reading obsolete edits must not rewrite the library")
			}
		})
	}
}
