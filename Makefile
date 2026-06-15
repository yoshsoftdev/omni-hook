.PHONY: run build test

run:
	go run ./cmd

build:
	go build -ldflags="-s -w" -o bin/webhook-service ./cmd

test:
	go test ./... -count=1
