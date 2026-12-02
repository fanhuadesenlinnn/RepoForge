.PHONY: build check test

build:
	mkdir -p bin
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o bin/repoforge .

test:
	go test ./...

check:
	test -z "$$(gofmt -l $$(git ls-files '*.go'))"
	go test -race ./...
	go vet ./...
