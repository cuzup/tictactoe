GO      ?= go
BIN     := bin
ADDR    ?= :7777
# for the demo targets: where the bots connect and how many games each plays
CLIENT_ADDR ?= localhost:7777
GAMES       ?= 3

.PHONY: all build test vet fmt run-server dev clean demo-1 demo-2 demo-10 demo-100 web-install web-dev web-check web-build web-e2e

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
	$(GO) run ./cmd/server -addr $(ADDR)

# Everything for playing locally: the Go server (TCP :7777, WebSocket :7778)
# in the background plus the web app on http://localhost:3000.
# Ctrl-C stops both.
dev: build
	@test -d web/node_modules || (cd web && pnpm install)
	@$(BIN)/server -addr $(ADDR) & SRV=$$!; \
	trap 'kill -INT $$SRV 2>/dev/null; wait $$SRV' EXIT INT TERM; \
	cd web && pnpm dev

# Run N bot clients against a server that's already running (make run-server).
# demo-1 shows a single client waiting for an opponent: press Ctrl-C to stop it.
demo-1 demo-2 demo-10 demo-100: build
	$(BIN)/client -addr $(CLIENT_ADDR) -n $(subst demo-,,$@) -games $(GAMES) -random $(if $(filter demo-1 demo-2,$@),-delay 300ms,-quiet)

# The Next.js web app in web/ (needs Node.js and pnpm).
web-install:
	cd web && pnpm install

web-dev:
	cd web && pnpm dev

web-check:
	cd web && pnpm check

web-build:
	cd web && pnpm build

# Browser tests: starts the Go server and the web app on test ports itself.
web-e2e:
	cd web && pnpm e2e

clean:
	rm -rf $(BIN) web/.next
