GOCMD=go
GOBUILD=$(GOCMD) build
GOCLEAN=$(GOCMD) clean
GOTEST=$(GOCMD) test
GOGET=$(GOCMD) get
GOMOD=$(GOCMD) mod
GOLEM=$(GOCMD) tool golem
BINARY_NAME=nabu
BINARY_UNIX=$(BINARY_NAME)_unix

SCHEMA=./internal/store
WEB=web
WEB_BUNDLE=internal/webui/dist/app
GO_SOURCES=cmd internal
TEST_PACKAGES=./...
TEST_FLAGS=-race -count=1 -timeout=60m
TEST_REPORT=test-report.json

.PHONY: web-install web-typecheck web-lint web-test web-build web-check e2e dev-fake help build build-linux clean generate test test-coverage smoke lint deps deps-update fmt fmt-check vet check docker-build docker-info

help: ## Show this help message
	@echo "Available commands:"
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-20s\033[0m %s\n", $$1, $$2}'

$(WEB)/node_modules: $(WEB)/package-lock.json
	npm ci --prefix $(WEB)

web-install: ## Install the web dependencies from the lockfile
	npm ci --prefix $(WEB)

web-typecheck: $(WEB)/node_modules ## Typecheck the web app
	npm run typecheck --prefix $(WEB)

web-lint: $(WEB)/node_modules ## Lint the web app
	npm run lint --prefix $(WEB)

web-test: $(WEB)/node_modules ## Run the web unit tests
	npm test --prefix $(WEB)

web-build: $(WEB)/node_modules ## Build the web app into the bundle the binary embeds
	npm run build --prefix $(WEB) -- --outDir ../$(WEB_BUNDLE) --emptyOutDir

web-check: web-typecheck web-lint web-test web-build ## Run every web gate

e2e: web-build ## Run the real-browser tests and the web contract gate against a seeded server
	$(GOTEST) -tags e2e -race -count=1 -run 'TestBrowserE2E|TestEveryWebDocumentRunsAgainstTheRealServer|TestEveryWebDocumentFitsTheServerLimits' -v ./cmd/nabu

build: web-build ## Build the application with the embedded UI
	$(GOBUILD) -o $(BINARY_NAME) -v ./cmd/nabu

build-linux: web-build ## Build the application for Linux
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GOBUILD) -o $(BINARY_UNIX) -v ./cmd/nabu

clean: ## Clean build files
	$(GOCLEAN)
	rm -rf $(WEB_BUNDLE)
	rm -f $(BINARY_NAME) $(BINARY_UNIX) coverage.out $(TEST_REPORT)

generate: ## Regenerate the golem code and GraphQL schema from the store schema
	$(GOLEM) generate --schema $(SCHEMA) --app-out $(SCHEMA)

test: web-build ## Run all tests with the race detector; fail on any skipped test
	@command -v jq >/dev/null || { echo "jq is required to check for skipped tests"; exit 1; }
	@$(GOTEST) $(TEST_FLAGS) -json $(TEST_PACKAGES) > $(TEST_REPORT); status=$$?; \
	jq -rs '[.[] | select(.Action=="fail") | .Package] as $$failed | .[] | select(.Output != null and (.Package | IN($$failed[]))) | .Output' $(TEST_REPORT); \
	skipped=$$(jq -s '[.[] | select(.Action=="skip" and .Test != null)] | length' $(TEST_REPORT)) || exit 1; \
	if [ "$$status" -ne 0 ]; then echo "tests failed; report kept at $(TEST_REPORT)"; exit $$status; fi; \
	rm $(TEST_REPORT); \
	if [ "$$skipped" -ne 0 ]; then echo "$$skipped skipped tests"; exit 1; fi

test-coverage: ## Run tests with coverage and open browser
	$(GOTEST) $(TEST_FLAGS) -coverprofile=coverage.out $(TEST_PACKAGES)
	$(GOCMD) tool cover -html=coverage.out

smoke: web-build ## Run the end-to-end smoke test of the built binary
	$(GOTEST) $(TEST_FLAGS) -run TestSmoke -v ./cmd/nabu

dev-fake: web-build ## Serve the seeded development stack (fake bank) until interrupted
	$(GOTEST) -tags e2e -run TestDevServer -timeout 0 -v ./cmd/nabu

lint: web-build ## Run golangci-lint
	golangci-lint run $(TEST_PACKAGES)

deps: ## Download dependencies
	$(GOMOD) download
	$(GOMOD) tidy

deps-update: ## Update dependencies
	$(GOGET) -u ./...
	$(GOMOD) tidy

fmt: ## Format code
	gofmt -s -w $(GO_SOURCES)

fmt-check: ## Fail when a hand-written file is not gofmt-formatted
	@unformatted=$$(gofmt -s -l $(GO_SOURCES) | grep -v 'zz_golem_' || true); \
	if [ -n "$$unformatted" ]; then echo "$$unformatted"; exit 1; fi

vet: web-build ## Run go vet
	$(GOCMD) vet $(TEST_PACKAGES)

check: ## Run all checks (golem check, format, vet, lint, tests)
	$(GOLEM) check --schema $(SCHEMA) --app-out $(SCHEMA)
	$(MAKE) web-check fmt-check vet lint test e2e

VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo "dev")
GIT_SHA := $(shell git rev-parse --short HEAD 2>/dev/null || echo "unknown")
GIT_BRANCH := $(shell git rev-parse --abbrev-ref HEAD 2>/dev/null || echo "unknown")
BUILD_DATE := $(shell date -u +"%Y-%m-%dT%H:%M:%SZ")

DOCKER_LABELS := --label org.opencontainers.image.version=$(VERSION) \
                 --label org.opencontainers.image.revision=$(GIT_SHA) \
                 --label org.opencontainers.image.created=$(BUILD_DATE) \
                 --label org.opencontainers.image.title=$(BINARY_NAME)

DOCKER_BUILD_ARGS := --build-arg VERSION=$(VERSION) \
                     --build-arg GIT_SHA=$(GIT_SHA)

docker-build: ## Build Docker image for native architecture
	docker build $(DOCKER_LABELS) $(DOCKER_BUILD_ARGS) -t $(BINARY_NAME):latest -t $(BINARY_NAME):$(VERSION) .

docker-info: ## Show Docker build information
	@echo "Image:       $(BINARY_NAME)"
	@echo "Version:     $(VERSION)"
	@echo "Git SHA:     $(GIT_SHA)"
	@echo "Branch:      $(GIT_BRANCH)"
	@echo "Build Date:  $(BUILD_DATE)"
