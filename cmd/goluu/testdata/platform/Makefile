.PHONY: build vet test check

build:
	go build ./...

vet:
	go vet ./...

test:
	go test ./...

check: build vet test
	go run github.com/chenparty/goluu/cmd/goluu check .
