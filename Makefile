# The versions this commit is released as. make release tags whichever of them
# is not tagged yet; to release, change them here, make tidy, and commit. In Go
# the tag is the version, so these say what the tags should be, and make
# release makes them so.
CORE_VERSION    = v0.5.0
GORMKEY_VERSION = v0.1.0

# The core module and gormkey, which is a module of its own so that GORM and
# SQLite stay out of the core's requirements. ./... does not descend into a
# nested module, so each target that should cover both runs in each.
MODULES = . gormkey

all: generate tidy vet test
	go build

# generate rebuilds the parser from grammar.peg, which is the normative
# definition of the text format. internal/parser/parser.go is machine-made and
# must not be edited.
PIGEON = github.com/mna/pigeon@v1.3.0
generate:
	GOFLAGS=-mod=mod go run $(PIGEON) -o internal/parser/parser.go grammar.peg
	gofmt -w internal/parser/parser.go

# tidy also points gormkey's require at CORE_VERSION, the core in the same
# commit, which is the core gormkey's tests run against through the replace in
# its go.mod. The go command never fetches a replaced module's required
# version, so the require may name a version not tagged yet.
tidy:
	cd gormkey && go mod edit -require=github.com/tadhunt/datetime@$(CORE_VERSION)
	for m in $(MODULES); do (cd $$m && go mod tidy) || exit 1; done

vet:
	for m in $(MODULES); do (cd $$m && go vet ./...) || exit 1; done

fmt:
	for m in $(MODULES); do (cd $$m && go fmt ./...) || exit 1; done

test:
	for m in $(MODULES); do (cd $$m && go test -v ./...) || exit 1; done

# cover reports per-function coverage in each module, listing anything untested
# first. A function at 0.0% is usually either dead code or an API no test calls;
# go vet does not flag either.
#
# Each module gets its own report, from a run of module-cover inside it. The
# profiles cannot be merged: go tool cover finds a profile's source through the
# module it runs in, and neither module contains the other's packages.
cover:
	@for m in $(MODULES); do \
		$(MAKE) --no-print-directory -C $$m -f $(CURDIR)/Makefile module-cover || exit 1; \
	done

module-cover:
	@echo "##### $$(go list -m)"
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
	@echo

# cover-html writes each module's line-by-line report beside its cover.out.
cover-html: cover
	@for m in $(MODULES); do \
		(cd $$m && go tool cover -html=cover.out -o coverage.html) || exit 1; \
		echo "wrote $$m/coverage.html"; \
	done

# release tags CORE_VERSION and GORMKEY_VERSION, whichever is not tagged yet,
# core first, at HEAD of main as pushed. Releases are tagged here, never by
# hand. A pushed tag cannot be taken back, so release.sh checks everything
# first, including that gormkey builds against its core as a consumer would get
# it, without the replace. It reads the versions from this file as committed,
# so they cannot be overridden on the command line.
release:
	@./release.sh

.PHONY: all generate tidy vet fmt test cover module-cover cover-html release
