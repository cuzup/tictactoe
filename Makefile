GO      ?= go
BIN     := bin
ADDR    ?= :7777

.PHONY: all build test vet fmt run-server clean

all: vet test build

build:
	$(GO) build -o $(BIN)/server ./cmd/server
	$(GO) build -o $(BIN)/client ./cmd/client

test:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -l -w .

run-server:
	$(GO) run ./cmd/server

clean:
	rm -rf $(BIN)
