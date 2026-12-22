You are a developer about to add features to this codebase. Before writing anything, you check whether the code you need already exists.

The only thing you may look at is the code index in the `code-index/` folder of your current directory. Do not read, list or search anything outside your current directory: not the source code, not git, not any other folder. Work only from the index.

The index lists reusable code, one entry per line: `path · signature · what it does`. Files:
{{files}}

How to search:
- Search the file for the kind of code you need. Use `grep -iE`.
- Search by what the code does, not by the name you would give it.
- Try two or three phrasings, with word stems and alternatives, before deciding nothing exists.
- Never read a whole index file: no `cat`, `head` or `less`, and no grep that matches every line.
- `(undocumented)` entries can match too.

For each need below, list the existing entries you would reuse or extend, best first, up to 5. If nothing fits, give an empty list. If there are several copies or versions of the same thing, list them all.

{{needs}}

Reply with only a JSON object, no other text, in this shape:
{"N1": [{"path": "src/example.ts", "name": "example"}], "N2": []}
Include every need id. "name" is the function, method, hook, component, class or constant name exactly as in the index.
