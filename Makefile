# Troy: build, test, package and install. Needs Go and nothing else.
# On Windows without make: go build -o build\troy.exe .\cmd\troy, then Scripts\install.ps1.
PREFIX_BIN ?= $(HOME)/.local/bin

.PHONY: build test smoke install uninstall dist ui clean

build:
	go build -trimpath -o build/troy ./cmd/troy

test:
	go vet ./...
	go test ./...
	node --test "internal/web/jstest/**/*.test.mjs"

# Drives the built MCP server over real pipes, in both protocol generations.
smoke: build
	python3 Scripts/smoke-mcp.py build/troy

# Copies the command to $(PREFIX_BIN) and adds a launcher that opens the app.
install: build
	PREFIX_BIN="$(PREFIX_BIN)" Scripts/install.sh build/troy

# Removes exactly what install created. Never touches the database.
uninstall:
	PREFIX_BIN="$(PREFIX_BIN)" Scripts/install.sh --uninstall

# Every supported system, one archive each, into dist/.
dist:
	Scripts/dist.sh

# The app on a scratch database with the example project, without touching your own data.
ui: build
	build/troy --db build/scratch.db demo
	build/troy --db build/scratch.db ui

clean:
	rm -rf build dist
