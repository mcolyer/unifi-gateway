package gateway

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLatestFirmware(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			fmt.Fprint(w, `{"_embedded":{"firmware":[{"version":"v6.0.19+12345"}]}}`)
		case "/empty":
			fmt.Fprint(w, `{"_embedded":{"firmware":[]}}`)
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer server.Close()
	for _, path := range []string{"/ok", "/empty", "/blocked"} {
		t.Run(path, func(t *testing.T) {
			version, err := latestFirmware(context.Background(), server.Client(), server.URL+path)
			if path == "/ok" {
				if err != nil || version != "6.0.19.12345" {
					t.Fatalf("version = %q, error = %v", version, err)
				}
			} else if err == nil {
				t.Fatal("expected a lookup error")
			}
		})
	}
}
