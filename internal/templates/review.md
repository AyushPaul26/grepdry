## Check for duplicated code

**Code that already exists.** For every function, method, hook, component, class, constant
or SQL function the diff adds, exported or not, search the index **on the base branch** by
what the code does:

    git grep -iE '<two or three purpose words>' <base> -- '{{outDir}}/*.txt'

Use the base branch because the index on the pull request already lists the new code.

- Flag each likely duplicate with the existing entry's path and signature. Say what the new
  code does that the existing code does not, if anything.
- Flag a new dialog, sheet, drawer or panel that overlaps an existing one, even when the
  names differ.
- Flag anything the diff itself adds twice.
- Flag a fix that patches only one copy of duplicated logic.

**New code without a useful description.** Flag a doc comment that is missing, or whose first
sentence says nothing searchable, such as "Helper."

Leave the generated index out of the reviewed diff: `':(exclude){{outDir}}'`.
