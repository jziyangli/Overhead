# Contributing to Overhead

Use `main` for small tested changes. For substantial work, create a short-lived branch from current `main` and open a pull request. External contributors can use forks. Include regression tests and explain how you verified the change. Keep unrelated changes separate.

Fetch before starting and before pushing. If someone else has advanced `main`, integrate their changes, resolve conflicts and rerun the affected tests. Never force-push shared history. Keep the original authorship of work you integrate.

## Commit messages

Describe one change in each commit. Titles like `fix(engine): preserve encounters after resume` and `feat(history): filter flights by date` help with review. Plain-language messages are welcome. For squash merges, describe the combined change in the pull request title and summary.

## Preparing a release

1. Wait for the maintainer to request a release. Use a successful build of the intended `main` commit. Download its `release-review-<commit>` artifact from Actions. It includes every reachable commit since the highest published stable version and the net file changes. Before the first published release it includes all history and the file inventory. Draft releases and unpublished tags do not reset the comparison.
2. Review the actual diff and merged pull requests, including direct pushes, manual commits and squash merges. Check ambiguous titles, reversions and breaking changes. Credit contributors in the notes. Avoid listing reverted features or counting both a merge and its commits as separate features.
3. Choose the highest applicable change across all contributors. Use patch for fixes and compatible performance improvements, minor for compatible features and major for incompatible changes. Documentation or tests alone usually need no release. Check any version already changed by a contributor and avoid incrementing twice. Never reuse a distributed installer version for changed code.
4. Update the app project version and user-facing release notes together. Verify the exact candidate on `main`. If new changes land, review them before including them. Push the matching version tag on the reviewed commit to build the draft. Complete Windows acceptance checks and obtain publication approval before publishing.
