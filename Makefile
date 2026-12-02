GO ?= go

BINARY  ?= zuelose
PREFIX  ?= $(if $(HOME),$(HOME)/.local,/usr/local)
BINDIR  ?= $(PREFIX)/bin
LINKDIR ?= /usr/local/bin
DESTDIR ?=
VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

VERSION_PACKAGE = github.com/daum3ns/zuelose/internal/version
LDFLAGS = -s -w -X $(VERSION_PACKAGE).Version=$(VERSION)

.PHONY: build run test check vulncheck install link uninstall clean

build:
	$(GO) build -trimpath -ldflags "$(LDFLAGS)" -o "$(BINARY)" ./cmd/zuelose

run:
	$(GO) run ./cmd/zuelose

test:
	$(GO) test ./...
	python3 -m unittest scripts/test_changelog_release_notes.py

check: build test
	$(GO) vet ./...

vulncheck:
	govulncheck ./...

install: build
	install -d "$(DESTDIR)$(BINDIR)"
	install -m 0755 "$(BINARY)" "$(DESTDIR)$(BINDIR)/zuelose"
	@if [ -z "$(DESTDIR)" ]; then \
		echo "Installed $(BINDIR)/zuelose"; \
		if [ "$(BINDIR)" != "$(LINKDIR)" ]; then \
			echo "Add $(BINDIR) to PATH, or run: sudo make link BINDIR=$(BINDIR)"; \
		fi; \
	else \
		echo "Installed $(DESTDIR)$(BINDIR)/zuelose"; \
	fi

link:
	@if [ "$(BINDIR)" = "$(LINKDIR)" ]; then \
		echo "error: BINDIR and LINKDIR are both $(BINDIR)" >&2; \
		exit 1; \
	fi
	@if [ ! -x "$(BINDIR)/zuelose" ]; then \
		echo "error: $(BINDIR)/zuelose not found; run make install first" >&2; \
		exit 1; \
	fi
	@if [ -e "$(LINKDIR)/zuelose" ] && [ ! -L "$(LINKDIR)/zuelose" ]; then \
		echo "error: $(LINKDIR)/zuelose already exists and is not a symlink" >&2; \
		exit 1; \
	fi
	install -d "$(LINKDIR)"
	ln -sfn "$(BINDIR)/zuelose" "$(LINKDIR)/zuelose"
	@echo "Linked $(LINKDIR)/zuelose -> $(BINDIR)/zuelose"

uninstall:
	rm -f "$(DESTDIR)$(BINDIR)/zuelose"
	@if [ -z "$(DESTDIR)" ] && [ -L "$(LINKDIR)/zuelose" ] && [ "$$(readlink "$(LINKDIR)/zuelose")" = "$(BINDIR)/zuelose" ]; then \
		rm -f "$(LINKDIR)/zuelose" || echo "warning: run sudo make uninstall BINDIR=$(BINDIR) to remove $(LINKDIR)/zuelose"; \
	fi

clean:
	rm -f "$(BINARY)"
