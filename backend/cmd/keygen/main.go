// Command keygen prints fresh secrets as the APP_CONFIG fields that hold them (backend/.env):
// user JWT seed, OTP pepper, the admin key ring (separate JWT seed + TOTP encryption key) and the
// provider API key encryption key. Paste each value into the matching field.
package main

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
)

func key() []byte {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return b
}

func main() {
	std := base64.StdEncoding.EncodeToString
	fmt.Printf(`"auth": { "jwt_ed25519_seed": %q, "otp_pepper": %q }
"admin": { "jwt_ed25519_seed": %q, "totp_key": %q }
"providers": { "keys_key": %q }
`, std(key()), base64.RawURLEncoding.EncodeToString(key()), std(key()), std(key()), std(key()))
}
