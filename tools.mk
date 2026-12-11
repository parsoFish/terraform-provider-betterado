# Pinned developer tools. This file is the one place their versions live: the GNUmakefile
# includes it and the workflows cache ./bin on its hash, so a bump here is a bump everywhere.
#
# Every tool is installed into ./bin and ./bin goes first on PATH for every recipe, so a local
# run and a CI run execute the same binaries. A tool is installed again only when its pinned
# version changes (a stamp file under ./bin/.installed names the version that is present).
#
# Some tools need a newer Go than .go-version: GOTOOLCHAIN=auto lets `go install` fetch the
# toolchain a tool's own go.mod names (actions/setup-go exports GOTOOLCHAIN=local, which would
# refuse). The provider itself is always built with the Go in .go-version.
#
# Not installed here: shellcheck (a Haskell program, not a Go module) and terraform. Both are
# required on PATH: terraform at the version in .terraform-version (tfenv reads the same file),
# shellcheck from the distribution (CI's ubuntu-24.04 image ships it).

GOLANGCI_LINT_VERSION  := v2.12.2
GOFUMPT_VERSION        := v0.12.0
TERRAFMT_VERSION       := v1.0.1
TFPLUGINDOCS_VERSION   := v0.20.0
GORELEASER_VERSION     := v2.20.6
LEFTHOOK_VERSION       := v2.3.2
ACTIONLINT_VERSION     := v1.7.12
GOVULNCHECK_VERSION    := v1.11.0
# mockgen stays equal to go.uber.org/mock in go.mod
MOCKGEN_VERSION        := v0.5.0

BIN_DIR   := $(CURDIR)/bin
STAMP_DIR := $(BIN_DIR)/.installed

export PATH := $(BIN_DIR):$(PATH)

# $(call go_tool,<binary>,<package>,<version>) defines the rule that installs one tool.
define go_tool
STAMP_$(1) := $(STAMP_DIR)/$(1)-$(3)
$$(STAMP_$(1)):
	@echo "==> installing $(1) $(3)"
	@mkdir -p $$(STAMP_DIR)
	@GOFLAGS= GOTOOLCHAIN=auto GOBIN=$$(BIN_DIR) go install $(2)@$(3)
	@rm -f $$(STAMP_DIR)/$(1)-*
	@touch $$@
endef

$(eval $(call go_tool,golangci-lint,github.com/golangci/golangci-lint/v2/cmd/golangci-lint,$(GOLANGCI_LINT_VERSION)))
$(eval $(call go_tool,gofumpt,mvdan.cc/gofumpt,$(GOFUMPT_VERSION)))
$(eval $(call go_tool,terrafmt,github.com/katbyte/terrafmt,$(TERRAFMT_VERSION)))
$(eval $(call go_tool,tfplugindocs,github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs,$(TFPLUGINDOCS_VERSION)))
$(eval $(call go_tool,goreleaser,github.com/goreleaser/goreleaser/v2,$(GORELEASER_VERSION)))
$(eval $(call go_tool,lefthook,github.com/evilmartians/lefthook/v2,$(LEFTHOOK_VERSION)))
$(eval $(call go_tool,actionlint,github.com/rhysd/actionlint/cmd/actionlint,$(ACTIONLINT_VERSION)))
$(eval $(call go_tool,govulncheck,golang.org/x/vuln/cmd/govulncheck,$(GOVULNCHECK_VERSION)))
$(eval $(call go_tool,mockgen,go.uber.org/mock/mockgen,$(MOCKGEN_VERSION)))

ALL_TOOL_STAMPS := $(STAMP_golangci-lint) $(STAMP_gofumpt) $(STAMP_terrafmt) $(STAMP_tfplugindocs) \
	$(STAMP_goreleaser) $(STAMP_lefthook) $(STAMP_actionlint) $(STAMP_govulncheck) \
	$(STAMP_mockgen)
