// Command keygen prints fresh local secrets for backend/.env (JWT signing seed and OTP pepper).
package main

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
)

func main() {
	seed := make([]byte, 32)
	pepper := make([]byte, 32)
	_, _ = rand.Read(seed)
	_, _ = rand.Read(pepper)
	fmt.Printf("JWT_ED25519_SEED=%s\nOTP_PEPPER=%s\n", base64.StdEncoding.EncodeToString(seed), base64.RawURLEncoding.EncodeToString(pepper))
}
