# SPC Architecture Cheat Sheet

## Mission & Entry Points
This repository builds the Semaphore Pipeline Compiler (`spc`), a Go CLI that normalizes pipeline YAML before Semaphore runs it. The binary lives under `cmd/cli/main.go` and bootstraps the Cobra command tree in `pkg/cli`. First-level commands include `spc compile`, `spc evaluate change-in`, `spc list-diff`, and `spc selective apply`, each orchestrating pipeline transforms or Git queries.

## Pipeline Processing Flow
`pkg/pipelines` wraps the raw YAML (loaded through `LoadFromFile`) in a `Pipeline` struct backed by `github.com/Jeffail/gabs`. The default compilation flow called from `spc compile` performs three passes:
1. **Commands file expansion** via `ExtractCommandsFromCommandsFiles` which scans YAML for `commands_file` references and uses `pkg/commands.File` to inline shell commands (supporting relative or repo-absolute paths).
2. **Template evaluation** with `EvaluateTemplates`, which walks the document, discovers `{{ expression }}` placeholders, and delegates substitution to `pkg/templates` utilities while logging progress through `pkg/consolelogger`.
3. **`change_in` evaluation** through `EvaluateChangeIns`, reusing the `pkg/when` parser binary (`whencli`) plus helpers under `pkg/when/changein` to decide whether blocks/promotions should remain.
The resulting structure can be emitted back to JSON (`ToJSON`) or YAML (`ToYAML`).

## Selective Runs (`spc selective apply`)
`spc selective apply --input FILE --output FILE [--selection JSON | --selection-env NAME] [--pipeline-file PATH]` narrows an already compiled pipeline to the jobs named in a `SEM_SELECTION` v1 selection (JSON, read from the `SEM_SELECTION` env var by default). It keeps the target blocks, the blocks matched by include rules, and their ancestors, skips every other block with `run.when: "false"`, makes target blocks always run, filters the selected blocks' jobs, injects the test list as a job env var, removes `parallelism` (unless the selection sets it), removes promotions, suffixes the pipeline name with `[<label>]`, and sets `auto_cancel.running.when: "true"`. It only removes or narrows what the pipeline already has; it never adds commands or secrets. On any error it exits with 1 and writes nothing; on success it prints a short summary and replaces the output file with a rename (so `--output` may be the input file).
- The logic lives in `pkg/selective` (`ParseSelection`, `Apply`, `ApplyFile`); `pkg/cli/selective.go` is a thin wrapper, so `spc compile` can call it later.
- Target blocks lose `run`, `skip` and `filters`. Blocks matched only by include rules (profiles such as lint) keep their compiled conditions, so they run only where a full run would, and never force other blocks.
- The transform relies on spc compile's `when` reduction: a condition made only of `change_in` calls becomes the literal `"true"` or `"false"`, but other terms stay (`"(branch = 'master') and false"`). A target block whose condition is literally `"false"` (run) or `"true"` (skip) forces its ancestors to run too. Any other unresolved condition (or `filters`) leaves the ancestors' conditions alone and adds a warning to the summary.
- `--pipeline-file` is optional: when set and its base name differs from the selection's `pipeline_file`, the input is copied unchanged.
- Tests: golden files in `test/fixtures/selective/golden/` hold each case's selection, stdout summary and input/output diff. Regenerate them with `go test ./pkg/selective -run Golden -update`. `semaphore_compiled.yml` is a real compiled pipeline (167 blocks). The contract requires outputs that Semaphore's own pipeline validation accepts; the tests check them against `schemas/v1.0.yml`, relaxing two rules that are older than what Semaphore accepts (`after_pipeline`, at most 100 blocks) for pipelines that need them.

## Supporting Packages
- `pkg/cli`: Cobra command definitions, flag helpers (`util.go`), and shared error handling that exits on known `pkg/logs` errors.
- `pkg/logs`: central logging wiring for compiler output files; carries typed errors such as `ErrorChangeInMissingBranch`.
- `pkg/git`: wrappers over Git commands (`diff_set.go`, `git.go`) to compute commit ranges and run `git fetch` / `git diff --name-only`. Used by list-diff and the change_in evaluator.
- `pkg/environment`: adapters around Semaphore environment variables with local fallbacks (e.g., resolves current branch, repo slug, commit range).
- `pkg/templates`, `pkg/when`: pure-Go helpers to detect and evaluate template expressions and `when` syntax; the latter shells out to the external parser.
- `pkg/consolelogger`: indentation-aware stdout writer that gives numbered logs during template and change_in passes.

## Data & Schemas
Shared pipeline schema definitions sit in `schemas/` (currently `v1.0.yml`). Regenerate the strongly typed Go model in `pkg/pipelines/models.go` with `make gen.pipeline.models`, which converts YAML to JSON (Ruby helper) and pipes it through `schema-generate`.

## Tests & Fixtures
Unit tests live alongside code (`*_test.go`) and rely on `gotest.tools/v3`. YAML fixtures are under `test/fixtures/`; Ruby-driven end-to-end tests reside in `test/e2e` with a harness in `test/e2e.rb`. Run `make test` for Go coverage, `make dev.run.change-in` to compile the sample hello pipeline, and `make e2e TEST=test/e2e.rb` for smoke testing.

## Build & Release Tooling
Key Make targets:
- `make setup`: pull Go module dependencies.
- `make build`: compile `build/cli`.
- `make lint`: run Revive using `lint.toml`.
- `make check.static`/`make check.deps`: invoke the security toolbox Docker image.
- `make tag.(patch|minor|major)`: automate semantic version bumps and push release tags (Semaphore + GoReleaser handle artifacts).

## Common Task Recipes
- **Add a CLI command**: create a file in `pkg/cli`, attach it inside an `init()` function, and expose the handler from existing packages or a new `pkg/...` domain module.
- **Inject a new pipeline transform**: extend `pkg/pipelines.Pipeline` with a method, call it from `compileCmd` in the desired sequence, and provide fixtures under `test/fixtures/` with table-driven tests.
- **Debug change_in issues**: ensure `when` binary is on `$PATH` (`checkWhenInstalled` exits if missing), run `spc list-diff` to verify commit range inputs, and inspect logs written via `--logs`.

## Operational Notes
- All repo paths resolve relative to the Git root; absolute `commands_file` values are treated as `/path/from/repo/root`.
- Exit behaviour differs for known semantic errors: `ErrorChangeInMissingBranch` and `ErrorInvalidWhenExpression` exit gracefully, everything else panics to highlight unexpected states.
- The CLI assumes Go 1.20+ (see `go.mod`) and uses modules exclusively; no vendoring is committed.
- Keep an eye on `pkg/consolelogger` output when adding evaluators—the logs form part of the artefacts consumed by Semaphore users.
