VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: build build-arm64 test dev clean

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/rubka ./cmd/rubka

build-arm64:
	CGO_ENABLED=0 GOARCH=arm64 go build -trimpath -ldflags "$(LDFLAGS)" -o dist/rubka-arm64 ./cmd/rubka

test:
	gofmt -l . | (! grep .)
	go vet ./...
	go test ./...

# Local run without root: config and data in ./dev
dev: build
	@mkdir -p dev
	@test -f dev/config.json || printf '{"listen":"127.0.0.1:9000","data_dir":"%s/dev/data"}\n' "$(CURDIR)" > dev/config.json
	@test -f dev/data/users.json || ./dist/rubka init -config dev/config.json -user admin
	./dist/rubka serve -config dev/config.json

clean:
	rm -rf dist dev
