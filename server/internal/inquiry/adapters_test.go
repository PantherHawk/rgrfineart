package inquiry

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestResendSend(t *testing.T) {
	var got map[string]any
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
		w.WriteHeader(200)
	}))
	defer srv.Close()
	m := Resend{APIKey: "re_key", From: "RGR <i@x.example>", URL: srv.URL}
	if err := m.Send(context.Background(), "owner@x.example", "ada@example.com", "Inquiry: Close Quarters", "hello"); err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer re_key" || got["reply_to"] != "ada@example.com" || got["subject"] != "Inquiry: Close Quarters" || got["from"] != "RGR <i@x.example>" {
		t.Errorf("auth=%q body=%v", auth, got)
	}
	if to, _ := got["to"].([]any); len(to) != 1 || to[0] != "owner@x.example" {
		t.Errorf("to %v", got["to"])
	}

	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "nope", http.StatusUnprocessableEntity) }))
	defer bad.Close()
	if err := (Resend{URL: bad.URL}).Send(context.Background(), "a@b.co", "c@d.co", "s", "b"); err == nil {
		t.Error("non-2xx must be an error")
	}
}

func TestTurnstileVerify(t *testing.T) {
	var form map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		form = map[string]string{"secret": r.Form.Get("secret"), "response": r.Form.Get("response"), "remoteip": r.Form.Get("remoteip")}
		_, _ = w.Write([]byte(`{"success": ` + map[bool]string{true: "true", false: "false"}[r.Form.Get("response") == "good"] + `}`))
	}))
	defer srv.Close()
	v := Turnstile{Secret: "s3", URL: srv.URL}
	if ok, err := v.Verify(context.Background(), "good", "203.0.113.9"); err != nil || !ok {
		t.Fatalf("good token: %v %v", ok, err)
	}
	if form["secret"] != "s3" || form["remoteip"] != "203.0.113.9" {
		t.Errorf("form %v", form)
	}
	if ok, _ := v.Verify(context.Background(), "bad", ""); ok {
		t.Error("bad token accepted")
	}
	if ok, _ := v.Verify(context.Background(), "", ""); ok {
		t.Error("empty token accepted")
	}
}
