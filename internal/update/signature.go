package update

import (
	"bytes"
	"crypto/sha256"
	"crypto/sha512"
	_ "embed" // for the keys
	"encoding/pem"
	"errors"
	"fmt"
	"strings"

	"golang.org/x/crypto/ssh"
)

// releaseKeys are the public keys that may sign a release. install.sh gets the same from release.sh.
//
//go:embed release-keys
var releaseKeys string

const (
	// signatureNamespace keeps a signature that such a key made for something else from counting.
	signatureNamespace = "sessionbay-release"
	signatureMagic     = "SSHSIG"
	signatureVersion   = 1
)

// parseKeys reads one public key for each line. Anything else is an error, and not a key fewer.
func parseKeys(text string) ([]ssh.PublicKey, error) {
	var keys []ssh.PublicKey
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, _, options, _, err := ssh.ParseAuthorizedKey([]byte(line))
		if err != nil || len(options) > 0 || key.Type() != ssh.KeyAlgoED25519 {
			return nil, fmt.Errorf("the release keys have a line that is no ed25519 key: %q", line)
		}
		keys = append(keys, key)
	}
	return keys, nil
}

// verify checks what "ssh-keygen -Y sign -n sessionbay-release" wrote for the message. The format is
// in PROTOCOL.sshsig of OpenSSH.
func verify(keys []ssh.PublicKey, message, armored []byte) error {
	block, _ := pem.Decode(armored)
	if block == nil || block.Type != "SSH SIGNATURE" {
		return errors.New("it is no signature")
	}
	raw, ok := bytes.CutPrefix(block.Bytes, []byte(signatureMagic))
	if !ok {
		return errors.New("it is no signature")
	}
	var outer struct {
		Version       uint32
		PublicKey     []byte
		Namespace     string
		Reserved      string
		HashAlgorithm string
		Signature     []byte
	}
	if err := ssh.Unmarshal(raw, &outer); err != nil {
		return fmt.Errorf("it cannot be read: %w", err)
	}
	if outer.Version != signatureVersion || outer.Namespace != signatureNamespace {
		return errors.New("it was not made for a release of SessionBay")
	}
	var hash []byte
	switch outer.HashAlgorithm {
	case "sha512":
		sum := sha512.Sum512(message)
		hash = sum[:]
	case "sha256":
		sum := sha256.Sum256(message)
		hash = sum[:]
	default:
		return fmt.Errorf("its hash %q is unknown", outer.HashAlgorithm)
	}
	var signature ssh.Signature
	if err := ssh.Unmarshal(outer.Signature, &signature); err != nil {
		return fmt.Errorf("it cannot be read: %w", err)
	}
	signed := append([]byte(signatureMagic), ssh.Marshal(struct {
		Namespace, Reserved, HashAlgorithm string
		Hash                               []byte
	}{outer.Namespace, outer.Reserved, outer.HashAlgorithm, hash})...)
	for _, key := range keys {
		if bytes.Equal(key.Marshal(), outer.PublicKey) {
			if err := key.Verify(signed, &signature); err != nil {
				return errors.New("it does not fit the checksums")
			}
			return nil
		}
	}
	return errors.New("its key is not one that this SessionBay trusts")
}
