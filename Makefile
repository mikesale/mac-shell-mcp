BINARY := mac-shell-mcp
PREFIX := /usr/local
BINDIR := $(PREFIX)/bin

.PHONY: build install uninstall test

build:
	go build -o $(BINARY) .

# `install` and `uninstall` may need root depending on how /usr/local
# is set up on this Mac. If you get permission denied, re-run with sudo.
install: build
	install -d $(BINDIR)
	install -m 0755 $(BINARY) $(BINDIR)/$(BINARY)

uninstall:
	rm -f $(BINDIR)/$(BINARY)

test:
	go test ./...
