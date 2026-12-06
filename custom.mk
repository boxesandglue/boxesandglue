#
# check is the default target: the lint and the tests, as CI runs them
#
.DEFAULT_GOAL := check

# GOLANGCI_LINT_VERSION is the golangci-lint the lint target expects: the one
# the CI workflow runs
GOLANGCI_LINT_VERSION := 2.14

.PHONY: lint
lint: ## check that the code is clean (gofmt, go vet, golangci-lint)
	@echo "Checking the code..."
	@unformatted="$$(gofmt -l .)"; \
		if [ -n "$$unformatted" ]; then echo "not formatted with gofmt (run gofmt -w):" >&2; echo "$$unformatted" >&2; exit 1; fi
	@go vet ./...
	@command -v golangci-lint >/dev/null 2>&1 || { echo "golangci-lint is not installed: go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v$(GOLANGCI_LINT_VERSION).0" >&2; exit 1; }
	@golangci-lint version 2>/dev/null | grep -q "version $(GOLANGCI_LINT_VERSION)\." || echo "warning: golangci-lint is not v$(GOLANGCI_LINT_VERSION), which CI runs: its findings may differ" >&2
	@golangci-lint run ./...

.PHONY: build
build: ## compile every package
	@go build ./...

.PHONY: test
test: ## run the tests with the race detector
	@go test -race -count=1 ./...

.PHONY: check
check: lint test ## lint and test: run before every commit

.PHONY: cover
cover: ## run the tests and write coverage.txt
	@go test -race -count=1 -coverprofile=coverage.txt ./...

.PHONY: clean
clean: ## remove build output and coverage files
	@rm -rf dist build coverage.txt coverage.html

.PHONY: patterns-extra
patterns-extra: ## write dist/galley-patterns-extra.tar.gz: the pattern sets that are not built in, with their licences
	@mkdir -p dist
	@tar -czf dist/galley-patterns-extra.tar.gz patterns-extra
	@echo "dist/galley-patterns-extra.tar.gz"

# FUZZTIME is how long make fuzz runs each fuzz target
FUZZTIME ?= 30s

.PHONY: fuzz
fuzz: ## run every fuzz target for FUZZTIME each (default 30s); go test runs their seeds anyway
	@for pkg in $$(go list ./...); do \
		for target in $$(go test -list '^Fuzz' "$$pkg" | grep '^Fuzz'); do \
			echo "$$pkg $$target"; \
			go test "$$pkg" -run '^$$' -fuzz "^$$target$$" -fuzztime $(FUZZTIME) || exit 1; \
		done; \
	done

# CONTAINER runs the secret scanners; podman works as well
CONTAINER ?= docker

# the scanners run at their latest release; CI pins its versions
# (.github/workflows/ci.yml), and "make scanners" shows when they fall behind:
# versions that differ disagree on findings
GITLEAKS_IMAGE := zricethezav/gitleaks:latest
TRUFFLEHOG_IMAGE := ghcr.io/trufflesecurity/trufflehog:latest

.PHONY: scanners
scanners: ## pull the latest secret scanners and compare their versions with CI's pins (run before every commit)
	@$(CONTAINER) pull -q $(GITLEAKS_IMAGE) >/dev/null
	@$(CONTAINER) pull -q $(TRUFFLEHOG_IMAGE) >/dev/null
	@echo "gitleaks:   latest $$($(CONTAINER) run --rm $(GITLEAKS_IMAGE) version | tr -d v), CI $$(sed -n 's/.*GITLEAKS_VERSION: *//p' .github/workflows/ci.yml)"
	@echo "TruffleHog: latest $$($(CONTAINER) run --rm $(TRUFFLEHOG_IMAGE) --version 2>&1 | awk '{print $$2}'), CI $$(sed -n 's/.*trufflehog@.*# *v//p' .github/workflows/ci.yml)"

.PHONY: secrets
secrets: scanners ## scan the history and the working tree for secrets with gitleaks and TruffleHog, as CI does (run before every commit)
	@echo "gitleaks: history..."
	@$(CONTAINER) run --rm -v "$(CURDIR)":/repo:ro $(GITLEAKS_IMAGE) git /repo --config /repo/.gitleaks.toml --no-banner --redact
	@echo "gitleaks: working tree..."
	@$(CONTAINER) run --rm -v "$(CURDIR)":/repo:ro $(GITLEAKS_IMAGE) dir /repo --config /repo/.gitleaks.toml --no-banner --redact
	@echo "TruffleHog: history..."
	@$(CONTAINER) run --rm -v "$(CURDIR)":/repo:ro $(TRUFFLEHOG_IMAGE) git file:///repo --results=verified,unknown --fail --no-update
	@echo "TruffleHog: working tree..."
	@$(CONTAINER) run --rm -v "$(CURDIR)":/repo:ro $(TRUFFLEHOG_IMAGE) filesystem /repo --exclude-paths=/repo/.trufflehog-exclude --results=verified,unknown --fail --no-update

# ACCEPTED_VULNS are the module-level findings that do not fail "make vuln":
# each is explained under "Known Vulnerabilities" in the README
ACCEPTED_VULNS :=

# govulncheck runs through "go run" so that it is always built with the
# current toolchain (a binary built with an older Go cannot read newer sources);
# "-scan module" flags every vulnerable module in go.mod, called or not, as
# CI's dependency review does. The symbol scan accepts nothing: a finding there
# means the code reaches the vulnerability.
.PHONY: vuln
vuln: ## check go.mod and the code for known vulnerabilities with govulncheck; only ACCEPTED_VULNS may be reported (run before every commit)
	@# both always run: a finding in one must not hide the other
	@set -o pipefail; rc=0; \
	found="$$(go run golang.org/x/vuln/cmd/govulncheck@latest -scan module -format json | jq -r 'select(.finding) | .finding.osv' | sort -u)" || { echo "the module scan failed" >&2; rc=1; }; \
	for id in $$found; do \
		case " $(ACCEPTED_VULNS) " in \
			*" $$id "*) echo "accepted: $$id" ;; \
			*) echo "NOT accepted: $$id (https://pkg.go.dev/vuln/$$id)" >&2; rc=1 ;; \
		esac; \
	done; \
	for id in $(ACCEPTED_VULNS); do \
		case " "$$(echo $$found)" " in \
			*" $$id "*) ;; \
			*) echo "$$id is no longer reported: remove it from ACCEPTED_VULNS and the README" >&2 ;; \
		esac; \
	done; \
	go run golang.org/x/vuln/cmd/govulncheck@latest ./... || rc=1; \
	exit $$rc
