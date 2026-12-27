# Public source verification

This independent branch contains only the workflow and a pinned public revision in `source.sha`. Update the pin to test another public commit in this fork. A push to `ci/hui-verify` runs the backend, web Console and macOS shell checks on hosted runners. No private overlays, release credentials, deployment steps or release artifacts. Passing these checks is not production authorization. Do not merge this branch into the source branches.
