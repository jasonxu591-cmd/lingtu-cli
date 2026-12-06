package distribution

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/url"
	"regexp"
)

type Artifact struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}
type Manifest struct {
	Schema    int                 `json:"schema"`
	Version   string              `json:"version"`
	Artifacts map[string]Artifact `json:"artifacts"`
	Skills    map[string]Artifact `json:"skills,omitempty"`
	Sources   map[string]string   `json:"sources,omitempty"`
}
type Signed struct {
	Payload   string `json:"payload"`
	Signature string `json:"signature"`
}

var VersionPattern = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(?:-[a-z0-9][a-z0-9.-]*)?$`)

func Sign(m Manifest, key ed25519.PrivateKey) ([]byte, error) {
	b, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	s := Signed{Payload: base64.StdEncoding.EncodeToString(b), Signature: base64.StdEncoding.EncodeToString(ed25519.Sign(key, b))}
	return json.MarshalIndent(s, "", "  ")
}
func Verify(b []byte, key ed25519.PublicKey) (Manifest, error) {
	var out Manifest
	var s Signed
	if json.Unmarshal(b, &s) != nil {
		return out, fmt.Errorf("invalid signed manifest")
	}
	payload, e := base64.StdEncoding.DecodeString(s.Payload)
	if e != nil {
		return out, fmt.Errorf("invalid payload")
	}
	sig, e := base64.StdEncoding.DecodeString(s.Signature)
	if e != nil || len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, payload, sig) {
		return out, fmt.Errorf("manifest signature invalid")
	}
	if json.Unmarshal(payload, &out) != nil || out.Schema != 1 || !VersionPattern.MatchString(out.Version) || len(out.Artifacts) == 0 {
		return out, fmt.Errorf("unsupported manifest")
	}
	all := make([]Artifact, 0, len(out.Artifacts)+len(out.Skills))
	for _, a := range out.Artifacts {
		all = append(all, a)
	}
	for name, a := range out.Skills {
		if !regexp.MustCompile(`^lingtu-[a-z0-9-]+$`).MatchString(name) {
			return out, fmt.Errorf("invalid skill name")
		}
		all = append(all, a)
	}
	for _, a := range all {
		u, err := url.Parse(a.URL)
		hash, he := hex.DecodeString(a.SHA256)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.Fragment != "" || he != nil || len(hash) != 32 || a.Bytes <= 0 {
			return out, fmt.Errorf("invalid artifact")
		}
	}
	return out, nil
}
func Private(b []byte) (ed25519.PrivateKey, error) {
	p, _ := pem.Decode(b)
	if p == nil {
		return nil, fmt.Errorf("invalid private PEM")
	}
	k, err := x509.ParsePKCS8PrivateKey(p.Bytes)
	if err != nil {
		return nil, fmt.Errorf("invalid private key")
	}
	key, ok := k.(ed25519.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("Ed25519 key required")
	}
	return key, nil
}
func Public(b []byte) (ed25519.PublicKey, error) {
	p, _ := pem.Decode(b)
	if p == nil {
		return nil, fmt.Errorf("invalid public PEM")
	}
	k, err := x509.ParsePKIXPublicKey(p.Bytes)
	if err != nil {
		return nil, fmt.Errorf("invalid public key")
	}
	key, ok := k.(ed25519.PublicKey)
	if !ok {
		return nil, fmt.Errorf("Ed25519 key required")
	}
	return key, nil
}
func Hash(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
