## Search before you write

`{{outDir}}/` lists the reusable code in this repo, one per line:
`path · signature · what it does`. One file per area:

{{files}}

Before you write a helper, method, hook, component, dialog, constant or SQL function,
check whether it already exists:

- Search the file for the code you are writing, not `*.txt`. Results from other languages
  crowd out the ones you need.
- Search by **what the code does**, not by the name you would give it. Always use `-i`.
- Try two or three phrasings, with word stems and alternatives, before you decide that
  nothing exists.
- Avoid bare type names such as `uuid` or `string`: they match every signature that uses
  them. Pair them with a purpose (`valid.*uuid`), or search descriptions only by matching
  after the second ` · `.

      grep -iE 'valid.*uuid|is.?uuid' {{first}}
      grep -iE 'iso.?8601|timestamp' {{first}}
      grep -iE ' · [^·]* · .*(retry|backoff)' {{first}}     # descriptions only

Never read a whole index file; they are large.

When you find a near match, read it, then use or extend it. If it does not fit, say why in
the pull request. `(undocumented)` entries can match too, so open them before you rule them
out.

Give each new function, method, hook, component, class or constant a doc comment. Its first sentence should
say what the code does in words someone would search for: "Formats a number as US
currency", not "Helper for the invoice view". Then run `{{regenerate}}` and commit the
result. CI fails when the index is out of date.
