SHELL := /bin/bash
.SHELLFLAGS := -eu -o pipefail -c

BIN_DIR := dist
PKG_MAIN := ./cmd/neoask
LDFLAGS := -s -w -X github.com/hwasub/neoask/internal/version.Version=$(shell sed -n 's/^var Version = "\(.*\)"$$/\1/p' internal/version/version.go)

# (os, arch, suffix, GOOS, GOARCH) — names match the existing Bun release artifacts
# so install.sh / install.ps1 URLs continue to work without modification.
TARGETS := \
	darwin-arm64::darwin:arm64 \
	darwin-x64::darwin:amd64 \
	linux-x64::linux:amd64 \
	linux-arm64::linux:arm64 \
	linux-x64-musl::linux:amd64 \
	windows-x64:.exe:windows:amd64

BINARIES := neoask-darwin-arm64 neoask-darwin-x64 neoask-linux-x64 neoask-linux-arm64 neoask-linux-x64-musl neoask-windows-x64.exe

.PHONY: all build build-all compress clean test vet checksums release smoke tidy

all: build

build: $(BIN_DIR)
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN_DIR)/neoask$(EXT) $(PKG_MAIN)

build-all: $(BIN_DIR)
	@for spec in $(TARGETS); do \
		IFS=':' read -r tag suffix goos goarch <<< "$$spec"; \
		out="$(BIN_DIR)/neoask-$$tag$$suffix"; \
		echo "==> $$out (GOOS=$$goos GOARCH=$$goarch)"; \
		CGO_ENABLED=0 GOOS=$$goos GOARCH=$$goarch go build -trimpath -ldflags '$(LDFLAGS)' -o "$$out" $(PKG_MAIN); \
	done

compress: build-all
	cd $(BIN_DIR) && printf '%s\n' $(BINARIES) | xargs -P 4 -n 1 gzip -9nkf

checksums: compress
	cd $(BIN_DIR) && sha256sum $(BINARIES) $(BINARIES:=.gz) > checksums.txt

release: clean checksums
	cp LICENSE $(BIN_DIR)/LICENSE
	cp THIRD_PARTY_NOTICES.md $(BIN_DIR)/THIRD_PARTY_NOTICES.md

test:
	go test ./... -race

vet:
	go vet ./...

tidy:
	go mod tidy

smoke: build
	./$(BIN_DIR)/neoask --help >/dev/null
	./$(BIN_DIR)/neoask version
	./$(BIN_DIR)/neoask --version

clean:
	rm -rf $(BIN_DIR)

$(BIN_DIR):
	@mkdir -p $(BIN_DIR)
