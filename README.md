# Dawn

Dawn runs coding agents in Docker and records execution results. The CLI supports guided setup, multiple suites, live progress, resource limits, resuming runs, and comparing saved results. Agent definitions are provided for Codex, Claude Code, Gemini CLI, OpenCode, and Pi.

## Acknowledgments

Dawn is a modified version of [Margin-Lab/evals](https://github.com/Margin-Lab/evals). We thank the Margin Eval authors and contributors for the original runtime.

In accordance with the GNU Affero General Public License, version 3 (AGPL-3.0), we make the complete corresponding source code for our modified Dawn runtime publicly available in this source distribution. The full license text is in [LICENSE](LICENSE).

**Modification notice, 2026-12-19.** We modified the [upstream runtime](https://github.com/Margin-Lab/evals/tree/b57dfe92313c885e9b27b807a6a9fbdd965d2c77) to add guided setup, multi-suite execution, execution profiles, resource accounting, and run comparison. This release also separates the runtime from evaluation content and builds its embedded files from source.

## Build

Use macOS or Linux with Bash, Go 1.25.4, and either sha256sum or shasum. The first build needs access to the Go modules listed in the workspace. Run these commands at the source root.

```sh
bash scripts/build-dawn.sh --output bin/dawn
./bin/dawn --version
./bin/dawn --help
```

The build compiles the agent server for Linux on amd64 and arm64, packages the built-in definitions, and embeds those files in the CLI. The input list for the built-in definitions is in [files.go](cli/cmd/package-definitions/files.go). Update it when adding or renaming a bundled hook.

## Run

Start Docker and configure the credentials for the agent you intend to use. Run `./bin/dawn start` to select a local suite directory and configure the run. Supply evaluation content separately.

The `--suite` option accepts a local directory. For a selection pack, put the JSON or ZIP file inside a local checkout of the repository it describes. The declared commit and files must already exist there. Dawn reads the Git objects from disk and checks the source identity against the local origin metadata. Agent providers and Docker can still require network access.

To start with an empty suite, set a destination outside the source directory.

```sh
./bin/dawn init suite --suite ../my-suite --name example
./bin/dawn init case --suite ../my-suite --case first
```

Replace the generated placeholders with your own inputs and checks before starting a run. Keep credentials, input files, logs, and results outside the source distribution. To update Dawn, rebuild from source.

## Verify

Use Git for local checkout tests and Node.js 24 for the JavaScript tests. The standard checks use temporary directories and local test servers. They do not require a model account.

```sh
bash scripts/check.sh
```

Set `RACE=1` to run the Go tests with the race detector on a supported host. Optional Docker and provider integration tests require additional setup.
