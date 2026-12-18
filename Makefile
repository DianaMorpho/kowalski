GO  ?= go
BIN ?= kow

.PHONY: build kow build-linux web web-build web-test test vet lint-leaks clean

# build rebuilds the dashboard (needs Node.js 18 or newer), then kow with the dashboard embedded.
build: web kow

# kow builds only the Go binary, embedding the dashboard committed in internal/dashboard/ui/dist.
kow:
	$(GO) build -o $(BIN) ./cmd/kow

# build-linux cross-compiles kow for a Linux x86_64 machine, such as a dev box that runs kow node. The SQLite driver is
# pure Go, so it needs no C toolchain.
build-linux:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build -o $(BIN)-linux-amd64 ./cmd/kow

web: web/node_modules
	cd web && npm run build

# web-build is web under the name the dashboard's other targets use.
web-build: web

# web-test runs the dashboard's unit and DOM tests (Vitest with happy-dom).
web-test: web/node_modules
	cd web && npm test

web/node_modules: web/package.json web/package-lock.json
	cd web && npm ci --no-audit --no-fund
	touch web/node_modules

test:
	$(GO) test -race -count=1 ./...

vet:
	$(GO) vet ./...

lint-leaks:
	scripts/lint-leaks.sh

clean:
	rm -f $(BIN) $(BIN)-linux-amd64
