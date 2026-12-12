#!/bin/sh
set -eu

case "$#:${1-}" in
    0:) prefix=/usr/local ;;
    1:--user) prefix=${HOME:?HOME is required for --user}/.local ;;
    *) printf 'Usage: sh %s [--user]\n' "$0" >&2; exit 1 ;;
esac

payload_line=$(awk '/^# KYROTERM_ARCHIVE_FOLLOWS$/ { print NR + 1; exit }' "$0")
if [ -z "$payload_line" ] || [ "$(uname -s)" != Linux ] || [ "$(uname -m)" != x86_64 ]; then
    echo 'This installer requires a Linux x86-64 system and a bundled archive.' >&2
    exit 1
fi

bindir=$prefix/bin
mkdir -p -- "$bindir"
staged=$(mktemp -d "$bindir/.kyroterm.XXXXXX")
trap 'rm -rf -- "$staged"' EXIT
trap 'exit 1' HUP INT TERM
tail -n "+$payload_line" -- "$0" > "$staged/payload.tar.gz"
for file in kyroterm libghostty-vt.so KyroTerm-LICENSE.txt Ghostty-LICENSE.txt; do
    if ! tar -xOzf "$staged/payload.tar.gz" -- "$file" > "$staged/$file" || [ ! -s "$staged/$file" ]; then
        printf 'Installer payload is missing or damaged: %s\n' "$file" >&2
        exit 1
    fi
done
chmod 0755 "$staged/kyroterm"
chmod 0644 "$staged/libghostty-vt.so"
install -Dm0644 -T -- "$staged/Ghostty-LICENSE.txt" "$prefix/share/doc/kyroterm/Ghostty-LICENSE.txt"
install -Dm0644 -T -- "$staged/KyroTerm-LICENSE.txt" "$prefix/share/doc/kyroterm/KyroTerm-LICENSE.txt"
mv -fT -- "$staged/libghostty-vt.so" "$bindir/libghostty-vt.so"
mv -fT -- "$staged/kyroterm" "$bindir/kyroterm"
printf 'Installed KyroTerm to %s\n' "$bindir/kyroterm"
exit 0
# KYROTERM_ARCHIVE_FOLLOWS
