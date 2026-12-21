# Design decisions

## The index

**One file per area.** The file name tells you an entry's language and kind, and an agent can
limit its search to one file. Components are kept apart from functions because the most
common bad match is one when you wanted the other.

**No line numbers.** With them, any edit would change the index line of everything below it,
and most pull requests would conflict. Without them, a line changes only when its entry does.

**Undocumented entries are kept.** Their names and signatures can still match a search, and
`grep '(undocumented)$'` shows where docs are missing.

**First sentence only.** One useful sentence per line keeps search results short. A leading
ticket reference is removed, because it says when code was written and not what it does.
The sentence ends at a full stop, a list or a blank line. A comment with no full stop ends
where a line starts with a plain capitalised word, as in a note on its own line. Text such as
`toast()` is kept as written.

**Deprecations are shown.** When old and new versions of something both exist, the most
useful fact is which one to use. A JSDoc `@deprecated` tag, Go's `Deprecated:` paragraph, a
Python `@deprecated` decorator or Sphinx's `.. deprecated::` adds `DEPRECATED: <note>` to the
end of the description. A deprecated entry counts as documented, so it never raises the
ratchet: nobody should write docs for code on its way out.

**Ordinary comments count as docs.** Many helpers are documented with `//`, `#` or `--` lines
directly above them, so these are used when there is no formal doc comment.

**Private helpers are kept in Go and Python.** The helper someone copies is often a private
one. TypeScript and JavaScript list exports only, because nothing else can be imported.

**Methods are left out.** You find a method through its type, and listing them all would make
the index much larger.

## The generator

**Each language uses its own parser.** SQL is the exception and uses regular expressions.
SQL migrations are replayed rather than read one file at a time. Otherwise every
`CREATE OR REPLACE` would add another copy, and dropped functions would linger. The index
would then point agents at old definitions.
Files are parsed one at a time without type checking, which is fast and needs none of your
dependencies.

**All or nothing.** If a file can't be parsed or a runtime is missing, grepdry reports it and
writes nothing. A partial index would tell agents that code doesn't exist when it does.

**Each project's own runtime version.** Python's `ast` module only reads syntax as new as
the interpreter, so the first `python3` on PATH (often an old system Python) is wrong for many
repos. grepdry groups files by the nearest folder that declares a version, picks an installed
interpreter that fits, and runs one extractor per interpreter. A newer interpreter stands in
when the declared one is missing, since it still parses older code. grepdry fails only when
every installed interpreter is too old, and the error then lists everything it knows. Node is
picked the same way, but its version doesn't change how the bundled parser reads code, so a
mismatch only warns.

**The TypeScript parser is built in.** The index then doesn't depend on which TypeScript
version a repo has installed. TypeScript 7.0 also shipped without the parser's JavaScript API.

**Adding a language** means adding one extractor to `internal/extract`. It takes a list of
files and returns a kind, path, signature and raw doc comment for each entry. Everything else
is shared.

## The ratchet

`ratchet.json` holds the highest allowed number of undocumented entries for each area.
`generate` lowers a ceiling when the count drops and never raises it. To raise one, edit the
file by hand, which makes the change visible in review.

It counts entries and doesn't track names, so documenting one function makes room for another
undocumented one. That is a deliberate trade for something simple that works in any language.

If you want a stricter rule for TypeScript, use a lint rule with ESLint's bulk suppressions.
Run it with `--pass-on-unpruned-suppressions` (ESLint 9.28 or later), or deleting old code
will fail lint.

## Merges

Two pull requests can each pass `check` and still leave `main` out of date once both are
merged, because neither was checked with the other's changes. Any of these deals with it:

- Use a merge queue, or require branches to be up to date before merging.
- Run `check` on pushes to `main` too, as the CI snippet does, and fix it when it fails.
- Regenerate and commit from a job that runs on `main`.

If the index itself conflicts, take either side, resolve `ratchet.json` to the lower numbers,
and run `grepdry generate`.
