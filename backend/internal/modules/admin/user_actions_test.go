package admin

import (
	"encoding/json"
	"testing"
)

func TestUserWriteValidate(t *testing.T) {
	decode := func(s string) UserWriteP {
		var p UserWriteP
		if err := json.Unmarshal([]byte(s), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	p := decode(`{"name":"  Rahim ","email":" Rahim@Example.COM ","phone":"01712-345678"}`)
	if err := p.validate(true); err != nil {
		t.Fatal(err)
	}
	if *p.Name != "Rahim" || *p.Email.V != "rahim@example.com" || *p.Phone.V != "+8801712345678" {
		t.Fatalf("not normalised: %q %q %q", *p.Name, *p.Email.V, *p.Phone.V)
	}
	for name, body := range map[string]string{
		"no contact":       `{"name":"x"}`,
		"blank contact":    `{"email":"","phone":" "}`,
		"bad email":        `{"email":"nope"}`,
		"foreign phone":    `{"phone":"+14155550100"}`,
		"bad risk":         `{"email":"a@b.co","risk_tier":"vip"}`,
		"deleted status":   `{"email":"a@b.co","status":"deleted"}`,
		"device on create": `{"email":"a@b.co","device_id":"00000000-0000-0000-0000-000000000001"}`,
	} {
		p := decode(body)
		if err := p.validate(true); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
	// Update: absent stays absent, null and "" clear.
	p = decode(`{"email":null,"phone":""}`)
	if err := p.validate(false); err != nil {
		t.Fatal(err)
	}
	if !p.Email.Set || p.Email.V != nil || !p.Phone.Set || p.Phone.V != nil || p.DeviceID.Set {
		t.Fatalf("update opts wrong: %+v", p)
	}
	// Round trip through the stored payload keeps absent fields absent.
	var back UserWriteP
	if err := json.Unmarshal(mustJSON(decode(`{"name":"x"}`)), &back); err != nil {
		t.Fatal(err)
	}
	if back.Email.Set || back.Phone.Set || back.DeviceID.Set {
		t.Fatalf("absent fields became set after round trip: %+v", back)
	}
}

func TestDeviceValidate(t *testing.T) {
	var p DeviceP
	_ = json.Unmarshal([]byte(`{"platform":" Android ","device_id":" abc123 ","user_ip":"10.0.0.7","token":" t "}`), &p)
	if err := p.validate(true); err != nil {
		t.Fatal(err)
	}
	if *p.Platform != "android" || *p.DeviceID != "abc123" || *p.UserIP.V != "10.0.0.7" || *p.Token != "t" {
		t.Fatalf("not normalised: %+v", p)
	}
	for name, body := range map[string]string{
		"missing platform": `{"device_id":"x"}`,
		"missing id":       `{"platform":"ios"}`,
		"bad platform":     `{"platform":"windows","device_id":"x"}`,
		"bad ip":           `{"platform":"ios","device_id":"x","user_ip":"999.1.1.1"}`,
	} {
		var p DeviceP
		_ = json.Unmarshal([]byte(body), &p)
		if err := p.validate(true); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}
