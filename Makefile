.PHONY: fmt test lint check

fmt:
	gofmt -w ./cmd ./internal

test:
	go test ./...

lint:
	go vet ./...

check: fmt test lint
