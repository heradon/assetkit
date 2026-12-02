BINARY  ?= assetkit
VERSION ?= 1.0.0
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo dev)
DATE    ?= $(shell date -u +%Y-%m-%dT%H:%M:%SZ)
LDFLAGS  = -s -w -X main.version=$(VERSION) -X main.commit=$(COMMIT) -X main.buildDate=$(DATE)
TARGETS  = linux/amd64 linux/arm64 windows/amd64 windows/arm64

.PHONY: all web build test vet run clean cross docker

all: build

# Build the embedded frontend (Node.js is only required at build time).
web:
	cd web && pnpm install --frozen-lockfile && pnpm build

build: web
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BINARY) ./cmd/assetkit

test:
	go test ./... -count=1

vet:
	go vet ./...

run: build
	./$(BINARY) serve

clean:
	rm -f $(BINARY) $(BINARY).exe
	rm -rf web/dist internal/web/dist/assets

# Cross compilation for all supported platforms (pure Go, CGO disabled).
cross:
	@for target in $(TARGETS); do \
		os=$${target%/*}; arch=$${target#*/}; \
		out=dist/$(BINARY)-$$os-$$arch; \
		[ "$$os" = "windows" ] && out=$$out.exe; \
		echo "building $$out"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build -trimpath -ldflags "$(LDFLAGS)" -o $$out ./cmd/assetkit || exit 1; \
	done

docker:
	docker build -t assetkit:$(VERSION) .
