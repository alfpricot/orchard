# orchard — build recipes.
#
# The gate (just check) is what CI runs; run it before every push.
#
# Every recipe is POSIX sh, so `just check` behaves the same on Linux and on
# Windows with Git's sh first on PATH. CI does not use just; verify.yml spells
# the same steps out as workflow run steps.

set shell := ["sh", "-c"]

default: check

# Build the binary into ./bin.
build:
    go build -o bin/orchard ./cmd/orchard

# Format every Go file in place.
fmt:
    gofmt -w cmd internal

# Fail when anything is unformatted.
fmt-check:
    bad="$(gofmt -l cmd internal)"; if [ -n "$bad" ]; then echo "unformatted files:"; echo "$bad"; exit 1; fi

# Static analysis.
vet:
    go vet ./...

# go.mod and go.sum must already be tidy (tool directives included).
tidy-check:
    go mod tidy -diff

staticcheck:
    go tool staticcheck ./...

errcheck:
    go tool errcheck -ignoretests ./...

vulncheck:
    go tool govulncheck ./...

# Tests with the race detector, no result caching.
test-race:
    go test -race ./... -count=1

# The Windows binary still compiles (path and process code differs there).
build-windows:
    GOOS=windows GOARCH=amd64 go build -o /dev/null ./cmd/orchard

# The whole gate, in the same order CI runs it.
check: fmt-check vet tidy-check staticcheck errcheck vulncheck test-race build build-windows

# Run the CLI.
run +ARGS:
    go run ./cmd/orchard {{ARGS}}
