# What CI runs (.github/workflows), and more. `make check` runs all that CI does but the tests on arm64 and of the image, and
# `make help` lists all targets.

SHELL    := bash
GO       ?= go
GOLANGCI ?= github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0
FUZZTIME ?= 30s
CROSS_OS ?= linux darwin freebsd netbsd openbsd
# COUNT=1 runs every test again. Without it, Go keeps the result of a test whose package and inputs have not changed.
COUNT    ?=
# Empty where neither git nor the archive says it, which leaves the version to what Go knows.
STAMP     = $(shell scripts/version.sh 2>/dev/null)
CONTAINERS ?= $(shell command -v docker || command -v nerdctl)
TESTFLAGS = $(if $(COUNT),-count=$(COUNT))
# Every package but the root, which has the program and tests of the repository, and the service, which has no sums of its own.
MODEL     = $$($(GO) list ./... | grep '/updraft/' | grep -v -e '/plantapi' -e '/edgeapi' -e '/internal/api$$' -e '/internal/host$$' -e '/internal/manage$$' -e '/internal/podapi$$' -e '/internal/graph$$')
# Those that a page in a browser can hold: all but the program, which reads files and takes signals.
BROWSER   = $$($(GO) list ./... | grep '/updraft/' | grep -v -e '/internal/command$$' -e '/plantapi' -e '/edgeapi' -e '/internal/api$$' -e '/internal/host$$' -e '/internal/manage$$' -e '/internal/podapi$$' -e '/internal/graph$$')
# JSONDIR=<dir> also keeps each run's events as go test -json in that directory, for their times. Call keep ends the
# command of go test: $(call keep,NAME) writes <dir>/NAME.json and shows the text.
JSONDIR  ?=
asjson   = $(if $(JSONDIR),-json)
keep     = $(if $(JSONDIR),| $(GO) run github.com/sineferro/libhootl/cmd/timings record $(JSONDIR)/$(1).json)
# What make profile runs, and where it puts the CPU profiles. PROFILE_BENCH=<packages> also profiles the benchmarks of those.
PROFILE       ?= ./...
PROFILE_BENCH ?=
PROFILEDIR    ?= local/profile

.PHONY: build test bits race race-rooms race-rest fuzz reference fmt lint cross check dist test-image test-image-names verdict help

## build: the program, as ./updraft
build:
	$(GO) build -ldflags '-X main.stamped=$(STAMP)' -o updraft .

# go test takes the profile of one package at a time. Each is named after its package, with __ for each slash.
## profile: a CPU profile of the tests of each package, and of the benchmarks of PROFILE_BENCH, into local/profile
.PHONY: profile
profile:
	@mkdir -p $(PROFILEDIR)/tests $(PROFILEDIR)/benchmarks; \
	module=$$($(GO) list -m) || exit 1; failed=""; \
	take() { kind=$$1; pkg=$$2; shift 2; name=$${pkg#"$$module"}; name=$${name#/}; name=$${name:-$${module##*/}}; \
		$(GO) test -count=1 "$$@" -cpuprofile $(PROFILEDIR)/$$kind/$${name//\//__}.pb.gz -o $(PROFILEDIR)/test.bin $$pkg || \
			failed="$$failed $$pkg"; }; \
	tested=$$($(GO) list -f '{{if or .TestGoFiles .XTestGoFiles}}{{.ImportPath}}{{end}}' $(PROFILE)) || exit 1; \
	for pkg in $$tested; do take tests $$pkg; done; \
	if [ -n "$(PROFILE_BENCH)" ]; then \
		measured=$$($(GO) list $(PROFILE_BENCH)) || exit 1; \
		for pkg in $$measured; do take benchmarks $$pkg -run '^$$' -bench .; done; \
	fi; \
	if [ -n "$$failed" ]; then echo "profile: failed:$$failed"; exit 1; fi

## test: every test, those of the repository itself too
test:
	set -o pipefail; $(GO) test $(asjson) $(TESTFLAGS) ./... $(call keep,test)

## bits: the tests where Go computes in other ways: without and with fused products, and in WebAssembly. It needs node
bits:
	set -o pipefail; GOARCH=amd64 GOAMD64=v1 $(GO) test $(asjson) $(TESTFLAGS) $(MODEL) $(call keep,bits-v1)
	set -o pipefail; GOARCH=amd64 GOAMD64=v3 $(GO) test $(asjson) $(TESTFLAGS) $(MODEL) $(call keep,bits-v3)
	set -o pipefail; GOOS=js GOARCH=wasm $(GO) test $(asjson) $(TESTFLAGS) \
		-exec "$$($(GO) env GOROOT)/lib/wasm/go_js_wasm_exec" $(BROWSER) $(call keep,bits-wasm)

## race: the same as test, under the race detector
race: race-rooms race-rest

## race-rooms: the part of race that keeps four processors busy for minutes, so CI has it in a job of its own
race-rooms:
	set -o pipefail; $(GO) test -race -timeout 20m $(asjson) $(TESTFLAGS) ./plant ./room $(call keep,race-rooms)

## race-rest: all the rest of race
race-rest:
	set -o pipefail; $(GO) test -race $(asjson) $(TESTFLAGS) \
		$$($(GO) list ./... | grep -v -e '/updraft/plant$$' -e '/updraft/room$$') $(call keep,race)

## fuzz: run each fuzz target for FUZZTIME (default 30s); test runs only their seeds
fuzz:
	@failed=""; pkgs=$$($(GO) list ./...) || exit 1; for pkg in $$pkgs; do \
		list=$$($(GO) test -list '^Fuzz' $$pkg) || { echo "fuzz: cannot list $$pkg"; exit 1; }; \
		for target in $$(grep '^Fuzz' <<<"$$list" || true); do \
			echo "$$pkg $$target"; \
			$(GO) test -run '^$$' -fuzz "^$$target$$" -fuzztime $(FUZZTIME) -fuzzminimizetime 200x $$pkg || failed="$$failed $$pkg.$$target"; \
		done; \
	done; \
	if [ -n "$$failed" ]; then echo "fuzz failures:$$failed"; exit 1; fi

## reference: write docs/reference, and what the examples print, anew. Read the difference before you commit it
reference:
	$(GO) test -count=1 ./scenario -run '^TestReference$$' -update
	$(GO) test -count=1 ./internal/command -run '^(TestReference|TestStories)$$' -update
	$(GO) test -count=1 ./internal/api -run '^TestReference$$' -update
	$(GO) test -count=1 ./edgeapi/edgeserver -run '^TestReference$$' -update

## fmt: rewrite files with the configured formatters (gofmt)
fmt:
	$(GO) run $(GOLANGCI) fmt

## lint: gofmt, go mod tidy, go vet and golangci-lint (.golangci.yml)
lint:
	test -z "$$(gofmt -l .)"
	$(GO) mod tidy -diff
	$(GO) vet ./...
	$(GO) run $(GOLANGCI) run

## cross: every package builds and vets, tests included, on each unix of CROSS_OS and on arm64, and the model in WebAssembly
cross:
	@set -e; for os in $(CROSS_OS); do echo "cross: $$os"; export GOOS=$$os GOARCH=amd64; \
		$(GO) build ./...; $(GO) vet ./...; done
	GOOS=linux GOARCH=arm64 $(GO) vet ./...
	GOOS=js GOARCH=wasm $(GO) vet $(BROWSER)

## check: all that CI runs but what needs another processor or a container, with no test result from the cache
check: COUNT := 1
check: lint cross test-image-names test bits race dist
	@echo 'check: passed. CI also runs, and this did not:'
	@echo '  make test             on arm64'
	@echo '  make test-image       needs docker or nerdctl'
	@echo '  make profile          measures where the CPU time of the tests goes, and judges nothing'
	@echo '  integration.yml       needs checkouts of tyto and parliament: scripts/check-tyto.sh, scripts/check-parliament.sh'

## dist: the program for each system that a release has, and the licences, into local/dist
dist:
	scripts/build-release.sh local/dist

## test-image: build the image and try it. It needs BuildKit, by docker or nerdctl
test-image:
	$(CONTAINERS) build --tag updraft:test .
	CONTAINERS=$(CONTAINERS) scripts/test-image.sh updraft:test

## test-image-names: the script that says which release the image tag latest is of
test-image-names:
	scripts/test-image-names.sh

## verdict: fail unless each word of RESULTS is success. The job "ci" judges the other jobs so
verdict:
	@[ -n "$$RESULTS" ] || { echo 'verdict: RESULTS is empty'; exit 1; }
	@for r in $$RESULTS; do [ "$$r" = success ] || { echo "a run ended $$r"; exit 1; }; done

## help: list targets
help:
	@grep -E '^## ' $(MAKEFILE_LIST) | sed 's/^## //'
