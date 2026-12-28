<picture>
  <source media="(prefers-color-scheme: dark)" srcset=".github/assets/ato-banner-dark.png">
  <img alt="c8. Clause Eight · ATO" src=".github/assets/ato-banner-light.png" width="600">
</picture>

# ATO

Find EU personal data in code, test fixtures, logs and exports before it spreads. National numbers, cards and bank accounts are confirmed with their own rules (check digits, dates, lengths), every finding says why it was reported, and found values are masked in reports.

Open source under the [Apache License 2.0](LICENSE). A [Clause Eight](https://clauseeight.eu) tool, called pii-eu before 2.0.

## Two ways in

**I write code.** Find real personal data in the repository before it is committed. [Start here](#i-write-code).

**I keep the record of processing.** See which personal data an application stores and which outside companies its code names, on one page. [Start here](#i-keep-the-record-of-processing).

Both run on your own computer. ATO sends nothing anywhere.

## Install

macOS and Linux, with Homebrew:

```bash
brew install clause-eight/tap/ato
```

With Go 1.24 or later:

```bash
go install github.com/Clause-Eight/ato/v2/cmd/ato@latest
```

Release binaries (also for Windows), building from source and verifying downloads: [docs/INSTALL.md](docs/INSTALL.md).

## I write code

Run this in the project folder:

```bash
ato scan
```

```text
high    Payment card number: 1 in 1 file
high    Romanian personal number (CNP): 1 in 1 file

high    Payment card number: 1 in 1 file
  app/config.yml
    3:10  ••••••••••••3012
          brand prefix, length and Luhn check are valid; the word "card" is nearby

high    Romanian personal number (CNP): 1 in 1 file
  tests/fixtures/users.json
    5:15  •••••••••••••
          date, county code and check digit are valid; the word "cnp" is nearby; in a test, fixture or example path

ato: did not read all of docs/contract.pdf (a document format ATO does not open; its text was searched only for machine readable zones)
2 findings in 2 files · 2 files scanned · 1 skipped · 1 not read in full
```

The summary comes first and the result last, with what ATO did not look at just above it. A long list is cut short; `ato scan --all` shows every finding. Then:

```bash
ato fix --dry-run        # preview made-up values for the real ones in test files
ato fix                  # replace them
ato baseline             # accept what is left; later scans report only what is new
```

To keep one value on purpose, put `ato:ignore` and a reason in a comment on its line. Settings go in `.ato.toml` in the scanned folder: [docs/CONFIGURATION.md](docs/CONFIGURATION.md).

| Exit code | Meaning |
|---|---|
| `0` | Nothing found, and everything that may hold personal data was read |
| `1` | Findings |
| `2` | A wrong option or setting |
| `3` | No findings, but something was not read, or nothing was scanned. This is not a pass |

### In CI

```yaml
- uses: actions/checkout@<sha>
- uses: Clause-Eight/ato@<sha>
```

Findings appear as annotations on the pull request. The step also fails when something was not read. pre-commit, GitLab and Bitbucket: [docs/CI.md](docs/CI.md).

## I keep the record of processing

You need a copy of the application's code on your computer. If you do not work with code, ask a developer to run this and send you the file:

```bash
ato map --format html --output map.html path/to/the/application
```

Open `map.html` in a browser. The page lists:

- what needs a decision, why it matters, and the file and line to ask about;
- the tables and exports that hold personal data, and the kinds of data in each;
- the outside companies named in the code, such as payment or email providers;
- what ATO could not read.

It is a draft for the record of processing activities (GDPR Art. 30). The purposes, the legal bases and the retention periods need a person. A company named in the code may not receive personal data, and something that is missing from the page may still exist.

For the same fields as a table to open in a spreadsheet: `ato inventory --output inventory.csv path/to/the/application`. To see only what changed since last time: [docs/USAGE.md](docs/USAGE.md#a-data-map-for-the-record-of-processing).

## What it finds

- **National identifiers** for every EU country, plus EEA, Switzerland and the UK on request: personal numbers, tax IDs, social security and ID cards. [Coverage by country](docs/COVERAGE.md).
- **Financial data**: IBANs for every SEPA country, payment cards, EU VAT numbers.
- **Contact data**: email addresses and phone numbers.
- **Special categories** (GDPR Art. 9): health, genetic and biometric data in schemas, records and codes.
- **Where personal data goes**: log, error-tracker and analytics calls, Terraform data stores without encryption, retention or EU residency, and third-party services named in the code.

Every detector and how it confirms a match: [docs/DETECTORS.md](docs/DETECTORS.md).

## Documentation

| Guide | What's in it |
|---|---|
| [Install](docs/INSTALL.md) | Homebrew, Go, source, release binaries, verifying downloads |
| [Usage](docs/USAGE.md) | Every command: scan, exports and archives, container images, inventory, data map, Terraform, logs, fix |
| [Configuration](docs/CONFIGURATION.md) | Flags, `.ato.toml`, exit codes, ignore comments, baselines |
| [CI and pre-commit](docs/CI.md) | GitHub Actions, pre-commit, GitLab, Bitbucket |
| [How it decides](docs/HOW-IT-WORKS.md) | Validation, confidence and masking |
| [Detectors](docs/DETECTORS.md) · [Coverage](docs/COVERAGE.md) | Every identifier, by country |
| [Benchmarks](docs/BENCHMARKS.md) | Compared with other scanners on projects ATO was not tuned on, and where it misses |
| [Compatibility](docs/COMPATIBILITY.md) · [Upgrading](docs/UPGRADING.md) | What stays stable in 2.x; what can change in your pipeline with 2.1 |

## Contributing

A new identifier is one detector file, a generator and its tests. See [CONTRIBUTING.md](CONTRIBUTING.md). Test data must be synthetic.

## Licence

Copyright 2026 Clause Eight. Licensed under the [Apache License 2.0](LICENSE); see also [NOTICE](NOTICE).
