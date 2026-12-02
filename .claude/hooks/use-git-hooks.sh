#!/bin/sh
cd "${CLAUDE_PROJECT_DIR:-.}" && git config core.hooksPath .githooks
