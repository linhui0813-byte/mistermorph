# Public source verification

This independent branch contains only the workflow and a pinned public revision in `source.sha`. Update the pin to test another public commit in this fork. A push to `ci/hui-verify` runs only the public backend and web Console checks on hosted Linux runners. macOS builds and desktop tests run separately in a local, isolated environment against the same pinned public source. A green workflow does not cover those tests. No private overlays, release credentials, deployment steps or release artifacts. Passing these checks is not production authorization. Do not merge this branch into the source branches.

The Console job also applies a test-only correction to the pinned popup test. It scans the same view range in batches without advancing the test clock. The full suite still runs. The application source is unchanged.
