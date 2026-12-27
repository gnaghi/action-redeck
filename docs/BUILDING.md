# Building

| Part | Needs |
|---|---|
| engine and daemon | Go 1.25 or newer, Linux on x86-64 |
| Android app | Flutter 3.44, the Android SDK, a JDK 17 or newer |
| Decky plugin | Node.js 20 or newer, pnpm 9, Python 3 |

## Daemon

```sh
go vet ./...
go test ./...
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o dist/redeck ./cmd/redeck
```

The binary is static and runs as it is on SteamOS.

`redeck selftest` checks the engine against a small program of its own, without
a game.

### Tests that watch memory

Making a cheat uses hardware watchpoints. Where users may not use them
(`kernel.perf_event_paranoid` above 2, as on Debian), these tests are skipped.
They can run in a small virtual machine, which changes nothing on the computer:

```sh
scripts/test-vm.sh ./internal/memory/watch  -test.run Watcher
scripts/test-vm.sh ./internal/daemon/server -test.run "'MakeCheat|Neighbour'"
```

It needs QEMU, `/dev/kvm`, `busybox`, `setpriv` and `cpio`. `RACE=1` looks for
data races.

### Generated code

In `internal/memory/scanner`, `relative_kernels.go` and `scan_float*_*.go` are
written by the programs of `gen/`. After a change there:

```sh
go generate ./internal/memory/scanner/...
git diff --exit-code internal/memory/scanner
```

## Android app

```sh
cd mobile
flutter pub get
flutter analyze
flutter test
flutter build apk --release --target-platform android-arm64 --split-per-abi
```

The file is
`build/app/outputs/flutter-apk/app-arm64-v8a-release.apk`. Always keep
`--split-per-abi`: it adds 2000 to the version code, and Android refuses to
install a lower one over a higher one.

Flutter writes the path of the source folder in the app. For a file you give to
others, build from a folder whose path tells nothing about you, such as
`/var/tmp/action-redeck`.

Texts are in `lib/l10n/app_en.arb` and `app_fr.arb`; the Dart files next to them
are written by `flutter gen-l10n`.

### Signing

Without configuration, a release is signed with the debug key, and Gradle says
so. To use a key of your own:

```sh
mkdir -p ~/.config/redeck
keytool -genkeypair -v -keystore ~/.config/redeck/android-release.jks \
        -alias redeck -keyalg RSA -keysize 4096 -validity 10000
cp android/key.properties.example ~/.config/redeck/key.properties
chmod 600 ~/.config/redeck/key.properties ~/.config/redeck/android-release.jks
```

then fill in `key.properties`. `REDECK_KEY_PROPERTIES` names another file. Keep a
copy of the key somewhere safe: without it, no update can be installed over an
existing app. Never commit it.

## Decky plugin

```sh
cd decky
pnpm install --frozen-lockfile
pnpm run build
cd ..
scripts/package-decky.sh
python3 -m unittest discover -s decky/tests
```

The result is `dist/redeck-decky-<version>.zip`. It contains the daemon, built at
the same time. To test the archive itself:

```sh
REDECK_DECKY_ZIP=$PWD/dist/redeck-decky-<version>.zip \
        python3 -m unittest discover -s decky/tests
```

## Logo

The sources are `logo.svg` and `icon.svg`, in `packaging/logo/`. After a change
there, update by hand:

- `mobile/assets/images/logo.png`, 1200 x 720;
- the `ic_launcher*.png` files of `mobile/android/app/src/main/res/mipmap-*`;
- `decky/src/Logo.tsx`, which draws the same shapes.

## Versions

| Part | Where |
|---|---|
| daemon | `REDECK_VERSION` when packaging, else the commit |
| app | `version` in `mobile/pubspec.yaml`; the number after `+` must grow |
| plugin | `version` in `decky/package.json` |

The app and the daemon need not have the same version: see
[capabilities](API.md#service-and-capabilities).
