#!/usr/bin/env bash
# Lint the workflows and the committed shell around them.
#
# Two tools, both expected on PATH (CI installs pinned, checksum-verified
# copies; locally `brew install actionlint shellcheck` is enough):
#
#   actionlint  catches expression/context mistakes in the workflow YAML
#               itself: inputs on a push event, a typo in `needs`, a step
#               output that was never written. Those used to wait for a tag.
#   The shell linter (shellcheck) covers two things: every committed *.sh
#   under .github/scripts, and — through actionlint's integration, which is
#   on whenever it is on PATH — the `run:` blocks inside the workflows.
#   That integration is lossy around ${{ }} expressions, so actionlint
#   substitutes them before checking.
#
# Makefile recipes and Dockerfile RUN lines are deliberately out of scope:
# they are not committed shell files, and linting them needs an extractor
# fragile enough to become its own source of false failures.
#
# Usage: lint-workflows.sh [workflow.yml ...]
# With no arguments it lints .github/workflows/*.yml.
set -euo pipefail

missing=0
for tool in actionlint shellcheck; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    echo "lint-workflows: $tool is not on PATH" >&2
    missing=1
  fi
done
if [ "$missing" -ne 0 ]; then
  echo "install pinned versions in CI, or run: brew install actionlint shellcheck" >&2
  exit 1
fi

# Run from the repo root regardless of where the caller stands, so the
# default workflow glob and the script glob resolve the same way locally
# and in CI.
cd "$(cd "$(dirname "$0")/../.." && pwd)"

if [ "$#" -gt 0 ]; then
  workflows=("$@")
else
  workflows=(.github/workflows/*.yml)
fi

echo "actionlint $(actionlint -version | head -1)"
echo "shellcheck $(shellcheck --version | grep -m1 '^version:')"
# No -shellcheck= flag: the integration stays on so `run:` blocks are linted.
actionlint "${workflows[@]}"

# Committed shell: the scripts the workflows call. Prune vendored and built
# trees so a stray copy under web/ or dist/ is never linted as ours.
# Portable (no mapfile): macOS ships bash 3.2, CI ships bash 5, and one
# script has to run unchanged in both.
scripts=()
while IFS= read -r script; do
  scripts+=("$script")
done < <(find .github -name '*.sh' -type f | sort)
if [ "${#scripts[@]}" -gt 0 ]; then
  shellcheck "${scripts[@]}"
  echo "shellcheck: ${#scripts[@]} committed script(s) clean"
fi
