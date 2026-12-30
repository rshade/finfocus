BINARY=finfocus
VERSION?=$(shell git describe --tags --match 'v[0-9]*' --always --dirty)
COMMIT=$(shell git rev-parse HEAD)
BUILD_DATE=$(shell date -u +"%Y-%m-%dT%H:%M:%SZ")

# mise.toml is the pin. `mise which` returns that binary. A copy under
# $(HOME)/go/bin can lag the pin and reject the current config.
GOLANGCI_LINT?=$(shell mise which golangci-lint)
# Read from mise.toml, the single source of tool versions, so Renovate bumps
# to mise.toml cannot leave this check expecting an older release.
GOLANGCI_LINT_VERSION?=$(shell sed -n 's/^golangci-lint = "\(.*\)"/\1/p' mise.toml)
MARKDOWNLINT?=markdownlint
MARKDOWNLINT_CLI2?=markdownlint-cli2
MARKDOWNLINT_FILES?=AGENTS.md
ACTIONLINT?=$(HOME)/go/bin/actionlint
TYPOS?=$(shell mise which typos 2>/dev/null)
VALE?=$(shell mise which vale 2>/dev/null)
VALE_FILES?=docs/src/content/docs/

LDFLAGS=-ldflags "-X 'github.com/rshade/finfocus/pkg/version.version=$(VERSION)' \
                  -X 'github.com/rshade/finfocus/pkg/version.gitCommit=$(COMMIT)' \
                  -X 'github.com/rshade/finfocus/pkg/version.buildDate=$(BUILD_DATE)'"

.PHONY: all
all: build build-plugin

.PHONY: build
build:
	@echo "Building $(BINARY)..."
	@mkdir -p bin
	go build $(LDFLAGS) -o bin/$(BINARY) ./cmd/finfocus

.PHONY: build-recorder
build-recorder:
	@echo "Building recorder plugin..."
	@mkdir -p bin
	go build $(LDFLAGS) -o bin/finfocus-plugin-recorder ./plugins/recorder/cmd

.PHONY: build-plugin
build-plugin:
	@echo "Building Pulumi tool plugin..."
	@mkdir -p bin
	go build $(LDFLAGS) -o bin/pulumi-tool-finfocus ./cmd/finfocus

RECORDER_VERSION=0.1.0
RECORDER_INSTALL_DIR=$(HOME)/.finfocus/plugins/recorder/$(RECORDER_VERSION)

.PHONY: install-recorder
install-recorder: build-recorder
	@echo "Installing recorder plugin to $(RECORDER_INSTALL_DIR)..."
	@mkdir -p $(RECORDER_INSTALL_DIR)
	cp bin/finfocus-plugin-recorder $(RECORDER_INSTALL_DIR)/
	cp plugins/recorder/plugin.manifest.json $(RECORDER_INSTALL_DIR)/
	chmod 644 $(RECORDER_INSTALL_DIR)/plugin.manifest.json
	@echo "Recorder plugin installed successfully."
	@echo "Verify with: finfocus plugin list"

KUBERNETES_PLUGIN_DIR=plugins/kubernetes
# segmentio/asm is MIT-0, but go-licenses cannot find its license in the assembly subpackages.
# The nested plugin modules are this repo and carry no LICENSE file of their own.
LICENSE_IGNORE=github.com/segmentio/asm github.com/rshade/finfocus
ALLOWED_LICENSES=MIT,Apache-2.0,BSD-2-Clause,BSD-3-Clause,ISC,MPL-2.0
KUBERNETES_VERSION=$(shell jq -r '."plugins/kubernetes" // "0.0.0"' .release-please-manifest.json)
KUBERNETES_INSTALL_DIR=$(HOME)/.finfocus/plugins/kubernetes/v$(KUBERNETES_VERSION)

.PHONY: build-kubernetes
build-kubernetes:
	@mkdir -p bin
	go -C $(KUBERNETES_PLUGIN_DIR) build -ldflags "-X main.version=v$(KUBERNETES_VERSION)" \
		-o $(CURDIR)/bin/finfocus-plugin-kubernetes ./cmd

.PHONY: install-kubernetes
install-kubernetes: build-kubernetes
	@command -v jq >/dev/null 2>&1 || { \
		echo "install-kubernetes requires jq to stamp the installed plugin manifest version; install jq and retry" >&2; \
		exit 1; \
	}
	@if [ -z "$(KUBERNETES_VERSION)" ]; then \
		echo "install-kubernetes: KUBERNETES_VERSION resolved empty (check jq and .release-please-manifest.json)" >&2; \
		exit 1; \
	fi
	@mkdir -p $(KUBERNETES_INSTALL_DIR)
	cp bin/finfocus-plugin-kubernetes $(KUBERNETES_INSTALL_DIR)/
	jq --arg v "v$(KUBERNETES_VERSION)" '.version = $$v' \
		$(KUBERNETES_PLUGIN_DIR)/plugin.manifest.json > $(KUBERNETES_INSTALL_DIR)/plugin.manifest.json
	chmod 644 $(KUBERNETES_INSTALL_DIR)/plugin.manifest.json
	@echo "Verify with: finfocus plugin list"

.PHONY: test-kubernetes
test-kubernetes:
	go -C $(KUBERNETES_PLUGIN_DIR) test -race ./...

.PHONY: lint-kubernetes
lint-kubernetes:
	cd $(KUBERNETES_PLUGIN_DIR) && $(GOLANGCI_LINT) run --allow-parallel-runners ./...

SCORER_PLUGIN_DIR=plugins/scorer
SCORER_VERSION=$(shell jq -r '."plugins/scorer" // "0.1.0"' .release-please-manifest.json)
SCORER_INSTALL_DIR=$(HOME)/.finfocus/plugins/scorer/v$(SCORER_VERSION)

.PHONY: build-scorer
build-scorer:
	@mkdir -p bin
	go -C $(SCORER_PLUGIN_DIR) build -ldflags "-X main.version=v$(SCORER_VERSION)" \
		-o $(CURDIR)/bin/finfocus-plugin-scorer ./cmd

.PHONY: install-scorer
install-scorer: build-scorer
	@command -v jq >/dev/null 2>&1 || { \
		echo "install-scorer requires jq to stamp the installed plugin manifest version; install jq and retry" >&2; \
		exit 1; \
	}
	@if [ -z "$(SCORER_VERSION)" ]; then \
		echo "install-scorer: SCORER_VERSION resolved empty (check jq and .release-please-manifest.json)" >&2; \
		exit 1; \
	fi
	@mkdir -p $(SCORER_INSTALL_DIR)
	cp bin/finfocus-plugin-scorer $(SCORER_INSTALL_DIR)/
	jq --arg v "v$(SCORER_VERSION)" '.version = $$v' \
		$(SCORER_PLUGIN_DIR)/plugin.manifest.json > $(SCORER_INSTALL_DIR)/plugin.manifest.json
	chmod 644 $(SCORER_INSTALL_DIR)/plugin.manifest.json
	@echo "Set SCORER_API_KEY to enable scoring; see plugins/scorer/README.md for backend selection and data handling."
	@echo "Verify with: finfocus plugin list"

.PHONY: test-scorer
test-scorer:
	go -C $(SCORER_PLUGIN_DIR) test -race ./...

.PHONY: lint-scorer
lint-scorer:
	cd $(SCORER_PLUGIN_DIR) && $(GOLANGCI_LINT) run --allow-parallel-runners ./...

PROMETHEUS_PLUGIN_DIR=plugins/prometheus
PROMETHEUS_VERSION=$(shell jq -r '."plugins/prometheus" // "0.0.0"' .release-please-manifest.json)
PROMETHEUS_INSTALL_DIR=$(HOME)/.finfocus/plugins/prometheus/v$(PROMETHEUS_VERSION)

.PHONY: build-prometheus
build-prometheus:
	@mkdir -p bin
	go -C $(PROMETHEUS_PLUGIN_DIR) build -ldflags "-X main.version=v$(PROMETHEUS_VERSION)" \
		-o $(CURDIR)/bin/finfocus-plugin-prometheus ./cmd

.PHONY: install-prometheus
install-prometheus: build-prometheus
	@command -v jq >/dev/null 2>&1 || { \
		echo "install-prometheus requires jq to stamp the installed plugin manifest version; install jq and retry" >&2; \
		exit 1; \
	}
	@if [ -z "$(PROMETHEUS_VERSION)" ]; then \
		echo "install-prometheus: PROMETHEUS_VERSION resolved empty (check jq and .release-please-manifest.json)" >&2; \
		exit 1; \
	fi
	@mkdir -p $(PROMETHEUS_INSTALL_DIR)
	cp bin/finfocus-plugin-prometheus $(PROMETHEUS_INSTALL_DIR)/
	jq --arg v "v$(PROMETHEUS_VERSION)" '.version = $$v' \
		$(PROMETHEUS_PLUGIN_DIR)/plugin.manifest.json > $(PROMETHEUS_INSTALL_DIR)/plugin.manifest.json
	chmod 644 $(PROMETHEUS_INSTALL_DIR)/plugin.manifest.json
	@echo "Verify with: finfocus plugin list"

.PHONY: test-prometheus
test-prometheus:
	go -C $(PROMETHEUS_PLUGIN_DIR) test -race ./...

.PHONY: lint-prometheus
lint-prometheus:
	cd $(PROMETHEUS_PLUGIN_DIR) && $(GOLANGCI_LINT) run --allow-parallel-runners ./...

CARBON_PLUGIN_DIR=plugins/carbon
CARBON_VERSION=$(shell jq -r '."plugins/carbon" // "0.1.0"' .release-please-manifest.json)
CARBON_INSTALL_DIR=$(HOME)/.finfocus/plugins/carbon/v$(CARBON_VERSION)

.PHONY: build-carbon
build-carbon:
	@mkdir -p bin
	go -C $(CARBON_PLUGIN_DIR) build -ldflags "-X main.version=v$(CARBON_VERSION)" \
		-o $(CURDIR)/bin/finfocus-plugin-carbon ./cmd

.PHONY: install-carbon
install-carbon: build-carbon
	@command -v jq >/dev/null 2>&1 || { \
		echo "install-carbon requires jq to stamp the installed plugin manifest version; install jq and retry" >&2; \
		exit 1; \
	}
	@if [ -z "$(CARBON_VERSION)" ]; then \
		echo "install-carbon: CARBON_VERSION resolved empty (check jq and .release-please-manifest.json)" >&2; \
		exit 1; \
	fi
	@mkdir -p $(CARBON_INSTALL_DIR)
	cp bin/finfocus-plugin-carbon $(CARBON_INSTALL_DIR)/
	jq --arg v "v$(CARBON_VERSION)" '.version = $$v' \
		$(CARBON_PLUGIN_DIR)/plugin.manifest.json > $(CARBON_INSTALL_DIR)/plugin.manifest.json
	chmod 644 $(CARBON_INSTALL_DIR)/plugin.manifest.json
	@echo "Verify with: finfocus plugin list"

.PHONY: test-carbon
test-carbon:
	go -C $(CARBON_PLUGIN_DIR) test -race ./...

.PHONY: lint-carbon
lint-carbon:
	cd $(CARBON_PLUGIN_DIR) && $(GOLANGCI_LINT) run --allow-parallel-runners ./...

TAG_POLICY_PLUGIN_DIR=plugins/tag-policy
TAG_POLICY_VERSION=$(shell jq -r '."plugins/tag-policy" // "0.1.0"' .release-please-manifest.json)
TAG_POLICY_INSTALL_DIR=$(HOME)/.finfocus/plugins/tag-policy/v$(TAG_POLICY_VERSION)

.PHONY: build-tag-policy
build-tag-policy:
	@mkdir -p bin
	go -C $(TAG_POLICY_PLUGIN_DIR) build -ldflags "-X main.version=v$(TAG_POLICY_VERSION)" \
		-o $(CURDIR)/bin/finfocus-plugin-tag-policy ./cmd

.PHONY: install-tag-policy
install-tag-policy: build-tag-policy
	@command -v jq >/dev/null 2>&1 || { \
		echo "install-tag-policy requires jq to stamp the installed plugin manifest version; install jq and retry" >&2; \
		exit 1; \
	}
	@if [ -z "$(TAG_POLICY_VERSION)" ]; then \
		echo "install-tag-policy: TAG_POLICY_VERSION resolved empty (check jq and .release-please-manifest.json)" >&2; \
		exit 1; \
	fi
	@mkdir -p $(TAG_POLICY_INSTALL_DIR)
	cp bin/finfocus-plugin-tag-policy $(TAG_POLICY_INSTALL_DIR)/
	jq --arg v "v$(TAG_POLICY_VERSION)" '.version = $$v' \
		$(TAG_POLICY_PLUGIN_DIR)/plugin.manifest.json > $(TAG_POLICY_INSTALL_DIR)/plugin.manifest.json
	chmod 644 $(TAG_POLICY_INSTALL_DIR)/plugin.manifest.json
	@echo "Point plugins.tag-policy.policy_file at a HuJSON rule file. Verify with: finfocus plugin list"

.PHONY: test-tag-policy
test-tag-policy:
	go -C $(TAG_POLICY_PLUGIN_DIR) test -race ./...

.PHONY: lint-tag-policy
lint-tag-policy:
	cd $(TAG_POLICY_PLUGIN_DIR) && $(GOLANGCI_LINT) run --allow-parallel-runners ./...

.PHONY: license-check
license-check:
	@for dir in . $(KUBERNETES_PLUGIN_DIR) $(SCORER_PLUGIN_DIR) $(PROMETHEUS_PLUGIN_DIR) $(CARBON_PLUGIN_DIR) $(TAG_POLICY_PLUGIN_DIR); do \
		out=$$(cd $$dir && go-licenses check ./... $(addprefix --ignore ,$(LICENSE_IGNORE)) --allowed_licenses=$(ALLOWED_LICENSES) 2>&1) || { \
			echo "$$out" | grep -v '^W[0-9]* ' >&2; \
			echo "$$dir has a dependency outside the license allowlist" >&2; exit 1; }; \
	done
	@echo "licenses OK"

.PHONY: check-plugin-boundaries
check-plugin-boundaries:
	@for dir in $(KUBERNETES_PLUGIN_DIR) $(SCORER_PLUGIN_DIR) $(PROMETHEUS_PLUGIN_DIR) $(CARBON_PLUGIN_DIR) $(TAG_POLICY_PLUGIN_DIR); do \
		if go -C $$dir list -deps ./... | grep -E '^github.com/rshade/finfocus/(internal|pkg)(/|$$)'; then \
			echo "$$dir must not import finfocus core packages" >&2; exit 1; fi; \
	done
	@echo "plugin boundaries OK"

.PHONY: build-all
build-all: build build-recorder build-plugin build-kubernetes build-scorer build-prometheus build-carbon build-tag-policy

# Default test target - runs unit tests only (fast, for CI and local dev)
# Unit tests are colocated with source; see test/README.md for details
.PHONY: test
test: test-unit test-frontend test-zerolog-viewer test-vscode-extension test-kubernetes test-scorer test-prometheus test-carbon test-tag-policy

# Browser renderer regression tests use the Node version pinned in mise.toml.
.PHONY: test-frontend
test-frontend:
	node --experimental-vm-modules --disable-warning=ExperimentalWarning --test internal/webui/frontendtest/*.test.mjs

# The standalone zerolog viewer package has its own node:test suite.
.PHONY: test-zerolog-viewer
test-zerolog-viewer:
	node --test packages/zerolog-viewer/test/*.test.mjs

# The VS Code extension's pure-logic tests need no install.
.PHONY: test-vscode-extension
test-vscode-extension:
	node --test "packages/vscode-finfocus/test/unit/*.test.js"

# Browser acceptance is credential-free and requires the real binary and Chromium.
# Resolve the installer in the nested module, keeping its driver version matched.
PLAYWRIGHT_INSTALL_ARGS?=chromium
.PHONY: test-e2e-web
test-e2e-web: build
	go -C test/e2e run github.com/mxschmitt/playwright-go/cmd/playwright install $(PLAYWRIGHT_INSTALL_ARGS)
	FINFOCUS_BINARY=$(CURDIR)/bin/finfocus FINFOCUS_WEB_E2E_REQUIRED=1 go -C test/e2e test -tags e2e_web -run '^TestWebUI' -v -count=1 -timeout 10m ./...

.PHONY: test-unit
test-unit:
	@echo "Running unit tests..."
	go test -v ./internal/... ./pkg/...

.PHONY: test-race
test-race:
	@echo "Running unit tests with race detector..."
	go test -v -race ./internal/... ./pkg/...

# Integration tests - slower, requires more setup
.PHONY: test-integration
test-integration:
	@echo "Running integration tests..."
	go test -v -timeout 10m ./test/integration/...

.PHONY: test-integration-plugin
test-integration-plugin:
	go test -v ./test/integration/plugin/...

# E2E tests - requires AWS credentials and real infrastructure
.PHONY: test-e2e
test-e2e:
	@echo "Running E2E tests..."
	./test/e2e/run-e2e-tests.sh $(TEST_ARGS)

# Kind-based cost cluster E2E - requires Docker, kind, and kubectl; no cloud credentials
# Pinned so a just-published release whose assets are still uploading cannot break the run.
# renovate: datasource=github-releases depName=rshade/finfocus-plugin-aws-public
E2E_AWS_PUBLIC_VERSION?=v0.3.6
export E2E_AWS_PUBLIC_VERSION

.PHONY: test-e2e-kind
test-e2e-kind: build build-kubernetes build-prometheus
	./test/e2e/kind/setup.sh
	set -eu; \
	command -v jq >/dev/null 2>&1 || { echo "test-e2e-kind requires jq" >&2; exit 1; }; \
	home="$$(mktemp -d)"; \
	trap 'rm -rf "$$home"' EXIT; \
	kver_raw="$$(jq -r '."plugins/kubernetes" // empty' .release-please-manifest.json)"; \
	if [ -z "$$kver_raw" ]; then echo "kubernetes version missing from .release-please-manifest.json" >&2; exit 1; fi; \
	kver="v$$kver_raw"; \
	kdir="$$home/plugins/kubernetes/$$kver"; \
	mkdir -p "$$kdir"; \
	cp bin/finfocus-plugin-kubernetes "$$kdir/"; \
	jq --arg v "$$kver" '.version = $$v' plugins/kubernetes/plugin.manifest.json > "$$kdir/plugin.manifest.json"; \
	chmod 644 "$$kdir/plugin.manifest.json"; \
	ver='$(E2E_AWS_PUBLIC_VERSION)'; \
	case "$$ver" in v*) ;; *) ver="v$$ver" ;; esac; \
	echo "e2e-kind: FINFOCUS_HOME=$$home"; \
	echo "e2e-kind: aws-public $$ver"; \
	FINFOCUS_HOME="$$home" ./bin/finfocus plugin install "aws-public@$$ver" --metadata region=us-east-1 --force; \
	FINFOCUS_HOME="$$home" ./bin/finfocus plugin list; \
	cd test/e2e && FINFOCUS_HOME="$$home" FINFOCUS_BINARY="$(CURDIR)/bin/finfocus" go test -tags e2e_kind -run 'TestCostCluster_Kind($$|_)' -v -timeout 10m ./...
	kubectl --context "kind-$${KIND_CLUSTER:-finfocus-e2e}" apply -f test/e2e/kind/prometheus.yaml
	kubectl --context "kind-$${KIND_CLUSTER:-finfocus-e2e}" -n monitoring rollout status deployment/prometheus --timeout=180s
	cd test/e2e && FINFOCUS_BINARY=$(CURDIR)/bin/finfocus go test -tags e2e_kind -run '^TestCostCluster_KindHistorical$$' -v -timeout 15m ./...

# Regenerate the real Terraform state goldens (requires docker + mise; no cloud access)
.PHONY: gen-terraform-goldens
gen-terraform-goldens:
	./scripts/gen-terraform-goldens.sh

# Run all tests (unit + integration, excludes E2E which requires special setup)
.PHONY: test-all
test-all:
	@echo "Running all tests (unit + integration)..."
	go test -v -timeout 15m ./internal/... ./pkg/... ./test/integration/...

.PHONY: lint
lint: lint-kubernetes lint-scorer lint-prometheus lint-carbon lint-tag-policy lint-vscode-extension check-plugin-boundaries license-check
	@echo "Running golangci-lint (expected version $(GOLANGCI_LINT_VERSION))..."
	@$(GOLANGCI_LINT) --version | grep -q "$(GOLANGCI_LINT_VERSION)" || \
		(echo "golangci-lint $(GOLANGCI_LINT_VERSION) required. Install with"; \
		echo "  mise install"; exit 1)
	$(GOLANGCI_LINT) run --allow-parallel-runners
	@echo "Running markdownlint..."
	@command -v $(MARKDOWNLINT) >/dev/null 2>&1 || \
		(echo "markdownlint CLI not found. Install with"; \
		echo "  npm install -g markdownlint-cli@0.45.0"; exit 1)
	$(MARKDOWNLINT) $(MARKDOWNLINT_FILES)
	@$(MAKE) lint-actions

PNPM?=pnpm

.PHONY: lint-vscode-extension
lint-vscode-extension:
	@echo "Type-checking the VS Code extension..."
	$(PNPM) --dir packages/vscode-finfocus install --frozen-lockfile
	$(PNPM) --dir packages/vscode-finfocus run typecheck

.PHONY: lint-actions
lint-actions:
	@echo "Running actionlint..."
	@command -v $(ACTIONLINT) >/dev/null 2>&1 || \
		(echo "actionlint not found. Install with"; \
		echo "  go install github.com/rhysd/actionlint/cmd/actionlint@latest"; exit 1)
	find .github/workflows -name '*.yml' -not -name '*.lock.yml' -print0 | xargs -0 $(ACTIONLINT)

.PHONY: typos
typos:
	@echo "Running typos..."
	@test -n "$(TYPOS)" || (echo "typos not found. Install with: mise install"; exit 1)
	"$(TYPOS)" --config _typos.toml

.PHONY: validate
validate:
	@echo "Running validation..."
	@echo "Checking go modules..."
	go mod tidy -diff
	@echo "Running go vet..."
	go vet ./...
	@echo "Validation complete."

.PHONY: tools
tools: ## Install the toolchain pinned in mise.toml
	mise install

.PHONY: ensure
ensure: ensure-golangci-lint ensure-markdownlint ensure-markdownlint-cli2 ensure-actionlint
	@echo "All dev tools are ready."

.PHONY: ensure-golangci-lint
ensure-golangci-lint:
	@echo "==> golangci-lint $(GOLANGCI_LINT_VERSION)"
	@$(GOLANGCI_LINT) --version 2>/dev/null | grep -q "$(GOLANGCI_LINT_VERSION)" || \
		(echo "    Installing golangci-lint v$(GOLANGCI_LINT_VERSION)..." && \
		mise install golangci-lint)
	@echo "    OK"

.PHONY: ensure-markdownlint
ensure-markdownlint:
	@echo "==> markdownlint-cli"
	@command -v $(MARKDOWNLINT) >/dev/null 2>&1 || \
		(echo "    Installing markdownlint-cli@0.45.0..." && \
		npm install -g markdownlint-cli@0.45.0)
	@echo "    OK"

.PHONY: ensure-markdownlint-cli2
ensure-markdownlint-cli2:
	@echo "==> markdownlint-cli2"
	@command -v $(MARKDOWNLINT_CLI2) >/dev/null 2>&1 || \
		(echo "    Installing markdownlint-cli2..." && \
		npm install -g markdownlint-cli2)
	@echo "    OK"

.PHONY: ensure-actionlint
ensure-actionlint:
	@echo "==> actionlint"
	@command -v $(ACTIONLINT) >/dev/null 2>&1 || \
		(echo "    Installing actionlint..." && \
		go install github.com/rhysd/actionlint/cmd/actionlint@latest)
	@echo "    OK"

.PHONY: clean
clean:
	@echo "Cleaning..."
	rm -rf bin/

.PHONY: run
run: build
	@echo "Running $(BINARY)..."
	bin/$(BINARY) --help

.PHONY: dev
dev: build
	@echo "Running development build..."
	bin/$(BINARY)

.PHONY: inspect
inspect: build ## Launch the MCP Inspector for interactive testing
	@echo "Starting MCP Inspector for $(BINARY)..."
	@echo "Open the URL shown below in your browser to interact with the MCP server"
	npx @modelcontextprotocol/inspector $$(realpath bin/$(BINARY)) --mcp

.PHONY: docs-cli
docs-cli: ## Regenerate the CLI reference (docs/src/content/docs/reference/cli) from the command tree
	go run ./tools/gendocs

.PHONY: docs-examples
docs-examples: ## Rerun the documented commands (testdata/docs) and copy them and their output into the docs pages
	UPDATE_DOCS_EXAMPLES=1 go test -count=1 -run '^TestScripts$$' ./internal/docexamples
	go run ./tools/gendocexamples

.PHONY: docs-lint
docs-lint:
	@echo "Linting documentation..."
	@command -v markdownlint-cli2 >/dev/null 2>&1 || \
		(echo "markdownlint-cli2 not found. Install with:"; \
		echo "  npm install -g markdownlint-cli2"; exit 1)
	markdownlint-cli2 --config docs/.markdownlint-cli2.jsonc 'docs/**/*.md' '#docs/dist/**' '#docs/.astro/**' '#docs/node_modules/**'
	@echo "Documentation linting complete."

.PHONY: docs-vale-setup
docs-vale-setup:
	@test -n "$(VALE)" || (echo "vale not found. Install with: mise install vale"; exit 1)
	"$(VALE)" --config docs/.vale.ini sync
	@bash scripts/check-vale-ai-tells.sh

# Lints all of VALE_FILES, including the existing backlog, so it exits nonzero
# on the full tree. CI reports only the lines a pull request adds.
.PHONY: docs-vale
docs-vale: docs-vale-setup
	"$(VALE)" --config docs/.vale.ini $(VALE_FILES)

.PHONY: docs-vale-staged
docs-vale-staged:
	@python3 scripts/vale_staged.py "$(VALE)"

# Lines this branch adds since its merge base with BASE, at every alert level,
# in docs/src/content/docs only (the files CI's reviewdog checks). Fails on any
# finding: run it before opening a pull request, because CI posts warnings and
# suggestions on added lines as review comments.
BASE := origin/main
.PHONY: docs-vale-branch
docs-vale-branch:
	@python3 scripts/vale_staged.py "$(VALE)" "$(BASE)"

.PHONY: docs-sync
docs-sync:
	@echo "Syncing root documentation..."
	@test -f CONTRIBUTING.md || (echo "Error: CONTRIBUTING.md not found"; exit 1)
	@test -f README.md || (echo "Error: README.md not found"; exit 1)
	@mkdir -p docs/src/content/docs/support
	@echo "---" > docs/src/content/docs/support/contributing.md
	@echo "title: Contributing" >> docs/src/content/docs/support/contributing.md
	@echo "description: Development setup, guidelines, and workflow for contributing to FinFocus." >> docs/src/content/docs/support/contributing.md
	@echo "---" >> docs/src/content/docs/support/contributing.md
	@echo "" >> docs/src/content/docs/support/contributing.md
	@cat CONTRIBUTING.md | sed -E \
		-e '/^# /d' \
		-e 's|\]\(docs/src/content/docs/|](../|g' \
		-e 's|\]\(docs/\)|](../../)|g' \
		-e 's|\]\((\.specify/[^)]*)\)|](https://github.com/rshade/finfocus/blob/main/\1)|g' \
		-e 's|\]\(([A-Za-z0-9_][^):]*)\)|](https://github.com/rshade/finfocus/blob/main/\1)|g' \
		>> docs/src/content/docs/support/contributing.md
	@echo "---" > docs/src/content/docs/README.md
	@echo "title: Project README" >> docs/src/content/docs/README.md
	@echo "description: Cloud cost analysis for Pulumi infrastructure with projected costs, budgets, and plugin architecture." >> docs/src/content/docs/README.md
	@echo "---" >> docs/src/content/docs/README.md
	@echo "" >> docs/src/content/docs/README.md
	@echo "<!-- markdownlint-disable MD013 -->" >> docs/src/content/docs/README.md
	@cat README.md | sed -E \
		-e '/^# /d' \
		-e 's|\]\(docs/src/content/docs/|](./|g' \
		-e 's|\]\(docs/\)|](../)|g' \
		-e 's|\]\(CONTRIBUTING\.md\)|](./support/contributing.md)|g' \
		-e 's|\]\(([A-Za-z0-9_][^):]*/)\)|](https://github.com/rshade/finfocus/tree/main/\1)|g' \
		-e 's|\]\(([A-Za-z0-9_][^):]*)\)|](https://github.com/rshade/finfocus/blob/main/\1)|g' \
		>> docs/src/content/docs/README.md
	@echo "Documentation synced."

.PHONY: docs-serve
docs-serve: docs-sync
	@echo "Serving documentation locally at http://localhost:4321/finfocus/"
	@cd docs && npm ci > /dev/null 2>&1
	@cd docs && npm run dev

.PHONY: docs-build
docs-build: docs-sync
	@echo "Building documentation site..."
	@cd docs && npm ci > /dev/null 2>&1
	@cd docs && npm run build
	@echo "Documentation built to docs/dist/"

.PHONY: docs-validate
docs-validate: docs-sync docs-lint
	@echo "Validating documentation structure..."
	@test -f docs/src/content/docs/README.md || (echo "Missing: docs/src/content/docs/README.md"; exit 1)
	@bash scripts/validate-llms-txt.sh
	@test -f docs/astro.config.mjs || (echo "Missing: docs/astro.config.mjs"; exit 1)
	@test -f docs/.markdownlint-cli2.jsonc || (echo "Missing: docs/.markdownlint-cli2.jsonc"; exit 1)
	@echo "All required documentation files present"
	@echo "Documentation validation passed"

.PHONY: help
help:
	@echo "Available targets:"
	@echo "  build            - Build the binary"
	@echo "  build-recorder   - Build the recorder plugin"
	@echo "  build-plugin     - Build Pulumi tool plugin (pulumi-tool-finfocus)"
	@echo "  install-recorder - Build and install recorder plugin to ~/.finfocus/plugins/"
	@echo "  build-kubernetes - Build the kubernetes plugin"
	@echo "  install-kubernetes - Build and install kubernetes plugin to ~/.finfocus/plugins/"
	@echo "  build-scorer        - Build the recommendation scorer plugin"
	@echo "  install-scorer      - Build and install recommendation scorer plugin to ~/.finfocus/plugins/"
	@echo "  build-carbon     - Build the carbon estimation plugin"
	@echo "  install-carbon   - Install the carbon estimation plugin"
	@echo "  test-carbon      - Test the carbon plugin with race detection"
	@echo "  lint-carbon      - Lint the carbon plugin module"
	@echo "  build-tag-policy - Build the required-tag policy plugin"
	@echo "  install-tag-policy - Install the required-tag policy plugin"
	@echo "  test-tag-policy  - Test the tag-policy plugin with race detection"
	@echo "  lint-tag-policy  - Lint the tag-policy plugin module"
	@echo "  build-prometheus - Build the prometheus usage plugin"
	@echo "  install-prometheus - Build and install prometheus plugin to ~/.finfocus/plugins/"
	@echo "  build-all        - Build binary and all plugins"
	@echo "  test             - Run unit tests (fast, default)"
	@echo "  test-unit        - Run unit tests only"
	@echo "  test-kubernetes  - Run kubernetes plugin module tests"
	@echo "  test-scorer         - Run scorer plugin module tests"
	@echo "  test-prometheus  - Run prometheus plugin module tests"
	@echo "  test-race        - Run unit tests with race detector"
	@echo "  test-integration - Run integration tests (slower)"
	@echo "  test-integration-plugin - Run plugin integration tests"
	@echo "  test-e2e         - Run E2E tests (requires AWS credentials)"
	@echo "  test-e2e-kind    - Run kind-based cost cluster E2E (requires Docker, kind, kubectl)"
	@echo "  test-e2e-web     - Run real Chromium web acceptance (no cloud credentials)"
	@echo "  test-frontend    - Run web renderer regression tests (Node pinned in mise.toml)"
	@echo "  test-all         - Run all tests except E2E"
	@echo "  gen-terraform-goldens - Regenerate real Terraform state goldens (docker + mise)"
	@echo "  lint             - Run Go + Markdown linters"
	@echo "  lint-kubernetes  - Run golangci-lint on the kubernetes plugin module"
	@echo "  lint-scorer         - Run golangci-lint on the scorer plugin module"
	@echo "  lint-prometheus  - Run golangci-lint on the prometheus plugin module"
	@echo "  check-plugin-boundaries - Verify plugins/kubernetes, plugins/scorer, and plugins/prometheus do not import finfocus core packages"
	@echo "  lint-actions     - Run actionlint on GitHub workflows"
	@echo "  typos            - Check code and docs for misspellings with typos"
	@echo "  validate         - Run validation (go mod tidy, go vet)"
	@echo "  tools            - Install toolchain pinned in mise.toml (mise install)"
	@echo "  ensure           - Install all required dev tools"
	@echo "  clean            - Clean build artifacts"
	@echo "  run              - Build and run with --help"
	@echo "  dev              - Build and run"
	@echo "  inspect          - Launch MCP Inspector for interactive testing"
	@echo ""
	@echo "Documentation targets:"
	@echo "  docs-cli         - Regenerate the CLI reference from the command tree"
	@echo "  docs-lint        - Lint documentation markdown"
	@echo "  docs-examples    - Rerun documented commands and update their output"
	@echo "  docs-vale        - Lint documentation prose with Vale (VALE_FILES=<paths>)"
	@echo "  docs-vale-setup  - Download and check Vale styles for this worktree"
	@echo "  docs-vale-staged - Lint added lines in staged documentation"
	@echo "  docs-sync        - Sync root docs (README.md, CONTRIBUTING.md) to docs site"
	@echo "  docs-build       - Build documentation site"
	@echo "  docs-serve       - Serve documentation locally (http://localhost:4000)"
	@echo "  docs-validate    - Validate documentation structure"
	@echo ""
	@echo "E2E test options (make test-e2e TEST_ARGS='...' E2E_AWS_PUBLIC_VERSION=vX.Y.Z):"
	@echo "  -run TestName    - Run specific test"
	@echo "  -short           - Run without verbose output"
	@echo "  -timeout N       - Set timeout to N minutes"
	@echo ""
	@echo "  help             - Show this help message"
