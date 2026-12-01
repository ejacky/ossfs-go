GO ?= go
BIN := ossfs-go

.PHONY: all build test vet fmt integration clean

all: fmt vet build

build:
	$(GO) build -o $(BIN) ./cmd/ossfs-go

test:
	$(GO) test ./internal/...

vet:
	$(GO) vet ./...

fmt:
	gofmt -w $$(find . -name '*.go' -not -path './vendor/*')

# Requires /dev/fuse (Linux or WSL2).
integration:
	$(GO) test ./internal/fusefs -run TestMountReadOnly -v

clean:
	rm -f $(BIN)
