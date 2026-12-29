package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestServesTheFileAndNothingElse(t *testing.T) {
	h := handler([]byte(`{"zone":"z"}`))
	for _, tc := range []struct {
		method, path string
		code         int
		body         string
	}{
		{"GET", "/fleet.json", 200, `{"zone":"z"}`},
		{"GET", "/healthz", 200, ""},
		{"GET", "/", 404, "404 page not found\n"},
		{"GET", "/fleet.json/x", 404, "404 page not found\n"},
		{"GET", "/etc/passwd", 404, "404 page not found\n"},
		{"POST", "/fleet.json", 405, "Method Not Allowed\n"},
		{"DELETE", "/fleet.json", 405, "Method Not Allowed\n"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		if rec.Code != tc.code || rec.Body.String() != tc.body {
			t.Errorf("%s %s = %d %q; want %d %q", tc.method, tc.path, rec.Code, rec.Body, tc.code, tc.body)
		}
	}
}

func TestRefusesToStartWithoutAValidFile(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{bad, bad + ".missing"} {
		if _, err := load(path); err == nil {
			t.Errorf("load(%s) succeeded", path)
		}
	}
}
