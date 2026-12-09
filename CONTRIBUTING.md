# Contributing to Overhead

Use `main` for small tested changes. For substantial work, create a short-lived branch from current `main` and open a pull request. External contributors can use forks. Include regression tests and explain how you verified the change. Keep unrelated changes separate.

Fetch before starting and before pushing. If someone else has advanced `main`, integrate their changes, resolve conflicts and rerun the affected tests. Never force-push shared history. Keep the original authorship of work you integrate.

## Commit messages

Describe one change in each commit. Titles like `fix(engine): preserve encounters after resume` and `feat(history): filter flights by date` help with review. Plain-language messages are welcome. For squash merges, describe the combined change in the pull request title and summary.

## Build on Windows

1. For development, install Visual Studio 2026 (18.0 or later) with MSBuild, WinUI and .NET desktop development, a Windows SDK, a .NET SDK capable of targeting .NET 10, and Go 1.23 or later. Restore the NuGet dependencies. WiX 5.0.2 and its matching UI extension are restored by the MSI script. Python 3 runs the worker smoke and historical data importer. Windows Go race tests need a compatible 64-bit C compiler on PATH.
2. Open `Overhead.sln`, select Debug/x64 and start Overhead. Test Explorer runs the xUnit tests. Settings supports Windows device location, U.S. Census address search and manual coordinates. Sign-in controls are enabled for installed copies. Closing the main window keeps a configured app monitoring in the tray.
3. After modifying Go source, run the worker build below before F5. The release packaging script rebuilds the worker from source automatically.

```powershell
Set-Location engine
go vet ./...
go test -race -count=1 -cover ./...
go build -trimpath -ldflags '-s -w' -o ../app/Overhead.Engine.exe ./cmd/worker
Set-Location ..
python validation/process_smoke.py app/Overhead.Engine.exe
dotnet test tests/Overhead.Tests/Overhead.Tests.csproj -c Release
.\Build-MSI.cmd
$version = .\installer\Get-Version.ps1
.\validation\validate-msi.ps1 -Package "msi\Overhead-$version-x64.msi" -Published dist
```

For a clean custom publish destination, pass a new directory to `Build-MSI.ps1 -PublishDirectory`. Keep the engine and frontend from the same build.

Keep Go SDK installations and Python virtual environments outside the checkout. They can contain `.pem` certificate bundles and test fixtures; Git ignoring those files does not remove them from disk.

## Backend and database changes

The [offline broker checks](engine/labs/broker/README.md#engineering-gates) are the minimum regression suite for the shared feed. A change to a hot query, schema, cache key, limit or queue policy should include:

- **A workload and a bound:** name the access pattern, expected cardinality, bytes, in-flight work, deadline and overload response. Show the query plan or partition/row keys used. A global scan filtered to one region is not a bounded lookup.
- **Transaction boundaries:** keep provider calls, payload encoding/decoding and filtering outside the writer transaction. Keep quota reservation and refresh ownership atomic; publish conditionally; a later generation must not be returned under an earlier version.
- **Rollout and recovery:** version persisted changes, test migration from the preceding format with populated records, reject unknown formats, and document backup/rollback. Do not recover from a database error by starting with empty usage, tickets or history.
- **Evidence:** run race tests and vet; record dense and sparse benchmark inputs, before/after costs, and repeated results. Measure conditional polls separately from full responses; publish p95/p99 for representative concurrency. Investigate regressions rather than raising a CI budget to make a run pass.

The [Azure rollout gates](docs/azure-observation-cache.md#production-performance-gate) additionally require representative load and fault tests against Azure services at an approved cost. A passing SQLite test or microbenchmark is not production sign-off.

## Preparing a release

For the automated path, open [Build Windows MSI](https://github.com/jziyangli/Overhead/actions/workflows/windows-build.yml), choose **Run workflow** on **main**, and select patch, minor or major. Leave **Publish** unchecked for a preview with a downloadable installer and notes in the run summary. Check it to authorize public release after the tests, clean install and upgrade pass. No separate tag push or local build is required.

Review the changes and complete manual Windows acceptance before selecting Publish. The workflow includes direct commits and merged changes. It preserves an existing notes file for the target version, otherwise it lists commit subjects. A matching manual version bump is reused. Conflicts or intervening pushes stop publication. If publication fails after creating the tag, inspect the tag and draft before retrying. Never overwrite a distributed version.

### Manual alternative

1. Wait for the maintainer to request a release. Use a successful build of the intended `main` commit. Download its `release-review-<commit>` artifact from Actions. It includes every reachable commit since the highest published stable version and the net file changes. Before the first published release it includes all history and the file inventory. Draft releases and unpublished tags do not reset the comparison.
2. Review the actual diff and merged pull requests, including direct pushes, manual commits and squash merges. Check ambiguous titles, reversions and breaking changes. Credit contributors in the notes. Avoid listing reverted features or counting both a merge and its commits as separate features.
3. Choose the highest applicable change across all contributors. Use patch for fixes and compatible performance improvements, minor for compatible features and major for incompatible changes. Documentation or tests alone usually need no release. Check any version already changed by a contributor and avoid incrementing twice. Never reuse a distributed installer version for changed code.
4. Set `<Version>` in `app/Overhead.csproj` and add user-facing notes in `releases/<version>.md` for the draft. Verify the exact candidate on `main`. If new changes land, review them before including them. Push the matching version tag on the reviewed commit to build the draft. Complete Windows acceptance checks and obtain publication approval before publishing.
