# Makefile de httpproblem.
#
# Todo lo que se necesita viene con la toolchain de Go 1.24. No hay que
# instalar nada a mano y no hace falta red despues de clonar: el modulo no
# tiene dependencias externas.

GO      ?= go
PKG     ?= ./...
COVER_MIN ?= 90

.DEFAULT_GOAL := check

.PHONY: check
check: fmt-check vet test ## Puerta unica: formato, vet y suite por defecto

.PHONY: build
build: ## Compila el paquete
	$(GO) build $(PKG)

.PHONY: test
test: ## Suite por defecto (sin red, sin Docker)
	$(GO) test $(PKG)

.PHONY: race
race: ## Suite bajo el detector de carreras
	$(GO) test -race $(PKG)

.PHONY: cover
cover: ## Cobertura + puerta en COVER_MIN por ciento
	$(GO) test -covermode=atomic -coverprofile=coverage.out $(PKG)
	@$(GO) tool cover -func=coverage.out | tail -n 1
	@$(GO) tool cover -func=coverage.out | awk -v min=$(COVER_MIN) ' \
		/^total:/ { \
			pct = $$3; sub(/%/, "", pct); \
			if (pct + 0 < min + 0) { \
				printf "cobertura %.1f%% por debajo del minimo %s%%\n", pct, min; \
				exit 1 \
			} \
			printf "cobertura %.1f%% >= %s%%\n", pct, min \
		}'

.PHONY: cover-html
cover-html: cover ## Reporte HTML de cobertura en coverage.html
	$(GO) tool cover -html=coverage.out -o coverage.html
	@echo "abre coverage.html"

.PHONY: vet
vet: ## Analisis estatico de la toolchain
	$(GO) vet $(PKG)

.PHONY: fmt
fmt: ## Formatea el codigo
	$(GO) fmt $(PKG)

.PHONY: fmt-check
fmt-check: ## Falla si algo no esta formateado
	@out=$$(gofmt -l .); \
	if [ -n "$$out" ]; then echo "sin formatear:"; echo "$$out"; exit 1; fi

.PHONY: doc
doc: ## Sirve la documentacion godoc en http://localhost:6060
	$(GO) run golang.org/x/tools/cmd/godoc@latest -http=:6060

.PHONY: integration
integration: ## Tests etiquetados `integration` (hoy no hay ninguno; requieren red o Docker)
	$(GO) test -tags=integration $(PKG)

.PHONY: clean
clean: ## Borra artefactos locales
	$(GO) clean -testcache
	rm -f coverage.out coverage.html

.PHONY: help
help: ## Lista los objetivos
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) \
		| awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-14s\033[0m %s\n", $$1, $$2}'
