VERSION ?= $(shell date -u +v%Y.%m.%d 2>/dev/null || echo dev)

.PHONY: build cli vet test check

build:
	go build ./...

cli:
	go build -ldflags "-X main.version=$(VERSION)" ./cmd/goluu

vet:
	go vet ./...

test:
	go test ./...

check: build vet test
	go run ./cmd/goluu check
