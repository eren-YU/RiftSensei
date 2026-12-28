.PHONY: build-web build-pages build-darwin build-windows build-linux build release test

LDFLAGS := -s -w
ENTRY := ./cmd/riftsensei

build-web:
	cd web && pnpm build

build-pages:
	cd web && pnpm build:pages

build-darwin:
	mkdir -p bin
	CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags="$(LDFLAGS)" -o bin/riftsensei-darwin-arm64 $(ENTRY)
	CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o bin/riftsensei-darwin-amd64 $(ENTRY)

build-linux:
	mkdir -p bin
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS)" -o bin/riftsensei-linux-amd64 $(ENTRY)

build-windows:
	mkdir -p bin
	if [ -f packaging/windows/gen_syso.go ]; then go run packaging/windows/gen_syso.go -ico packaging/windows/riftsensei.ico -out cmd/riftsensei/rsrc_windows_amd64.syso; fi
	CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="$(LDFLAGS) -H=windowsgui" -o bin/riftsensei-windows-amd64.exe $(ENTRY)

build: build-web build-darwin build-windows

release: build-web build-darwin build-linux build-windows
	cd bin && (sha256sum riftsensei-* 2>/dev/null || shasum -a 256 riftsensei-*) > SHA256SUMS.txt

test:
	go test ./...
