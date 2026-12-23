#!/usr/bin/env bash
# Keeps the English and Brazilian Portuguese docs in step: every doc has its mirror, both link to
# each other near the top, both have the same headings structure and code blocks, and relative
# links point to files that exist.
set -euo pipefail
cd "$(dirname "$0")/.."

docs=(README CONTRIBUTING docs/HOW-IT-WORKS tests/README examples/README)
fail=0
err() { echo "✗ $*"; fail=1; }

shape() { # heading levels in order, then the number of fenced code blocks
  grep -E '^#{1,4} ' "$1" | sed -E 's/^(#+) .*/\1/' | tr '\n' ' '
  echo "| code:$(grep -cE '^```' "$1")"
}

for d in "${docs[@]}"; do
  en="$d.md" pt="$d.pt-BR.md"
  [ -f "$en" ] || { err "$en is missing"; continue; }
  [ -f "$pt" ] || { err "$pt is missing (mirror of $en)"; continue; }
  head -n 3 "$en" | grep -q "$(basename "$pt")" || err "$en: link to $(basename "$pt") in the first lines"
  head -n 3 "$pt" | grep -q "$(basename "$en")" || err "$pt: link to $(basename "$en") in the first lines"
  [ "$(shape "$en")" = "$(shape "$pt")" ] || err "$en and $pt differ in structure:
    en: $(shape "$en")
    pt: $(shape "$pt")"
done

# relative links must exist
broken=$(find . -name '*.md' -not -path './.git/*' -not -path '*/node_modules/*' -not -path './capture/target/*' | while IFS= read -r f; do
  dir=$(dirname "$f")
  grep -oE '\]\([^)#]+' "$f" | sed 's/^](//' | while IFS= read -r link; do
    case "$link" in http*|mailto:*) continue ;; esac
    [ -e "$dir/$link" ] || echo "✗ $f: broken link $link"
  done
done)
if [ -n "$broken" ]; then echo "$broken"; fail=1; fi

[ "$fail" -eq 0 ] && echo "✓ docs in step (${#docs[@]} pairs)"
exit "$fail"
