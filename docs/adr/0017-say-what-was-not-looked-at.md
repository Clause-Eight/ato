# 17. A scan says what it did not look at

Date: 2026-12-28 · Status: accepted · Extends [ADR 8](0008-incomplete-scans.md)

## Context

ADR 8 decided that a clean result means everything was read. Some ways of not reading data still ended in "No
personal data found" and exit code `0`: text in UTF-16, the part of a line after its first MiB, a folder that could
not be opened, a repository inside the repository, a link that leaves the folder, several database and mail formats,
and an `--include` pattern that matched no file. Settings that switched a detector off left no trace in the report,
and the data map said "no erasure" where it had only found no code it understands.

## Decision

1. Every report ends with what the scan did not look at, in every format: the files not read, with the reason, and the
   settings in effect that made it look at less or report less (the settings file, detectors switched off, countries,
   patterns with the number of files they left out, what git ignores, findings below the minimum confidence).
2. What can be read is read: UTF-16 text, text with stray NUL bytes, lines of any length, gzip and tar files under any
   name, `.jar`, `.war` and `.ear` files, a folder that git ignores or a link when it is the path given.
3. What cannot be read is listed and exits `3`, as in ADR 8. A link or submodule with nothing to read behind it is
   listed and does not, nor do the `._` files with file attributes that macOS adds to archives.
4. A scan that scanned no file says "Nothing was scanned" and exits `3`. `--staged` is the exception: a commit without
   files to scan exits `0`. `allow_partial` does not change this: it accepts files read in part, not an empty scan.
5. An ignore comment covers its own line. It covers the next line only when it stands alone on its line. Before, a
   comment after one value also hid the value below it.
6. A value in a name is personal data. Paths, column names and keys are checked like content; a value in one is
   reported, and masked wherever the name is printed. A first CSV row that holds a value is a row, not a header.
7. The map and the inventory name models in formats ATO recognises and does not read (SQLModel, Doctrine XML, Frappe
   DocType) and say how many schemas they rest on. Erasure and retention are "not determined" when no code is found.

## Compatibility

As in ADR 8, more cases of exit code `3` correct what `3` was meant to say. `allow_partial` keeps `0` for all of them
except files and folders that cannot be opened and scans that looked at no file. Point 5 can bring back a finding that a neighbour's comment hid. The
JSON formats only gain fields. Fingerprints and baselines keep working.

## Consequences

- Some pipelines that passed will stop with `3` and a list. That is the intended effect; the list says what to exclude,
  scan on its own or accept.
- Reports are a few lines longer.
- A file whose name holds a value cannot be opened from the report, since its path is masked.
