#!/usr/bin/env python3
"""Write the artifact verification step of release.yml out as a shell script.

The step stays inline in the workflow so a release does not depend on a helper
file being present at the tag being released. This copies it out unchanged,
which is what lets CI run the same bytes a dry run would run.
"""

import pathlib
import sys

import yaml

STEP_NAME = "Verify the artifacts a publish would upload"
REPO_ROOT = pathlib.Path(__file__).resolve().parents[2]
WORKFLOW = REPO_ROOT / ".github/workflows/release.yml"


def main() -> int:
    destination = pathlib.Path(sys.argv[1] if len(sys.argv) > 1 else "/dev/stdout")
    workflow = yaml.safe_load(WORKFLOW.read_text())
    steps = workflow["jobs"]["release"]["steps"]
    script = next((step["run"] for step in steps if step.get("name") == STEP_NAME), None)
    if script is None:
        print(f"no step named {STEP_NAME!r} in {WORKFLOW}", file=sys.stderr)
        return 1
    destination.write_text(script)
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
