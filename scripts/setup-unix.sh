#!/usr/bin/env bash
# dawgbets setup for macOS and Linux.
#
# Gets the code from GitHub (or updates it), checks it, builds dawg,
# downloads Betfair's free price files and loads them. Safe to run again.
# Needs Git and Go 1.24 or newer already installed.
#
#   bash setup-unix.sh [folder] [--kash]
set -euo pipefail

DIR="$HOME/dawgbets"
KASH=""
for arg in "$@"; do
  case "$arg" in
    --kash) KASH="-kash" ;;
    *) DIR="$arg" ;;
  esac
done
REPO="https://github.com/Jortboy3000/dawgbets.git"

step() { printf '\n== %s\n' "$1"; }

step "Checking Git and Go"
command -v git >/dev/null || { echo "Git isn't installed: get it from https://git-scm.com/downloads"; exit 1; }
command -v go >/dev/null || { echo "Go isn't installed: get it from https://go.dev/dl/"; exit 1; }
ver="$(go env GOVERSION)"; ver="${ver#go}"
major="${ver%%.*}"; rest="${ver#*.}"; minor="${rest%%[!0-9]*}"
if [ "$major" -lt 1 ] || { [ "$major" -eq 1 ] && [ "$minor" -lt 24 ]; }; then
  echo "Go $ver is too old; dawgbets needs 1.24 or newer: https://go.dev/dl/"; exit 1
fi
echo "Go $ver is new enough."

step "Getting the code into $DIR"
if [ -d "$DIR/.git" ]; then
  git -C "$DIR" pull --ff-only
elif [ -e "$DIR" ]; then
  echo "$DIR exists but isn't a copy of the repo. Move it or pass another folder."; exit 1
else
  git clone "$REPO" "$DIR"
fi
cd "$DIR"

step "Checking the code (tests)"
go test ./...

step "Building dawg"
go build -o dawg ./cmd/dawg

step "Downloading Betfair's free price files"
./dawg fetch $KASH

step "Loading the races"
./dawg load

step "Scoring the market (NSW and VIC)"
./dawg baseline -states NSW,VIC

mkdir -p data/stream
step "Done"
echo "dawgbets is set up in $DIR"
echo "Next: put a Betfair historical data .tar in $DIR/data/stream and run ./dawg moves"
