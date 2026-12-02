#!/usr/bin/env bash
set -uo pipefail

project="$(cd "${COCKPIT_PROJECT:-.}" && pwd)"
archive="${COCKPIT_ARCHIVE:-cockpit-run.tar.gz}"
[[ "$archive" = /* ]] || archive="$GITHUB_WORKSPACE/$archive"
out="$RUNNER_TEMP/cockpit-report-$GITHUB_RUN_ID-$GITHUB_RUN_ATTEMPT"
rm -rf "$out"

preexisting=0
if [[ -e "$archive" ]]; then
  preexisting=1
fi

args=(run --project "$project" --out "$out" --archive "$archive")
if [[ -n "${COCKPIT_SUITE:-}" ]]; then
  args+=(--suite "$COCKPIT_SUITE")
fi
if [[ "${COCKPIT_WIRE:-false}" = true ]]; then
  args+=(--wire)
fi
if [[ -n "${COCKPIT_DECLARATION_FILE:-}" ]]; then
  args+=(--declaration "$COCKPIT_DECLARATION_FILE")
fi
cache="$RUNNER_TEMP/cockpit-build-cache"
if [[ "${COCKPIT_BUILD_CACHE:-false}" = true ]]; then
  args+=(--build-cache "$cache")
fi

log="$RUNNER_TEMP/cockpit-run-$GITHUB_RUN_ID-$GITHUB_RUN_ATTEMPT.out"
cockpit "${args[@]}" | tee "$log"
code=${PIPESTATUS[0]}
echo "exit-code=$code" >> "$GITHUB_OUTPUT"

cache_state="" cache_note=""
if [[ "${COCKPIT_BUILD_CACHE:-false}" = true ]]; then
  skipped="$(sed -n 's/^.*build cache skipped: //p' "$log" | head -n 1 | tr -d '\r')"
  dropped="$(sed -n 's/^.*build cache dropped, the old one stays: //p' "$log" | head -n 1 | tr -d '\r')"
  if [[ -n "$skipped" ]]; then
    cache_state=skipped cache_note="The run built without the build cache: $skipped."
  elif [[ -n "$dropped" ]]; then
    cache_state=dropped cache_note="The build cache gate dropped the new cache and kept the old one: $dropped."
  elif grep -q 'build cache gate passed: ' "$log"; then
    cache_state=used
  fi
fi
if [[ -n "$cache_state" ]]; then
  echo "build-cache=$cache_state" >> "$GITHUB_OUTPUT"
fi
if [[ -n "$cache_note" ]]; then
  echo "::warning title=cockpit build cache::${cache_note//%/%25}"
fi
cache_summary() {
  if [[ -n "$cache_note" ]]; then
    printf '\n> [!WARNING]\n> %s\n' "$cache_note" >> "$GITHUB_STEP_SUMMARY"
  fi
}
if [[ "${COCKPIT_BUILD_CACHE:-false}" = true ]] && ! compgen -G "$cache/*.next" > /dev/null; then
  hash="$(cd "$cache" 2>/dev/null && export LC_ALL=C && shopt -s nullglob && indexes=(*/index.json) && ((${#indexes[@]})) && sha256sum "${indexes[@]}" | sha256sum | cut -c1-16)"
  if [[ -n "$hash" ]]; then
    echo "build-cache-hash=$hash" >> "$GITHUB_OUTPUT"
  fi
fi
if [[ "$preexisting" = 0 && -f "$archive" ]]; then
  echo "archive=$archive" >> "$GITHUB_OUTPUT"
fi

summary="$out/summary.json"
if [[ ! -f "$summary" ]]; then
  {
    echo "## cockpit run: no report bundle"
    echo
    echo "The run closed before its suite (exit code $code). The log of the Run the suite step names the stage and its last lines."
  } >> "$GITHUB_STEP_SUMMARY"
  cache_summary
  exit 0
fi

echo "verdict=$(jq -r '.verdict' "$summary")" >> "$GITHUB_OUTPUT"
declaration="${COCKPIT_DECLARATION_FILE:-.cockpit/project.yaml}"
if [[ -f "$out/meta.json" ]]; then
  declaration="$(jq -r '.declaration // ".cockpit/project.yaml"' "$out/meta.json")"
fi
jq -r --arg code "$code" --arg declaration "$declaration" -f "$GITHUB_ACTION_PATH/scripts/action-summary.jq" "$summary" >> "$GITHUB_STEP_SUMMARY"
cache_summary
