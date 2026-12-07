package profile

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSubscriptionRedirectDoesNotForwardTokenInReferer(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "" {
			t.Error("subscription URL leaked through Referer")
		}
		_, _ = w.Write([]byte("fixture"))
	}))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, http.StatusFound) }))
	defer source.Close()
	download, err := ReadSource(t.Context(), source.URL+"/token-in-path?token=private", "", nil)
	if err != nil || string(download.Raw) != "fixture" {
		t.Fatal(string(download.Raw), err)
	}
}
