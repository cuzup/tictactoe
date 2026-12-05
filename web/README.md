# Tic-tac-toe web app

The browser client for the Go server in the parent folder. It talks to the
server's WebSocket endpoint (`ws://localhost:7778/ws` by default).

```sh
pnpm install
pnpm dev          # http://localhost:3000 (start the Go server first: make run-server)
pnpm check        # lint + typecheck + unit tests
pnpm build
```

Use another server with `NEXT_PUBLIC_SERVER_URL=wss://example.com/ws pnpm dev`.
