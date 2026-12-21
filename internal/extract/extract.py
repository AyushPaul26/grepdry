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
    return re.sub(r"^(async\s+)?def\s+", lambda m: "async " if m.group(1) else "", "".join(header).lstrip())


def comment_above(lines, node):
    """Returns the run of # comments directly above a declaration and its decorators."""
    row = min([node.lineno] + [d.lineno for d in getattr(node, "decorator_list", [])]) - 2
    found = []
    while row >= 0 and lines[row].lstrip().startswith("#"):
        line = lines[row].strip()
        if not DIRECTIVE.match(line):
            found.append(line.lstrip("#").lstrip(":").strip())  # "#:" documents a constant
        row -= 1
    return "\n".join(reversed(found))


def is_overload(node):
    """Whether a function is a typing.overload stub, which the real definition repeats."""
    return any(
        getattr(d, "id", None) == "overload" or getattr(d, "attr", None) == "overload"
        for d in node.decorator_list
    )


def with_deprecation(node, doc):
    """Adds a note for a @deprecated decorator (PEP 702, or the deprecated package) to a doc."""
    for d in getattr(node, "decorator_list", []):
        func = d.func if isinstance(d, ast.Call) else d
        if (getattr(func, "id", None) or getattr(func, "attr", None)) != "deprecated":
            continue
        args = list(d.args) + [k.value for k in d.keywords if k.arg in ("reason", "message")] if isinstance(d, ast.Call) else []
        msg = next((a.value for a in args if isinstance(a, ast.Constant) and isinstance(a.value, str)), "")
        return f"{doc}\n\n@deprecated {msg}".strip()
    return doc


CONSTANT = re.compile(r"^[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+$|^[A-Z][A-Z0-9]{1,}$")
TYPE_FACTORIES = {"TypeVar", "ParamSpec", "TypeVarTuple", "NewType"}


def constant(lines, node):
    """Returns the source of a public UPPER_CASE module constant, or None.

    TypeVar and its kin are left out: they name types, not values anyone reuses.
    """
    targets = node.targets if isinstance(node, ast.Assign) else [node.target]
    if len(targets) != 1 or not isinstance(targets[0], ast.Name) or not CONSTANT.match(targets[0].id):
        return None
    value = node.value
    if value is None:
        return None
    if isinstance(value, ast.Call):
        func = value.func
        if getattr(func, "id", None) in TYPE_FACTORIES or getattr(func, "attr", None) in TYPE_FACTORIES:
            return None
    text = "".join(lines[node.lineno - 1 : node.end_lineno])
    return text[:400]


def docstring_after(body, i):
    """Returns the string literal right after a statement, which documents it by convention."""
    if i + 1 < len(body):
        nxt = body[i + 1]
        if isinstance(nxt, ast.Expr) and isinstance(nxt.value, ast.Constant) and isinstance(nxt.value.value, str):
            return nxt.value.value
    return ""


SELF = re.compile(r"\((?:self|cls)\s*(?:,\s*|(?=\)))")


def entries(path, tree, lines):
    """Yields the entries of one parsed file."""
    body = tree.body
    for i, node in enumerate(body):
        if isinstance(node, (ast.Assign, ast.AnnAssign)):
            text = constant(lines, node)
            if text is not None:
                doc = comment_above(lines, node) or docstring_after(body, i)
                yield {"kind": "constant", "path": path, "sig": text.strip(), "doc": doc}
            continue
        if not isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef, ast.ClassDef)):
            continue
        if is_overload(node) or node.name == "main":
            continue
        is_class = isinstance(node, ast.ClassDef)
        yield {
            "kind": "class" if is_class else "function",
            "path": path,
            "sig": signature(lines, node),
            "doc": with_deprecation(node, ast.get_docstring(node) or comment_above(lines, node)),
        }
        if not is_class:
            continue
        for member in node.body:
            if not isinstance(member, (ast.FunctionDef, ast.AsyncFunctionDef)):
                continue
            if member.name.startswith("_") or is_overload(member):
                continue
            sig = SELF.sub("(", signature(lines, member), count=1)
            is_async = sig.startswith("async ")
            yield {
                "kind": "method",
                "path": path,
                "sig": ("async " if is_async else "") + node.name + "." + sig[len("async ") if is_async else 0 :],
                "doc": with_deprecation(member, ast.get_docstring(member) or comment_above(lines, member)),
            }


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
            for entry in entries(path, tree, lines):
                print(json.dumps(entry))
        except (SyntaxError, ValueError, OSError, tokenize.TokenError) as err:
            errors.append(f"{path}: {err}")
    if errors:
        sys.exit("\n".join(errors))


main()
