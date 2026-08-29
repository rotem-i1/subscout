BINARY := subscout
PKG    := ./cmd/subscout

.PHONY: build install test race vet fmt fmtcheck lint clean

build: ## Build the binary into ./bin
	go build -o bin/$(BINARY) $(PKG)

install: ## Install into $GOBIN / $GOPATH/bin
	go install $(PKG)

test: ## Run unit tests
	go test ./...

race: ## Run unit tests with the race detector
	go test -race ./...

vet: ## Run go vet
	go vet ./...

fmt: ## Format all Go files
	gofmt -w .

fmtcheck: ## Fail if any file is not gofmt-clean
	@out=$$(gofmt -l .); if [ -n "$$out" ]; then echo "not gofmt-clean:"; echo "$$out"; exit 1; fi

lint: vet fmtcheck ## vet + gofmt check

clean: ## Remove build output
	rm -rf bin dist
