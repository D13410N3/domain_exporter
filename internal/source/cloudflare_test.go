package source

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCloudflareZonesPaginates(t *testing.T) {
	var pages int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer token" {
			t.Errorf("authorization header = %q", got)
		}
		pages++
		switch r.URL.Query().Get("page") {
		case "1":
			w.Write([]byte(`{"success":true,"result":[{"name":"one.ru"},{"name":"two.ru"}],"result_info":{"page":1,"total_pages":2}}`))
		default:
			w.Write([]byte(`{"success":true,"result":[{"name":"three.ovh"}],"result_info":{"page":2,"total_pages":2}}`))
		}
	}))
	defer srv.Close()

	cf := NewCloudflare("token", srv.URL)
	got, err := cf.Zones(context.Background())
	if err != nil {
		t.Fatalf("Zones: %v", err)
	}
	want := []string{"one.ru", "two.ru", "three.ovh"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	if pages != 2 {
		t.Fatalf("pages = %d, want 2", pages)
	}
}

func TestCloudflareZonesError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`{"success":false,"errors":[{"code":10000,"message":"Authentication error"}]}`))
	}))
	defer srv.Close()

	cf := NewCloudflare("bad", srv.URL)
	if _, err := cf.Zones(context.Background()); err == nil {
		t.Fatal("expected an error")
	}
}
