#!/bin/sh
set -eu

root=$(git rev-parse --show-toplevel)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT HUP INT TERM
git init -q "$tmp/repo"
cd "$tmp/repo"
git config user.name Test
git config user.email test@example.com
git -c core.hooksPath=/dev/null commit -q --allow-empty -m initial
mkdir .githooks
cp "$root/.githooks/pre-commit" .githooks/pre-commit

printf 'package main\n\nfunc main() {}\n' > 'valid file.go'
git add 'valid file.go'
printf 'package main\nfunc main( ) { }\n' > 'valid file.go'
.githooks/pre-commit > "$tmp/output" 2>&1
[ "$(git show ':valid file.go')" = "$(printf 'package main\n\nfunc main() {}')" ]
[ "$(cat 'valid file.go')" = "$(printf 'package main\nfunc main( ) { }')" ]

git add 'valid file.go'
if .githooks/pre-commit > "$tmp/output" 2>&1; then
  echo 'unformatted staged Go passed' >&2; exit 1
fi
grep -Fq 'valid file.go' "$tmp/output"
printf 'package main\n\nfunc main() {}\n' > 'valid file.go'
git add 'valid file.go'
printf 'trailing space \n' > whitespace.txt
git add whitespace.txt
if .githooks/pre-commit > "$tmp/output" 2>&1; then
  echo 'staged whitespace passed' >&2; exit 1
fi
git reset -q -- whitespace.txt
rm whitespace.txt
secret="ghp_$(printf 'Z4m91xQa7Bv3N8kY2pT5sRc6Df0HjUeLwGq1')"
for suffix in '' ' '; do
  printf 'token=%s%s\n' "$secret" "$suffix" > secret.txt
  git add secret.txt
  printf 'clean\n' > secret.txt
  if .githooks/pre-commit > "$tmp/output" 2>&1; then
    echo 'staged secret passed' >&2; exit 1
  fi
  if grep -Fq "$secret" "$tmp/output"; then
    echo 'secret was not redacted' >&2; exit 1
  fi
done
echo 'pre-commit staged checks passed'
