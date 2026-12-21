# grepdry

**Your coding agent keeps rewriting code you already have. grepdry helps it look first.**

grepdry writes a plain-text index of your repo, with one line for each reusable function,
method, hook, component, class and constant:

```
web/src/utils/format.ts · formatCurrency(value: number): string · Formats a number as US currency.
backend/ttl.go · clampTTL(requested int, min, max time.Duration) time.Duration · Converts a requested lifetime into a bounded duration.
app/time_utils.py · to_iso_ms(ts: datetime) -> str · Formats a datetime as ISO 8601 UTC with milliseconds.
db/is_staff.sql · is_staff() → boolean · Whether the caller has the staff role.
```

You commit the index, and agents grep it by **what the code does** before they write
something new. An agent that would have guessed `formatMoney` and found nothing searches for
`currency` and finds `formatCurrency`.

There is no server, model or API key. Any agent that can run grep can use it.

## Quick start

```sh
go install github.com/rifflock/grepdry@latest

cd your-repo
grepdry init                            # detects languages and builds the index
grepdry snippet agents >> AGENTS.md     # or CLAUDE.md: tells agents to search first
grepdry snippet ci > .github/workflows/code-index.yml
```

Run `grepdry generate` after you add, rename or re-document code, and commit the result.

**Don't skip the agent instructions.** The index does nothing if your agents never search it.

## How it works

| Part | What it does |
|---|---|
| **Index** | `grepdry generate` parses your code and writes `docs/code-index/*.txt`. |
| **Freshness check** | `grepdry check` fails CI when the index is out of date. |
| **Ratchet** | `grepdry check` also fails when the number of undocumented entries goes up. Existing code is left alone. |
| **Instructions** | `grepdry snippet agents` gets agents to search before they write. `grepdry snippet review` gets a review agent to catch what they miss. |

## Languages

| Language | What is indexed | What you need installed |
|---|---|---|
| Go | functions and methods, exported or not; types; exported constants and variables | nothing |
| SQL | functions and procedures | nothing |
| Python | top-level functions and classes; public methods; public `UPPER_CASE` constants | Python 3.9 or later |
| TypeScript, JavaScript | exported functions, classes, hooks and components; public methods of exported classes; exported constants with a literal value; renamed re-exports (`export { X as Y } from "./x"`) | Node 18 or later |

You only need the runtimes for languages your repo uses. Your code is parsed, never run, and
its dependencies don't need to be installed.

### Which Python and Node grepdry uses

Python can only parse syntax as new as itself, so grepdry runs each project's files with the
version that project declares. In a monorepo, two projects can use two versions.

1. `GREPDRY_PYTHON` or `GREPDRY_NODE`, if set.
2. For Python, the project's virtual environment: `.venv` or `venv` in the project folder or
   any folder above it.
3. An installed version that fits what the project declares. grepdry checks the nearest
   folder that declares one:
   - **Python:** `.python-version`, `.tool-versions`, `mise.toml`, Pipfile, then
     `requires-python` or Poetry's `python` in `pyproject.toml`.
   - **Node:** `.nvmrc`, `.node-version`, `.tool-versions`, `mise.toml`, then `volta` or
     `engines` in `package.json`.

   grepdry finds installed versions on `PATH` and in pyenv, uv, asdf, mise, conda, nvm, fnm,
   Volta, n and Homebrew. Your shell doesn't need to have activated any of them.
4. If nothing installed fits, a newer version stands in with a warning, because it can still
   parse older code. If every installed version is too old, grepdry stops and tells you what
   the project asks for, what it found and how to fix it.

When a project declares nothing, grepdry uses the newest version installed. `grepdry init`
prints which interpreter it picked for each project and why.

Go and SQL are parsed inside the grepdry binary. If a `go.mod` asks for a newer Go than
grepdry was built with and a file fails to parse, the error says so. TypeScript and
JavaScript are always parsed by grepdry's bundled TypeScript parser, so the index doesn't
change with what's in `node_modules`. Only the Node version that runs the parser comes from
the project.

Left out by default:
- tests, fixtures, mocks, stubs and stories, including `test/`, `e2e/` and `.storybook/`
  folders
- generated files: any file whose first lines say `@generated`, `Code generated`, or
  "generated" with "do not edit", and some generated files that don't: Supabase's
  `database.types.ts`, `__generated__/` folders and `*.generated.ts`
- tool config files such as `next.config.mjs`, `tailwind.config.ts` and `eslint.config.js`
- entry points that only a framework or runtime calls: Go and Python `main()`, Next.js
  entry, metadata and middleware files, and Cloudflare `WorkerEntrypoint`, `DurableObject`
  and `WorkflowEntrypoint` classes
- private methods, SQL `pg_temp` functions and CommonJS `module.exports`

`grepdry init` lists the folders with the most entries. If any of them hold scripts or other
code nobody reuses, add them to an area's `exclude`. Generated code with no header and an
unusual name needs this too, for example a Supabase types file you renamed, or an OpenAPI
client:

```json
{ "name": "ts-functions", "lang": "ts", "exclude": ["src/types/supabase.ts", "src/api/client/**"] }
```

UI kits copied into the repo, such as shadcn/ui, stay in the index, so agents use the
existing dialog instead of building another. When `grepdry init` finds a shadcn
`components.json`, it gives the kit's folder its own `ts-ui` area with `"ratchet": false`,
so the kit's undocumented components don't hide the count for your own code.

Constants count as entries, so the ratchet asks for their docs too. An agent that can't find
a status list will define it again, just as it would a helper.

### SQL functions: migrations and schema folders

SQL functions are indexed as the database has them now. That works whether you keep functions
in migrations, in a declarative schema folder (such as Supabase's `supabase/schemas`), or both.

- **Migrations** are files in a `migrations`, `migration` or `migrate` folder. grepdry replays
  each folder in the order the migrations run, sorting numbers by value so `V2` comes before
  `V10`. The latest `CREATE` of a function wins and `DROP FUNCTION` removes it. Functions are
  matched by name and number of arguments.
- **Down migrations are skipped:** `down.sql` (Diesel), `*.down.sql` (golang-migrate), Flyway
  `U1__*.sql` files, and the down half of dbmate (`-- migrate:down`) and goose
  (`-- +goose Down`) files.
- **Any other SQL file is a schema file.** A function defined there wins over its migration
  copy, so the index points at the definition you edit. Functions found only in migrations
  are still indexed.

## Configuration

`grepdry init` writes a `grepdry.json` like this one. Each area becomes one index file.

```json
{
  "areas": [
    { "name": "web-functions", "lang": "ts", "root": "web/src", "kinds": ["function", "method", "hook", "class", "constant"], "framework": "nextjs" },
    { "name": "web-components", "lang": "ts", "root": "web/src", "kinds": ["component"], "framework": "nextjs" },
    { "name": "backend", "lang": "go", "root": "backend", "exclude": ["**/gen/**"] }
  ]
}
```

| Area field | Meaning |
|---|---|
| `name` | The index file's name, without `.txt`. |
| `lang` | `go`, `python`, `sql` or `ts` (which includes JavaScript). |
| `root` | The directory to index. Default: the whole repo. |
| `kinds` | Any of `function`, `method`, `hook`, `component`, `class`, `type` and `constant`. Default: all. |
| `exclude` | Extra globs to leave out. |
| `framework` | `nextjs` leaves out files that Next.js calls itself, such as `page.tsx`. |
| `ratchet` | `false` allows new undocumented entries. Default: `true`. Each area's ceiling is kept in `ratchet.json` in `outDir`. To accept the current count as the new ceiling, such as after changing `exclude`, delete the area's line there and run `grepdry generate`. `grepdry init` starts every ceiling again from the current counts. |
| `description` | Text for the index file's header. |

| Top-level field | Default |
|---|---|
| `outDir` | `docs/code-index` |
| `regenerateCommand` | `grepdry generate` (shown in error messages) |
| `ticketPattern` | A regex for ticket references to remove from docs, anywhere in the first sentence. Default: `PROJ-123:` at the start, or `(PROJ-123)` anywhere. |
| `limits` | `{ "signature": 200, "doc": 220 }` characters |

Set `GREPDRY_PYTHON` or `GREPDRY_NODE` to use a specific interpreter (see
[Which Python and Node grepdry uses](#which-python-and-node-grepdry-uses)).

## Why grep instead of embeddings?

grep needs no setup, and an agent can retry with different words until it finds something.

We tried this on 24 real duplicates from a private production monorepo with about 7,500 index
entries. For each one, we hid the duplicate and described what its author had needed:

| Method | Existing code in the top 5 |
|---|---|
| Agent using grep on the index | 23 of 24 |
| Embedding search (best of two local models) | 19 of 24 |
| BM25 keyword search | 13 of 24 |

Read this as "grep is enough", not "grep beats embeddings". The agent could search several
times and judge the results, while the other methods only ranked one query. It is also a small
sample from one repo that we can't publish. And every agent was told to search, so it doesn't
show how often agents search on their own.

To run a similar test on your own code, see [Testing whether the index helps](docs/evaluating.md).

## More

- [Design decisions](docs/design.md)
- [Finding duplicates you already have](docs/finding-duplicates.md)
- [Testing whether the index helps](docs/evaluating.md)

## Author

Created by [Michael Riffle](https://github.com/rifflock) to help engineers get better results from
coding agents. Issues and pull requests are welcome.

## License

[MIT](LICENSE). The binary includes the TypeScript parser, under the Apache License 2.0. See
[THIRD_PARTY_LICENSES](THIRD_PARTY_LICENSES).
