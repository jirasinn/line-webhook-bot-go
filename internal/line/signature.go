// Package line holds the small pieces of the LINE Messaging API this demo needs:
// webhook signature verification, payload types, a reply client and Flex builders.
package line

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
)

// SignatureHeader is the HTTP header LINE uses to send the webhook signature.
const SignatureHeader = "X-Line-Signature"

// Sign returns the base64 HMAC-SHA256 of body using the channel secret.
// This is the value LINE puts in X-Line-Signature. It is exported so tests
// (and curl helpers) can produce valid requests.
func Sign(channelSecret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(channelSecret))
	mac.Write(body)
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// VerifySignature reports whether signature is the correct signature of the
// raw request body. It must be called with the exact bytes received, before
// any JSON parsing or re-encoding, because re-encoding changes the bytes.
//
// The comparison is constant-time (hmac.Equal) so an attacker cannot learn the
// signature byte by byte from response timing.
func VerifySignature(channelSecret string, body []byte, signature string) bool {
	if channelSecret == "" || signature == "" {
		return false
	}
	got, err := base64.StdEncoding.DecodeString(signature)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(channelSecret))
	mac.Write(body)
	return hmac.Equal(got, mac.Sum(nil))
}
