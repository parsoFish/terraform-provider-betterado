# One make target per tier. The GitHub Actions jobs run the same targets, one per job.
#
#   make test        while working: offline unit tests
#   make check       the gate, identical to pull request CI
#   make testacc     once, when the work closes: the live suite
#
# Tool versions are pinned in tools.mk; `make tools` installs them into ./bin, which goes first
# on PATH for every recipe.

include tools.mk

.DEFAULT_GOAL := help

TESTTAGS := all
SDK_FORK := third_party/azure-devops-go-api/azuredevops/v7
GATE     := fmt-check lint test deps-check docs-check examples-check release-check workflow-lint

export TF_SCHEMA_PANIC_ON_ERROR := 1

.PHONY: help tools hooks build install clean fmt fmt-check lint test check deps-check docs docs-check \
	examples-check release-check workflow-lint vuln testacc

help: ## List the targets
	@echo "Targets:"
	@awk -F':.*## ' '/^[a-z][a-z-]*:.*## / { printf "  %-16s %s\n", $$1, $$2 }' $(MAKEFILE_LIST)

tools: $(ALL_TOOL_STAMPS) ## Install the pinned tools into ./bin (a no-op when present)
	@echo "tools: every pinned tool is in $(BIN_DIR)"

hooks: $(STAMP_lefthook) ## Install the git hooks (lefthook.yml: formatting of staged files)
	lefthook install

# ---- tier 1: while working ----

test: ## Offline unit tests with every build tag, plus the SDK fork's; PKG=./path/... narrows to those packages
ifeq ($(PKG),)
	go vet -tags "$(TESTTAGS)" ./azuredevops/internal/acceptancetests/
	go test -tags "$(TESTTAGS)" $$(go list ./... | grep -v /acceptancetests)
	cd $(SDK_FORK) && GOFLAGS=-mod=mod go test -count=1 ./...
else
	go test -tags "$(TESTTAGS)" $(PKG)
endif

fmt: $(STAMP_gofumpt) $(STAMP_terrafmt) ## Fix formatting: gofmt -s, gofumpt and terrafmt
	./scripts/fmt.sh fix

# ---- tier 2: the gate ----

check: ## The whole gate in order, stopping at the first failure: fmt-check lint test deps-check docs-check examples-check release-check workflow-lint
	@for target in $(GATE); do \
		echo "==> make $$target"; \
		$(MAKE) --no-print-directory $$target || exit 1; \
	done
	@echo "check: every gate target passed"

fmt-check: $(STAMP_gofumpt) $(STAMP_terrafmt) ## Formatting is clean; FILES="a.go b_test.go" limits it to those files
	./scripts/fmt.sh check $(FILES)

lint: $(STAMP_golangci-lint) ## golangci-lint over every package
	golangci-lint run ./...

deps-check: ## go mod tidy and go mod vendor change nothing
	@echo "==> go mod tidy"
	@go mod tidy
	@git diff --exit-code -- go.mod go.sum || \
		(echo; echo "go.mod/go.sum differ after 'go mod tidy': commit the result."; exit 1)
	@echo "==> go mod vendor"
	@go mod vendor
	@git diff --compact-summary --exit-code -- vendor || \
		(echo; echo "vendor/ differs after 'go mod vendor': commit the result."; exit 1)
	@test -z "$$(git ls-files --others --exclude-standard -- vendor)" || \
		(git ls-files --others --exclude-standard -- vendor; echo; echo "'go mod vendor' adds these files: commit them."; exit 1)

docs: $(STAMP_tfplugindocs) ## Regenerate docs/ from the schema, examples/ and templates/ (guides come from templates/guides/)
	@./scripts/check-terraform.sh
	tfplugindocs generate --provider-name betterado

docs-check: docs ## docs/ is what 'make docs' generates
	@git diff --exit-code -- docs || \
		(echo; echo "docs/ differs from the generated pages: run 'make docs' and commit the result."; exit 1)
	@test -z "$$(git ls-files --others --exclude-standard -- docs)" || \
		(git ls-files --others --exclude-standard -- docs; echo; echo "'make docs' creates these files: commit them."; exit 1)

examples-check: ## Every examples/ folder validates on its own (offline)
	@./scripts/check-terraform.sh
	./scripts/examples-check.sh

release-check: $(STAMP_goreleaser) ## What a merge to main would publish; builds every archive, publishes nothing
	./scripts/release.sh check

workflow-lint: $(STAMP_actionlint) ## actionlint over .github/workflows and shellcheck over scripts/
	@command -v shellcheck >/dev/null 2>&1 || { echo "shellcheck is required: apt install shellcheck (or brew install shellcheck)"; exit 1; }
	actionlint
	shellcheck scripts/*.sh

# ---- tier 3: once, when the work closes ----

testacc: ## The whole live suite against a real organisation; RUN=regex TAG=x JOBS=n PARALLEL=n ACC_ENV_FILE=file ARGS=--plan
	./scripts/testacc.sh $(ARGS)

# ---- helpers ----

vuln: $(STAMP_govulncheck) ## govulncheck ./... (a weekly workflow runs it; not part of the gate)
	govulncheck ./...

build: ## Build the provider into ./bin
	go build -trimpath -o bin/terraform-provider-betterado .

install: ## go install the provider; point a dev_overrides entry for parsoFish/betterado at the Go bin directory (go env GOPATH, then bin)
	go install -trimpath .

clean: ## Remove build output (dist/ and the provider binary); the tools in ./bin stay
	$(RM) -r dist bin/terraform-provider-betterado terraform-provider-betterado
