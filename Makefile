GO ?= go
NPM ?= npm
GOFLAGS ?= -trimpath
LDFLAGS ?= -s -w
GOARCH ?= amd64
HOST_OS := $(shell $(GO) env GOOS)

FRONTEND_SOURCES := $(shell find web/src -type f) web/index.html web/vite.config.js web/package.json web/package-lock.json

.PHONY: all help deps frontend build build-linux build-linux-arm64 build-windows run test vet check

all: build

help:
	@echo "Norte — alvos disponíveis:"
	@echo "  make deps          instala as dependências do frontend"
	@echo "  make frontend      compila o frontend Svelte"
	@echo "  make build         compila em out/ para a plataforma atual"
	@echo "  make build-linux   gera out/linux-norte (amd64)"
	@echo "  make build-linux-arm64 gera out/linux-norte-arm64 (ARM64)"
	@echo "  make build-windows gera out/windows-norte.exe (amd64)"
	@echo "  make run           compila o frontend e inicia o servidor"
	@echo "  make test          executa os testes Go com race detector"
	@echo "  make check         executa testes e go vet"

deps: web/node_modules/.package-lock.json

web/node_modules/.package-lock.json: web/package.json web/package-lock.json
	cd web && $(NPM) ci

frontend: deps $(FRONTEND_SOURCES)
	cd web && $(NPM) run build

build: frontend
	mkdir -p out
	CGO_ENABLED=0 GOOS=$(HOST_OS) GOARCH=$(GOARCH) $(GO) build $(GOFLAGS) -ldflags="$(LDFLAGS)" -o out/$(HOST_OS)-norte ./cmd/saas

build-linux: frontend
	mkdir -p out
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build $(GOFLAGS) -ldflags="$(LDFLAGS)" -o out/linux-norte ./cmd/saas

build-linux-arm64: frontend
	mkdir -p out
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(GO) build $(GOFLAGS) -ldflags="$(LDFLAGS)" -o out/linux-norte-arm64 ./cmd/saas

build-windows: frontend
	mkdir -p out
	CGO_ENABLED=0 GOOS=windows GOARCH=$(GOARCH) $(GO) build $(GOFLAGS) -ldflags="$(LDFLAGS)" -o out/windows-norte.exe ./cmd/saas

run: frontend
	$(GO) run ./cmd/saas

test:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

check: test vet
