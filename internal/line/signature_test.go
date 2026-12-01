package line

import "testing"

const (
	testSecret = "test-secret"
	testBody   = `{"destination":"Uxxx","events":[]}`
	// Computed independently (not with this package) using .NET HMACSHA256 + Base64,
	// so the test fails if Sign and VerifySignature are wrong in the same way.
	testSignature = "9aKj45qsc6dXO3K95/8MovyOYJ2aao21TFB3EheGGsE="
)

func TestSign_KnownVector(t *testing.T) {
	if got := Sign(testSecret, []byte(testBody)); got != testSignature {
		t.Fatalf("Sign() = %q, want %q", got, testSignature)
	}
}

func TestVerifySignature(t *testing.T) {
	tests := []struct {
		name      string
		secret    string
		body      string
		signature string
		want      bool
	}{
		{"valid", testSecret, testBody, testSignature, true},
		{"tampered body", testSecret, testBody + " ", testSignature, false},
		{"wrong secret", "other-secret", testBody, testSignature, false},
		{"empty signature", testSecret, testBody, "", false},
		{"not base64", testSecret, testBody, "%%%not-base64%%%", false},
		{"empty secret never verifies", "", testBody, testSignature, false},
		{"signature of different body", testSecret, testBody, Sign(testSecret, []byte("other")), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := VerifySignature(tt.secret, []byte(tt.body), tt.signature); got != tt.want {
				t.Fatalf("VerifySignature() = %v, want %v", got, tt.want)
			}
		})
	}
}
