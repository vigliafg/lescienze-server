BINARY  := lescienze
VERSION ?= $(shell cat VERSION 2>/dev/null || echo dev)
BIN_DIR := bin
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all build test vet fmt run tidy clean cross dist pubblico

all: build

build:
	@mkdir -p $(BIN_DIR)
	go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/$(BINARY) ./cmd/lescienze

test:
	go test ./...

vet:
	go vet ./...

fmt:
	gofmt -l -w .

run:
	go run ./cmd/lescienze $(ARGS)

tidy:
	go mod tidy

# Static binaries for every supported platform (CGO disabled).
cross:
	@mkdir -p $(BIN_DIR)
	@for t in linux/amd64 linux/arm64 windows/amd64 darwin/amd64 darwin/arm64; do \
		os=$${t%/*}; arch=$${t#*/}; ext=""; \
		if [ "$$os" = windows ]; then ext=".exe"; fi; \
		echo "build $$os/$$arch"; \
		GOOS=$$os GOARCH=$$arch CGO_ENABLED=0 \
			go build -trimpath -ldflags "$(LDFLAGS)" \
			-o $(BIN_DIR)/$(BINARY)-$$os-$$arch$$ext ./cmd/lescienze || exit 1; \
	done

clean:
	rm -rf $(BIN_DIR)

# Cross-build everything, then package the archives and SHA256SUMS in dist/.
dist: cross
	VERSION=$(VERSION) ./packaging/build-dist.sh

# Build the public repository payload (server + tools, five targets).
pubblico:
	VERSION=$(VERSION) ./scripts/build-pubblico.sh
