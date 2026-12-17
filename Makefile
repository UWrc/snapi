BINDIR ?= /usr/local/sbin

.PHONY: build install

build:
	go build -buildvcs=false -o snapi .

install: build
	install -d "$(DESTDIR)$(BINDIR)"
	install -m 755 snapi "$(DESTDIR)$(BINDIR)/snapi"
