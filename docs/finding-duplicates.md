# Finding duplicates you already have

The index helps stop new duplicates. You can also use it to find old ones.

1. **Look at recent duplicates first.** Find five to ten in your git history and work out why
   each was written. Did the author not search, search for the wrong words, or find the code
   and reject it? If they didn't search, better agent instructions will help most.

2. **Look for repeated names.** This lists names defined more than once:

   ```sh
   grep -hv '^#' docs/code-index/*.txt | awk -F ' · ' '{ print $2 }' |
     sed -E 's/^(async|class) //; s/[^A-Za-z0-9_.].*//' | sort | uniq -c | sort -rn | awk '$1 > 1'
   ```

3. **Group components by role.** Several upload dialogs or invite modals are worth a look:

   ```sh
   grep -iE '(dialog|sheet|drawer|modal|panel|pane)\b' docs/code-index/ts-components.txt
   ```

4. **Look for copied bodies.** A clone detector such as `jscpd`, PMD CPD or `dupl` finds copies
   whose names have drifted apart.

5. **Look for inline logic.** Search the source, not the index, for code that should call a
   helper: UUID patterns, currency formatting, role checks.

6. **Decide whether each match is a duplicate or a variant.** Two `formatDuration` functions
   that take seconds and milliseconds are variants: rename and document them. Before you merge
   true duplicates, add tests that hold their output steady.

7. **Document the most-used code first.** You don't need to document everything. Start with
   undocumented entries that many files import.
