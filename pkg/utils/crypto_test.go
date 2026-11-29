package utils

import (
	"encoding/base64"
	"testing"
)

func TestAesEncryptDecryptRoundTrip(t *testing.T) {
	key := "0123456789abcdef"
	plain := "hello-ytb2bili-secret"

	enc, err := AesEncrypt(key, []byte(plain))
	if err != nil {
		t.Fatalf("AesEncrypt() error = %v", err)
	}

	dec, err := AesDecrypt(key, enc)
	if err != nil {
		t.Fatalf("AesDecrypt() error = %v", err)
	}
	if string(dec) != plain {
		t.Fatalf("AesDecrypt() = %q, want %q", string(dec), plain)
	}
}

func TestAesDecryptRejectsMalformedCiphertextWithoutPanic(t *testing.T) {
	key := "0123456789abcdef"

	cases := []struct {
		name string
		raw  []byte
	}{
		{name: "empty", raw: []byte{}},
		{name: "non-block-multiple", raw: []byte("short")},
		{name: "bad-padding-block", raw: make([]byte, 16)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			encoded := base64.StdEncoding.EncodeToString(tc.raw)
			if _, err := AesDecrypt(key, encoded); err == nil {
				t.Fatalf("AesDecrypt(%s) error = nil, want error", tc.name)
			}
		})
	}
}
