.PHONY: check test verify format build vet lint race vuln modules integration inventory parity-m7 parity-m8 parity-report-m8 parity release-parity

export GOWORK := off

check: format build vet lint test modules inventory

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

inventory:
	go run ./scripts/inventory
	python3 scripts/check-telegraph-parity.py
	PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s scripts -p 'test_*parity.py'

parity-m7: inventory
	python3 scripts/check-telegraph-parity.py --verify M7

parity-m8: inventory
	./scripts/integration.sh parity-m8

parity-report-m8: inventory
	./scripts/integration.sh parity-report-m8

parity: inventory
	./scripts/integration.sh parity

release-parity: inventory
	./scripts/integration.sh release
