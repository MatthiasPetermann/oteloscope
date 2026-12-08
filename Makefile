SQLC_VERSION ?= v1.31.1
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X oteloscope/internal/buildinfo.Version=$(VERSION) -X main.version=$(VERSION)
GOBUILD := CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)"

.PHONY: all oteloscope otelsim test generate check-generated run demo clean version
all: oteloscope otelsim
oteloscope:
	$(GOBUILD) -o oteloscope ./cmd/oteloscope
otelsim:
	$(GOBUILD) -o otelsim ./cmd/otelsim
# Regenerates internal/store/sqlcgen from internal/store/schema.sql and internal/store/queries/*.sql (see sqlc.yaml).
# The generated code is committed, so a normal build needs neither sqlc nor network access.
generate:
	go run github.com/sqlc-dev/sqlc/cmd/sqlc@$(SQLC_VERSION) generate

# Fails when the committed generated code does not match the SQL files.
check-generated: generate
	git diff --exit-code -- internal/store/sqlcgen

test:
	go test -race ./...
run: oteloscope
	./oteloscope
demo: all
	./oteloscope & pid=$$!; trap "kill $$pid" EXIT INT TERM; sleep 1; ./otelsim
version:
	@echo $(VERSION)
clean:
	rm -f oteloscope otelsim
