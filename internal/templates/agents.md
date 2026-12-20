## Search before you write

`{{outDir}}/` lists the reusable functions, hooks, components and classes in this repo,
one per line: `path · signature · what it does`.

Before you write a helper, hook, component, dialog or SQL function, check whether it
already exists:

- Search by **what the code does**, not by the name you would give it. Always use `-i`.
- Try two or three phrasings, with word stems and alternatives, before you decide that
  nothing exists.
- Choose the right file, and add a second word to narrow the results.

      grep -i uuid {{outDir}}/*.txt
      grep -iE 'iso.?8601|timestamp' {{outDir}}/*.txt
      grep -iE 'upload.*(dialog|modal|sheet|pane)' {{outDir}}/*.txt

Never read a whole index file; they are large.

When you find a near match, read it, then use or extend it. If it does not fit, say why in
the pull request. `(undocumented)` entries can match too, so open them before you rule them
out.

Give each new function, hook, component or class a doc comment. Its first sentence should
say what the code does in words someone would search for: "Formats a number as US
currency", not "Helper for the invoice view". Then run `{{regenerate}}` and commit the
result. CI fails when the index is out of date.
