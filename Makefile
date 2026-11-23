# Nombre provisional del binario hasta resolver #5.
BIN      ?= app
PKG      := ./cmd/$(BIN)
DIST     := dist
PLATFORMS := linux/amd64 linux/arm64 windows/amd64 windows/arm64 darwin/amd64 darwin/arm64

export CGO_ENABLED := 0

.PHONY: build test lint fmt tidy cross clean

build:
	go build -trimpath -o $(DIST)/$(BIN) $(PKG)

test:
	go test ./...

lint:
	go vet ./...
	golangci-lint run ./...

fmt:
	gofmt -s -w .

tidy:
	go mod tidy

cross:
	@for p in $(PLATFORMS); do \
		os=$${p%/*}; arch=$${p#*/}; ext=; [ $$os = windows ] && ext=.exe; \
		echo "-> $$os/$$arch"; \
		GOOS=$$os GOARCH=$$arch go build -trimpath -o $(DIST)/$(BIN)-$$os-$$arch$$ext $(PKG) || exit 1; \
	done

clean:
	rm -rf $(DIST)
