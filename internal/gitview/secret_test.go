package gitview

import (
	"context"
	"strings"
	"testing"
)

func TestIsSecret(t *testing.T) {
	for _, path := range []string{
		".env", "a/.env.local", ".envrc", "service.env", "env.txt", "k/server.key", "a.PEM", "terraform.tfstate", "prod.tfvars",
		".ssh/config", "id_ed25519", "a/id_rsa", "auth.json", "token.json", "kubeconfig", ".vault-token", ".netrc", "service-account-1.json",
		"credentials.json", "aws_credentials", "secret.yaml", "secrets.yml", "secrets.prod.yaml", "client_secret_123-abc.json", "db-password.txt",
		"server.key.bak", "server.key~", "ca.pem.old", "credentials.json.bak", "id_rsa.bak", "terraform.tfstate.backup", ".env~", "auth.json.1",
		".env-prod", ".env_local", "tokens.json", "api_keys.json", "config/api-key.yaml", "apikey.txt", "apiKeys.json", "access_tokens.json", "prod.tfvars.json", "a.auto.tfvars.json",
	} {
		if !IsSecret(path) {
			t.Errorf("%s would show", path)
		}
	}
	for _, path := range []string{
		"rotate-secrets.sh", "secrets.tf", "secretary.txt", "password_field.dart", "locales/password.json", "web/i18n/en/password.yaml",
		"id_rsa.pub", "environment.go", "credentials.go", "internal/secrets/scan.go", "secrets/readme.txt", "secret_test.go", "keys.ts", "monkey",
		"docs/secrets.md", "a.keynote", "labels.key.ts", "password_test.py", "design-tokens.json", "tokenizer.json", "config.yaml",
		"environment.json", ".environment", "api_keys.go", "api-keys.md", "tokens.css", "tokens.ts", "keys.json", "tfvars.md",
	} {
		if IsSecret(path) {
			t.Errorf("%s would be hidden", path)
		}
	}
}

func (r repo) lookSince(since Since) Repository {
	r.t.Helper()
	got, err := New().Look(context.Background(), r.dir, since)
	if err != nil {
		r.t.Fatal(err)
	}
	return got
}

// shown is all that the files of a repository show, by their names. A secret one has only its name.
func (r repo) shown(since Since) map[string]string {
	r.t.Helper()
	out, v := map[string]string{}, New()
	repo := r.lookSince(since)
	for _, f := range repo.Files {
		d, err := v.Diff(context.Background(), r.dir, since, f.Path)
		if err != nil {
			r.t.Fatalf("%s: %v", f.Path, err)
		}
		if f.Secret && (!d.Secret || f.Added != nil || f.Removed != nil) || d.Secret && d.Text != "" {
			r.t.Errorf("%s tells more than its name: %+v, %+v", f.Path, f, d)
		}
		if out[f.Path] = d.Text; d.Secret {
			out[f.Path] = "secret"
		}
	}
	return out
}

func TestRenamedSecret(t *testing.T) {
	const envFile = "# settings\nTOKEN=hidden-1\nOTHER=hidden-2\nMORE=hidden-3\n"
	for name, change := range map[string]func(r repo){
		"to another name":  func(r repo) { r.git("mv", ".env", "settings.txt") },
		"and edited":       func(r repo) { r.git("mv", ".env", "settings.txt"); r.write("settings.txt", envFile+"new\n") },
		"to a secret name": func(r repo) { r.git("mv", "plain.txt", "credentials.json") },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRepo(t)
			r.write(".env", envFile)
			r.write("plain.txt", "KEY=hidden-4\n")
			r.write("same.go", "same\n")
			r.git("add", ".")
			r.git("commit", "-qm", "first")
			r.git("checkout", "-qb", "work")
			r.write("same.go", "other\n")
			change(r)
			for _, since := range []Since{SinceCommit, SinceBranch} {
				shown := r.shown(since)
				for path, text := range shown {
					if strings.Contains(text, "hidden") {
						t.Errorf("%s shows %q", path, text)
					}
				}
				if len(shown) != 2 || !strings.Contains(shown["same.go"], "+other") {
					t.Errorf("a file beside it: %q", shown)
				}
				if got := r.lookSince(since); got.Added != 1 || got.Removed != 1 {
					t.Errorf("the sum tells of it: +%d -%d", got.Added, got.Removed)
				}
			}
		})
	}
}

func TestPrivateKeyInAnyFile(t *testing.T) {
	key := "a\n-----BEGIN OPENSSH PRIVATE KEY-----\n" + strings.Repeat("hidden\n", 20) + "-----END OPENSSH PRIVATE KEY-----\n"
	r := newRepo(t)
	for _, name := range []string{"notes.txt", "removed.txt", "moved.txt"} {
		r.write(name, name+key)
	}
	r.write("same.go", "x\n")
	r.git("add", ".")
	r.git("commit", "-qm", "first")
	r.write("notes.txt", strings.Replace("notes.txt"+key, "hidden\nhidden\n-----END", "hidden\nchanged\n-----END", 1)) // the diff has no BEGIN
	r.write("removed.txt", "a\n")
	r.git("mv", "moved.txt", "there.txt")
	r.write("there.txt", "new\nmoved.txt"+key)
	r.write("untracked.txt", key)
	r.write("same.json", `{"key": "-----BEGIN PRIVATE KEY-----\nhidden"}`)
	r.write("same.go", "// a PRIVATE KEY is not here\n")
	shown := r.shown(SinceCommit)
	for _, path := range []string{"notes.txt", "removed.txt", "there.txt", "same.json", "untracked.txt"} {
		if shown[path] != "secret" {
			t.Errorf("%s: %q", path, shown[path])
		}
	}
	if !strings.Contains(shown["same.go"], "is not here") {
		t.Errorf("only the words: %q", shown["same.go"])
	}
}

// A path is a file's, never a folder's that has the same name now.
func TestFileThatBecameAFolder(t *testing.T) {
	r := newRepo(t)
	r.write("[a]*", "x\n")
	r.write("conf", "plain\n")
	r.git("add", ".")
	r.git("commit", "-qm", "first")
	r.git("rm", "-q", "conf")
	r.write("[a]*", "y\n")
	r.write("conf/.env", "TOKEN=hidden\n")
	r.write("conf/other", "beside\n")
	r.git("add", "-A")
	shown := r.shown(SinceCommit)
	if got := shown["conf"]; got != "@@ -1 +0,0 @@\n-plain" {
		t.Errorf("the file: %q", got)
	}
	if got := shown["[a]*"]; got != "@@ -1 +1 @@\n-x\n+y" {
		t.Errorf("a name like a pattern: %q", got)
	}
}
