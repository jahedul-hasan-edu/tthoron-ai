package mailer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestResendSend(t *testing.T) {
	var got map[string]any
	var auth, idem string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/emails" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		auth, idem = r.Header.Get("Authorization"), r.Header.Get("Idempotency-Key")
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"id":"abc"}`))
	}))
	defer srv.Close()

	r := NewResend("re_test", "Tthoron AI <login@mail.example.com>")
	r.base = srv.URL
	m := OTPMessage("user@example.com", "123456", 5*time.Minute, "cid-1")
	if err := r.Send(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer re_test" || idem != "otp-cid-1" {
		t.Fatalf("headers: auth=%q idem=%q", auth, idem)
	}
	if got["from"] != "Tthoron AI <login@mail.example.com>" || got["to"].([]any)[0] != "user@example.com" {
		t.Fatalf("body: %v", got)
	}
	for _, f := range []string{"subject", "text", "html"} {
		if !strings.Contains(got[f].(string), "123456") {
			t.Fatalf("%s lacks the code: %v", f, got[f])
		}
	}
}

func TestResendError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403)
		w.Write([]byte(`{"name":"validation_error","message":"domain is not verified"}`))
	}))
	defer srv.Close()
	r := NewResend("re_test", "x@example.com")
	r.base = srv.URL
	err := r.Send(context.Background(), Message{To: "a@example.com", Subject: "s", Text: "t"})
	if err == nil || !strings.Contains(err.Error(), "403") || !strings.Contains(err.Error(), "not verified") {
		t.Fatalf("err = %v", err)
	}
}
