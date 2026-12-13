PREFIX ?= $(HOME)/.local
BINDIR ?= $(PREFIX)/bin
# Release builds (GoReleaser) print the tag without its "v"; match them.
VERSION ?= $(shell git describe --tags --dirty 2>/dev/null | sed 's/^v//' || echo dev)
LDFLAGS := -s -w -X main.version=$(or $(VERSION),dev)

.PHONY: build install uninstall

build:
	go build -trimpath -ldflags '$(LDFLAGS)' -o saastatus .
	go build -trimpath -ldflags '-s -w' -o saastatus-kind ./cmd/saastatus-kind

# go install needs an absolute GOBIN and creates it when missing.
install:
	GOBIN='$(abspath $(DESTDIR)$(BINDIR))' go install -trimpath -ldflags '$(LDFLAGS)' . ./cmd/saastatus-kind

uninstall:
	rm -f '$(DESTDIR)$(BINDIR)/saastatus' '$(DESTDIR)$(BINDIR)/saastatus-kind'
