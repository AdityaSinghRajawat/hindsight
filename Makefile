GO ?= go
SOAK_DIR ?= /tmp/hindsight-soak
SOAK_DURATION ?= 5m

.PHONY: build daemon cli vet fmt test test-unit test-integration coverage clean

build:
	$(GO) build ./...

daemon:
	$(GO) build -o bin/hindsightd ./cmd/hindsightd

cli:
	$(GO) build -o bin/hindsight ./cmd/hindsight

vet:
	$(GO) vet ./...

fmt:
	gofmt -l -w cmd internal migrations scripts tests

test:
	$(GO) test ./tests/...

test-unit:
	$(GO) test ./tests/unit/...

test-integration:
	$(GO) test ./tests/integration/...

coverage:
	$(GO) test -coverpkg=./internal/services/...,./internal/repositories/... -coverprofile=coverage.out ./tests/...
	$(GO) tool cover -func=coverage.out

corpus:
	$(GO) run scripts/generateCorpus.go -dir /tmp/hindsight-corpus -count 5000

benchmark:
	$(GO) run scripts/benchmarkSearch.go -runs 200

soak:
	$(GO) run scripts/soakTest.go -dir $(SOAK_DIR) -duration $(SOAK_DURATION)

clean:
	rm -rf bin coverage.out
