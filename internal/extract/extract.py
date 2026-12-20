"""Prints one JSON line per top-level function and class in the files named on stdin."""

import ast
import io
import json
import re
import sys
import tokenize

DIRECTIVE = re.compile(r"#\s*(noqa|type:|pylint:|pyright:|mypy:|ruff:|fmt:|isort:|pragma:|!|-\*-)", re.I)


def signature(lines, node):
    """Returns the declaration header as written, without comments or the final colon.

    Slicing the source, rather than using ast.unparse, keeps the output the same on
    every Python version.
    """
    start = node.lineno - 1
    reader = iter(lines[start:]).__next__
    depth, comments, end = 0, [], None
    for tok in tokenize.generate_tokens(reader):
        if tok.type == tokenize.COMMENT:
            comments.append((tok.start, tok.end))
        elif tok.type == tokenize.OP:
            if tok.string in "([{":
                depth += 1
            elif tok.string in ")]}":
                depth -= 1
            elif tok.string == ":" and depth == 0:
                end = tok.start
                break
    header = lines[start : start + end[0]]
    header[-1] = header[-1][: end[1]]
    for (row, left), (_, right) in reversed(comments):
        header[row - 1] = header[row - 1][:left].rstrip() + header[row - 1][right:]
    return re.sub(r"^(async\s+)?def\s+", lambda m: "async " if m.group(1) else "", "".join(header))


def comment_above(lines, node):
    """Returns the run of # comments directly above a declaration and its decorators."""
    row = min([node.lineno] + [d.lineno for d in node.decorator_list]) - 2
    found = []
    while row >= 0 and lines[row].startswith("#"):
        if not DIRECTIVE.match(lines[row]):
            found.append(lines[row].lstrip("#").strip())
        row -= 1
    return "\n".join(reversed(found))


def is_overload(node):
    """Whether a function is a typing.overload stub, which the real definition repeats."""
    return any(
        getattr(d, "id", None) == "overload" or getattr(d, "attr", None) == "overload"
        for d in node.decorator_list
    )


def main():
    errors = []
    for path in filter(None, sys.stdin.buffer.read().decode("utf-8").split("\0")):
        try:
            with open(path, "rb") as f:
                raw = f.read()
            tree = ast.parse(raw, path)
            encoding, _ = tokenize.detect_encoding(io.BytesIO(raw).readline)
            text = raw.decode(encoding).replace("\r\n", "\n").replace("\r", "\n")
            lines = io.StringIO(text).readlines()
            for node in tree.body:
                if not isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef, ast.ClassDef)):
                    continue
                if is_overload(node):
                    continue
                entry = {
                    "kind": "class" if isinstance(node, ast.ClassDef) else "function",
                    "path": path,
                    "sig": signature(lines, node),
                    "doc": ast.get_docstring(node) or comment_above(lines, node),
                }
                print(json.dumps(entry))
        except (SyntaxError, ValueError, OSError, tokenize.TokenError) as err:
            errors.append(f"{path}: {err}")
    if errors:
        version = ".".join(map(str, sys.version_info[:3]))
        sys.exit(
            "\n".join(errors)
            + f"\nParsed with Python {version}. If the code needs a newer version, point"
            + " GREPDRY_PYTHON at one; otherwise add the file to the area's \"exclude\"."
        )


main()
