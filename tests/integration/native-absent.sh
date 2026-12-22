#!/bin/sh
# native-absent.sh — controle da issue #200: o dry-run com um pacote nativo
# ausente exigido por outra ferramenta deve falhar nomeando o pacote fora do
# índice, em vez de completar como se a dependência estivesse satisfeita.
set -eu

DIR=$(CDPATH= cd "$(dirname "$0")" && pwd)
BIN=${DEPENGINE_BIN:-depengine}

set +e
output=$("$BIN" install --dry-run --schema "$DIR/native-absent.toml" 2>&1)
code=$?
set -e
printf "%s\n" "$output"

if [ "$code" -eq 0 ]; then
    echo "native-absent control: dry-run succeeded with a missing native package" >&2
    exit 1
fi
printf "%s\n" "$output" | grep -q "package not found in the current package index" || {
    echo "native-absent control: failure did not name the missing native package" >&2
    exit 1
}
echo "Native-absent control passed."
