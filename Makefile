MODULE := github.com/jeremyhahn/go-sysmon
VERSION := $(shell cat VERSION 2>/dev/null || echo "0.1.0")
GIT_COMMIT := $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")
BUILD_DATE := $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS := -X main.version=$(VERSION) -X main.gitCommit=$(GIT_COMMIT) -X main.buildDate=$(BUILD_DATE)

# Feature flags (set to 0 to disable)
WITH_SYSTRAY ?= 1

# Build tags — desktop + systray assembled dynamically
#
# SERVER_TAGS carries `prometheus`: remote write and date-range history are
# compiled into sysmon-server only; the desktop and systray builds are realtime
# with no time-series dependency (#100). Both shapes are built and tested.
# nvml is on both shipped builds but not the default build: NVML has no pure-Go
# implementation, and the default must build with CGO_ENABLED=0 (#8). See
# check-cgo-clean below.
# systray compiles the tray into the desktop binary (cmd/sysmon/tray_desktop.go);
# WITH_SYSTRAY=0 leaves it out, and closing the window then quits.
SERVER_TAGS := prometheus,nvml
DESKTOP_BASE_TAGS := desktop,production,webkit2_41,nvml
DESKTOP_TAGS := $(DESKTOP_BASE_TAGS)
ifeq ($(WITH_SYSTRAY),1)
  DESKTOP_TAGS := $(DESKTOP_BASE_TAGS),systray
endif
# The published container image. The Dockerfile does not build through make, so
# it names the same tags itself; this is the copy the gates below check.
IMAGE_TAGS := nvml

# Build shapes: every tag set a go-sysmon binary or an embedding consumer is
# built with. `make vet`, `make lint` and `make test` run over each one, because
# vet and test report success over the files their tags select and say nothing
# about the rest -- the desktop build's test files stopped compiling with every
# gate green (#204). check-build-tags fails when a build constraint names a tag
# that no shape here sets, so a new tag cannot arrive without a shape that
# compiles it. Each shape is also a target: `make test-shape-desktop`.
#
#   default          what an embedder of pkg/* gets; CGO_ENABLED=0 and FIPS clean
#   image            the published container image (Dockerfile)
#   server           sysmon-server, the release and `make deploy` binary
#   desktop          sysmon, the desktop release binary, with the tray
#   desktop-notray   sysmon built with WITH_SYSTRAY=0
SHAPE_default :=
SHAPE_image := $(IMAGE_TAGS)
SHAPE_server := $(SERVER_TAGS)
SHAPE_desktop := $(DESKTOP_BASE_TAGS),systray
SHAPE_desktop-notray := $(DESKTOP_BASE_TAGS)
BUILD_SHAPES := default image server desktop desktop-notray

# Check shapes are compiled, vetted and linted but ship nothing. nomegaraid
# stands in for a target without the RAID passthrough (see megaraid_unsupported.go),
# and its unit tests run here too; integration's run in their container
# (make integration-test), so here they are vetted only.
SHAPE_nomegaraid := nomegaraid
SHAPE_integration := integration
TEST_SHAPES := $(BUILD_SHAPES) nomegaraid
ALL_SHAPES := $(BUILD_SHAPES) nomegaraid integration

PKG_ALL := ./...

FRONTEND_DIR := cmd/sysmon/frontend
# Defined here, beside FRONTEND_DIR, and not next to the rule that builds it:
# prerequisites are expanded when make READS a rule, so a := defined further down
# the file expands to nothing in `build-frontend: $(FRONTEND_STAMP)` above it --
# which silently left build-frontend with no prerequisites at all and no install
# step, so a fresh checkout ran `npm run check` against an absent node_modules.
FRONTEND_STAMP := $(FRONTEND_DIR)/node_modules/.install-stamp
# DOCKER_IMAGE names the integration image built from DEVCONTAINER_DOCKERFILE.
# Override it when several checkouts build at once on one Docker daemon, so
# one does not run the image another just built.
DOCKER_IMAGE ?= go-sysmon-test
# DEVCONTAINER_DOCKERFILE is the one integration environment: every
# integration run -- the whole suite and each package's -- happens inside it,
# never on the host (CLAUDE.md). The suite's code lives in test/integration.
DEVCONTAINER_DOCKERFILE := build/docker/devcontainer/Dockerfile

# TEST_LOG_DIR keeps each Go suite's output as a file as well as on the
# terminal: one log per test shape, one for FIPS mode and one for the
# integration suite, plus the desktop session's own logs under desktop/. CI
# uploads the directory when a job fails, so a failure's diagnostics can be
# downloaded rather than scrolled for (#225). See
# docs/testing/architecture.md#ci-artifacts.
TEST_LOG_DIR ?= test-logs
DESKTOP_LOG_DIR := $(TEST_LOG_DIR)/desktop

# The suites that tee their output into TEST_LOG_DIR run under bash with
# pipefail, so a failing test fails the target and not only the tee that
# follows it. Scoped to these targets: other recipes pipe into tail and head,
# where a pipeline's status is meant to be the last command's.
test-shape-% test-fips integration-test integration-test-% test-extensions-desktop: SHELL := /bin/bash
test-shape-% test-fips integration-test integration-test-% test-extensions-desktop: .SHELLFLAGS := -o pipefail -c

# Analysis tool versions. This is the only place they are pinned: `make lint`,
# `make vulncheck` and `make gosec` refuse a binary built at any other version,
# and every workflow installs through `make tools`, so a local run and CI run
# the same tools. Pins are exact module versions, which Go checksums on install.
#
# Every pin is the latest stable release. `make
# check-latest` fails when one is not, and the daily check-latest workflow files
# an issue for it (#183).
GOLANGCI_LINT_VERSION := v2.16.0
ACTIONLINT_VERSION := v1.7.12
GOSEC_VERSION := v2.31.0
GOVULNCHECK_VERSION := v1.11.0
CYCLONEDX_GOMOD_VERSION := v1.12.0

# The module each tool is released from, which is what check-latest asks for
# the latest version of, and the package inside it that is installed.
GOLANGCI_LINT_MOD := github.com/golangci/golangci-lint/v2
ACTIONLINT_MOD := github.com/rhysd/actionlint
GOSEC_MOD := github.com/securego/gosec/v2
GOVULNCHECK_MOD := golang.org/x/vuln
CYCLONEDX_GOMOD_MOD := github.com/CycloneDX/cyclonedx-gomod

GOLANGCI_LINT_PKG := $(GOLANGCI_LINT_MOD)/cmd/golangci-lint
ACTIONLINT_PKG := $(ACTIONLINT_MOD)/cmd/actionlint
GOSEC_PKG := $(GOSEC_MOD)/cmd/gosec
GOVULNCHECK_PKG := $(GOVULNCHECK_MOD)/cmd/govulncheck
CYCLONEDX_GOMOD_PKG := $(CYCLONEDX_GOMOD_MOD)/cmd/cyclonedx-gomod

# Base releases and Node.js. Go is pinned by go.mod's go directive, which the
# workflows read through setup-go's go-version-file. Node.js is pinned in
# NODE_VERSION_FILE, which setup-node reads through node-version-file. The
# Debian and Ubuntu releases are pinned here. Dockerfiles cannot read any of
# these, so each FROM repeats the release exactly, and `make check-pins`
# fails when one disagrees. Each is the latest stable release -- for Node.js
# the latest LTS, for Ubuntu the latest LTS -- and `make check-latest` fails
# when one is not.
NODE_VERSION_FILE := .node-version
DEBIAN_RELEASE := trixie
UBUNTU_RELEASE := 26.04
# HOSTED_RUNNER_RELEASE is the Ubuntu release of every versioned GitHub-hosted
# runner label the workflows use (ubuntu-26.04, ubuntu-26.04-arm): the newest
# generally available one in actions/runner-images, which lags Ubuntu's own
# releases, so it is its own pin. ubuntu-latest is not one of these: it names
# whichever release GitHub currently serves, so there is nothing to pin.
HOSTED_RUNNER_RELEASE := 26.04
PIN_ARGS = -node-file $(NODE_VERSION_FILE) -debian $(DEBIAN_RELEASE) -ubuntu $(UBUNTU_RELEASE) -hosted-runner $(HOSTED_RUNNER_RELEASE)

# PINNED_TOOLS names every pinned tool by its variable prefix; check-latest
# checks each one. A tool pinned above and missing here is a tool nothing keeps
# current, so add it to both.
PINNED_TOOLS := GOLANGCI_LINT ACTIONLINT GOSEC GOVULNCHECK CYCLONEDX_GOMOD

# TOOL verifies a binary against its pin, and installs the pin when asked.
TOOL := ./scripts/tool.sh

# Analysis tools resolve to GOBIN when a copy is there, then to PATH, and
# finally to the GOBIN path so a missing tool is reported by name.
#
# GOBIN comes first because that is where `make tools` installs a pinned version
# when the one on PATH is wrong -- on the CI runner, a stale image copy in
# /usr/local/bin. When GOBIN has no copy, the PATH lookup still finds the image's
# baked tools; pointing only at GOBIN is what broke `make lint` in CI before
# (#39/#21). Locally GOBIN is normally on PATH, so both resolve to one file.
GOBIN_DIR := $(shell go env GOBIN)
ifeq ($(GOBIN_DIR),)
  GOBIN_DIR := $(shell go env GOPATH)/bin
endif
tool = $(or $(wildcard $(GOBIN_DIR)/$(1)),$(shell command -v $(1) 2>/dev/null),$(GOBIN_DIR)/$(1))

GOLANGCI_LINT ?= $(call tool,golangci-lint)
ACTIONLINT ?= $(call tool,actionlint)
GOSEC ?= $(call tool,gosec)
GOVULNCHECK ?= $(call tool,govulncheck)
CYCLONEDX_GOMOD ?= $(call tool,cyclonedx-gomod)

# Cinnamon applet paths
APPLET_UUID := sysmon-go@sysmon
APPLET_SRC := extensions/cinnamon/$(APPLET_UUID)
APPLET_DEST := $(HOME)/.local/share/cinnamon/applets/$(APPLET_UUID)
# The applet's pure logic lives in extensions/shared and is installed alongside
# applet.js: Cinnamon's require() resolves against the applet directory only and
# rejects a path containing a subdirectory.
EXTENSION_SHARED := extensions/shared
DESKTOP_IMAGE := go-sysmon-desktop-test

ADDR ?= :8081
INTERVAL ?= 1000

.PHONY: all help deps build build-desktop build-server build-frontend dev serve audit audit-report check-bundle-current frontend-deps test \
        coverage coverage-report check-package-targets check-coverage-exceptions integration-test \
        test-e2e lint lint-workflows fmt fmt-check vet clean docker-build deploy deploy-binary \
        ci ci-fast vulncheck vuln gosec audit check-signed check-conflicts check-cgo-clean release-build release-build-desktop changelog-assemble check-changelog clean-dist \
        build-both generate check-generated check-ts check-nolint \
        check-build-tags check-release-builder check-devcontainer-base check-cpu-baseline test-fips check-pins check-latest check-runtime-uncached \
        tools tool-golangci-lint tool-actionlint tool-gosec tool-govulncheck tool-cyclonedx-gomod sbom test-sbom \
        install-extension-cinnamon uninstall-extension-cinnamon scan-image scan-image-sarif \
        test-extensions test-extensions-desktop desktop-docker-build \

all: build test lint ## Build, test and lint; what make runs with no target

# help lists each target here with the "##" text on its rule line.
help: ## List the make targets
	@awk '{ line = line $$0 } \
	     /\\$$/ { sub(/\\$$/, "", line); next } \
	     line ~ /^[a-z][a-zA-Z0-9_%-]*:/ { \
	       name = text = line; sub(/:.*/, "", name); \
	       if (!sub(/^.* ## /, "", text)) text = "(no description)"; \
	       sub(/ ## .*/, "", line); \
	       if (line !~ /=/) printf "%-36s %s\n", name, text } \
	     { line = "" }' $(firstword $(MAKEFILE_LIST))
	@echo ""
	@echo "Each package also has test-<name>, coverage-<name> and integration-test-<name>,"
	@echo "and bench-<name> when it has a benchmark. For a target ending in %, put a build"
	@echo "shape in place of the %."

## Dependencies

deps: ## Install the GTK and WebKit packages the desktop build links against
	@echo "Installing system dependencies for Wails v2 desktop build..."
	@if command -v apt-get >/dev/null 2>&1; then \
		sudo apt-get install -y \
			pkg-config \
			build-essential \
			libgtk-3-dev \
			libwebkit2gtk-4.1-dev \
			libsoup-3.0-dev; \
	elif command -v dnf >/dev/null 2>&1; then \
		sudo dnf install -y \
			pkgconf-pkg-config \
			gcc \
			gtk3-devel \
			webkit2gtk4.1-devel \
			libsoup3-devel; \
	elif command -v pacman >/dev/null 2>&1; then \
		sudo pacman -S --needed \
			pkgconf \
			base-devel \
			gtk3 \
			webkit2gtk-4.1 \
			libsoup3; \
	else \
		echo "Unsupported package manager. Install manually: pkg-config, gtk3, webkit2gtk-4.1, libsoup-3.0 (dev packages)"; \
		exit 1; \
	fi

## Build targets

# build produces everything needed to run the solution: the web UI bundle that
# both binaries embed, the desktop binary, and the headless server binary.
build: build-frontend build-desktop build-server ## Build the dashboard bundle, the desktop app and the server

build-desktop: build-frontend ## Build the desktop app, bin/sysmon
	CGO_ENABLED=1 go build -tags "$(DESKTOP_TAGS)" -ldflags "$(LDFLAGS)" -o bin/sysmon ./cmd/sysmon

# build-server depends on build-frontend because cmd/sysmon embeds
# frontend/dist; without it the //go:embed directive fails to compile.
#
# CGO is required: pkg/collector imports NVIDIA go-nvml, which does not build
# with CGO_ENABLED=0. The result is dynamically linked and needs a matching
# glibc on the target host. No desktop tag, so no Wails runtime is pulled in.
build-server: build-frontend ## Build the headless server, bin/sysmon-server
	CGO_ENABLED=1 go build -tags "$(SERVER_TAGS)" -ldflags "$(LDFLAGS)" -o bin/sysmon-server ./cmd/sysmon

# svelte-check runs before the bundle: it is what catches a call site left
# behind by a regenerated interface, and it needs the generated files to be
# current -- which is why this VERIFIES them and does not rewrite them.
#
# check-generated, not generate, and that distinction is the whole point: the
# build must not mutate a checked-in source file. `ci` runs lint (which contains
# check-generated) and build in one target, so under `make -j` a generate here
# would race that check -- and if the generate won, check-generated would compare
# files it had just rewritten and pass over generated output that was never
# committed, which is precisely the drift the gate exists to catch. Vite could
# equally read a half-rewritten source. Verifying is idempotent and safe to run
# concurrently with anything; regenerating is not. Change a Go wire type and the
# build tells you to run `make generate` and commit the result.
#
# Depends on the shared install rather than running its own `npm install`: under
# `make -j` that raced check-bundle-current's `npm ci` in the same directory, and
# because npm ci deletes and recreates node_modules either build could observe a
# half-replaced dependency tree. One install target, keyed to the lockfile, is
# also what makes a local build match the hosted one.
build-frontend: check-generated $(FRONTEND_STAMP) ## Type-check and build the dashboard bundle
	cd $(FRONTEND_DIR) && npm run check && npm run build

# generate rewrites the dashboard's wire types and runtime schema from
# pkg/types/types.go.
#
# It is Go only -- no npm, no node -- so it runs in the same builds that must
# work without a JavaScript toolchain at all.
generate: ## Regenerate the dashboard's TypeScript from pkg/types/types.go
	go run ./cmd/tsgen

# check-generated fails when the committed TypeScript does not match what the
# current pkg/types produces.
#
# The whole value of generating these is that they cannot drift from the Go
# types, and that only holds if something checks. A regenerated file that was
# never committed is the hand-mirror problem back again, with the added
# confusion of a file that says DO NOT EDIT and is wrong.
#
# It generates into a temporary directory and diffs, rather than regenerating in
# place and asking git: a working tree with legitimate uncommitted work in it
# must not fail this, and a `git diff` check cannot tell the two apart.
#
# Every step is joined with `&&`, the closing echo included. With a `;` before
# it, a failing mktemp or a generator that does not compile skipped the
# comparison and then ran the echo, whose zero status became the recipe's --
# so the gate announced "current" without having compared anything, and
# build-frontend depends on it.
check-generated: ## Check that the generated TypeScript is current
	@tmp=$$(mktemp -d) && trap 'rm -rf "$$tmp"' EXIT && \
	go run ./cmd/tsgen -out "$$tmp" && \
	for f in types.generated.ts schema.generated.ts; do \
		if ! diff -u "$(FRONTEND_DIR)/src/lib/$$f" "$$tmp/$$f"; then \
			echo ""; \
			echo "$$f is out of date. Run 'make generate' and commit the result."; \
			exit 1; \
		fi; \
	done && \
	echo "Generated TypeScript is current."

dev: ## Run the desktop app in Wails development mode
	cd cmd/sysmon && wails dev

## Test targets

# -race is on by default: the monitor broadcasts to concurrent subscribers and
# two real data races shipped undetected while this target ran without it.
# Every shape, because a build tag that is only ever compiled one way is not
# tested (#100, #204): see BUILD_SHAPES at the top of this file.
test: $(addprefix test-shape-,$(TEST_SHAPES)) ## Run the unit tests with -race in every test shape

# The desktop shapes link GTK and WebKit, so they need the packages `make deps`
# installs; so do their vet and lint below.
test-shape-%: ## Run the unit tests in one shape
	@mkdir -p $(TEST_LOG_DIR)
	go test -tags "$(SHAPE_$*)" $(PKG_ALL) -race -count=1 2>&1 | tee $(TEST_LOG_DIR)/unit-$*.log

# test-fips runs the suite in FIPS 140-3 mode, in the shapes a FIPS consumer
# embeds (go-quicbaas builds pkg/collector with CGO_ENABLED=0 GOFIPS140=latest,
# #8). The tagged run matters too: pkg/prom encodes protobuf and snappy by hand,
# so if anything in it reaches a non-approved primitive, this is where it shows
# (#100).
FIPS_ENV := GOFIPS140=latest GODEBUG=fips140=on
test-fips: ## Run the unit tests in FIPS 140-3 mode
	@mkdir -p $(TEST_LOG_DIR)
	$(FIPS_ENV) go build $(PKG_ALL)
	$(FIPS_ENV) go build -tags prometheus $(PKG_ALL)
	$(FIPS_ENV) go test -count=1 -timeout=900s $(PKG_ALL) 2>&1 | tee $(TEST_LOG_DIR)/fips.log
	$(FIPS_ENV) go test -tags prometheus -count=1 -timeout=900s $(PKG_ALL) 2>&1 | tee $(TEST_LOG_DIR)/fips-prometheus.log

# build-both compiles the two shapes without running anything, which is the
# cheap half of the same guarantee.
build-both: ## Compile the untagged and server shapes
	CGO_ENABLED=1 go build ./...
	CGO_ENABLED=1 go build -tags "$(SERVER_TAGS)" ./...

## Per-package targets

# Every Go package gets test-<name>, coverage-<name> and integration-test-<name>,
# and bench-<name> once it has a benchmark. They are generated from the package
# list `go list` prints, so a new package gets its targets with no edit here,
# and `make check-package-targets` (part of lint) fails if one ever does not.
#
# <name> is the package directory with a leading pkg/ or internal/ dropped and
# each remaining slash a dash: pkg/collector is collector, internal/tsgen is
# tsgen, pkg/types/typestest is types-typestest, cmd/sysmon is cmd-sysmon.
#
# test-<name> and coverage-<name> run the package in every test shape that
# compiles it from a different set of files, since a file behind a tag is
# only built -- and so only tested and measured -- in the shapes that set it.
# coverage-<name> reports the union of those runs and fails below
# COVERAGE_FLOOR; integration-test-<name> runs the integration suite in the
# devcontainer and does the same for the package's integration coverage. See
# docs/testing/engineering.md#coverage.
COVERAGE_FLOOR := 90
GO_PACKAGE_DIRS := $(shell go list -f '{{.Dir}}' ./... | sed 's|^$(CURDIR)/||')
BENCH_PACKAGE_DIRS := $(sort $(foreach d,$(GO_PACKAGE_DIRS),$(if $(shell grep -lsE '^func Benchmark' $(d)/*_test.go),$(d))))
pkg_name = $(subst /,-,$(patsubst internal/%,%,$(patsubst pkg/%,%,$(1))))
PACKAGE_NAMES := $(foreach d,$(GO_PACKAGE_DIRS),$(call pkg_name,$(d)))

# TEST_SHAPE_TAGS quotes each test shape's tags, so the untagged shape
# survives as "" rather than vanishing from the word list.
TEST_SHAPE_TAGS := $(foreach s,$(TEST_SHAPES),"$(SHAPE_$(s))")
PKGTEST := ./scripts/pkgtest.sh

define PACKAGE_TARGETS
.PHONY: test-$(call pkg_name,$(1)) coverage-$(call pkg_name,$(1)) integration-test-$(call pkg_name,$(1))
test-$(call pkg_name,$(1)):
	$(PKGTEST) test ./$(1) $(TEST_SHAPE_TAGS)

coverage-$(call pkg_name,$(1)):
	$(PKGTEST) coverage $(COVERAGE_FLOOR) ./$(1) $(TEST_SHAPE_TAGS)

integration-test-$(call pkg_name,$(1)): docker-build
	@mkdir -p $(TEST_LOG_DIR)
	docker run --rm --privileged $(DOCKER_IMAGE) $(PKGTEST) integration $(COVERAGE_FLOOR) ./$(1) 2>&1 | tee $(TEST_LOG_DIR)/integration-$(call pkg_name,$(1)).log
endef

define BENCH_TARGET
.PHONY: bench-$(call pkg_name,$(1))
bench-$(call pkg_name,$(1)):
	go test ./$(1) -bench=. -benchmem -count=1 -run='^$$$$'
endef

$(foreach d,$(GO_PACKAGE_DIRS),$(eval $(call PACKAGE_TARGETS,$(d))))
$(foreach d,$(BENCH_PACKAGE_DIRS),$(eval $(call BENCH_TARGET,$(d))))

# coverage holds every package to COVERAGE_FLOOR in one run. CI does not run it.
coverage: $(addprefix coverage-,$(PACKAGE_NAMES)) ## Measure every package's unit coverage and fail below the floor

# coverage-report prints every package's unit coverage and applies no floor.
coverage-report: ## Print every package's unit coverage, with no floor
	@$(MAKE) --no-print-directory --keep-going COVERAGE_FLOOR=0 coverage

# check-coverage-exceptions fails when build/coverage-exceptions holds an entry
# that is malformed, unapproved, of an unknown category, or names a path that
# no longer exists.
check-coverage-exceptions: ## Check the entries of build/coverage-exceptions
	@$(PKGTEST) check-exceptions

# check-package-targets fails when a package has no test-, coverage- or
# integration-test- target, or has a benchmark and no bench- target, or when
# two package directories map to one target name.
check-package-targets: ## Check that every package has its make targets
	@./scripts/check-package-targets.sh

# check-ci-pipeline fails when CI stops holding the SPEC row ci-pipeline: vet,
# lint, test and scan in every shipped shape, the PR and full tiers, a pinned
# scanner, no host Docker socket. See
# docs/testing/architecture.md#ci-tiers.
check-ci-pipeline: ## Check that CI covers every shape, tier and pin
	@python3 scripts/check-ci-pipeline.py .

# integration-test-ci-pipeline proves the row: the checker's own tests (each
# rule fails on a fixture that breaks it) and the checker over this
# repository. It reads .github/, which the devcontainer's context leaves out,
# so it runs on the host and needs no Docker.
.PHONY: check-ci-pipeline integration-test-ci-pipeline
integration-test-ci-pipeline: ## Test the CI pipeline checker
	python3 -I -B scripts/check-ci-pipeline-test.py

# check-lockfile-registry fails, naming each package path, when a `resolved`
# value in the frontend lockfile does not start with https://registry.npmjs.org/.
# A lockfile written against a private registry installs only where that
# registry is reachable, and CI cannot reach it (#125, #126).
check-lockfile-registry: ## Check that the frontend lockfile uses the public npm registry
	@python3 -I -B scripts/check-lockfile-registry.py $(FRONTEND_DIR)/package-lock.json

# integration-test-lockfile-registry proves the rule on fixtures: a good
# lockfile passes, another host and plain http each fail naming the package.
.PHONY: check-lockfile-registry integration-test-lockfile-registry
integration-test-lockfile-registry: ## Test the lockfile registry checker
	python3 -I -B scripts/check-lockfile-registry-test.py

## E2E tests

# test-e2e drives the real server in a headless browser. "playwright install"
# is deliberately run without --with-deps: that flag apt-installs system
# packages, which a test target must never do to a developer's machine. Install
# the OS libraries once by hand if the browser fails to launch.
test-e2e: build-server build-frontend ## Run the browser tests against the real server
	cd $(FRONTEND_DIR) && npx playwright install chromium && npx playwright test

## Desktop extension tests

# test-extensions is tier 1 and tier 2: the shared modules' unit tests plus a
# harness that loads applet.js against stand-in GObject Introspection objects.
# Both run in-process under Node, need no display, and are part of `make ci`.
# It also runs the tier 3 runner script against stand-in desktop tools, to prove
# its session gate fails closed.
test-extensions: ## Run the desktop extension tests that need no display
	node --test 'extensions/tests/*.test.js'

# test-extensions-desktop is tier 3: a real Cinnamon session on headless Xorg, driven
# through the org.Cinnamon D-Bus Eval method. It needs a Cinnamon install and
# software GL, so it is slow and is not part of `make ci` -- run it nightly or
# before touching applet.js.
#
# The tmpfs over /sys/class/drm hides the host's GPUs, so the container sees the
# same (empty) set of DRM devices on every host (#163). What Cinnamon logs at
# startup depends on that set, and the runner refuses any other view.
#
# The session's logs (cinnamon.log, xorg.log, the bus and udisksd logs) live in
# the container, so the container is created rather than run with --rm: they
# are copied into DESKTOP_LOG_DIR whether the run passed or not, and then it is
# removed. It is addressed by the ID docker create prints, never by a name --
# CI jobs share one Docker daemon, and a fixed name would collide.
test-extensions-desktop: desktop-docker-build ## Run the desktop extension in a real Cinnamon session; needs Docker
	@rm -rf $(DESKTOP_LOG_DIR) && mkdir -p $(DESKTOP_LOG_DIR)
	cid=$$(docker create --shm-size=256m --mount type=tmpfs,destination=/sys/class/drm $(DESKTOP_IMAGE)) || exit; \
	docker start --attach $$cid 2>&1 | tee $(DESKTOP_LOG_DIR)/run.log; status=$$?; \
	docker cp $$cid:/var/log/sysmon-desktop/. $(DESKTOP_LOG_DIR)/ || status=1; \
	docker rm $$cid >/dev/null || status=1; \
	exit $$status

desktop-docker-build: ## Build the image test-extensions-desktop runs in
	docker build -t $(DESKTOP_IMAGE) -f test/desktop/Dockerfile .

## Integration tests

# integration-test builds the devcontainer and runs the full suite inside it,
# where smartmontools and dmidecode are available and the host is untouched.
#
# The suite runs with every package instrumented and reports each package's
# integration coverage (scripts/pkgtest.sh integration), and fails when any
# package is below COVERAGE_FLOOR -- leaving out only what the approved
# build/coverage-exceptions names, whose figures are still reported (#167).
integration-test: docker-build ## Run the integration suites in the devcontainer; needs Docker
	@mkdir -p $(TEST_LOG_DIR)
	docker run --rm --privileged $(DOCKER_IMAGE) $(PKGTEST) integration $(COVERAGE_FLOOR) 2>&1 | tee $(TEST_LOG_DIR)/integration.log

# integration-test-project-docs proves the project-docs row of docs/SPEC.md:
# SPEC.md, an agreeing ROADMAP.md and a feature folder per feature. It reads
# the working tree on the host, since the devcontainer's .dockerignore drops
# docs/ (inside it the suite skips).
.PHONY: integration-test-project-docs
integration-test-project-docs: ## Check the SPEC, the roadmap and the feature docs
	@mkdir -p $(TEST_LOG_DIR)
	go test -tags integration -count=1 ./test/integration/projectdocs/ 2>&1 | tee $(TEST_LOG_DIR)/integration-project-docs.log

docker-build: ## Build the devcontainer image
	docker build -t $(DOCKER_IMAGE) -f $(DEVCONTAINER_DOCKERFILE) .

# serve runs the web UI locally. Override the listen address and poll rate with
# e.g. `make serve ADDR=:9090 INTERVAL=500`.
serve: build-server ## Build the server and run it on ADDR
	bin/sysmon-server serve --addr $(ADDR) --interval $(INTERVAL)


## Desktop extensions

install-extension-cinnamon: ## Install the Cinnamon applet for this user
	mkdir -p $(APPLET_DEST)
	cp -r $(APPLET_SRC)/* $(APPLET_DEST)/
	cp $(EXTENSION_SHARED)/*.js $(APPLET_DEST)/

uninstall-extension-cinnamon: ## Remove the Cinnamon applet
	rm -rf $(APPLET_DEST)

## Lint

# lint fails the build on any finding. gofmt and vet always run; golangci-lint
# must be the pinned version (see GOLANGCI_LINT_VERSION), and `make tools`
# installs it. check-generated keeps the dashboard's TypeScript in step with
# pkg/types.
lint: fmt-check vet lint-workflows check-conflicts check-cgo-clean check-generated check-build-tags check-release-builder check-devcontainer-base check-pins check-runtime-uncached check-nolint check-package-targets check-coverage-exceptions check-ts check-ci-pipeline check-lockfile-registry \
	$(addprefix lint-shape-,$(ALL_SHAPES)) ## Run formatting, vet, golangci-lint and the repository's own checks

# golangci-lint in one shape. Its unused check is what finds code that only one
# shape compiles and no shape calls. Every shape runs the same .golangci.yml, so
# errcheck's full test-code coverage (#196) reaches every tagged test file --
# the integration shape is what lints test/integration at all.
lint-shape-%: ## Run golangci-lint in one shape
	@$(TOOL) check "$(GOLANGCI_LINT)" $(GOLANGCI_LINT_PKG) $(GOLANGCI_LINT_VERSION)
	$(GOLANGCI_LINT) run --build-tags "$(SHAPE_$*)" $(PKG_ALL)

# check-nolint fails when any Go file silences a guard linter -- errcheck,
# errname or forbidigo -- with //nolint. Each holds a rule with no exceptions
# (errcheck since #196/#207, the error-naming and typed-error rules since
# #194), and a directive is the one way around it the linter cannot report.
# See the script for what counts.
check-nolint: ## Check that no nolint directive silences a guard linter
	@./scripts/check-nolint.sh

# check-ts type-checks the frontend TypeScript that svelte-check does not
# cover: the Playwright specs and their fixtures (tests/tsconfig.json), and the
# Node-side configuration -- vite.config.ts, svelte.config.js,
# playwright.config.ts and e2e-port.ts (tsconfig.node.json). svelte-check
# covers src/ only, so the specs had never been type-checked and one already
# carried an error nothing reported (#196); the build configuration was left
# out the same way (#209).
#
# This is what makes `lint` need node. The committed bundle exists so that
# BUILDING the Go binary never does, and that still holds; type-checking
# cannot happen without the TypeScript compiler the files are written for.
check-ts: $(FRONTEND_STAMP) ## Type-check the browser tests and the frontend build configuration
	cd $(FRONTEND_DIR) && npm run check:tests && npm run check:node

# tools installs every pinned analysis tool that is missing or at the wrong
# version, and leaves a matching one alone. The per-tool targets let a CI job
# fetch only what it runs. cyclonedx-gomod is left out: only `make sbom` runs
# it, and `make tool-cyclonedx-gomod` installs it.
tools: tool-golangci-lint tool-actionlint tool-gosec tool-govulncheck ## Install the pinned analysis tools

tool-golangci-lint: ## Install the pinned golangci-lint
	@$(TOOL) ensure "$(GOLANGCI_LINT)" $(GOLANGCI_LINT_PKG) $(GOLANGCI_LINT_VERSION) "$(GOBIN_DIR)" "$(origin GOLANGCI_LINT)"

tool-actionlint: ## Install the pinned actionlint
	@$(TOOL) ensure "$(ACTIONLINT)" $(ACTIONLINT_PKG) $(ACTIONLINT_VERSION) "$(GOBIN_DIR)" "$(origin ACTIONLINT)"

tool-gosec: ## Install the pinned gosec
	@$(TOOL) ensure "$(GOSEC)" $(GOSEC_PKG) $(GOSEC_VERSION) "$(GOBIN_DIR)" "$(origin GOSEC)"

tool-govulncheck: ## Install the pinned govulncheck
	@$(TOOL) ensure "$(GOVULNCHECK)" $(GOVULNCHECK_PKG) $(GOVULNCHECK_VERSION) "$(GOBIN_DIR)" "$(origin GOVULNCHECK)"

tool-cyclonedx-gomod: ## Install the pinned cyclonedx-gomod
	@$(TOOL) ensure "$(CYCLONEDX_GOMOD)" $(CYCLONEDX_GOMOD_PKG) $(CYCLONEDX_GOMOD_VERSION) "$(GOBIN_DIR)" "$(origin CYCLONEDX_GOMOD)"

# check-signed fails when a commit on this branch carries no signature.
#
# Not part of `lint`, deliberately. It needs a base commit to have a range to
# scan, so locally it would print SKIPPED on every run -- and a line that is
# always skipped teaches people to read past it, which is how the next real
# skip goes unnoticed. CI passes the PR base and it does real work there.
check-signed: ## Check that every commit on the branch is signed
	@SIGNED_SCAN_BASE="$(SIGNED_SCAN_BASE)" ./scripts/check-signed-commits.sh

# check-conflicts fails when a git conflict marker has been committed.
#
# It is part of lint because the class it catches is invisible to everything
# else: the committed frontend bundle is generated output that nothing compiles
# and no test reads, so a marker in it survives every other gate (#40).
#
# Set CONFLICT_SCAN_BASE to also scan each commit ahead of that base. Without
# it only the working tree is scanned, and the script says so rather than
# reporting a pass it did not earn.
check-conflicts: ## Check for committed conflict markers
	@CONFLICT_SCAN_BASE="$(CONFLICT_SCAN_BASE)" ./scripts/check-conflict-markers.sh

# check-cgo-clean asserts the default build needs no cgo, which is what lets a
# consumer embed pkg/collector in a static, cross-compiled or FIPS binary (#8).
#
# It builds the whole module rather than pkg/collector alone, because the
# property a consumer depends on is transitive: one unguarded cgo import
# anywhere in the import graph takes it away, and the failure appears in their
# build rather than in ours. `go vet` is included because it compiles the test
# binary too, which is how an nvml import in a _test.go file would slip through.
check-cgo-clean: ## Check that the default build needs no cgo
	CGO_ENABLED=0 go build ./...
	CGO_ENABLED=0 go vet ./...

# check-bundle-current verifies the committed dashboard bundle matches its source.
#
# cmd/sysmon/frontend/dist is generated output that is committed on purpose --
# //go:embed all:frontend/dist means a clone without it cannot `go build` -- and
# nothing checked the two copies agreed. They have disagreed three times; most
# recently `main` served a dashboard built before #130's PSI card and #132's swap
# types, with every test passing, because no test reads the bundle.
#
# Not a prerequisite of `lint`, deliberately: it rebuilds the whole bundle,
# which is a build rather than a check of source, and as its own CI job a stale
# bundle is reported as exactly that. (`lint` does need node since #196, for
# check-ts; that type-checks the specs and the build configuration and builds
# nothing.)
# frontend-deps installs the node toolchain when it is absent OR older than the
# lockfile, so check-bundle-current can run from an aggregate target on a fresh
# checkout without paying for npm every time.
#
# Keyed to package-lock.json rather than to vite's presence: an existing checkout
# whose lockfile has moved on would otherwise build the bundle with a stale
# dependency graph, while the hosted job's clean `npm ci` uses the new one -- and
# the two would then disagree about whether the committed bundle is current, which
# is precisely the question this gate exists to answer.
# package.json as well as the lockfile: a manifest change without a lockfile
# change would otherwise leave an existing stamp in place, so a local build would
# use stale dependencies while a clean CI checkout's npm ci rejects the
# manifest/lockfile mismatch -- the two disagreeing again, which is the failure
# this stamp exists to avoid.
$(FRONTEND_STAMP): $(FRONTEND_DIR)/package-lock.json $(FRONTEND_DIR)/package.json
	cd $(FRONTEND_DIR) && npm ci
	@touch $@

frontend-deps: $(FRONTEND_STAMP) ## Install the frontend's npm packages

check-bundle-current: frontend-deps ## Check that the committed dashboard bundle matches its source
	@./scripts/check-bundle-current.sh

# lint-workflows validates the GitHub Actions files with the same expression
# parser GitHub uses. A rejected workflow fails the run before any job starts,
# which surfaces as "0 jobs" rather than as a test failure -- so it is worth
# catching here rather than after a push.
#
# actionlint shells out to shellcheck and pyflakes for `run:` blocks when they
# are on PATH, and silently skips those checks when they are not. CI runners
# ship both, so a missing shellcheck locally means `make lint` is quietly
# weaker than the same target in CI -- which is exactly how an SC2046 reached
# main. The warning below makes that visible instead of silent.
lint-workflows: ## Run actionlint over the GitHub Actions workflows
	@command -v shellcheck >/dev/null 2>&1 || \
		echo "warning: shellcheck not installed; actionlint will skip run-block checks (CI runs them)"
	@command -v pyflakes >/dev/null 2>&1 || command -v pyflakes3 >/dev/null 2>&1 || \
		echo "warning: pyflakes not installed; actionlint will skip python checks (CI runs them)"
	@$(TOOL) check "$(ACTIONLINT)" $(ACTIONLINT_PKG) $(ACTIONLINT_VERSION)
	$(ACTIONLINT) .github/workflows/*.yml

# fmt-check fails when any tracked Go file is not gofmt-clean, listing offenders.
fmt-check: ## Check that the Go files are gofmt-clean
	@unformatted=$$(gofmt -l cmd internal pkg test); \
	if [ -n "$$unformatted" ]; then \
		echo "The following files are not gofmt-clean:"; \
		echo "$$unformatted"; \
		echo "Run 'make fmt' to fix."; \
		exit 1; \
	fi
	@echo "gofmt: clean"

fmt: ## Format the Go files
	gofmt -w cmd internal pkg test

# vet runs in every shape, test files included. The nomegaraid shape is here
# because the hardware RAID passthrough is built only for the 64-bit ABI its
# packet layout describes, with a stub elsewhere. pkg/collector cannot be
# compiled for a 32-bit target at all (NVML, issue #8), so the stub was
# unverifiable and silently stopped compiling: two symbols that untagged files
# use lived only in the tagged ones. Selecting a file is not the same as
# building it, and this is what checks the difference.
vet: $(addprefix vet-shape-,$(ALL_SHAPES)) ## Run go vet in every shape

vet-shape-%: ## Run go vet in one shape
	go vet -tags "$(SHAPE_$*)" $(PKG_ALL)

# check-pins fails when any version reference disagrees with the pin it
# repeats: a golang, node, debian or ubuntu image tag in a Dockerfile, compose
# file or workflow, or an actions/setup-go or actions/setup-node step. Offline,
# so it runs in lint. See docs/testing/architecture.md#check-pins.
check-pins: ## Check that every version reference agrees with its pin
	go run ./cmd/checkpins $(PIN_ARGS)

# check-latest fails when any pin is not at its latest stable release: Go,
# each pinned tool, Node.js LTS, the Debian and Ubuntu releases, and every
# action the workflows use. It needs the network, so it is not part of lint -- an upstream release
# must never fail an unrelated PR. The daily check-latest workflow runs it with
# CHECK_LATEST_FLAGS="-file-issue -github-api ... -repo owner/name" and files a
# GitHub issue instead. Exit 1 means something lags; 2 means an item could not
# be checked, which is never read as current.
CHECK_LATEST_ARGS = $(PIN_ARGS) $(foreach t,$(PINNED_TOOLS),-tool $(call tool_name,$(t))=$($(t)_MOD)@$($(t)_VERSION))
tool_name = $(notdir $($(1)_PKG))
check-latest: ## Check that every pin is at its latest release; needs the network
	go run ./cmd/checklatest $(CHECK_LATEST_ARGS) $(CHECK_LATEST_FLAGS)

# check-build-tags fails when a build constraint names a tag no shape sets --
# a file no gate compiles -- or when the Dockerfile builds the image with tags
# other than IMAGE_TAGS, the shape that stands for it here.
check-build-tags: ## Check that every build tag belongs to a shape
	go run ./cmd/buildtags -shapes "$(foreach s,$(ALL_SHAPES),$(SHAPE_$(s)))"
	@grep -qE '^RUN go build .*-tags $(IMAGE_TAGS) ' Dockerfile || { \
		echo "Dockerfile does not build with -tags $(IMAGE_TAGS) (IMAGE_TAGS): update one to match the other."; \
		exit 1; }

# BUILDER_IMAGE is shell text that prints the Dockerfile's builder image,
# digest included.
BUILDER_IMAGE = awk 'toupper($$1) == "FROM" && $$NF == "builder" { print $$2 }' Dockerfile

# check-release-builder fails unless every job container in release.yml is the
# Dockerfile's builder image, digest included, and there is at least one. The
# release binaries and the container image then come from one toolchain.
check-release-builder: ## Check that release.yml uses the Dockerfile's builder image
	@builder=$$($(BUILDER_IMAGE)); \
	test -n "$$builder" || { echo "Dockerfile has no builder stage (FROM <image> AS builder)."; exit 1; }; \
	awk -v want="$$builder" '$$1 == "container:" { n++; if ($$2 != want) bad = 1 } END { exit n && !bad ? 0 : 1 }' .github/workflows/release.yml || { \
		echo "release.yml does not build the release binaries in the Dockerfile's builder image ($$builder): update one to match the other."; \
		exit 1; }
	@echo "release.yml builds the release binaries in the Dockerfile's builder image."

# check-devcontainer-base fails unless the devcontainer is built from the
# Dockerfile's builder image, digest included. A digest left behind when the
# tag moves would otherwise keep building the old toolchain.
check-devcontainer-base: ## Check that the devcontainer uses the Dockerfile's builder image
	@builder=$$($(BUILDER_IMAGE)); \
	test -n "$$builder" || { echo "Dockerfile has no builder stage (FROM <image> AS builder)."; exit 1; }; \
	base=$$(awk 'toupper($$1) == "FROM" { print $$2; exit }' $(DEVCONTAINER_DOCKERFILE)); \
	test "$$base" = "$$builder" || { \
		echo "$(DEVCONTAINER_DOCKERFILE) is built from $$base, not the Dockerfile's builder image ($$builder): update one to match the other."; \
		exit 1; }
	@echo "The devcontainer is built from the Dockerfile's builder image."

# check-runtime-uncached fails unless the Dockerfile's final stage is named
# runtime and every workflow step that builds the image passes
# no-cache-filters: runtime. That stage upgrades Debian's packages, and a
# layer reused from the build cache would not hold the fixes published since.
check-runtime-uncached: ## Check that image builds never cache the runtime stage
	@awk 'toupper($$1) == "FROM" { last = $$NF } END { exit last == "runtime" ? 0 : 1 }' Dockerfile || { \
		echo "The Dockerfile's final stage is not named runtime (FROM <image> AS runtime)."; exit 1; }
	@awk '/uses: docker\/build-push-action@/ { builds++ } /^ +no-cache-filters: runtime$$/ { fresh++ } END { exit builds && builds == fresh ? 0 : 1 }' .github/workflows/*.yml || { \
		echo "A workflow builds the image without no-cache-filters: runtime, so the runtime stage's package upgrade can come from the build cache."; exit 1; }
	@echo "Every image build runs the runtime stage's package upgrade fresh."

## Clean

clean-dist: ## Remove the release artifacts
	rm -rf $(RELEASE_DIR)

clean: clean-dist ## Remove build output, test logs and node_modules
	go clean ./...
	rm -rf bin/ /tmp/coverage-*.out $(TEST_LOG_DIR) $(SBOM_DIR)
	rm -rf $(FRONTEND_DIR)/dist $(FRONTEND_DIR)/node_modules

## Deployment

# There are two ways to put sysmon on another host, and they are for different
# situations:
#
#   make deploy         a supervised systemd service that survives reboot
#   make deploy-binary  one file into /usr/local/bin, you arrange to run it
#
# `deploy` is the one to reach for. `deploy-binary` exists for dropping a build
# onto a machine to run by hand.
#
# Full documentation: docs/deployment/

SSH_OPTS ?= -o BatchMode=yes -o ConnectTimeout=10

# deploy builds the server binary here, copies it to the target over SSH,
# creates a dedicated service account, installs an environment file and a
# hardened systemd unit, and starts the service. The target needs systemd, SSH
# key access and sudo -- no container runtime, no registry, no Go and no Node.
#
#   make deploy HOST=host.example.com
#   make deploy HOST=host.example.com USER=deploy
#   make deploy HOST=host.example.com SYSMON_ADDR=:9090
#   make deploy HOST=host.example.com SYSMON_ADDR=10.0.0.5:8081
#
# It is idempotent: re-running converges, and it will not overwrite the
# target's /etc/go-sysmon/sysmon.env once that exists.
#
# USER defaults to the environment's $USER, which is what ssh would use anyway;
# set it explicitly when the account on the target differs.
CONF_DIR ?= /etc/go-sysmon
BIN_DIR ?= /usr/local/bin
SVC_USER ?= sysmon
SUDO ?= sudo

deploy: build-server ## Install the server on HOST as a systemd service
	@HOST='$(HOST)' \
	 SSH_USER='$(USER)' \
	 CONF_DIR='$(CONF_DIR)' \
	 BIN_DIR='$(BIN_DIR)' \
	 SVC_USER='$(SVC_USER)' \
	 SYSMON_ADDR='$(SYSMON_ADDR)' \
	 VERSION='$(VERSION)' \
	 SSH_OPTS='$(SSH_OPTS)' \
	 SUDO='$(SUDO)' \
	 bash scripts/deploy.sh

# deploy-binary copies the server binary to another Linux host and reports how
# to run it. The frontend is embedded, so this single file is the whole
# application -- but nothing supervises it and nothing starts it at boot.
#
#   make deploy-binary HOST=host.example.com
#   make deploy-binary HOST=user@host DEST=/usr/local/bin
#
# The binary is dynamically linked against glibc (CGO is required by the NVIDIA
# NVML dependency), so the target needs a glibc at least as new as the build
# host's. The target is checked before anything is copied.
DEST ?= /usr/local/bin

deploy-binary: build-server ## Copy the server binary to HOST
	@test -n "$(HOST)" || { echo "HOST is required, e.g. make deploy-binary HOST=host.example.com"; exit 1; }
	@echo "==> checking $(HOST)"
	@ssh $(SSH_OPTS) $(HOST) 'test "$$(uname -m)" = x86_64 || { echo "target is not x86_64"; exit 1; }; echo "    arch  $$(uname -m)"; echo "    glibc $$(ldd --version | head -1)"'
	@echo "==> copying bin/sysmon-server to $(HOST):$(DEST)"
	@scp -q bin/sysmon-server $(HOST):/tmp/sysmon-server
	@ssh $(SSH_OPTS) $(HOST) 'sudo install -m 0755 /tmp/sysmon-server $(DEST)/sysmon-server && rm -f /tmp/sysmon-server'
	@echo "==> verifying"
	@ssh $(SSH_OPTS) $(HOST) '$(DEST)/sysmon-server version'
	@echo ""
	@echo "Installed. Start the web service on the target with:"
	@echo "    ssh $(HOST) '$(DEST)/sysmon-server serve --addr :8080'"
	@echo ""
	@echo "For a service that survives logout and reboot, use 'make deploy' instead"
	@echo "(docs/deployment/), or write a unit by hand from deploy/go-sysmon.service."

## CI/CD

# vulncheck reports known vulnerabilities in dependencies *and* in the Go
# standard library the project is built against. The go directive in go.mod
# pins the patched compiler (there is no separate toolchain directive), so this
# fails if that pin regresses.
# gosec rule policy.
#
# G304 (file inclusion via variable) and G115 (integer overflow on conversion)
# are excluded repo-wide, not because they are unimportant but because they do
# not discriminate here: reading a /sys or /proc path assembled from a device
# name is what this program does, and every sysfs value arrives as a string
# that must be converted to a sized integer. Roughly 40 of the 42 findings were
# those two rules on exactly that pattern, which drowns out anything real --
# gosec's own value showed up as G112, a genuinely missing ReadHeaderTimeout.
#
# Individual exceptions to the remaining rules carry a #nosec comment naming
# the reason at the call site.
GOSEC_EXCLUDE ?= G304,G115
GOSEC_ARGS ?= -exclude-dir=cmd/sysmon/frontend -exclude=$(GOSEC_EXCLUDE) -severity medium

# gosec and govulncheck run in every shape, like vet: a finding in code only the
# desktop or server build compiles -- Wails, the tray, NVML, remote write -- is a
# finding in a binary we ship, and an untagged scan never reads that code.
gosec: $(addprefix gosec-shape-,$(ALL_SHAPES)) ## Run gosec in every shape

gosec-shape-%: ## Run gosec in one shape
	@$(TOOL) check "$(GOSEC)" $(GOSEC_PKG) $(GOSEC_VERSION)
	$(GOSEC) -concurrency 4 -tags "$(SHAPE_$*)" $(GOSEC_ARGS) ./...

vulncheck: $(addprefix vulncheck-shape-,$(BUILD_SHAPES)) ## Run govulncheck in every shipped shape

# vuln is a second name for vulncheck.
vuln: vulncheck ## Same as vulncheck

vulncheck-shape-%: ## Run govulncheck in one shape
	@$(TOOL) check "$(GOVULNCHECK)" $(GOVULNCHECK_PKG) $(GOVULNCHECK_VERSION)
	$(GOVULNCHECK) -tags "$(SHAPE_$*)" ./...

# audit checks the frontend dependency tree. scripts/audit-gate.py recognises a
# completed report (auditReportVersion and metadata.vulnerabilities) and exits 1
# for findings, 2 for an audit that never completed. CI does not fail on it and
# tells the two apart by that exit code (Frontend vulnerability scan, ci.yml).
# --no-offline is required: with offline set, npm reports a clean audit without
# contacting the advisory endpoint.
AUDIT_LEVEL ?= low
# AUDIT_STATUS_FILE, when set, is where the gate records its exit code. GNU make
# returns 2 for any failed recipe, so a caller cannot tell the gate's 1 from its 2
# through this target's status -- CI needs the distinction and reads the file.
AUDIT_STATUS_FILE ?=

audit: ## Check the frontend dependencies for known vulnerabilities
	@tmp=$$(mktemp -d); \
	( cd $(FRONTEND_DIR) && npm audit --no-offline --audit-level=$(AUDIT_LEVEL) --json >$$tmp/audit.json 2>$$tmp/audit.err ) || true; \
	rc=0; AUDIT_STATUS_FILE="$(AUDIT_STATUS_FILE)" python3 scripts/audit-gate.py $$tmp/audit.json $(AUDIT_LEVEL) || rc=$$?; \
	if [ $$rc -eq 2 ] && [ -s $$tmp/audit.err ]; then \
		echo "--- what npm said ---"; head -5 $$tmp/audit.err; \
	fi; \
	rm -rf $$tmp; exit $$rc

# audit-report is `audit` without the power to stop a pipeline, and it is what the
# aggregate ci targets use.
#
# CI does not fail on advisories or an unreachable endpoint, so `make ci` does
# not either. Direct `make audit` keeps its non-zero status.
audit-report: ## Run audit without failing on its result
	@$(MAKE) --no-print-directory audit || true

# scan-image builds the container and scans it, plus the binaries inside it,
# for known vulnerabilities. Trivy runs from its own image rather than an
# action, so this behaves identically here, on GitHub and on a self-hosted
# runner -- an action that installs itself through a nested checkout cannot.
#
# The scanner is TRIVY_SCANNER, pinned by digest: the same digest ci.yml's
# Container Image job runs (`make check-ci-pipeline` fails if they differ).
# It gets the image as a tarball by `docker cp`, the way CI does: never the
# host Docker socket, and never a bind mount, which the daemon would resolve
# on its own host rather than in a job container.
#
# TRIVY_SEVERITY defaults to the two levels worth failing a build over.
TRIVY_SEVERITY ?= CRITICAL,HIGH
TRIVY_IMAGE ?= go-sysmon:scan
TRIVY_SCANNER := aquasec/trivy@sha256:6c905f47039ccead7e05e9c452b9a880e02d5a410d7eb6b70fa71fd9f7f54a36
TRIVY_TARBALL := go-sysmon-scan.tar

# trivy_scan builds TRIVY_IMAGE and scans its tarball in a scanner container
# addressed by the ID docker create prints, so parallel runs do not collide.
# $(1) is Trivy's output format, $(2) an optional redirect of its report.
define trivy_scan
docker build --no-cache-filter runtime -t $(TRIVY_IMAGE) .
docker save $(TRIVY_IMAGE) -o $(TRIVY_TARBALL)
cid=$$(docker create $(TRIVY_SCANNER) image --input /tmp/scan.tar \
    --severity $(TRIVY_SEVERITY) --no-progress --format $(1)) || { rm -f $(TRIVY_TARBALL); exit 1; }; \
status=0; \
docker cp $(TRIVY_TARBALL) $$cid:/tmp/scan.tar && docker start -a $$cid $(2) || status=1; \
docker rm -f $$cid >/dev/null; rm -f $(TRIVY_TARBALL); exit $$status
endef

scan-image: ## Build the container image and scan it with Trivy
	$(call trivy_scan,table)

# scan-image-sarif emits machine-readable output for the Security tab.
scan-image-sarif: ## Scan the container image and write a SARIF report
	$(call trivy_scan,sarif,> trivy-results.sarif)

# ci runs the full pipeline exactly as the GitHub workflow does, so a green
# local run means a green CI run. Ordered cheapest-first: formatting and vet
# fail in seconds, the browser suite takes a minute.
#
#   make ci          full pipeline
#   make ci-fast     everything except the container and browser suites
# ci runs the full pipeline exactly as the GitHub workflow does, so a green local
# run means a green CI run. Ordered cheapest-first: formatting and vet fail in
# seconds, the browser suite takes a minute. One dependency graph, so shared
# prerequisites are built once -- check-bundle-current reads the bundle from HEAD
# rather than the working tree, so it does not care whether build has run yet.
ci: fmt-check vet lint vulncheck gosec audit-report test test-fips test-extensions check-bundle-current build build-both integration-test test-e2e ## Run the full CI pipeline; needs Docker
	@echo ""
	@echo "CI pipeline passed."

ci-fast: fmt-check vet lint vulncheck gosec audit-report test test-fips test-extensions check-bundle-current build build-both ## Run the CI pipeline without the container and browser suites
	@echo ""
	@echo "CI (fast) passed. Container and browser suites were skipped."

# release-build produces the artifacts the release workflow publishes.
#
# CGO is mandatory (the NVIDIA NVML dependency does not build without it), so
# the server binary is dynamically linked against glibc and must be built on,
# or cross-compiled for, the target architecture. That is why this builds the
# host architecture only; the release workflow runs it on a runner of each.
#
# The C toolchain that does the cgo link decides which CPUs the binary starts
# on, whatever GOAMD64 says. release.yml therefore runs this inside the
# Dockerfile's builder image and then runs check-cpu-baseline on the result.
RELEASE_DIR ?= dist
release-build: build-frontend ## Build the release server binary into RELEASE_DIR
	@mkdir -p $(RELEASE_DIR)
	CGO_ENABLED=1 go build -trimpath -tags "$(SERVER_TAGS)" -ldflags "$(LDFLAGS) -s -w" \
		-o $(RELEASE_DIR)/sysmon-server-$(VERSION)-linux-$(shell go env GOARCH) ./cmd/sysmon
	cd $(RELEASE_DIR) && sha256sum sysmon-server-$(VERSION)-linux-$(shell go env GOARCH) \
		> sysmon-server-$(VERSION)-linux-$(shell go env GOARCH).sha256
	@echo "Built $(RELEASE_DIR)/sysmon-server-$(VERSION)-linux-$(shell go env GOARCH)"

# release-build-desktop additionally links the Wails GUI, which requires the
# GTK and WebKit development packages from "make deps".
release-build-desktop: build-frontend ## Build the release desktop binary into RELEASE_DIR
	@mkdir -p $(RELEASE_DIR)
	CGO_ENABLED=1 go build -trimpath -tags "$(DESKTOP_TAGS)" -ldflags "$(LDFLAGS) -s -w" \
		-o $(RELEASE_DIR)/sysmon-$(VERSION)-linux-$(shell go env GOARCH) ./cmd/sysmon
	cd $(RELEASE_DIR) && sha256sum sysmon-$(VERSION)-linux-$(shell go env GOARCH) \
		> sysmon-$(VERSION)-linux-$(shell go env GOARCH).sha256
	@echo "Built $(RELEASE_DIR)/sysmon-$(VERSION)-linux-$(shell go env GOARCH)"

# check-cpu-baseline fails when a binary's ELF notes demand a CPU above its
# architecture's baseline. It checks every binary in RELEASE_DIR and fails on
# an empty one. Name other binaries with BINARIES:
#
#   make check-cpu-baseline BINARIES=bin/sysmon-server
BINARIES ?= $(filter-out %.sha256,$(wildcard $(RELEASE_DIR)/sysmon-*))
check-cpu-baseline: ## Check that the release binaries run on the baseline CPU
	@./scripts/check-cpu-baseline.sh $(BINARIES)

# sbom writes a CycloneDX SBOM for each binary in SBOM_BINARIES and one for the
# Go module, into SBOM_DIR. scripts/sbom.py merges what the tools report and
# fails when a component has no version or licence, or when a file disagrees
# with its binary. A licence no tool can read goes in build/sbom-licences.
#
#   make tool-cyclonedx-gomod
#   make sbom SBOM_BINARIES="bin/sysmon bin/sysmon-server"
#
# SBOM_DIR is not RELEASE_DIR: release code takes every sysmon-* file there for
# a binary. SBOM_COMMIT is the commit the module's file names, so it has to be
# the one checked out. npm lists every package, not --omit dev, which also
# drops a shipped package that a dev tool depends on; sbom.py leaves out what
# the lockfile marks dev.
SBOM_DIR ?= sbom
SBOM_BINARIES ?= $(BINARIES)
SBOM_COMMIT ?= $(shell git rev-parse HEAD)
sbom: $(FRONTEND_STAMP) ## Write a CycloneDX SBOM for each binary and the Go module
	@$(TOOL) check "$(CYCLONEDX_GOMOD)" $(CYCLONEDX_GOMOD_PKG) $(CYCLONEDX_GOMOD_VERSION) || { echo "Run: make tool-cyclonedx-gomod" >&2; exit 1; }
	@test -n "$(strip $(SBOM_BINARIES))" || { echo "sbom: no binaries; name them with SBOM_BINARIES" >&2; exit 1; }
	@test "$(SBOM_COMMIT)" = "$$(git rev-parse HEAD)" || { echo "sbom: SBOM_COMMIT is not the checked-out commit" >&2; exit 1; }
	@set -e; parts=$$(mktemp -d); trap 'rm -rf "$${parts:?}"' EXIT; \
	"$(CYCLONEDX_GOMOD)" mod -json -std -licenses -assert-licenses -noserial -notimestamp -output "$$parts/mod.json" .; \
	(cd $(FRONTEND_DIR) && npm sbom --sbom-format cyclonedx --package-lock-only) > "$${parts:?}/npm.json"; \
	for b in $(SBOM_BINARIES); do \
		part="$${parts:?}/$$(basename "$$b")"; \
		"$(CYCLONEDX_GOMOD)" bin -json -std -noserial -notimestamp -output "$$part.json" "$$b"; \
		go version -m "$$b" > "$${part:?}.txt"; \
	done; \
	python3 -I -B scripts/sbom.py merge --parts "$$parts" --frontend $(FRONTEND_DIR) \
		--overrides build/sbom-licences --version "v$(VERSION)" --commit "$(SBOM_COMMIT)" \
		--out "$(SBOM_DIR)" $(SBOM_BINARIES)

# test-sbom runs the tests of scripts/sbom.py on fixtures. No network.
test-sbom: ## Run the tests of scripts/sbom.py
	python3 -I -B scripts/sbom-test.py

# RELEASE is read LITERALLY by the two targets below. A command-line variable
# is auto-exported, and `$(RELEASE)` would expand it while make builds the
# recipe environment, so `RELEASE='$(shell ...)'` would run before any check.
# `$(value ...)` takes the text unexpanded. `override` stops the internal name
# being set directly to skip that. `unexport` keeps both names out of every
# other recipe. This is the pattern from the handbook's release-alpha.mk.
unexport RELEASE ASM_RELEASE CHK_RELEASE RELEASE_TAG_RE

# RELEASE_TAG_RE is the shape a release tag must have: vX.Y.Z with no leading
# zeroes, optionally -alpha or -rc.N (N from 1). Those are the only three kinds
# of release; there is no -beta (release-versioning.md §1a). It is matched with
# grep -z, so the whole value must match: a value with a newline in it is
# refused, where plain grep would accept it on its first line alone.
override RELEASE_TAG_RE := ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-alpha|-rc\.[1-9][0-9]*)?$$

# changelog-assemble folds the changelog.d fragments into a new CHANGELOG.md
# section and deletes them (release-versioning.md §5).
#
# This is a COMMITTED step, done before tagging. release.yml never does it: the
# workflow's copy of the repository is thrown away, so a fragment folded in
# there would never reach it. Run it, read the diff, commit CHANGELOG.md and the
# fragment deletions together, then tag. It doesn't commit for you, because the
# changelog is the one release artefact a person should read before it's
# published.
#
#   make changelog-assemble RELEASE=v0.3.0-alpha
changelog-assemble: override export ASM_RELEASE := $(value RELEASE)
changelog-assemble: ## Fold changelog.d into CHANGELOG.md for RELEASE
	@test -n "$$ASM_RELEASE" || { echo 'ERROR: state the version explicitly: make changelog-assemble RELEASE=vX.Y.Z-alpha'; exit 1; }
	@printf '%s' "$$ASM_RELEASE" | grep -Ezq '$(RELEASE_TAG_RE)' || { echo "ERROR: not a release tag (vX.Y.Z, optionally -alpha or -rc.N): $$ASM_RELEASE"; exit 1; }
	@set -eu; \
	ver="$${ASM_RELEASE#v}"; \
	frags=$$(ls changelog.d/*.md 2>/dev/null || true); \
	test -n "$$frags" || { echo 'ERROR: changelog.d holds no fragments; nothing to assemble'; exit 1; }; \
	! awk -v h="## [$$ver]" 'index($$0, h) == 1 { f = 1 } END { exit f ? 0 : 1 }' CHANGELOG.md || { echo "ERROR: CHANGELOG.md already has a [$$ver] section. Fold the new fragments into it by hand, or release them as the next version"; exit 1; }; \
	{ \
	  printf '## [%s] - %s\n\n' "$$ver" "$$(date -u +%Y-%m-%d)"; \
	  for f in $$frags; do cat "$$f"; printf '\n'; done; \
	} > .changelog-section; \
	awk 'NR==FNR { sec = sec $$0 "\n"; next } \
	     !done && /^## \[/ { printf "%s", sec; done = 1 } \
	     { print } \
	     END { if (!done) printf "%s", sec }' .changelog-section CHANGELOG.md > .changelog-new; \
	mv .changelog-new CHANGELOG.md; \
	rm -f .changelog-section $$frags; \
	echo "Assembled $$(echo "$$frags" | wc -w) fragment(s) into CHANGELOG.md as [$$ver]."; \
	echo "Review the diff, then commit CHANGELOG.md and the fragment deletions together."

# check-changelog refuses a release that would publish notes out of step with
# the tag. release.yml runs it before building anything. It fails if:
#
#   - the tag is not a release tag, or VERSION is not exactly the tag without
#     its "v" (compared byte for byte, so a stray space or line doesn't pass);
#   - changelog.d still holds unassembled fragments;
#   - CHANGELOG.md has no "## [X.Y.Z...]" heading for the version. The heading
#     is matched literally at the start of a line, and only outside a fenced
#     code block (CommonMark fences), so a quoted example doesn't count.
#
#   make check-changelog RELEASE=v0.2.0-alpha
check-changelog: override export CHK_RELEASE := $(value RELEASE)
check-changelog: ## Check that VERSION and CHANGELOG.md match RELEASE
	@test -n "$$CHK_RELEASE" || { echo 'ERROR: state the tag: make check-changelog RELEASE=vX.Y.Z-alpha'; exit 1; }
	@printf '%s' "$$CHK_RELEASE" | grep -Ezq '$(RELEASE_TAG_RE)' || { echo "ERROR: not a release tag (vX.Y.Z, optionally -alpha or -rc.N): $$CHK_RELEASE"; exit 1; }
	@printf '%s\n' "$${CHK_RELEASE#v}" | cmp -s - VERSION || { echo "ERROR: VERSION is not exactly $${CHK_RELEASE#v}; bump it in the release commit. It holds:"; od -c VERSION; exit 1; }
	@frags=$$(ls changelog.d/*.md 2>/dev/null || true); \
	test -z "$$frags" || { echo "ERROR: changelog.d still holds unassembled fragments:"; echo "$$frags" | sed 's/^/  /'; echo "Run: make changelog-assemble RELEASE=$$CHK_RELEASE, review, commit, then tag."; exit 1; }
	@ver="## [$${CHK_RELEASE#v}]"; awk -v ver="$$ver" ' \
	  function fence(s,   i, n) { \
	    i = 1; while (i <= 3 && substr(s, i, 1) == " ") i++; \
	    fch = substr(s, i, 1); if (fch != "~" && fch != "\140") return 0; \
	    n = 0; while (substr(s, i + n, 1) == fch) n++; \
	    info = substr(s, i + n); return n >= 3 ? n : 0 } \
	  { n = fence($$0) } \
	  open { if (n >= open && fch == opench && info ~ /^[ \t]*$$/) open = 0; next } \
	  n && !(fch == "\140" && index(info, "\140")) { open = n; opench = fch; next } \
	  index($$0, ver) == 1 { f = 1 } \
	  END { exit f ? 0 : 1 }' CHANGELOG.md || { echo "ERROR: CHANGELOG.md has no \"$$ver\" section heading outside a code block"; exit 1; }
	@echo "CHANGELOG.md is ready for $$CHK_RELEASE."
