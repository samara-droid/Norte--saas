GO ?= go
NPM ?= npm
GOFLAGS ?= -trimpath
LDFLAGS ?= -s -w
GOARCH ?= amd64

FRONTEND_SOURCES := $(shell find web/src -type f) web/index.html web/vite.config.js web/package.json web/package-lock.json

.PHONY: all help deps frontend build build-linux build-windows run test vet check

all: build

help:
	@echo "SAAs — alvos disponíveis:"
	@echo "  make deps          instala as dependências do frontend"
	@echo "  make frontend      compila o frontend Svelte"
	@echo "  make build         compila o binário para a plataforma atual"
	@echo "  make build-linux   compila um binário Linux amd64"
	@echo "  make build-windows compila saas.exe para Windows amd64"
	@echo "  make run           compila o frontend e inicia o servidor"
	@echo "  make test          executa os testes Go com race detector"
	@echo "  make check         executa testes e go vet"

deps: web/node_modules/.package-lock.json

web/node_modules/.package-lock.json: web/package.json web/package-lock.json
	cd web && $(NPM) ci

frontend: deps $(FRONTEND_SOURCES)
	cd web && $(NPM) run build

build: frontend
	CGO_ENABLED=0 $(GO) build $(GOFLAGS) -ldflags="$(LDFLAGS)" -o saas ./cmd/saas

build-linux: frontend
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GO) build $(GOFLAGS) -ldflags="$(LDFLAGS)" -o saas ./cmd/saas

build-windows: frontend
	CGO_ENABLED=0 GOOS=windows GOARCH=$(GOARCH) $(GO) build $(GOFLAGS) -ldflags="$(LDFLAGS)" -o saas.exe ./cmd/saas

run: frontend
	$(GO) run ./cmd/saas

test:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

check: test vet
