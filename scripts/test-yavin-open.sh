#!/usr/bin/env bash
set -euo pipefail

environment=test
if [[ ${1:-} == --prod ]]; then
    environment=prod
    shift
fi

state=open
value=2
if [[ ${1:-} == --resolved ]]; then
    state=resolved
    value=6
    shift
fi

if [[ $# -ne 1 || ! ${1:-} =~ ^REQ[0-9]+$ ]]; then
    printf 'Usage: %s [--prod] [--resolved] REQ_NUMBER (disposable request)\n' "$0" >&2
    exit 2
fi

cd -- "$(dirname -- "$0")/.."
args=(--env "$environment" -r "$1" -s "$state" --comments 'Yavin state test')

printf 'Sending string state "%s" (%s) to %s in %s.\n' "$value" "$state" "$1" "$environment"
go run . "${args[@]}"
printf 'Check the resulting state in UW Connect (%s).\n' "$environment"
