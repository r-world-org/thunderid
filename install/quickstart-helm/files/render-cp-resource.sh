#!/bin/sh
# Copyright 2026 The ThunderID Authors
# SPDX-License-Identifier: Apache-2.0
# Offline only: preserve the entire pinned managed resource, including its children.
set -eu
test "$#" -eq 1
origin=${CP_CONSOLE_URL%/console}
case "$origin" in *[!A-Za-z0-9.:/-]*) exit 1 ;; esac
printf '%s\n' "$origin" | grep -Eq '^https://[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?(:[1-9][0-9]{0,4})?$'
test "$CP_CONSOLE_URL" = "$origin/console"
case "$origin" in *:*:*) test "${origin##*:}" -le 65535 ;; esac
expected=c604cbb496be563457cfcd37b3ea8fbffef3b10c6414604ee1cf0d56aefe077d
if command -v sha256sum >/dev/null; then
    digest=$(sha256sum < "$1")
else
    digest=$(shasum -a 256 < "$1")
fi
if [ "${digest%% *}" != "$expected" ]; then
    echo "Unexpected CP resource seed; verify all permissions before updating the pin" >&2
    exit 1
fi
sed "s|^identifier: https://localhost:8095$|identifier: $origin|" "$1"
