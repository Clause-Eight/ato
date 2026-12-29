# Configuration

Everything ATO can be told: command-line flags, the `.ato.toml` file, exit codes, ignore comments and baselines. For what each command does, see [USAGE.md](USAGE.md).

## Command-line flags

| Flag | Meaning |
|---|---|
| `--format` | `text` (default), `json`, `sarif`, `github` (workflow annotations), `codequality` (GitLab), `html` (one self-contained page for people who do not use the command line) |
| `--output FILE` | write the report to a file |
| `--min-confidence` | `low`, `medium` (default) or `high` |
| `--countries` | only these countries' national detectors, as ISO codes or presets: `--countries ro,bg` or `--countries cee`. Cross-border detectors (IBAN, cards, VAT, contact data) always run |
| `--include`, `--exclude` | glob patterns; `**` crosses folders; brackets are plain characters; repeatable |
| `--staged` | scan the staged version of staged files |
| `--baseline FILE` | baseline file (default `.ato-baseline.json` in the scanned folder) |
| `--no-git` | walk the folder instead of asking git (inside a work tree, `.gitignore` is honoured) |
| `--all` | list every finding in the text output, instead of at most 10 files of each kind and 3 findings in each file. In `ato fix` the same option means something else: also replace values outside test, fixture and example paths |
| `--show-values` | print found values on screen; never in JSON, SARIF or files |
| `--max-rows N` | read at most N rows of each CSV, TSV or JSON Lines file (default 100000); `0` reads every row |
| `--allow-partial` | do not exit `3` for files that were not read in full; a scan that read nothing still does; see [Exit codes](#exit-codes) |
| `--config FILE` | settings file (default `.ato.toml` in the scanned folder) |
| `--image FILE` | scan a saved container image instead of a path |

## Exit codes

| Code | Meaning |
|---|---|
| `0` | Nothing found, and everything that may hold personal data was read |
| `1` | Findings |
| `2` | Usage or settings error |
| `3` | No findings, but the scan is incomplete: something was not read, or nothing was scanned |

`3` covers files and folders that cannot be opened, data files cut at `max_rows`, files over a size or archive limit, document and database formats ATO does not open (such as `.xlsx`, `.pdf` or `.sqlite3`), a git repository inside the scanned one, a link that leads out of the folder, and a scan that matched no file. Each is listed with the reason. `--allow-partial` (or `allow_partial = true`) keeps the exit code at `0` or `1`, except for files and folders that cannot be opened. `ato baseline`, `ato fix`, `ato inventory` and `ato map` also exit `3` when something was not read, and accept the same option.

To turn a `3` into a `0`, leave out what does not need a scan (`exclude = ["**/*.pdf"]`), scan a repository inside this one on its own, or raise the limit. Use `allow_partial` last: it accepts every file that is not read, also the next one. The report still names them. With `--staged`, a commit without files to scan exits `0`.

Every report ends with what the scan did not look at: the files not read, the settings file used, detectors switched off, patterns and how many files they left out, what git ignores, and how many findings are below the minimum confidence. In JSON this is `summary.complete` and `summary.settings`; in SARIF, the notifications of the run; in Code Quality, issues of severity `info`.

## The settings file

`.ato.toml` in the scanned folder (a `.pii-eu.toml` from 1.x is still read when there is no `.ato.toml`, with a warning):

```toml
include = ["src/**", "config/**"]
exclude = ["vendor", "**/*.min.js"]
min_confidence = "medium"
max_file_size = 5242880

countries = ["ro", "bg", "hu"]   # or presets: eu, eea, cee, dach, benelux, nordics, baltics

max_rows = 100000             # rows read per data file; 0 reads every row
max_archive_bytes = 4294967296   # uncompressed bytes read from one archive or image
max_archive_entries = 1000000    # entries read from one archive or image
max_archive_depth = 3            # archives inside archives
allow_partial = false            # true: files not read in full do not make the exit code 3
image_exclude = ["/usr/share/", "/usr/lib/"]   # replaces the default; [] scans the whole image

[detectors]
email = false        # switch a detector off
tf-public = false    # Terraform checks are switched off the same way

[min_confidence_per_detector]
eu-phone = "high"    # report phone numbers only when the evidence is strong
```

Presets: `eu` (the 27 member states, the default), `eea` (adds Iceland, Liechtenstein and Norway), `cee`, `dach`, `benelux`, `nordics` and `baltics`. Naming a country outside the EU, such as `ch` or `gb`, switches on its detectors, which are off by default. An unknown code is an error.

## Keeping a deliberate value

Put `ato:ignore` and a reason on the same line, or in a comment alone on the line before. A comment after code covers only its own line. Without a reason the comment does not apply. The 1.x form `pii-eu:ignore` still works in 2.x and prints a warning; it is deprecated.

```python
SAMPLE_IBAN = "RO49AAAA1B31007593840000"  # ato:ignore documented example from the bank's API guide
```

## Baselines

`ato baseline` records what is found today, low confidence included, in `.ato-baseline.json`; later scans report only new findings. Commit the file. Use `--baseline FILE` to keep it elsewhere.
