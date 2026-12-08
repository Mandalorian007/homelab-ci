package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestDeviceFlowPendingSlowDownSuccess(t *testing.T) {
	polls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["client_id"] != ClientID {
			t.Errorf("client_id = %q", body["client_id"])
		}
		switch r.URL.Path {
		case "/api/auth/device/code":
			_ = json.NewEncoder(w).Encode(Code{
				DeviceCode: "dc", UserCode: "WXYZ-1234",
				VerificationURI: "https://hl.example.com/device", ExpiresIn: 600, Interval: 2,
			})
		case "/api/auth/device/token":
			if body["grant_type"] != DeviceCodeGrant || body["device_code"] != "dc" {
				t.Errorf("bad poll body %v", body)
			}
			polls++
			w.Header().Set("Content-Type", "application/json")
			switch polls {
			case 1:
				w.WriteHeader(400)
				_, _ = w.Write([]byte(`{"error":"authorization_pending"}`))
			case 2:
				w.WriteHeader(400)
				_, _ = w.Write([]byte(`{"error":"slow_down"}`))
			default:
				_, _ = w.Write([]byte(`{"access_token":"sess_123","token_type":"Bearer"}`))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	f := NewDeviceFlow(srv.URL)
	var waits []time.Duration
	f.Sleep = func(ctx context.Context, d time.Duration) error { waits = append(waits, d); return nil }

	c, err := f.RequestCode(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if c.URL() != "https://hl.example.com/device" {
		t.Fatalf("url = %s", c.URL())
	}
	tok, err := f.Poll(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if tok.AccessToken != "sess_123" {
		t.Fatalf("token = %+v", tok)
	}
	want := []time.Duration{2 * time.Second, 2 * time.Second, 7 * time.Second}
	if len(waits) != 3 || waits[0] != want[0] || waits[1] != want[1] || waits[2] != want[2] {
		t.Fatalf("waits = %v, want %v", waits, want)
	}
}

func TestDeviceFlowDenied(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		_, _ = w.Write([]byte(`{"error":"access_denied"}`))
	}))
	defer srv.Close()
	f := NewDeviceFlow(srv.URL)
	f.Sleep = func(context.Context, time.Duration) error { return nil }
	_, err := f.Poll(context.Background(), &Code{DeviceCode: "dc", Interval: 1})
	if e, ok := err.(*Error); !ok || e.Code != "access_denied" {
		t.Fatalf("err = %v", err)
	}
}

func TestVerificationURIComplete(t *testing.T) {
	c := &Code{VerificationURI: "https://x/device", VerificationURIComplete: "https://x/device?user_code=AB"}
	if c.URL() != "https://x/device?user_code=AB" {
		t.Fatal(c.URL())
	}
}
