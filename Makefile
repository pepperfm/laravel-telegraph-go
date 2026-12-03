.PHONY: check test verify format build vet lint race vuln modules integration

export GOWORK := off

check: format build vet lint test modules

verify: check race vuln integration

format:
	@files="$$(gofmt -l .)" && if [ -n "$$files" ]; then printf '%s\n' "$$files"; exit 1; fi

build:
	go build -mod=readonly ./...

vet:
	go vet -mod=readonly -tags=integration ./...

lint:
	@set -e; tool="$$(command -v golangci-lint || true)"; \
	if [ -z "$$tool" ]; then bin="$$(go env GOBIN)"; \
		if [ -z "$$bin" ]; then bin="$$(go env GOPATH)/bin"; fi; tool="$$bin/golangci-lint"; fi; \
	if [ ! -x "$$tool" ]; then echo "BLOCKED: golangci-lint v2 is required"; exit 1; fi; \
	version="$$("$$tool" version)"; \
	printf '%s\n' "$$version" | grep -Eq 'version v?2\.' || { echo "BLOCKED: golangci-lint v2 is required"; exit 1; }; \
	"$$tool" run --build-tags integration ./...

test:
	go test -mod=readonly -count=1 ./...

race:
	CGO_ENABLED=1 go test -mod=readonly -race -count=1 ./...

vuln:
	@set -e; tool="$$(command -v govulncheck || true)"; \
	if [ -z "$$tool" ]; then bin="$$(go env GOBIN)"; \
		if [ -z "$$bin" ]; then bin="$$(go env GOPATH)/bin"; fi; tool="$$bin/govulncheck"; fi; \
	if [ ! -x "$$tool" ]; then echo "BLOCKED: govulncheck is required"; exit 1; fi; \
	"$$tool" -test -tags integration ./...

modules:
	go mod tidy -diff
	go mod verify

integration:
	./scripts/integration.sh
