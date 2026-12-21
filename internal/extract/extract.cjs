// Prints one JSON line per exported function, hook, component and class in the files
// named on stdin.
"use strict";
const fs = require("node:fs");
const { posix } = require("node:path");
const ts = require("./typescript.cjs");

const WRAPPERS = new Set(["forwardRef", "memo", "cache", "observer"]);
const DIRECTIVE = /^\/\/\s*(eslint|@ts-|prettier-ignore|biome-ignore|istanbul|c8 |v8 |#region|#endregion|\/)/;
const FILE_TAGS = new Set(["file", "fileoverview", "license", "packageDocumentation", "module"]);

/** Returns the source of a node without its comments. */
function textOf(node, sf) {
  return node
    .getText(sf)
    .replace(/\/\*[\s\S]*?\*\//g, "")
    .replace(/(^|\s)\/\/.*$/gm, "$1");
}

/** Returns type parameters as written, such as `<T extends string>`, or "". */
function typeParams(node, sf) {
  return node.typeParameters?.length
    ? `<${node.typeParameters.map((p) => textOf(p, sf)).join(", ")}>`
    : "";
}

/** Returns a statement's doc: its last described JSDoc block, else the // run above it. */
function docOf(stmt, sf) {
  for (const block of [...(stmt.jsDoc ?? [])].reverse()) {
    if (block.tags?.some((t) => FILE_TAGS.has(t.tagName.text))) continue;
    let text = ts.getTextOfJSDocComment(block.comment)?.trim() ?? "";
    // The index shows @deprecated, so agents know which of two copies to use.
    const deprecated = block.tags?.find((t) => t.tagName.text === "deprecated");
    if (deprecated) text += `\n\n@deprecated ${ts.getTextOfJSDocComment(deprecated.comment)?.trim() ?? ""}`;
    // {@link target} reads as its target, and {@link target|label} as its label.
    if (text) return text.trim().replace(/\{@link(?:code|plain)?\s+([^\s|}]+)(?:[\s|]+([^}]*))?\}/g, (_, target, label) => label?.trim() || target);
  }
  const src = sf.text;
  const lines = [];
  let below = stmt.getStart(sf);
  for (const c of (ts.getLeadingCommentRanges(src, stmt.getFullStart()) ?? []).reverse()) {
    const gap = src.slice(c.end, below);
    if (c.kind !== ts.SyntaxKind.SingleLineCommentTrivia || (gap.match(/\n/g) ?? []).length !== 1) break;
    const text = src.slice(c.pos, c.end);
    if (!DIRECTIVE.test(text)) lines.unshift(text.slice(2).trim());
    below = c.pos;
  }
  return lines.join("\n");
}

/** Strips parentheses, `as`, `satisfies` and known wrapper calls such as memo(). */
function unwrap(expr) {
  let wrapped = false;
  for (let depth = 0; expr && depth < 8; depth++) {
    if (
      ts.isParenthesizedExpression(expr) ||
      ts.isAsExpression(expr) ||
      ts.isSatisfiesExpression(expr) ||
      ts.isNonNullExpression(expr)
    ) {
      expr = expr.expression;
    } else if (ts.isCallExpression(expr)) {
      const callee = ts.isPropertyAccessExpression(expr.expression) ? expr.expression.name : expr.expression;
      if (!ts.isIdentifier(callee) || !WRAPPERS.has(callee.text) || !expr.arguments.length) break;
      wrapped = callee.text !== "cache";
      expr = expr.arguments[0];
    } else break;
  }
  return { expr, wrapped };
}

/** Returns the entries for one source file. */
function extract(path, text) {
  // Reading the text of a {@link} tag needs parent nodes, hence the final argument.
  const sf = ts.createSourceFile(path, text, ts.ScriptTarget.Latest, true);
  const jsx = /\.[jt]sx$/.test(path);
  const locals = new Map(); // name -> { stmt, node, declaration? }
  const exported = []; // { name, local } with local a value from the map above
  const reexports = [];

  const hasModifier = (node, kind) => node.modifiers?.some((m) => m.kind === kind);

  for (const stmt of sf.statements) {
    const isExport = hasModifier(stmt, ts.SyntaxKind.ExportKeyword);
    const declared = [];
    if (ts.isFunctionDeclaration(stmt) || ts.isClassDeclaration(stmt)) {
      if (!stmt.name) continue; // an anonymous default export has nothing to search for
      const earlier = locals.get(stmt.name.text);
      const doc = docOf(stmt, sf) || (earlier?.overload ? earlier.doc : "");
      const overload = ts.isFunctionDeclaration(stmt) && !stmt.body;
      declared.push([stmt.name.text, { node: stmt, doc, overload }]);
    } else if (ts.isVariableStatement(stmt)) {
      const isConst = (stmt.declarationList.flags & ts.NodeFlags.Const) !== 0;
      for (const d of stmt.declarationList.declarations) {
        if (ts.isIdentifier(d.name) && d.initializer)
          declared.push([d.name.text, { node: d.initializer, type: d.type, doc: docOf(stmt, sf), isConst }]);
      }
    }
    for (const [name, local] of declared) {
      locals.set(name, local);
      if (isExport) exported.push({ name, local: name });
    }
    if (ts.isExportDeclaration(stmt) && stmt.moduleSpecifier && !stmt.isTypeOnly && stmt.exportClause?.elements) {
      // export { X as Y } from "./m": Y is the name the rest of the code is meant to use.
      for (const el of stmt.exportClause.elements) {
        const original = el.propertyName?.text;
        if (el.isTypeOnly || !original || original === el.name.text || el.name.text === "default") continue;
        reexports.push({ name: el.name.text, original, from: stmt.moduleSpecifier.text, doc: docOf(stmt, sf), path });
      }
    } else if (ts.isExportDeclaration(stmt) && !stmt.moduleSpecifier && !stmt.isTypeOnly && stmt.exportClause?.elements) {
      for (const el of stmt.exportClause.elements) {
        const local = (el.propertyName ?? el.name).text;
        exported.push({ name: el.name.text === "default" ? local : el.name.text, local });
      }
    } else if (ts.isExportAssignment(stmt)) {
      const { expr } = unwrap(stmt.expression);
      if (expr && ts.isIdentifier(expr)) exported.push({ name: expr.text, local: expr.text });
    }
  }

  const entries = [];
  for (const { name, local } of exported) {
    const found = locals.get(local);
    if (!found || found.overload) continue;
    let { node, type, doc } = found;
    let wrapped = false;
    if (!ts.isFunctionDeclaration(node) && !ts.isClassLike(node)) {
      ({ expr: node, wrapped } = unwrap(node));
      if (wrapped && node && ts.isIdentifier(node) && locals.has(node.text)) {
        const inner = locals.get(node.text); // memo(Local): describe the local
        doc ||= inner.doc;
        type ??= inner.type;
        node = ts.isFunctionDeclaration(inner.node) ? inner.node : unwrap(inner.node).expr;
      }
    }
    const isHook = /^use[A-Z0-9]/.test(name);
    let kind = isHook ? "hook" : wrapped || (jsx && /^[A-Z]/.test(name)) ? "component" : "function";
    let sig;
    if (ts.isClassLike(node)) {
      const heritage = (node.heritageClauses ?? []).map((h) => " " + textOf(h, sf)).join("");
      if (ENTRYPOINTS.test(heritage)) continue; // the platform calls these, not other code
      kind = /^ extends (React\.)?(Pure)?Component\b/.test(heritage) ? "component" : "class";
      sig = `class ${name}${typeParams(node, sf)}${heritage}`;
      if (kind === "class") entries.push(...methodsOf(node, name, sf));
    } else if (ts.isFunctionDeclaration(node) || ts.isArrowFunction(node) || ts.isFunctionExpression(node)) {
      const params = `${typeParams(node, sf)}(${node.parameters.map((p) => textOf(p, sf)).join(", ")})`;
      const returns = node.type ? `: ${textOf(node.type, sf)}` : "";
      const async = hasModifier(node, ts.SyntaxKind.AsyncKeyword) ? "async " : "";
      const annotated = type && !node.type ? `: ${textOf(type, sf)} =` : "";
      sig = `${async}${name}${annotated ? annotated + " " : ""}${params}${returns}`;
    } else if (isHook && ts.isCallExpression(node)) {
      // A hook built by a factory, such as a store: show the call that builds it.
      const typeArgs = node.typeArguments?.length ? `<${node.typeArguments.map((a) => textOf(a, sf)).join(", ")}>` : "";
      sig = `${name} = ${textOf(node.expression, sf)}${typeArgs}(…)`;
    } else if (found.isConst && isLiteral(node)) {
      kind = "constant";
      const value = textOf(found.node, sf).replace(/\s+/g, " ").slice(0, 400);
      sig = `const ${name}${type ? ": " + textOf(type, sf) : ""} = ${value}`;
    } else continue;
    entries.push({ kind, path, sig, doc, name });
  }
  return { entries, reexports };
}

// Base classes of entry points that a platform such as Cloudflare Workers calls.
const ENTRYPOINTS = /\bextends\s+(WorkerEntrypoint|DurableObject|WorkflowEntrypoint)\b/;

/** Returns the public methods of a class: not private, protected or #private. */
function methodsOf(cls, className, sf) {
  const out = [];
  for (const m of cls.members) {
    if (!ts.isMethodDeclaration(m) || !m.name || ts.isPrivateIdentifier(m.name)) continue;
    if (!(ts.isIdentifier(m.name) || ts.isStringLiteral(m.name))) continue;
    const mods = m.modifiers ?? [];
    if (mods.some((x) => x.kind === ts.SyntaxKind.PrivateKeyword || x.kind === ts.SyntaxKind.ProtectedKeyword)) continue;
    const abstract = mods.some((x) => x.kind === ts.SyntaxKind.AbstractKeyword);
    if (!m.body && !abstract) continue; // an overload signature; the implementation follows
    const async = mods.some((x) => x.kind === ts.SyntaxKind.AsyncKeyword) ? "async " : "";
    const params = `${typeParams(m, sf)}(${m.parameters.map((p) => textOf(p, sf)).join(", ")})`;
    const returns = m.type ? `: ${textOf(m.type, sf)}` : "";
    const name = `${className}.${m.name.text}`;
    out.push({ kind: "method", path: sf.fileName, sig: `${async}${name}${params}${returns}`, doc: docOf(m, sf), name });
  }
  return out;
}

/** Whether an expression is a literal value: what a constant is, not code. */
function isLiteral(expr) {
  if (!expr) return false;
  if (ts.isCallExpression(expr) && textOf(expr.expression, expr.getSourceFile()) === "Object.freeze")
    return isLiteral(unwrap(expr.arguments[0]).expr);
  if (ts.isPrefixUnaryExpression(expr)) return ts.isNumericLiteral(expr.operand);
  return (
    ts.isArrayLiteralExpression(expr) ||
    ts.isObjectLiteralExpression(expr) ||
    ts.isStringLiteral(expr) ||
    ts.isNoSubstitutionTemplateLiteral(expr) ||
    ts.isNumericLiteral(expr) ||
    ts.isBigIntLiteral(expr) ||
    expr.kind === ts.SyntaxKind.TrueKeyword ||
    expr.kind === ts.SyntaxKind.FalseKeyword
  );
}

const EXTENSIONS = [".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs"];

/** Finds the indexed file a relative import such as "./sheet" or "./sheet.js" names. */
function resolveImport(from, spec, known) {
  if (!spec.startsWith(".")) return null;
  const base = posix.join(posix.dirname(from), spec);
  const stem = base.replace(/\.[cm]?[jt]sx?$/, "");
  for (const c of [base, ...EXTENSIONS.map((e) => stem + e), ...EXTENSIONS.map((e) => `${stem}/index${e}`)])
    if (known.has(c)) return c;
  return null;
}

/** Turns `export { X as Y } from "./m"` into an entry for Y, described as X is. */
function reexportEntry(re, byPath) {
  const target = byPath.get(resolveImport(re.path, re.from, byPath) ?? "")?.find((e) => e.name === re.original);
  if (target) {
    const escaped = re.original.replace(/[$]/g, "\\$&");
    const sig = target.sig.replace(new RegExp(`(^|\\s)${escaped}(?=[<(:= ]|$)`), `$1${re.name}`);
    return { kind: target.kind, path: re.path, sig, doc: target.doc || re.doc };
  }
  const kind = /^use[A-Z0-9]/.test(re.name) ? "hook" : /^[A-Z]/.test(re.name) && /x$/.test(re.path) ? "component" : "function";
  return { kind, path: re.path, sig: `${re.name} = ${re.original} from "${re.from}"`, doc: re.doc };
}

const errors = [];
const byPath = new Map(); // path -> entries
const reexports = [];
for (const path of fs.readFileSync(0, "utf8").split("\0").filter(Boolean)) {
  try {
    const found = extract(path, fs.readFileSync(path, "utf8"));
    byPath.set(path, found.entries);
    reexports.push(...found.reexports);
  } catch (err) {
    errors.push(`${path}: ${err.message}`);
  }
}
const out = [];
for (const entries of byPath.values())
  for (const { kind, path, sig, doc } of entries) out.push(JSON.stringify({ kind, path, sig, doc }) + "\n");
for (const re of reexports) out.push(JSON.stringify(reexportEntry(re, byPath)) + "\n");
if (errors.length) {
  fs.writeSync(2, errors.join("\n") + "\n");
  process.exitCode = 1;
} else process.stdout.write(out.join(""));
