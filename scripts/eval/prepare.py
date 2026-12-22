#!/usr/bin/env python3
"""Builds blind sandboxes for comparing the code index at two or more commits.

Usage: prepare.py --repo PATH --needs needs.json --out DIR COMMIT [COMMIT ...]

For each commit, writes DIR/<label>/code-index/*.txt (the index as it was at that commit)
and DIR/<label>/prompt.md (the needs, without their targets). Labels are letters assigned
in random order, so whoever runs the agents can't tell which commit is which.
DIR/key.json maps labels to commits; keep it away from the agents.
"""
import argparse, json, os, random, string, subprocess, sys

HERE = os.path.dirname(os.path.abspath(__file__))


def git(repo, *args):
    return subprocess.run(["git", "-C", repo, *args], check=True, capture_output=True, text=True).stdout


def out_dir(repo, commit):
    try:
        return json.loads(git(repo, "show", f"{commit}:grepdry.json")).get("outDir", "docs/code-index")
    except subprocess.CalledProcessError:
        return "docs/code-index"


def main():
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--repo", required=True)
    p.add_argument("--needs", required=True)
    p.add_argument("--out", required=True)
    p.add_argument("commits", nargs="+")
    a = p.parse_args()
    if len(a.commits) > 26:
        sys.exit("at most 26 commits")
    if os.path.exists(a.out) and os.listdir(a.out):
        sys.exit(f"{a.out} is not empty")

    needs = json.load(open(a.needs))
    needs_text = "\n".join(f'{n["id"]}: {n["need"]}' for n in needs)
    template = open(os.path.join(HERE, "prompt.md")).read()
    labels = random.sample(string.ascii_uppercase[: len(a.commits)], len(a.commits))
    key = {}

    for label, commit in zip(labels, a.commits):
        try:
            sha = git(a.repo, "rev-parse", "--verify", f"{commit}^{{commit}}").strip()
        except subprocess.CalledProcessError:
            sys.exit(f"{commit}: not a commit in {a.repo}")
        src = out_dir(a.repo, sha)
        names = [n for n in git(a.repo, "ls-tree", "--name-only", f"{sha}:{src}").split() if n.endswith(".txt")]
        if not names:
            sys.exit(f"{commit}: no index files in {src}")
        dest = os.path.join(a.out, label, "code-index")
        os.makedirs(dest)
        files = []
        for name in sorted(names):
            text = git(a.repo, "show", f"{sha}:{src}/{name}")
            open(os.path.join(dest, name), "w").write(text)
            first = text.splitlines()[0] if text else ""
            desc = first.removeprefix("# grepdry index:").strip() if first.startswith("# grepdry index:") else ""
            files.append(f"- code-index/{name}" + (f": {desc}" if desc else ""))
        prompt = template.replace("{{files}}", "\n".join(files)).replace("{{needs}}", needs_text)
        open(os.path.join(a.out, label, "prompt.md"), "w").write(prompt)
        key[label] = {"commit": commit, "sha": sha}

    json.dump(dict(sorted(key.items())), open(os.path.join(a.out, "key.json"), "w"), indent=2)
    print(f"Wrote {len(labels)} sandboxes to {a.out}: {', '.join(sorted(labels))}")


if __name__ == "__main__":
    main()
