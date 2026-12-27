package gitview

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os/exec"
	"path"
	"regexp"
	"strings"
)

var (
	secretFile = regexp.MustCompile(`^(\.env([._-].+)?|\.envrc|env\.txt|id_(rsa|dsa|ecdsa|ed25519)|(auth|tokens)\.json|kubeconfig` +
		`|\.(netrc|npmrc|pypirc|pgpass|git-credentials|htpasswd|dockercfg|vault-token)|service[-_]?account.*\.json` +
		`|.+\.(env|pem|key|p8|p12|pfx|jks|keystore|kdbx?|ppk|tfvars(\.json)?|tfstate|ovpn))$`)
	secretFolder = regexp.MustCompile(`(^|/)\.(ssh|gnupg|aws|kube|docker)/`)
	// These words are also those of code and of texts, so they count only for data.
	secretWord   = regexp.MustCompile(`(^|[^a-z])(secrets?|passwords?|credentials?|token|(api|access|auth|refresh)[-_.]?tokens|api[-_.]?keys?)([^a-z]|$)`)
	dataFile     = regexp.MustCompile(`^\.?[^.]+$|\.(json|ya?ml|toml|ini|conf|cfg|txt|env|properties|xml)$`)
	translations = regexp.MustCompile(`(^|/)(locales|i18n)/`)

	publicKey  = regexp.MustCompile(`(^|/)id_[a-z0-9]+\.pub$`)
	backup     = regexp.MustCompile(`(\.(bak|old|orig|backup|\d+)|~)$`)
	privateKey = regexp.MustCompile(`-----? ?BEGIN [A-Z0-9 ]*PRIVATE KEY|PuTTY-User-Key-File`)
)

// IsSecret knows the usual names of files with secrets, so that none is shown by accident.
func IsSecret(name string) bool {
	name = backup.ReplaceAllString(strings.ToLower(name), "")
	if publicKey.MatchString(name) {
		return false
	}
	base := path.Base(name)
	return secretFile.MatchString(base) || secretFolder.MatchString(name) ||
		secretWord.MatchString(base) && dataFile.MatchString(base) && !translations.MatchString(name)
}

// hasPrivateKey looks for the plain words first, which is much faster in a long text.
func hasPrivateKey(text []byte) bool {
	return (bytes.Contains(text, []byte("PRIVATE KEY")) || bytes.Contains(text, []byte("PuTTY-User-Key-File"))) && privateKey.Match(text)
}

// markSecrets marks the files that have or had the name of a secret one.
func (r *Repository) markSecrets() {
	for i, f := range r.Files {
		r.Files[i].Secret = IsSecret(f.Path) || f.From != "" && IsSecret(f.From)
	}
}

// maxSearched is how much of a file is searched for a private key.
const maxSearched = 8 << 20

// withheld says why nothing of a file may be shown: it holds a private key, as it was or as it is, or
// is too long to be searched for one. The part that changed need not show that it is a key.
func withheld(ctx context.Context, repo Repository, f File) (secret bool, why Why, err error) {
	before := f.From
	if before == "" {
		before = f.Path
	}
	if f.Change != Added {
		text, err := git(ctx, repo.Root, nil, maxSearched, "cat-file", "blob", repo.base+":"+before)
		var ended *exec.ExitError // it was not there, or is a repository of its own
		if err != nil && !errors.As(err, &ended) && !errors.Is(err, ErrTooLarge) {
			return false, "", err
		}
		if hasPrivateKey(text) {
			return true, "", nil
		}
		if errors.Is(err, ErrTooLarge) {
			return false, WhyLarge, nil
		}
	}
	text, err := readFile(repo.Root, f.Path, maxSearched+1)
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, errNoText):
		return false, "", nil
	case err != nil:
		return false, "", err
	case hasPrivateKey(text):
		return true, "", nil
	case len(text) > maxSearched:
		return false, WhyLarge, nil
	}
	return false, "", nil
}
