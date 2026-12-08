#!/usr/bin/env bash
# Build, test and package ordos-board.
set -euo pipefail

here="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
platforms="linux-amd64 linux-arm64 darwin-arm64"

usage() {
	cat <<'TEXT'
Usage: ./run.sh <command> [arguments]

  build [dev|prod] [--platform PLATFORM] [--version VERSION]
                  build the server; prod embeds the interface and packages
                  the result (default: prod)
  package [--platform PLATFORM] [--version VERSION]
                  package an existing production build
  design-system <sync [PATH | --ref REF]|check>
                  copy Sienna into design-system/, or check that copy
  serve DIRECTORY build and start a board whose working directory holds
                  config.yaml, secrets.yaml and data/
  test [LEVEL]    check formatting, vet, and run tests with the race detector
  cover [LEVEL]   run the same checks and report test coverage
  ui [SCRIPT]     run the interface checks, or one of its npm scripts

Test levels: unit, integration, or both by default.
Platforms: linux-amd64, linux-arm64, darwin-arm64; the default is this host.
Without a version, builds use the commit hash, with -dirty for local changes.
TEXT
}

runChecks() {
	cd "$here"
	# gofmt -l succeeds even when it lists unformatted files; check its output.
	unformatted="$(gofmt -l cmd internal)"
	if [ -n "$unformatted" ]; then
		echo "files requiring gofmt:" >&2
		echo "$unformatted" >&2
		exit 1
	fi
	go vet -tags integration ./...
	go test -race "$@" ./...
}

integrationTests() {
	cd "$here"
	# An empty match set is valid here. The caller reports it explicitly.
	grep -rl '^//go:build integration' --include='*_test.go' cmd internal 2>/dev/null |
		xargs grep -h '^func Test' 2>/dev/null |
		sed -n 's/^func \(Test[A-Za-z0-9_]*\)(t \*testing\.T).*/\1/p' |
		sort -u |
		paste -sd'|' - ||
		true
}

runTests() {
	local level="$1"
	shift
	case "$level" in
	unit) runChecks "$@" ;;
	integration)
		local pattern
		pattern="$(integrationTests || true)"
		if [ -z "$pattern" ]; then
			echo "no tests with the integration tag" >&2
			exit 1
		fi
		runChecks -tags integration -run "^($pattern)\$" "$@"
		;;
	all) runChecks -tags integration "$@" ;;
	*) echo "test level must be unit, integration or all" >&2; exit 1 ;;
	esac
}

# Prints the version embedded in builds: ORDOS_BOARD_VERSION, else the commit.
buildVersion() {
	local version="${ORDOS_BOARD_VERSION:-}"
	if [ -z "$version" ]; then
		version="$(git -C "$here" rev-parse --short HEAD 2>/dev/null || echo dev)"
		if [ -n "$(git -C "$here" status --porcelain 2>/dev/null)" ]; then version="$version-dirty"; fi
	fi
	[[ "$version" =~ ^[A-Za-z0-9][A-Za-z0-9.+_-]*$ ]] || { echo "invalid version: $version" >&2; return 1; }
	printf '%s\n' "$version"
}

installInterface() {
	[ -d "$here/ui/node_modules" ] || npm --prefix "$here/ui" ci --no-audit --no-fund
}

build() {
	local mode=prod platform version tags=""
	platform="$(go env GOOS)-$(go env GOARCH)"
	case "${1:-}" in dev | prod) mode="$1"; shift ;; esac
	while [ "$#" -gt 0 ]; do
		case "$1" in
		--platform | --version)
			[ "$#" -ge 2 ] || { echo "$1 requires a value" >&2; exit 1; }
			if [ "$1" = --platform ]; then platform="$2"; else export ORDOS_BOARD_VERSION="$2"; fi
			shift 2
			;;
		*) echo "unknown build argument: $1" >&2; exit 1 ;;
		esac
	done
	case " $platforms " in *" $platform "*) ;; *) echo "unsupported platform: $platform" >&2; exit 1 ;; esac
	version="$(buildVersion)"
	if [ "$mode" = prod ]; then
		npm --prefix "$here/ui" ci --no-audit --no-fund
		ORDOS_BOARD_VERSION="$version" npm --prefix "$here/ui" run build
		rm -rf "$here/internal/pages/dist"
		cp -R "$here/build/ordos-board/dist" "$here/internal/pages/dist"
		tags=ui
	fi
	local bin="$here/build/$platform/ordos-board/bin"
	mkdir -p "$bin"
	(cd "$here" && CGO_ENABLED=0 GOOS="${platform%-*}" GOARCH="${platform##*-}" \
		go build -ldflags "-X main.version=$version" -tags "$tags" -o "$bin/ordos-board" ./cmd/ordos-board)
	printf '%s\n' "$version" >"$bin/../VERSION"
	if [ "$mode" = prod ]; then python3 "$here/tools/package.py" --platform "$platform" --version "$version"; fi
}

serve() {
	local directory="${1:-}"
	if [ -z "$directory" ]; then
		echo "serve needs a working directory" >&2
		exit 1
	fi
	directory="$(cd -- "$directory" && pwd)"
	build dev
	cd "$directory"
	exec "$here/build/$(go env GOOS)-$(go env GOARCH)/ordos-board/bin/ordos-board"
}

cover() {
	runTests "${1:-all}" -coverprofile="$here/coverage.out"
	go tool cover -func="$here/coverage.out" | tail -1
}

command="${1:-}"
shift || true
case "$command" in
build) build "$@" ;;
package) exec python3 "$here/tools/package.py" "$@" ;;
design-system) exec "$here/tools/design-system.sh" "$@" ;;
serve) serve "$@" ;;
test) runTests "${1:-all}" "${@:2}" ;;
cover) cover "$@" ;;
ui)
	installInterface
	if [ "$#" = 0 ]; then
		npm --prefix "$here/ui" run types
		npm --prefix "$here/ui" test
	else
		exec npm --prefix "$here/ui" run "$1" -- "${@:2}"
	fi
	;;
"" | -h | --help | help) usage ;;
*)
	echo "unknown command: $command" >&2
	usage >&2
	exit 1
	;;
esac
