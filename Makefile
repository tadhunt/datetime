all: generate tidy vet test
	go build

# generate rebuilds the parser from grammar.peg, which is the normative
# definition of the text format. internal/parser/parser.go is machine-made and
# must not be edited.
PIGEON = github.com/mna/pigeon@v1.3.0
generate:
	GOFLAGS=-mod=mod go run $(PIGEON) -o internal/parser/parser.go grammar.peg
	gofmt -w internal/parser/parser.go
tidy:
	go mod tidy

vet:
	go vet ./...

fmt:
	go fmt ./...

test:
	go test -v ./...

# cover reports per-function coverage, listing anything untested first.
# A function at 0.0% is usually either dead code or an API no test calls;
# go vet does not flag either.
cover:
	@# -coverpkg so the datetime tests count coverage in internal/parser too;
	@# without it that package reports 0%, having no tests of its own.
	go test -coverpkg=./... -coverprofile=cover.raw ./...
	@# Drop the generated parser: it is machine-made, most of its runtime is
	@# unused by this grammar, and leaving it in buries the hand-written code
	@# the untested list is meant to surface.
	@grep -v '/internal/parser/parser.go:' cover.raw > cover.out
	@rm -f cover.raw
	@echo
	@echo "=== untested functions ==="
	@go tool cover -func=cover.out | awk '$$3 == "0.0%"' || true
	@# Partially covered functions are where the untested paths hide once every
	@# function is called by something. A refusal that no test provokes reads as
	@# covered in the total and is not.
	@echo "=== partially covered functions ==="
	@go tool cover -func=cover.out | awk '$$1 != "total:" && $$3 != "0.0%" && $$3 != "100.0%"' || true
	@echo "=== total, generated parser excluded ==="
	@go tool cover -func=cover.out | tail -1

# cover-html opens the line-by-line report.
cover-html: cover
	go tool cover -html=cover.out -o coverage.html
	@echo "wrote coverage.html"

.PHONY: all generate tidy vet fmt test cover cover-html
