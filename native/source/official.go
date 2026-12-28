package source

import (
	"crypto/ed25519"
	"encoding/base64"
)

// OfficialPublicKeyBase64 is the Ed25519 public key for Serendipity404/playlet-sources.
const OfficialPublicKeyBase64 = "Zb7jgKVUVnEd/UYwetSTBrUsDYVewV2L3G2zveuiMtc="

func OfficialPublicKey() ed25519.PublicKey {
	raw, err := base64.StdEncoding.DecodeString(OfficialPublicKeyBase64)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil
	}
	return ed25519.PublicKey(raw)
}
