.DEFAULT_GOAL := build

GO ?= go
PNPM ?= pnpm
OUT_DIR ?= release

# Use Git Bash/POSIX sh for every recipe, including Windows builds.
SHELL := sh
.SHELLFLAGS := -c

TARGET_OS := $(shell $(GO) env GOOS)
ifeq ($(TARGET_OS),windows)
EXE := .exe
endif
OUTPUT ?= $(OUT_DIR)/gothrough$(EXE)
EMBEDDED_TAGS := embedweb,nomsgpack
DEPS_STAMP := frontend/node_modules/.gothrough-pnpm-installed
DEPS_INPUTS := frontend/package.json frontend/pnpm-lock.yaml frontend/pnpm-workspace.yaml mise.toml

.PHONY: build install test test-race clean help

# A single dependency chain preserves ordering even with make -j.
build: internal/webassets/dist/index.html
	mkdir -p "$(dir $(OUTPUT))"
	$(GO) build -tags $(EMBEDDED_TAGS) -trimpath -ldflags="-s -w" -o "$(OUTPUT)" ./cmd
	mkdir -p "$(dir $(OUTPUT))config"
	if [ ! -e "$(dir $(OUTPUT))config/config.yaml" ]; then cp config/config.yaml "$(dir $(OUTPUT))config/config.yaml"; fi
	@echo Built: $(OUTPUT)

install: $(DEPS_STAMP)
	$(GO) mod download

# Keep the stamp with the installed packages. Invalidate it before a forced
# reinstall so a failed attempt cannot leave a stale success marker.
$(DEPS_STAMP): $(DEPS_INPUTS)
	rm -f -- "$@"
	$(PNPM) -C frontend install --frozen-lockfile
	touch "$@"

# install is phony, so rebuild assets on every invocation and share the result
# between build, test and test-race in the same make invocation.
internal/webassets/dist/index.html: install
	$(PNPM) -C frontend run build
	# Refresh only the generated copy, so obsolete hashed assets are not embedded.
	test -f frontend/dist/index.html
	test "$$(cd internal/webassets && pwd -P)" = "$$(pwd -P)/internal/webassets"
	test ! -L internal/webassets/dist
	rm -rf -- internal/webassets/dist
	mkdir -p internal/webassets/dist
	cp -R frontend/dist/. internal/webassets/dist/

test: internal/webassets/dist/index.html
	$(PNPM) -C frontend run lint
	$(PNPM) -C frontend test
	$(GO) test ./...
	$(GO) vet ./...
	$(GO) test -tags $(EMBEDDED_TAGS) ./...
	$(GO) vet -tags $(EMBEDDED_TAGS) ./...

# Race detection requires a C compiler; keep it separate from routine checks.
test-race: internal/webassets/dist/index.html
	CGO_ENABLED=1 $(GO) test -race -tags $(EMBEDDED_TAGS) ./...

# Keep runtime configuration, data, and installed dependencies.
# Run separately from build/test so parallel make cannot remove active outputs.
clean:
	rm -f -- "$(OUTPUT)"
	rm -rf -- frontend/dist internal/webassets/dist

help:
	@echo make build          - Reuse unchanged dependencies and build the embedded executable
	@echo make install        - Download Go modules and install frontend dependencies as needed
	@echo make test           - Build frontend, lint and test frontend, then backend tests and vet with and without embedded assets
	@echo make test-race      - Build frontend and run embedded backend race tests, requires a C compiler
	@echo make clean          - Remove build outputs and keep runtime config, data, and dependencies
	@echo make OUTPUT=release/custom.exe - Customize the output file
