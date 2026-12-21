# Testing whether the index helps

This test checks whether agents find existing code by searching the index, and whether
something you changed made them better at it. Changes worth testing include adding doc
comments, changing `exclude`, or upgrading grepdry.

You describe a few needs in plain words, give them to fresh agents that can only see the
index, and count how often the existing code turns up in their answers. You can compare the
index at two or more commits. The agents don't know which commit they're searching, or which
answers count.

## 1. Write the needs

A need is something a developer wanted, written without the existing code's name, plus the
entries that should turn up for it:

```json
[
  {
    "id": "N1",
    "need": "Show a temporary notification message to the user",
    "targets": [
      { "path": "hooks/use-toast.ts", "name": "toast" },
      { "path": "hooks/use-toast.ts", "name": "useToast" }
    ]
  }
]
```

- `targets` are index entries: the path, and the name as it appears in the signature. List
  every copy, if the code exists more than once.
- A path matches if the agent's path ends with it, so `utils/format.ts` matches
  `web/src/utils/format.ts`.

**Pick needs an agent could miss.** A capable agent adds conventional names to its
searches: asked for a "notification", it also tries `toast`. When your code uses the names
anyone would guess, agents find it with or without doc comments, and the test can't tell the
indexes apart. In a small Next.js app with about 75 function entries, agents found 12 of 12
needs both before and after the duplicate code was documented.

The best needs come from real duplicates in your git history, where the author wrote new code
because they didn't find the old (see [Finding duplicates you already have](finding-duplicates.md)).
Describe what that author needed, as they would have put it. Ten to twenty needs is enough.

## 2. Build the sandboxes

```sh
python3 scripts/eval/prepare.py --repo path/to/your-repo --needs needs.json --out /tmp/grepdry-eval \
  <commit-before> <commit-after>
```

For each commit this writes a folder holding only the index at that commit and a
`prompt.md` with the needs and none of the targets. The folders get letters in random order;
`key.json` says which is which. Put the output outside any repository, so an agent started
there doesn't load the repo's agent instructions.

## 3. Run the agents

Start a fresh agent in each folder with that folder's `prompt.md`, and save its reply as
`<letter>-<run>.json`. Run each folder two or three times; answers vary between runs.

With Claude Code, this limits the agent to `grep`, `cut` and `wc`:

```sh
cd /tmp/grepdry-eval
for dir in */; do
  label=${dir%/}
  for run in 1 2; do
    (cd "$label" && claude -p "$(cat prompt.md)" --tools Bash \
      --allowedTools "Bash(grep:*)" "Bash(cut:*)" "Bash(wc:*)" < /dev/null) > "$label-$run.json"
  done
done
```

Your own user-level instructions, such as `~/.claude/CLAUDE.md`, still load. Any agent that
can run shell commands works, as long as you tell it to stay in the folder and start it with
no memory of your code.

## 4. Score the answers

```sh
python3 scripts/eval/score.py --needs needs.json --key /tmp/grepdry-eval/key.json /tmp/grepdry-eval/*-*.json
```

The output looks like this (example numbers):

```
commit                   run               found  every copy
abc1234                  B-1.json          7/12       3/12
abc1234                  B-2.json          8/12       3/12
def5678                  A-1.json         11/12       9/12
def5678                  A-2.json         11/12      10/12
```

- **found:** one of the need's targets is in the agent's top 5.
- **every copy:** all of the need's targets are in the top 5. This matters when code exists
  more than once, because the agent should see every copy before it picks one.

Add `--detail` to see each need's answer.

## Reading the result

- If every commit scores close to the maximum, your needs are too easy to tell the indexes
  apart. Replace the needs whose code has conventional names.
- A small difference across two runs is noise. Run more times, or add needs, before you trust
  it.
- The test assumes the agent searches. It can't tell you how often agents search when nobody
  tells them to; for that, count new duplicates in pull requests over time.
