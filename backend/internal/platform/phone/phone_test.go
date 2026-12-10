package phone

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestSMSNetBDSend(t *testing.T) {
	var q map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/sendsms" {
			t.Errorf("path %s", r.URL.Path)
		}
		q = map[string]string{"key": r.URL.Query().Get("api_key"), "to": r.URL.Query().Get("to"), "msg": r.URL.Query().Get("msg")}
		w.Write([]byte(`{"error":0,"msg":"Request successfully submitted","data":{"request_id":1234}}`))
	}))
	defer srv.Close()
	s := NewSMSNetBD("k123", "", 5*time.Minute)
	s.base = srv.URL
	if err := s.SendOTP(context.Background(), "+8801712345678", "654321"); err != nil {
		t.Fatal(err)
	}
	if q["key"] != "k123" || q["to"] != "8801712345678" || !strings.Contains(q["msg"], "654321") {
		t.Fatalf("query %v", q)
	}
}

func TestSMSNetBDErrors(t *testing.T) {
	for code, want := range map[int]Kind{417: Account, 421: Account, 416: Recipient, 420: Recipient, 409: Temporary} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode(map[string]any{"error": code, "msg": "x"})
		}))
		s := NewSMSNetBD("secretkey", "", 5*time.Minute)
		s.base = srv.URL
		err := s.SendOTP(context.Background(), "+8801712345678", "1")
		srv.Close()
		if KindOf(err) != want {
			t.Fatalf("code %d: kind %v want %v (%v)", code, KindOf(err), want, err)
		}
	}
	// Transport errors must not leak the key from the query string.
	s := NewSMSNetBD("secretkey", "", time.Minute)
	s.base = "http://127.0.0.1:1"
	err := s.SendOTP(context.Background(), "+8801712345678", "1")
	if err == nil || strings.Contains(err.Error(), "secretkey") || KindOf(err) != Temporary {
		t.Fatalf("err = %v", err)
	}
}

func TestSMSNetBDBalance(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"error":0,"msg":"Success","data":{"balance":"123.4500"}}`))
	}))
	defer srv.Close()
	s := NewSMSNetBD("k", "", time.Minute)
	s.base = srv.URL
	if b, err := s.Balance(context.Background()); err != nil || b != 123.45 {
		t.Fatalf("balance %v %v", b, err)
	}
}

func TestWhatsApp(t *testing.T) {
	var body map[string]any
	status, resp := 200, `{"messages":[{"id":"wamid"}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/PNID/messages" || r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("%s %s", r.URL.Path, r.Header.Get("Authorization"))
		}
		json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(status)
		w.Write([]byte(resp))
	}))
	defer srv.Close()
	w := NewWhatsApp("tok", "PNID", "login_code", "")
	w.base = srv.URL
	if err := w.SendOTP(context.Background(), "+8801712345678", "777888"); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(body)
	if body["to"] != "8801712345678" || !strings.Contains(string(b), `"777888"`) || !strings.Contains(string(b), `"login_code"`) {
		t.Fatalf("body %s", b)
	}
	status, resp = 400, `{"error":{"message":"Recipient is not a valid WhatsApp user","code":131026}}`
	if err := w.SendOTP(context.Background(), "+8801712345678", "1"); KindOf(err) != Recipient {
		t.Fatalf("err %v", err)
	}
	status, resp = 401, `{"error":{"message":"Invalid OAuth access token","code":190}}`
	if err := w.SendOTP(context.Background(), "+8801712345678", "1"); KindOf(err) != Account {
		t.Fatalf("err %v", err)
	}
}
