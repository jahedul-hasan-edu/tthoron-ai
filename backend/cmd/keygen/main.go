// Command keygen prints fresh local secrets for backend/.env: user JWT seed, OTP pepper,
// and the admin key ring (separate JWT seed + TOTP encryption key).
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
	fmt.Printf("JWT_ED25519_SEED=%s\n", std(key()))
	fmt.Printf("OTP_PEPPER=%s\n", base64.RawURLEncoding.EncodeToString(key()))
	fmt.Printf("ADMIN_JWT_ED25519_SEED=%s\n", std(key()))
	fmt.Printf("ADMIN_TOTP_KEY=%s\n", std(key()))
}
