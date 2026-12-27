# Quava desktop app (Wails v3: Go backend + Vite/TypeScript frontend).
#
#   make build      frontend + binary -> build/quava-gui
#   make windows    frontend + build/quava-gui.exe, also from Linux (needs the wails3 CLI)
#   make dev        live-reloading development build (needs the wails3 CLI)
#   make bindings   regenerate frontend/bindings after changing a Go service
#   make install    install quava-gui, its icon and launcher entry for this user
#
# The app uses the GTK3 + WebKitGTK 4.1 backend (`gtk3` build tag): it is
# packaged on every current distro (Fedora: webkit2gtk4.1-devel gtk3-devel,
# Debian/Ubuntu: libwebkit2gtk-4.1-dev libgtk-3-dev). Dropping the tag builds
# against GTK4 + WebKitGTK 6.0 instead.

TARGET    := build/quava-gui
TAGS      ?= gtk3
GO_TAGS   := $(TAGS),production
WAILS3    ?= wails3
# Version shown in the .exe properties; numbers only, e.g. VERSION=0.1.8.
VERSION   ?= 0.0.0
WIN_ARCH  ?= amd64

GO_SOURCES       := $(wildcard *.go) go.mod go.sum
FRONTEND_SOURCES := $(shell find frontend/src frontend/bindings -type f) frontend/index.html frontend/package.json frontend/vite.config.ts

.PHONY: all build windows frontend bindings dev run test lint clean install uninstall

all: build

build: $(TARGET)

$(TARGET): frontend/dist/index.html $(GO_SOURCES) res/icon.png res/io.quava.Desktop.svg
	mkdir -p $(dir $@)
	go build -tags $(GO_TAGS) -trimpath -buildvcs=false -ldflags="-w -s" -o $@ .

# Go links in any .syso in the package folder; the name limits it to Windows builds.
windows: frontend/dist/index.html
	mkdir -p build
	$(WAILS3) generate icons -input res/icon.png -sizes "192,128,64,48,32,16" -windowsfilename build/icon.ico -macfilename ""
	sed 's/0\.0\.0/$(VERSION)/' res/windows/info.json > build/info.json
	$(WAILS3) generate syso -arch $(WIN_ARCH) -icon build/icon.ico -manifest res/windows/app.manifest -info build/info.json -out rsrc_windows_$(WIN_ARCH).syso
	GOOS=windows GOARCH=$(WIN_ARCH) CGO_ENABLED=0 go build -tags production -trimpath -buildvcs=false -ldflags="-w -s -H windowsgui" -o build/quava-gui.exe .

frontend: frontend/dist/index.html

frontend/node_modules/.package-lock.json: frontend/package.json frontend/package-lock.json
	cd frontend && npm ci --no-audit --no-fund

frontend/dist/index.html: frontend/node_modules/.package-lock.json $(FRONTEND_SOURCES)
	cd frontend && npm run build

bindings:
	$(WAILS3) generate bindings -f '-tags $(TAGS)' -clean=true -ts -d frontend/bindings

dev: frontend/node_modules/.package-lock.json
	$(WAILS3) dev -config build-config.yml -port 9245

run: build
	./$(TARGET)

test:
	go test -tags $(TAGS) ./...
	cd frontend && npm run typecheck

clean:
	rm -rf build frontend/dist *.syso

# Installed as quava-gui because `quava` is already the command-line tool.
# The launcher's Exec gets the full path: GNOME hides launchers whose program
# isn't on its own PATH, which usually lacks ~/.local/bin.
install: build
	install -Dm755 $(TARGET) "$(HOME)/.local/bin/quava-gui"
	install -Dm644 res/icon.png "$(HOME)/.local/share/icons/hicolor/192x192/apps/io.quava.Desktop.png"
	install -Dm644 res/io.quava.Desktop.svg "$(HOME)/.local/share/icons/hicolor/scalable/apps/io.quava.Desktop.svg"
	sed 's|^Exec=quava-gui$$|Exec=$(HOME)/.local/bin/quava-gui|' res/io.quava.Desktop.desktop \
		| install -Dm644 /dev/stdin "$(HOME)/.local/share/applications/io.quava.Desktop.desktop"
	-gtk-update-icon-cache -q -t "$(HOME)/.local/share/icons/hicolor"
	-update-desktop-database -q "$(HOME)/.local/share/applications"
	@echo "Installed Quava. Launch it from your app menu or run quava-gui."

uninstall:
	rm -f "$(HOME)/.local/bin/quava-gui" \
		"$(HOME)/.local/share/icons/hicolor/192x192/apps/io.quava.Desktop.png" \
		"$(HOME)/.local/share/icons/hicolor/scalable/apps/io.quava.Desktop.svg" \
		"$(HOME)/.local/share/applications/io.quava.Desktop.desktop"
