# Local checks only (no CI: verify on your own machine before pushing).

# Check the module as it is released: dependencies from go.mod's tagged versions, not a
# workspace in a parent folder. `make wasmcheck GOWORK=` uses a go.work if you want one.
GOWORK ?= off
export GOWORK

WASMLIST   := internal/archtest/wasmclean.txt
WASM_CLEAN := $(shell awk '$$1=="clean"{print $$2}' $(WASMLIST))
WASM_STUB  := $(shell awk '$$1=="stub"{print $$2}' $(WASMLIST))
WASM_STUBTAGS := wpmu_nojs,wpmu_nodb

.PHONY: all build test race vet wasmcheck corpus

all: build vet test

build:
	go build ./...

vet:
	go vet ./...

test:
	go test ./...

race:
	go test -race ./...

# wasmcheck: the packages a browser build needs still build and vet for js/wasm
# (docs/design/15-web.md). The list and the reason for every exception are in $(WASMLIST).
wasmcheck:
	@echo "js/wasm, default tags: $(words $(WASM_CLEAN)) packages"
	GOOS=js GOARCH=wasm go build $(WASM_CLEAN)
	GOOS=js GOARCH=wasm go vet $(WASM_CLEAN)
	@echo "js/wasm, -tags $(WASM_STUBTAGS) (browser backends not written yet): $(WASM_STUB)"
	GOOS=js GOARCH=wasm go build -tags $(WASM_STUBTAGS) $(WASM_STUB)
	GOOS=js GOARCH=wasm go vet -tags $(WASM_STUBTAGS) $(WASM_STUB)
	go test -run 'TestWasmClean' ./internal/archtest
	@echo "wasmcheck: ok"

# corpus: real Mudlet packages installed, loaded and played against (docs/design/21-package-corpus.md).
# Downloads the list in lang/lua/mudlet/testdata/corpus/packages.json once into a cache outside the
# repository (MUDLET_CORPUS_CACHE, default <user cache>/waypointmu/mudlet-corpus); results.md,
# results.json and logs/ go to MUDLET_CORPUS_OUT (default the cache). MUDLET_CORPUS=a,b runs some.
corpus:
	go test -tags corpus -run TestCorpus -count=1 -v -timeout 60m ./lang/lua/mudlet
