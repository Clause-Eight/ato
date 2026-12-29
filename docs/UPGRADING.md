# Upgrading

## From 2.0 to 2.1

2.1 no longer calls a scan clean when it did not read everything, and it reads more. **A pipeline that was green can turn red, although nothing in the repository changed.** Baselines, fingerprints, settings and saved maps keep working.

The GitLab and Bitbucket templates of 2.0 install the code of `main` when `ATO_VERSION` is not set, so those pipelines get 2.1 without a change on your side. Set `ATO_VERSION` to a release tag, or take the new templates, which install the latest release.

Before you change the version in CI, run 2.1 once on your computer, in the project folder:

```bash
ato scan; echo "exit code $?"
```

The end of the report names what was not read.

### Exit code 3: something was not read

These passed in 2.0.2 and now exit `3` when there are no findings:

| What the report says | What to do |
|---|---|
| "a git repository inside this one", such as a submodule that is checked out | Scan it on its own and exclude its folder here. An empty submodule folder does not matter |
| "a link to a path outside the scanned folder" | Scan the target if it may hold personal data, and exclude the link |
| "a document format ATO does not open", now also for `.sqlite3`, `.msg`, `.pst`, `.dbf` and more | Exclude the files that hold no personal data, such as `exclude = ["**/*.sqlite3"]` |
| "cannot open the folder" | Fix the permissions, or exclude the folder. `--allow-partial` does not cover this one |
| "Nothing was scanned" | Check the path and the `include` patterns: they matched no file |

To accept every file that is not read in full, use `--allow-partial`, or `allow_partial = true` in `.ato.toml`. That also hides the next such file from the exit code, so prefer `exclude`.

`ato baseline` and `ato fix` now also exit `3` when something was not read, after they did their work. `ato map` and `ato inventory` do so for models in SQLModel, Doctrine XML and Frappe DocType, which ATO recognises but does not read.

`ato map --diff` now exits `3` instead of `0` when any file was not read, for example a PDF, even if the map did not change. If you use it in CI, exclude those files or use `--allow-partial`.

### Exit code 1: new findings

- **More is read**: UTF-16 text, text with stray NUL bytes, lines longer than 1 MiB, `.jar`, `.war` and `.ear` files, compressed files under any name (`app.log.1`), and values in file and folder names.
- **More field names are recognised** in log calls and models, such as `user.nume` or `user.card_holder`.
- **`ato:ignore` after code covers only its own line.** In 2.0 it also hid the line below. Give that line its own comment.

Look at each new finding. Then remove the value, run `ato fix` for test files, add `ato:ignore` with a reason, or accept what is left with `ato baseline`.

### Exit code 2: a wrong pattern

A `[` that is never closed in `include` or `exclude` is now an error. Close it.

### Text output

`ato scan` now starts with a summary, puts high confidence first and cuts long lists short; `ato scan --all` lists everything. A script that reads the text output will break: use `--format json`, which has the same fields as before and some new ones.

More published test cards and example IBANs are recognised. They are reported at low confidence, so they are hidden by default. A job that failed only because of them turns green.

### The GitHub Action

With `fail-on-findings: "false"` the step now fails when something was not read. Exclude those files, or set the new input `allow-partial: "true"`.

Every change is listed in [Compatibility](COMPATIBILITY.md#changed-in-21).

## From pii-eu 1.x

The product was renamed from pii-eu to ATO in 2.0.0 ([ADR 12](adr/0012-rename-to-ato.md)). Install the `ato` command and replace `pii-eu` with `ato` in scripts, CI and pre-commit settings. Rename `.pii-eu.toml` to `.ato.toml` and `.pii-eu-baseline.json` to `.ato-baseline.json`, and write `ato:ignore` in new comments. The old file names, `pii-eu:ignore`, the `pii-eu` pre-commit hook id and the `PII_EU_` variables of the CI templates keep working in 2.x with a warning. Baselines and fingerprints are unchanged, and SARIF results still carry the `piiEu/v1` fingerprint, so GitHub code scanning keeps its alerts. Every change is listed in [Compatibility](COMPATIBILITY.md#changes-in-20).
