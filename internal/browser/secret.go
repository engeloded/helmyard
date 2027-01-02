package browser

import (
	"crypto/rand"
	"encoding/base64"
)

func randomSecret() string {
	var value [24]byte
	// rand.Read always fills the buffer; unrecoverable OS errors terminate the process.
	_, _ = rand.Read(value[:])
	return base64.RawURLEncoding.EncodeToString(value[:])
}
