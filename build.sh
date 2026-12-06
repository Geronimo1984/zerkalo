#!/bin/bash
# Сборка ZERKALO: ZERKALO.app для macOS и ZERKALO.exe для Windows.
# Сборка ограничена двумя потоками, чтобы не загружать компьютер.
set -e
cd "$(dirname "$0")"
export PATH="$HOME/sdk/go/bin:$PATH" GOFLAGS=-p=2
mkdir -p build

echo "Тесты движка"
go test ./internal/...

echo "macOS: ZERKALO.app"
CGO_ENABLED=1 CGO_LDFLAGS="-framework UniformTypeIdentifiers" MACOSX_DEPLOYMENT_TARGET=11.0 \
	go build -tags desktop,production -ldflags "-w -s" -o build/ZERKALO ./desktop
APP="build/ZERKALO.app"
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
mv build/ZERKALO "$APP/Contents/MacOS/ZERKALO"
[ -f assets/icon.icns ] && cp assets/icon.icns "$APP/Contents/Resources/icon.icns"
cat > "$APP/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleName</key><string>ZERKALO</string>
	<key>CFBundleDisplayName</key><string>ZERKALO</string>
	<key>CFBundleIdentifier</key><string>ru.zerkalo.app</string>
	<key>CFBundleVersion</key><string>1.0.1</string>
	<key>CFBundleShortVersionString</key><string>1.0.0</string>
	<key>CFBundleExecutable</key><string>ZERKALO</string>
	<key>CFBundleIconFile</key><string>icon.icns</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>LSMinimumSystemVersion</key><string>11.0</string>
	<key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
PLIST
# Подпись «для себя» (ad-hoc): без неё macOS на Apple Silicon не запустит программу.
codesign --force --deep -s - "$APP" 2>/dev/null || true

echo "Windows: ZERKALO.exe"
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags desktop,production -ldflags "-w -s -H windowsgui" -o build/ZERKALO.exe ./desktop

echo "Готово: $(ls build | tr '\n' ' ')"
