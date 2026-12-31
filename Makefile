# The recipes (clean's rm -rf too) name paths relative to the working
# folder, so they run only in magpie's own, known by its go.mod: run from
# another one (make -f path/to/Makefile) they would act there. make -C
# works. go.mod is read relative to the working folder, so a path with
# spaces (or a symlinked Makefile) changes nothing.
ifneq ($(shell sed -n 's/^module //p' go.mod 2>/dev/null),github.com/yetone/magpie)
  $(error run make in magpie's folder (make -C path/to/magpie), not in $(CURDIR))
endif

# A tag may hold $, ( or `, which the shell lines below would run: the
# version keeps only what a version is spelled with.
VERSION ?= $(or $(shell git describe --tags --always --dirty 2>/dev/null | tr -cd 'A-Za-z0-9._+-'),dev)
# HEAPDEPTH: Go keeps every stack its heap profile sampled for good, up to
# 128 frames each; 20 is enough to name who allocated (internal/heaprate).
# It is read before any init and //go:debug doesn't know it, so it goes in
# as the runtime's own default. A GODEBUG the user sets still wins.
HEAPDEPTH = -X runtime.godebugDefault=profstackdepth=20
LDFLAGS  = -s -w $(HEAPDEPTH) -X main.version=$(VERSION)
TAGS     = production
# Tags every build of the binary takes. grpcnotrace: sigstore's Rekor v2
# client links gRPC, whose request tracing (golang.org/x/net/trace) renders
# its /debug pages with html/template. A reachable template Execute calls
# reflect's MethodByName with a name the linker can't know, so it keeps
# every exported method of every type it can reach. Without it (and with
# protobuf v1.36.12) the CLI is about 7.7MB smaller; the GUI's Wails
# bindings still reach such a call. magpie never runs gRPC, and nothing
# serves the /debug pages the tracing registers (lean_test.go).
LEAN     = grpcnotrace
# Android only: Skydive's WebRTC (pion) reads the network interfaces through
# wlynxg/anet there, which names net.zoneCache by go:linkname. Go's linker
# has refused that name since 1.23 unless told not to check, as anet's README
# says to.
ANDROIDLD = -checklinkname=0
TARGETS  = darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64 windows/arm64 android/arm64

# The GUI links the platform webview through cgo, so it is built natively.
# `nogui` builds the terminal-only magpie, which cross-compiles anywhere.
# macOS 12 is the oldest Go (1.25 and later) runs on; Info.plist says so too.
ifeq ($(shell uname -s),Darwin)
  export CGO_CFLAGS  = -mmacosx-version-min=12.0
  export CGO_LDFLAGS = -mmacosx-version-min=12.0
endif
# On Linux, GTK 3 and WebKitGTK 4.1: older distributions have them, where
# Wails' default GTK 4 and WebKitGTK 6 would leave them out.
ifeq ($(shell uname -s),Linux)
  TAGS += gtk3
endif
# Termux uses Android's libc and has no desktop webview. Keep the web UI
# and terminal commands, without linking GTK or Wails.
ifeq ($(shell go env GOOS),android)
  TAGS = nogui
  LDFLAGS += $(ANDROIDLD)
endif

.PHONY: assets-pack conpty-pair build-release build cli install test test-ui app icons release release-cli release-windows release-linux clean dev dev-once

# A release build embeds the UI's files as one zip instead of the tree
# (internal/gui/assets_packed.go): a Windows or Linux download is the raw
# binary, and the scripts, styles and svgs are a quarter of their size packed.
# The zip is not kept in git; every release target makes it first. The JSON
# snapshots a packedassets file embeds as <name>.gz are gzipped beside
# their tree's copy (build/datapack, ~0.9MB). The chat page's zip goes in
# with its text as Zstandard and without the fonts no browser loads beside
# their woff2 (build/chatpack, ~0.6MB).
assets-pack:
	@go run ./build/assetpack internal/gui/assets internal/gui/assets.zip
	@go run ./build/datapack
	@go run ./build/chatpack internal/gateway/chatpage/chat-demo-v0.1.1.zip internal/gateway/chatpage/chat-demo.packed.zip

# The small program a plugin starts tui-helper and mcp-helper as
# (internal/helperexe, MAGPIE_HELPER_EXE), and `magpie mcp memory` and its
# like turn into (internal/mcpearly): those alone, without the app's inits. Built for the system the release is for, just before
# it, and embedded with -tags packedhelper beside its SHA-256.
# -buildvcs=false: the same source at two commits is the same bytes, so
# an update that didn't change the helpers reuses the copy written before.
HELPER = CGO_ENABLED=0 go build $$F -trimpath -buildvcs=false -ldflags="-s -w" -o internal/helperexe/helper.bin ./internal/helperexe/cmd && \
	{ sha256sum internal/helperexe/helper.bin 2>/dev/null || shasum -a 256 internal/helperexe/helper.bin; } | cut -c1-64 > internal/helperexe/helper.sum

# The ConPTY a Windows release carries for Windows before 11 24H2
# (internal/conptypair, #5205): Microsoft's, from nuget.org, checked against its pinned hashes and
# embedded with -tags conptypair.
conpty-pair:
	@go run ./build/conpty

# Every build but the test runs takes Go's runtime with the macOS page
# release of build/darwin/footprint-overlay.sh: with Go's own, heap Go
# gave back stayed in Activity Monitor's Memory on macOS 27. It replaces
# a darwin-only file, so other systems' builds are the same with it.
# overlay-go.sh: the go that takes the overlay, when go.mod's version was
# fetched into the module cache.
OVERLAY = P=$$(sh build/darwin/overlay-go.sh .overlay) || exit 1; export PATH="$$P$$PATH"; [ -z "$$P" ] || unset GOROOT; F=$$(sh build/darwin/footprint-overlay.sh .overlay) || exit 1;

# The desktop app's release builds link the copy of Wails
# build/leandeps.sh makes, through its -modfile ($$M): it leaves out a
# call of reflect that kept every exported method in the app (~9MB on
# Windows and macOS, TestNothingKeepsEveryMethod).
LEANDEPS = M=$$(sh build/leandeps.sh .leandeps) || exit 1;

build:
	$(OVERLAY) go build $$F -tags "$(TAGS) $(LEAN)" -trimpath -ldflags="$(LDFLAGS)" -o magpie .

cli:
	$(OVERLAY) CGO_ENABLED=0 go build $$F -tags "nogui $(LEAN)" -trimpath -ldflags="$(LDFLAGS)" -o magpie .

build-release: assets-pack
	$(OVERLAY) $(LEANDEPS) $(HELPER) && go build $$M $$F -tags "$(TAGS) packedassets packedhelper $(LEAN)" -trimpath -ldflags="$(LDFLAGS)" -o magpie .

install:
	go install -tags "$(TAGS) $(LEAN)" -trimpath -ldflags="$(LDFLAGS)" .

test:
	go vet -tags "$(TAGS)" ./... && go test -tags "$(TAGS)" ./...

# The browser regressions under internal/gui/tests: the real pages in
# Playwright's Chromium and WebKit; see internal/gui/tests/README.md.
UI_TESTS = $(wildcard internal/gui/tests/*.test.cjs)
# Files are independent and run in parallel; 1 diagnoses a flaky one.
UI_TEST_CONCURRENCY ?= 2
# A test that never ends fails after this, and its file's process exits
# with it, browsers and all: one hung file once held a machine's suite
# lock for 8h (#8534). The longest test seen in a whole suite under load
# took ~10 minutes; a test's own timeout option still wins.
UI_TEST_TIMEOUT ?= 1800000

test-ui:
	@test -n "$(UI_TESTS)" || { echo "no GUI tests found under internal/gui/tests" >&2; exit 1; }
	node --test --test-concurrency=$(UI_TEST_CONCURRENCY) --test-timeout=$(UI_TEST_TIMEOUT) --test-force-exit $(UI_TESTS)

# macOS bundle: menu bar app with no Dock icon (LSUIElement). With
# SKYDIVE_APP=1 it has Skydive's engine in it as an app of its own, which a
# signed magpie then starts in place of itself (skydive.OwnApp). Sign that
# one first, with build/darwin/skydive/skydive.entitlements.
SKYDIVE  = "magpie.app/Contents/Helpers/magpie Skydive.app"
app: build-release
	@rm -rf magpie.app
	@mkdir -p magpie.app/Contents/MacOS magpie.app/Contents/Resources
	@cp magpie magpie.app/Contents/MacOS/magpie
	@cp build/darwin/magpie.icns magpie.app/Contents/Resources/magpie.icns
	@cp build/darwin/Assets.car magpie.app/Contents/Resources/Assets.car
	@cp THIRD_PARTY_NOTICES magpie.app/Contents/Resources/THIRD_PARTY_NOTICES
	@sed 's/@VERSION@/$(VERSION)/' build/darwin/Info.plist > magpie.app/Contents/Info.plist
ifdef SKYDIVE_APP
	@mkdir -p $(SKYDIVE)/Contents/MacOS $(SKYDIVE)/Contents/Resources
	$(OVERLAY) go build $$F -trimpath -ldflags="-s -w" -o $(SKYDIVE)/Contents/MacOS/magpie-skydive ./internal/skydive/app
	@cp build/darwin/magpie.icns $(SKYDIVE)/Contents/Resources/magpie.icns
	@sed 's/@VERSION@/$(VERSION)/' build/darwin/skydive/Info.plist > $(SKYDIVE)/Contents/Info.plist
endif
	@echo "  magpie.app"

icons:
	@go run build/icon/gen.go tray internal/gui/tray.png
	@go run build/icon/gen.go tray-flap internal/gui/trayflap
	@go run build/icon/gen.go tray-loop internal/gui/trayloop
	@go run build/icon/gen.go tray-linux internal/gui/traylinux
	@# Windows draws an app's icon to the edges of its square: the exe's
	@# icon group (build/windows/winres.json) and the tray's .ico
	@for s in 16 20 24 32 40 48 64 128 256; do \
		go run build/icon/gen.go win $$s build/windows/icon-$$s.png; \
	done
	@go run build/icon/gen.go win-ico internal/gui/icon-windows.ico
	@go run build/icon/gen.go app 1024 internal/gui/icon-1024.png
	@go run build/icon/gen.go app 256 internal/gui/icon-256.png
	@rm -rf build/darwin/magpie.iconset && mkdir -p build/darwin/magpie.iconset
	@for s in 16 32 128 256 512; do \
		go run build/icon/gen.go app $$s build/darwin/magpie.iconset/icon_$${s}x$${s}.png; \
		go run build/icon/gen.go app $$((s*2)) build/darwin/magpie.iconset/icon_$${s}x$${s}@2x.png; \
	done
	@iconutil -c icns build/darwin/magpie.iconset -o build/darwin/magpie.icns && rm -rf build/darwin/magpie.iconset
	@# macOS 26 draws the Dock icon from AppIcon.icon (Xcode 26's actool) in every icon
	@# style: light, dark, and clear or tinted, where the bird's luminance takes the tint;
	@# the compiled Assets.car is kept in the tree so a release needn't have it
	@go run build/icon/gen.go glyph 1024 build/darwin/AppIcon.icon/Assets/magpie.png
	@rm -rf build/darwin/actool && mkdir -p build/darwin/actool
	@xcrun actool build/darwin/AppIcon.icon --compile build/darwin/actool --platform macosx \
		--minimum-deployment-target 11.0 --app-icon AppIcon --output-partial-info-plist build/darwin/actool/partial.plist >/dev/null
	@mv build/darwin/actool/Assets.car build/darwin/Assets.car && rm -rf build/darwin/actool

release: clean build-release
	@mkdir -p dist
	@cp magpie dist/magpie-$(shell go env GOOS)-$(shell go env GOARCH)
	@$(MAKE) --no-print-directory release-cli

release-cli: assets-pack conpty-pair
	@mkdir -p dist
	@$(OVERLAY) for t in $(TARGETS); do \
		os=$${t%/*}; arch=$${t#*/}; ext=""; [ $$os = windows ] && ext=.exe; \
		echo "  $$os/$$arch (cli)"; \
		ld=""; [ $$os = android ] && ld="$(ANDROIDLD)"; \
		ht=""; if [ $$os = darwin ] || [ $$os = linux ]; then GOOS=$$os GOARCH=$$arch $(HELPER) || exit 1; ht=packedhelper; fi; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch go build $$F -tags "nogui packedassets conptypair $$ht $(LEAN)" -trimpath -ldflags="$(LDFLAGS) $$ld" -o dist/magpie-cli-$$os-$$arch$$ext . || exit 1; \
	done

# The desktop app for Windows: the system WebView2 needs no cgo, so both
# arches cross-compile. Linked as a GUI program (no console window), with
# the icon, version and a DPI-aware manifest from build/windows. It carries
# magpie.com, the console program a terminal runs for `magpie` and waits
# for, which it writes beside itself (internal/update/com.go, #3737).
# The launcher is built without the commit stamped in (-buildvcs=false):
# magpie.com is written again whenever its bytes differ, and with the
# commit in them every release wrote a new one though the launcher was the
# same (TestLauncherSameAtEveryCommit).
WINVER = $(shell echo $(VERSION) | sed -E 's/^v//; s/[^0-9.].*//')
release-windows: assets-pack conpty-pair
	@mkdir -p dist
	@go run github.com/tc-hib/go-winres@v0.3.3 make --in build/windows/winres.json --arch amd64,arm64 --out rsrc \
		--file-version "$(or $(WINVER),0.0.0)" --product-version "$(or $(WINVER),0.0.0)"
	@$(LEANDEPS) for arch in amd64 arm64; do \
		echo "  windows/$$arch (app)"; \
		CGO_ENABLED=0 GOOS=windows GOARCH=$$arch go build -trimpath -buildvcs=false -ldflags="-s -w" -o internal/update/launcher-$$arch.com ./internal/update/launcher || exit 1; \
		CGO_ENABLED=0 GOOS=windows GOARCH=$$arch go build $$M -tags production,comlauncher,packedassets,conptypair,$(LEAN) -trimpath -ldflags="$(LDFLAGS) -H windowsgui" -o dist/magpie-windows-$$arch.exe . || exit 1; \
	done; rm -f rsrc_windows_*.syso internal/update/launcher-*.com

# The desktop app for Linux links GTK 3 and WebKitGTK 4.1 through cgo, so it
# is built natively, one arch per machine.
release-linux: assets-pack
	@mkdir -p dist
	@echo "  linux/$(shell go env GOARCH) (app)"
	@$(LEANDEPS) $(HELPER) && go build $$M -tags "$(TAGS) packedassets packedhelper $(LEAN)" -trimpath -ldflags="$(LDFLAGS)" -o dist/magpie-linux-$(shell go env GOARCH) .

clean:
	rm -rf magpie magpie.exe magpie.app dist .overlay .leandeps internal/gui/assets.zip internal/*/*.json.gz internal/gateway/chatpage/chat-demo.packed.zip rsrc_windows_*.syso internal/update/launcher-*.com internal/conptypair/amd64 internal/conptypair/arm64 internal/helperexe/helper.bin internal/helperexe/helper.sum

# Development: the UI is served from internal/gui/assets and the window
# reloads itself when a file there is saved. With fswatch installed, the
# windows stay up and a Go change rebuilds and restarts only the backend
# behind them (build/dev.sh); without it, dev-once runs the app as one
# process. Uses its own ports so a running magpie keeps serving the agents.
DEV_ADDR ?= 127.0.0.1:3426
DEV_UI ?= 127.0.0.1:3427
DEV_BACKEND ?= 127.0.0.1:3428
DEV_CONTROL ?= 127.0.0.1:3429
dev:
	@if command -v fswatch >/dev/null; then \
	  MAGPIE_ADDR=$(DEV_ADDR) MAGPIE_DEV_UI=$(DEV_UI) MAGPIE_DEV_BACKEND=$(DEV_BACKEND) MAGPIE_DEV_CONTROL=$(DEV_CONTROL) build/dev.sh; \
	else $(MAKE) --no-print-directory dev-once; fi

dev-once:
	@go build -tags dev -o magpie-dev . && echo "  magpie-dev · UI from internal/gui/assets, reload on save · gateway $(DEV_ADDR)"
	@MAGPIE_ADDR=$(DEV_ADDR) MAGPIE_DEV_UI=$(DEV_UI) ./magpie-dev app
