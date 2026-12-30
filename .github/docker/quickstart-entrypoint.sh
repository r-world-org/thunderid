#!/bin/bash
# Copyright 2026 The ThunderID Authors
# SPDX-License-Identifier: Apache-2.0

# Entrypoint of the quickstart image. Runs the pack's one-time setup on first start, then starts
# the two planes. Setup is skipped once it has completed, so key material and databases kept on
# a volume mounted at /opt/thunderid-quickstart survive restarts.
#
# Setup is not interactive here. Set ADMIN_USERNAME and ADMIN_PASSWORD to choose the account; a
# password left unset is generated and printed in the container log.

set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"
SETUP_MARKER="${QUICKSTART_SETUP_MARKER:-$SCRIPT_DIR/.quickstart-setup-done}"

if [ ! -f "$SETUP_MARKER" ]; then
    ./setup.sh
fi

exec ./start.sh
