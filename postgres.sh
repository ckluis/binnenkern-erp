#!/usr/bin/env bash
# Runs the ERP flows against a disposable local PostgreSQL database.
set -euo pipefail
cd "$(dirname "$0")"
db="bk_erp_test_$(date +%s)_$$"
export PGHOST=127.0.0.1
createdb -w "$db"
trap 'dropdb -w "$db"' EXIT
BK_COMMERCE_DB="postgres://127.0.0.1/$db?sslmode=disable" go test -race -count=1 -run 'TestCommerce' -v .
