package distribution

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"testing"
)

func TestManifestAuthenticationAndSchema(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	m := Manifest{Schema: 1, Version: "v0.1.0", Artifacts: map[string]Artifact{"darwin-arm64": {URL: "https://cdn.example/cli.tar.gz", SHA256: Hash([]byte("binary")), Bytes: 6}}}
	b, err := Sign(m, priv)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Verify(b, pub)
	if err != nil || got.Version != m.Version {
		t.Fatal(err)
	}
	var signed Signed
	json.Unmarshal(b, &signed)
	payload, _ := base64.StdEncoding.DecodeString(signed.Payload)
	payload = append(payload, ' ')
	signed.Payload = base64.StdEncoding.EncodeToString(payload)
	tampered, _ := json.Marshal(signed)
	if _, err = Verify(tampered, pub); err == nil {
		t.Fatal("tampered payload accepted")
	}
	wrong, _, _ := ed25519.GenerateKey(rand.Reader)
	if _, err = Verify(b, wrong); err == nil {
		t.Fatal("wrong key accepted")
	}
	m.Schema = 2
	b, _ = Sign(m, priv)
	if _, err = Verify(b, pub); err == nil {
		t.Fatal("unsupported schema accepted")
	}
}
