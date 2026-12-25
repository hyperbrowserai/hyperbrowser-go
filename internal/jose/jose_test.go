package jose

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"testing"
)

// TestKeyWrap uses the vector of RFC 3394, section 4.6.
func TestKeyWrap(t *testing.T) {
	kek, _ := hex.DecodeString("000102030405060708090A0B0C0D0E0F101112131415161718191A1B1C1D1E1F")
	key, _ := hex.DecodeString("00112233445566778899AABBCCDDEEFF000102030405060708090A0B0C0D0E0F")
	want := "28c9f404c4b810f4cbccb35cfb87f8263f5786e2d80ed326cbc7f0e71a99f43bfb988b9b7a02dd21"
	wrapped, err := wrapKey(kek, key)
	if err != nil || hex.EncodeToString(wrapped) != want {
		t.Fatalf("wrapped = %x, %v", wrapped, err)
	}
	unwrapped, err := unwrapKey(kek, wrapped)
	if err != nil || !bytes.Equal(unwrapped, key) {
		t.Fatalf("unwrapped = %x, %v", unwrapped, err)
	}
	wrapped[3] ^= 1
	if _, err := unwrapKey(kek, wrapped); err == nil {
		t.Error("a changed key was unwrapped")
	}
}

func TestParseRejectsMalformedEnvelopes(t *testing.T) {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	good, err := SealECDH(key.PublicKey(), Header{Alg: ECDHES, Kid: "k", Ctx: "c"}, []byte("v"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(good); err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(good, ".")
	for name, compact := range map[string]string{
		"empty": "", "four parts": strings.Join(parts[:4], "."), "six parts": good + ".x",
		"not base64": "!" + good, "not JSON": Base64([]byte("x")) + "." + strings.Join(parts[1:], "."),
		"no IV": strings.Join([]string{parts[0], parts[1], "", parts[3], parts[4]}, "."),
	} {
		envelope, err := Parse(compact)
		if err == nil {
			_, err = envelope.OpenECDH(key)
		}
		if err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	// The header is authenticated.
	header := strings.Replace(string(mustDecode(t, parts[0])), `"c"`, `"d"`, 1)
	envelope, err := Parse(Base64([]byte(header)) + "." + strings.Join(parts[1:], "."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := envelope.OpenECDH(key); err == nil {
		t.Error("a changed header was accepted")
	}
}

func mustDecode(t *testing.T, segment string) []byte {
	t.Helper()
	data, err := decode(segment, "header")
	if err != nil {
		t.Fatal(err)
	}
	return data
}
