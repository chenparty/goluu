.PHONY: build vet test check run

build:
	go build ./...

vet:
	go vet ./...

test:
	go test ./...

check: build vet test
	go run github.com/chenparty/goluu/cmd/goluu check

run:
	go run .
