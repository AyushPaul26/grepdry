#!/usr/bin/env python3
"""Scores agents' answers against the needs' targets.

Usage: score.py --needs needs.json --key DIR/key.json ANSWER.json [ANSWER.json ...]

Each answer file is named <label>-<anything>.json, such as A-1.json, and holds the JSON
object an agent replied with. A need is found when one of its targets is in the agent's
top 5; it is fully found when all of its targets are.
"""
import argparse, collections, json, os


def load_answer(path):
    """Reads an agent's reply, ignoring any text or code fence around the JSON object."""
    text = open(path).read()
    start, end = text.find("{"), text.rfind("}")
    if start < 0 or end < start:
        raise SystemExit(f"{path}: no JSON object found")
    return json.loads(text[start : end + 1])


def main():
    p = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    p.add_argument("--needs", required=True)
    p.add_argument("--key", required=True)
    p.add_argument("--detail", action="store_true", help="show each need's result")
    p.add_argument("answers", nargs="+")
    a = p.parse_args()
    needs = json.load(open(a.needs))
    key = json.load(open(a.key))
    by_commit = collections.defaultdict(list)

    for f in a.answers:
        label = os.path.basename(f).split("-", 1)[0].split(".", 1)[0]
        if label not in key:
            raise SystemExit(f"{f}: label {label!r} is not in {a.key}")
        answer = load_answer(f)
        found = full = 0
        detail = []
        for n in needs:
            got = [(e["path"], e["name"]) for e in answer.get(n["id"], [])[:5]]
            hit = [t for t in n["targets"] if any(path.endswith(t["path"]) and name == t["name"] for path, name in got)]
            found += bool(hit)
            full += len(hit) == len(n["targets"])
            detail.append(f'    {n["id"]:5} {len(hit)}/{len(n["targets"])}  {", ".join(name for _, name in got) or "-"}')
        by_commit[key[label]["commit"]].append((os.path.basename(f), found, full, detail))

    total = len(needs)
    print(f"{'commit':24} {'run':14} {'found':>8} {'every copy':>11}")
    for commit, runs in by_commit.items():
        for name, found, full, detail in runs:
            print(f"{commit:24} {name:14} {found:>4}/{total:<3} {full:>6}/{total:<3}")
            if a.detail:
                print("\n".join(detail))


if __name__ == "__main__":
    main()
