# CI and pre-commit

A job fails in two cases: ATO found something (exit code `1`), or it found nothing but could not read everything (`3`). The report names the files. What to do about a `3`: [exit codes](CONFIGURATION.md#exit-codes).

On a repository that already has findings, run `ato baseline` once and commit `.ato-baseline.json`. The job then fails only on what is new.

Pin a version, so that a new release does not change the result of a pipeline on its own.

## GitHub Actions

```yaml
- uses: actions/checkout@<sha>
- uses: Clause-Eight/ato@<sha>
```

Findings appear as annotations on the pull request. Files that were not read appear as warnings, and settings that leave something out as notices.

| Input | Default | Meaning |
|---|---|---|
| `path` | `.` | folder to scan |
| `min-confidence` | `medium` | `low`, `medium` or `high` |
| `fail-on-findings` | `"true"` | `"false"`: findings do not fail the step. It still fails when something was not read |
| `allow-partial` | `"false"` | `"true"`: files not read in full do not fail the step. A file or folder that cannot be opened still does |
| `sarif` | none | also write a SARIF file to this path |

The output `findings` holds the number of findings.

To show the findings under code scanning, upload the SARIF file, also when the scan failed. The job needs the permission `security-events: write`:

```yaml
- uses: Clause-Eight/ato@<sha>
  with:
    sarif: ato.sarif
- uses: github/codeql-action/upload-sarif@<sha>
  if: ${{ !cancelled() }}
  with:
    sarif_file: ato.sarif
```

## pre-commit

```yaml
repos:
  - repo: https://github.com/Clause-Eight/ato
    rev: <tag or sha>
    hooks:
      - id: ato
```

The hook scans the staged files. A staged file that ATO cannot read in full, such as a PDF, stops the commit with exit code `3`. Exclude such files in `.ato.toml`, or accept all of them with `args: [--allow-partial]`.

## GitLab

```yaml
include:
  - remote: https://raw.githubusercontent.com/Clause-Eight/ato/<tag>/ci/gitlab/ato.gitlab-ci.yml

variables:
  ATO_VERSION: <tag>
```

Findings appear in the Code Quality widget of the merge request. Without `ATO_VERSION` the job installs the newest code from `main`. `ATO_MIN_CONFIDENCE` is `medium` by default. The template: [ci/gitlab/ato.gitlab-ci.yml](../ci/gitlab/ato.gitlab-ci.yml).

## Bitbucket

Copy the step from [ci/bitbucket/bitbucket-pipelines.yml](../ci/bitbucket/bitbucket-pipelines.yml) and set `ATO_VERSION` to a tag. Without it the step installs the newest code from `main`. The report is kept as the artifact `ato.json`.

## The data map in a pull request

Save the map on the main branch, then compare in the pull request:

```bash
ato map --format json --output ato-map.json   # on the main branch; commit the file
ato map --diff ato-map.json                   # in the pull request
```

The second command exits `1` when a kind of personal data, a store, an outside company or a log of personal data is new, and `3` when nothing is new but something was not read.
