# What CI runs (.github/workflows), and more. `make check` runs all that CI does but the tests on arm64, and `make help` lists
# all targets.

SHELL    := bash
GO       ?= go
GOLANGCI ?= github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0
FUZZTIME ?= 30s
CROSS_OS ?= linux darwin freebsd netbsd openbsd
# COUNT=1 runs every test again. Without it, Go keeps the result of a test whose package and inputs have not changed.
COUNT    ?=
TESTFLAGS = $(if $(COUNT),-count=$(COUNT))
# Every package but the root, which has the program and tests of the repository, and the service, which has no sums of its own.
MODEL     = $$($(GO) list ./... | grep '/updraft/' | grep -v -e '/plantapi' -e '/internal/api$$' -e '/internal/host$$' -e '/internal/podapi$$' -e '/internal/graph$$')
# Those that a page in a browser can hold: all but the program, which reads files and takes signals.
BROWSER   = $$($(GO) list ./... | grep '/updraft/' | grep -v -e '/internal/command$$' -e '/plantapi' -e '/internal/api$$' -e '/internal/host$$' -e '/internal/podapi$$' -e '/internal/graph$$')

.PHONY: build test bits race fuzz reference fmt lint cross check verdict help

## build: the program, as ./updraft
build:
	$(GO) build -o updraft .

## test: every test, those of the repository itself too
test:
	$(GO) test $(TESTFLAGS) ./...

## bits: the tests where Go computes in other ways: without and with fused products, and in WebAssembly. It needs node
bits:
	GOARCH=amd64 GOAMD64=v1 $(GO) test $(TESTFLAGS) $(MODEL)
	GOARCH=amd64 GOAMD64=v3 $(GO) test $(TESTFLAGS) $(MODEL)
	GOOS=js GOARCH=wasm $(GO) test $(TESTFLAGS) -exec "$$($(GO) env GOROOT)/lib/wasm/go_js_wasm_exec" $(BROWSER)

## race: the same as test, under the race detector
race:
	$(GO) test -race $(TESTFLAGS) ./...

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

## check: all that CI runs but the tests on arm64, with no test result from the cache
check: COUNT := 1
check: lint cross test bits race
	@echo 'check: passed. CI also runs the tests on arm64, and this did not.'

## verdict: fail unless each word of RESULTS is success. The job "ci" judges the other jobs so
verdict:
	@[ -n "$$RESULTS" ] || { echo 'verdict: RESULTS is empty'; exit 1; }
	@for r in $$RESULTS; do [ "$$r" = success ] || { echo "a run ended $$r"; exit 1; }; done

## help: list targets
help:
	@grep -E '^## ' $(MAKEFILE_LIST) | sed 's/^## //'
