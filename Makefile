# Thin wrappers over the crossplane CLI (v2.5.0), the functions' languages (Go, Python, KCL), git-cliff and the docs site. `make help` lists the targets.
# The Crossplane Helm chart version, WITHOUT a leading "v": `project run` caches the chart as crossplane-<version>.tgz and loads it by the value given.
CROSSPLANE_CHART_VERSION ?= 2.5.0
DOCS_DIR ?= docs

# The project's name and package repository, read from crossplane-project.yaml.
PROJECT  := $(shell awk '/^  name:/ { print $$2; exit }' crossplane-project.yaml)
PACKAGE  := $(shell awk '/^  repository:/ { print $$2; exit }' crossplane-project.yaml)
# Cluster-wide manifests the package cannot carry (RBAC, ProviderConfigs): every deploy/*.yaml is applied by `make run`.
comma    := ,
empty    :=
space    := $(empty) $(empty)
DEPLOY   := $(wildcard deploy/*.yaml)
EXTRA_RESOURCES ?= $(if $(DEPLOY),--extra-resources=$(subst $(space),$(comma),$(DEPLOY)))
# Another local control plane than the default one: its kind cluster has this name.
CONTROL_PLANE ?=
# `project run` reuses the local registry container, which keeps serving the index it read first; stopping it makes the CLI start it fresh.
REGISTRY_CONTAINER ?= $(or $(CONTROL_PLANE),crossplane-$(PROJECT))-registry

# Functions by language, found by their manifest. tests/ (the end-to-end tests) is a Go module whatever the functions are written in.
GO_FUNCTIONS  := $(patsubst %/,%,$(dir $(wildcard functions/*/go.mod)))
PY_FUNCTIONS  := $(patsubst %/,%,$(dir $(wildcard functions/*/pyproject.toml)))
KCL_FUNCTIONS := $(patsubst %/,%,$(dir $(wildcard functions/*/kcl.mod)))
# What runs in the clusters, beside Crossplane: the fleet server, and the caller check in Traefik.
GO_COMPONENTS := $(patsubst %/,%,$(dir $(wildcard components/*/go.mod)))
GO_MODULES    := $(GO_FUNCTIONS) $(GO_COMPONENTS) $(patsubst %/,%,$(dir $(wildcard tests/go.mod)))
DEFINITIONS   := $(wildcard apis/*/definition.yaml)
# The Go checks, the same in CI and in the pre-commit hooks: go run fetches them once, then finds them in Go's cache, so a commit needs no network.
GO_TOOL       := GOPROXY="file://$$(go env GOMODCACHE)/cache/download,$$(go env GOPROXY)" go run
GOLANGCI_LINT ?= $(GO_TOOL) github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0
GOVULNCHECK   ?= $(GO_TOOL) golang.org/x/vuln/cmd/govulncheck@v1.10.0
# Python functions: one virtualenv for all of them, with each function's dependencies and the tools (pytest, coverage, ruff, pip-audit).
PYTHON ?= python3
VENV   := _output/venv
PY_TOOLS := pytest coverage ruff pip-audit
# A release: VERSION=vX.Y.Z[-pre] names the git tag, the Configuration package's tag and the changelog section alike.
VERSION ?=
# Where fn-fleet names the fleet server's image: `make release` writes the version there.
FLEET_SERVER := apis/xfleets/definition.yaml
SEMVER  := ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$$

.PHONY: help demo build run stop venv test lint vuln coverage package-refs crd-check e2e-basic-setup e2e-basic e2e-setup e2e-automation e2e e2e-clean changelog release-notes release reference reference-check traefik-values traefik-values-check docs-deps docs-build docs-serve

help: ## list the targets
	@grep -E '^[a-z0-9-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{ printf "  %-15s %s\n", $$1, $$2 }'

demo: ## start here: two local clusters, and a service shared between them, in about 5 minutes. `make e2e-clean stop` removes them
	hack/demo.sh

build: ## build the functions and the Configuration package into _output/, regenerating schemas/
	crossplane project build

run: ## build and run on a local kind control plane with Crossplane $(CROSSPLANE_CHART_VERSION), applying deploy/*.yaml
	-@docker stop $(REGISTRY_CONTAINER) >/dev/null 2>&1
	crossplane project run $(if $(CONTROL_PLANE),--control-plane-name=$(CONTROL_PLANE)) --crossplane-version=$(CROSSPLANE_CHART_VERSION) $(EXTRA_RESOURCES)

stop: ## tear the local control plane down
	crossplane project stop

venv: ## the Python functions' virtualenv in $(VENV): their dependencies (the bindings from schemas/python) and the tools
	@[ -n "$(PY_FUNCTIONS)" ] || { echo "no Python functions"; exit 0; }; \
	[ -d schemas/python ] || { echo "schemas/python is missing: make build first"; exit 1; }; \
	[ -x $(VENV)/bin/python ] || $(PYTHON) -m venv $(VENV); \
	$(VENV)/bin/pip install -q --upgrade pip $(PY_TOOLS); \
	for d in $(PY_FUNCTIONS); do \
		$(VENV)/bin/python -c 'import os, sys, tomllib; d = sys.argv[1]; \
			deps = tomllib.load(open(os.path.join(d, "pyproject.toml"), "rb"))["project"]["dependencies"]; \
			print("\n".join(os.path.normpath(os.path.join(d, x.split("file:", 1)[1])) if "@ file:" in x else x for x in deps))' $$d \
			> $(VENV)/$$(basename $$d).txt && $(VENV)/bin/pip install -q -r $(VENV)/$$(basename $$d).txt || exit 1; done

# -count=1: Go would reuse a cached result after a change to a file of another function, which some tests read.
test: ## unit tests of every function and component: go test, pytest (tests/ in each Python function), kcl test (*_test.k)
	@for d in $(GO_FUNCTIONS) $(GO_COMPONENTS); do (cd $$d && go test -count=1 ./...) || exit 1; done
	@if [ -n "$(PY_FUNCTIONS)" ]; then $(MAKE) -s venv && for d in $(PY_FUNCTIONS); do echo "$$d"; \
		(cd $$d && PYTHONPATH=. $(CURDIR)/$(VENV)/bin/python -m pytest -q -p no:cacheprovider tests) || exit 1; done; fi
	@for d in $(KCL_FUNCTIONS); do echo "$$d"; (cd $$d && kcl test ./...) || exit 1; done
	@[ -n "$(GO_FUNCTIONS)$(PY_FUNCTIONS)$(KCL_FUNCTIONS)" ] || echo "no functions yet"

lint: ## golangci-lint on every Go module (.golangci.yml), ruff on every Python function (ruff.toml), kcl lint on every KCL function
	@fail=0; for d in $(GO_MODULES); do echo "$$d"; (cd $$d && $(GOLANGCI_LINT) run ./...) || fail=1; done; exit $$fail
	@if [ -n "$(PY_FUNCTIONS)" ]; then $(MAKE) -s venv && for d in $(PY_FUNCTIONS); do echo "$$d"; \
		$(VENV)/bin/ruff check --no-cache $$d && $(VENV)/bin/ruff format --no-cache --check $$d || exit 1; done; fi
	@for d in $(KCL_FUNCTIONS); do echo "$$d"; (cd $$d && kcl lint .) || exit 1; done

vuln: ## known vulnerabilities: govulncheck on every Go module (the code paths called), pip-audit on every Python function's dependencies
	@fail=0; for d in $(GO_MODULES); do echo "$$d"; (cd $$d && $(GOVULNCHECK) -tags e2e ./...) || fail=1; done; exit $$fail
	@if [ -n "$(PY_FUNCTIONS)" ]; then $(MAKE) -s venv && for d in $(PY_FUNCTIONS); do echo "$$d"; \
		$(VENV)/bin/pip-audit -r $(VENV)/$$(basename $$d).txt || exit 1; done; fi

coverage: ## unit tests with coverage of the Go and Python functions, per function and in total; writes _output/coverage/ and a shields.io badge
	@rm -rf _output/coverage && mkdir -p _output/coverage && : > _output/coverage/summary.txt
	@for d in $(GO_FUNCTIONS) $(GO_COMPONENTS); do n=$$(basename $$d); \
		(cd $$d && go test -count=1 -coverprofile=$(CURDIR)/_output/coverage/$$n.out ./... >/dev/null) || exit 1; \
		awk -v n=$$n 'FNR == 1 { next } { t += $$2; if ($$3 > 0) c += $$2 } END { print n, c + 0, t + 0 }' _output/coverage/$$n.out >> _output/coverage/summary.txt; done
	@if [ -n "$(PY_FUNCTIONS)" ]; then $(MAKE) -s venv && for d in $(PY_FUNCTIONS); do n=$$(basename $$d); \
		(cd $$d && PYTHONPATH=. COVERAGE_FILE=$(CURDIR)/_output/coverage/$$n.coverage $(CURDIR)/$(VENV)/bin/coverage run --source=function \
			-m pytest -q -p no:cacheprovider tests >/dev/null && \
		 COVERAGE_FILE=$(CURDIR)/_output/coverage/$$n.coverage $(CURDIR)/$(VENV)/bin/coverage json -q -o $(CURDIR)/_output/coverage/$$n.json) || exit 1; \
		$(VENV)/bin/python -c 'import json, sys; t = json.load(open(sys.argv[2]))["totals"]; print(sys.argv[1], t["covered_lines"], t["num_statements"])' \
			$$n _output/coverage/$$n.json >> _output/coverage/summary.txt; done; fi
	@awk '{ printf "%-12s %5.1f%%\n", $$1, $$3 ? 100 * $$2 / $$3 : 0; c += $$2; t += $$3 } \
		END { if (!t) { print "no functions with coverage yet"; msg = "no tests"; color = "lightgrey" } \
		else { pct = 100 * c / t; printf "%-12s %5.1f%%\n", "total", pct; msg = sprintf("%.0f%%", pct); \
			color = pct >= 80 ? "brightgreen" : pct >= 60 ? "yellow" : "red" } \
		printf "{\"schemaVersion\":1,\"label\":\"coverage\",\"message\":\"%s\",\"color\":\"%s\"}\n", msg, color > "_output/coverage/coverage.json" }' \
		_output/coverage/summary.txt

package-refs: ## each of the project's own function images, by the digest the Configuration pins (the release signs them)
	@layer=""; for l in $$(tar -xOf _output/$(PROJECT).xpkg manifest.json | jq -r '.[] | select(any(.RepoTags[]; endswith(":configuration"))) | .Layers[]'); do \
		tar -xOf _output/$(PROJECT).xpkg $$l | tar -tz 2>/dev/null | grep -qx package.yaml && layer=$$l; done; \
	tar -xOf _output/$(PROJECT).xpkg $$layer | tar -xzO package.yaml | \
		awk '/kind: Function/ { f = 1; next } f && /package:/ { p = $$2 } f && /version:/ { print p "@" $$2; f = 0 }' | grep '^$(PACKAGE)_' || true

crd-check: ## validate each API's CRD (CEL cost included) against the current cluster, installing nothing
	@for d in $(DEFINITIONS); do \
		out=$$(crossplane xrd convert $$d | sed '/^  ownerReferences:/,/^    uid:/d' | kubectl apply --dry-run=server -f - 2>&1) \
			|| { echo "$$d: $$out"; exit 1; }; \
		echo "$$d: valid"; done
	@[ -n "$(DEFINITIONS)" ] || echo "no APIs yet"

e2e-basic-setup: ## after `make run`: Traefik, a load balancer and a certificate, on this one cluster (what GitHub runs)
	hack/e2e/setup.sh basic

# The proof that the concept works, one test for each part. `make e2e` has every test.
BASIC := TestConfigurationIsInstalledAndHealthy|TestTheHubServesTheListToMembersOnly|TestAClusterJoinsAndSaysWhyWhenItCannot|TestACallLeavesThroughItsOwnTraefikAndOnlyToWhoProvesItsName|TestATeamSharesAServiceWithTheClustersItNames
e2e-basic: ## the proof that the concept works, on one cluster, after `make e2e-basic-setup`: about 3 minutes
	cd tests && go test -count=1 -tags e2e -timeout 15m -v -run '^($(BASIC))$$' ./...

e2e-setup: ## after `make run`: a second control plane, gpu, and on both Traefik, a load balancer and a certificate (kind, helm, openssl)
	hack/e2e/setup.sh

e2e-automation: ## after `make e2e-setup`: cert-manager on both clusters, and OpenBao in dev mode, shared with gpu
	hack/e2e/automation.sh

e2e-clean: ## remove the peer cluster, the load balancers and the test certificates; `make stop` removes the control plane
	kind delete cluster --name milkydns-gpu
	-@docker rm -f milkydns-gpu-registry >/dev/null 2>&1
	hack/e2e/load-balancer.sh stop
	rm -rf _output/e2e

e2e: ## every end-to-end test, on two clusters, after `make e2e-setup` and `make e2e-automation`: for your own machine, about 40 minutes
	cd tests && go test -count=1 -tags e2e -timeout 75m ./...

changelog: ## CHANGELOG.md from the git history (git-cliff, cliff.toml); with VERSION=vX.Y.Z, unreleased commits go under that version
	git-cliff $(if $(VERSION),--tag $(VERSION)) -o CHANGELOG.md

release-notes: ## preview release VERSION=vX.Y.Z as its GitHub release will show it: release-notes/VERSION.md, then the changelog
	@echo "$(VERSION)" | grep -Eq '$(SEMVER)' || { echo "VERSION must look like v1.2.3 or v1.2.3-rc.1, not '$(VERSION)'"; exit 1; }
	@notes=$$(git-cliff --unreleased --tag $(VERSION) --strip all 2>/dev/null); \
	echo "$$notes" | grep -q '^### ' || { echo "no Conventional Commit since the last release: $(VERSION) would have empty notes"; exit 1; }; \
	if echo "$$notes" | grep -q '^### Breaking changes' && [ ! -f release-notes/$(VERSION).md ]; then \
		echo "breaking changes since the last release: write release-notes/$(VERSION).md first (copy release-notes/TEMPLATE.md)"; exit 1; fi; \
	if [ -f release-notes/$(VERSION).md ]; then cat release-notes/$(VERSION).md; fi; \
	echo "$$notes"

# Paths make release may find changed and commits with the release; anything else must be committed first.
RELEASE_PATHS := CHANGELOG.md docs release-notes development-docs

release: ## prepare release VERSION=vX.Y.Z on main: unit tests, CHANGELOG.md, a chore(release) commit (with RELEASE_PATHS) and the tag. Pushing is yours
	@echo "$(VERSION)" | grep -Eq '$(SEMVER)' || { echo "VERSION must look like v1.2.3 or v1.2.3-rc.1, not '$(VERSION)'"; exit 1; }
	@[ "$$(git rev-parse --abbrev-ref HEAD)" = main ] || { echo "release from main, not $$(git rev-parse --abbrev-ref HEAD)"; exit 1; }
	@out=$$(git status --porcelain -- . $(foreach p,$(RELEASE_PATHS),':(exclude)$(p)')); [ -z "$$out" ] || \
		{ echo "changes outside $(RELEASE_PATHS): commit or stash them first"; echo "$$out"; exit 1; }
	@! git rev-parse -q --verify "refs/tags/$(VERSION)" >/dev/null || { echo "tag $(VERSION) exists already"; exit 1; }
	@! git ls-remote --exit-code --tags origin "refs/tags/$(VERSION)" >/dev/null 2>&1 || { echo "tag $(VERSION) exists on origin"; exit 1; }
	@$(MAKE) -s release-notes >/dev/null
	$(MAKE) test
	git-cliff --tag $(VERSION) -o CHANGELOG.md
	sed -i.bak 's|default: $(PACKAGE)-fleet-server:.*|default: $(PACKAGE)-fleet-server:$(VERSION)|' $(FLEET_SERVER) && rm $(FLEET_SERVER).bak
	@grep -q 'default: $(PACKAGE)-fleet-server:$(VERSION)$$' $(FLEET_SERVER) || { echo "$(FLEET_SERVER) does not name the fleet server's image"; exit 1; }
	$(MAKE) build reference
	git add -A -- $(RELEASE_PATHS) $(FLEET_SERVER) schemas
	git commit -m "chore(release): $(VERSION)"
	git tag -a $(VERSION) -m "$(PROJECT) $(VERSION)"
	@echo; echo "Ready. Check the commit and the tag, then: git push origin main $(VERSION)"
	@echo "The Release workflow tests the tag, pushes $(PACKAGE):$(VERSION), signs it and publishes the notes."

reference: ## fill the reference pages' example, field and status tables from apis/*/definition.yaml and examples/
	python3 $(DOCS_DIR)/scripts/reference.py

reference-check: ## fail on an XRD field without a description, or a reference page out of date (the pre-commit hook and CI)
	python3 $(DOCS_DIR)/scripts/reference.py --check

traefik-values: ## write deploy/traefik/callercheck.yaml, the Helm values that load components/callercheck into Traefik
	python3 hack/traefik-values.py

traefik-values-check: ## fail if those values are not what the plugin's source gives (CI)
	python3 hack/traefik-values.py --check

docs-deps: ## install the docs site's gems (once)
	cd $(DOCS_DIR) && bundle install

docs-build: ## build the docs site, as the Pages workflow does
	cd $(DOCS_DIR) && bundle exec jekyll build

docs-serve: ## serve the docs with live reload at http://127.0.0.1:4000/<baseurl>/
	cd $(DOCS_DIR) && bundle exec jekyll serve --livereload
