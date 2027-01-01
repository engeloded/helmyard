# The web pages are built first, since they become part of the program.
# The Go tests need neither them nor Node.

DIST := internal/webui/dist

.PHONY: build web release lint test test-web test-tasks test-live-github e2e e2e-small

build: web
	go build -trimpath -o bin/helmyard ./cmd/helmyard

# The archives to install from, for Linux and both Macs, in dist/. It needs a clean tree and
# VERSION=x.y.z.
release: web
	packaging/release.sh "$(VERSION)"

web: web/node_modules/.package-lock.json
	cd web && npm run build
	find $(DIST) -mindepth 1 ! -name .gitkeep -delete
	cp -R web/dist/. $(DIST)/

# npm writes this file at the end of an install. No package runs a script of its own.
web/node_modules/.package-lock.json: web/package.json web/package-lock.json
	cd web && npm ci --ignore-scripts
	touch $@

# As CI does. golangci-lint has to be installed: https://golangci-lint.run/docs/welcome/install/
lint: web/node_modules/.package-lock.json
	golangci-lint run
	GOOS=darwin golangci-lint run
	cd web && npm run lint && npm run typecheck
	shellcheck install.sh packaging/*.sh test/lxc/run.sh .github/scripts/*.sh .github/rulesets/*.sh

# Few packages at a time: they start tmux servers and the host can be shared.
test: test-web test-tasks
	go vet ./...
	go test -race -p 4 -timeout 30m ./...

test-web: web/node_modules/.package-lock.json
	cd web && npm run typecheck && npm run test:run

# The ticket engine. Its packages have fixed versions and checksums, as npm's have.
test-tasks: tasks/.venv/ready
	cd tasks && .venv/bin/python -B -m pytest -q -p no:cacheprovider -n 4 $(PYTEST_FLAGS)

tasks/.venv/ready: tasks/requirements.txt tasks/requirements-test.txt
	rm -rf tasks/.venv
	python3 -m venv tasks/.venv
	tasks/.venv/bin/python -m pip install --quiet --disable-pip-version-check --require-hashes --no-deps \
	    --only-binary :all: -r tasks/requirements.txt -r tasks/requirements-test.txt
	touch $@

# Writes to real GitHub with your gh, only in a private repository with "throwaway" in its name.
test-live-github:
	HELMYARD_LIVE_GITHUB_REPO="$(REPO)" go test -tags githublive -count=1 -run '^TestLive' -v ./internal/tracker/github

e2e: build
	cd web && npm run test:e2e

e2e-small: build
	cd web && npm run test:e2e:small
