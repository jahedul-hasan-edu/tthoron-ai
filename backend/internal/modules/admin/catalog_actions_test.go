package admin

import (
	"encoding/json"
	"testing"
)

func TestModelSettingsPayload(t *testing.T) {
	var p ModelP
	if err := json.Unmarshal([]byte(`{"temperature": null, "top_p": 0.9, "modes": ["text","image"]}`), &p); err != nil {
		t.Fatal(err)
	}
	if !p.Temperature.Set || p.Temperature.V != nil {
		t.Fatal("null must mean clear")
	}
	if p.TopK.Set {
		t.Fatal("absent must mean leave alone")
	}
	if !p.TopP.Set || *p.TopP.V != 0.9 || p.validate() != nil {
		t.Fatal("valid payload rejected")
	}
	// Stored payloads are re-decoded: absent must stay absent, null must stay "clear".
	var back ModelP
	if err := json.Unmarshal(mustJSON(p), &back); err != nil {
		t.Fatal(err)
	}
	if back.TopK.Set || !back.Temperature.Set || back.Temperature.V != nil || *back.TopP.V != 0.9 {
		t.Fatalf("round trip lost field states: %s", mustJSON(p))
	}
	bad := []string{`{"temperature": 3}`, `{"top_p": 0}`, `{"top_k": 0}`, `{"modes": []}`, `{"modes": ["audio"]}`,
		`{"reasoning_effort": "max"}`, `{"cost_type": "free"}`, `{"timeout_s": 5}`, `{"empty_retries": 9}`, `{"base_url": "ftp://x"}`}
	for _, b := range bad {
		var q ModelSettingsP
		if err := json.Unmarshal([]byte(b), &q); err != nil {
			t.Fatal(err)
		}
		if q.validate() == nil {
			t.Fatalf("accepted %s", b)
		}
	}
}
