// Prints one JSON line per exported function, hook, component and class in the files
// named on stdin.
"use strict";
const fs = require("node:fs");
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
    const text = ts.getTextOfJSDocComment(block.comment)?.trim();
    // {@link target} reads as its target, and {@link target|label} as its label.
    if (text) return text.replace(/\{@link(?:code|plain)?\s+([^\s|}]+)(?:[\s|]+([^}]*))?\}/g, (_, target, label) => label?.trim() || target);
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
      for (const d of stmt.declarationList.declarations) {
        if (ts.isIdentifier(d.name) && d.initializer)
          declared.push([d.name.text, { node: d.initializer, type: d.type, doc: docOf(stmt, sf) }]);
      }
    }
    for (const [name, local] of declared) {
      locals.set(name, local);
      if (isExport) exported.push({ name, local: name });
    }
    if (ts.isExportDeclaration(stmt) && !stmt.moduleSpecifier && !stmt.isTypeOnly && stmt.exportClause?.elements) {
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
      kind = /^ extends (React\.)?(Pure)?Component\b/.test(heritage) ? "component" : "class";
      sig = `class ${name}${typeParams(node, sf)}${heritage}`;
    } else if (ts.isFunctionDeclaration(node) || ts.isArrowFunction(node) || ts.isFunctionExpression(node)) {
      const params = `${typeParams(node, sf)}(${node.parameters.map((p) => textOf(p, sf)).join(", ")})`;
      const returns = node.type ? `: ${textOf(node.type, sf)}` : "";
      const async = hasModifier(node, ts.SyntaxKind.AsyncKeyword) ? "async " : "";
      const annotated = type && !node.type ? `: ${textOf(type, sf)} =` : "";
      sig = `${async}${name}${annotated ? annotated + " " : ""}${params}${returns}`;
    } else if (isHook && ts.isCallExpression(node)) {
      sig = name; // a hook built by a factory, such as a store
    } else continue;
    entries.push({ kind, path, sig, doc });
  }
  return entries;
}

const errors = [];
const out = [];
for (const path of fs.readFileSync(0, "utf8").split("\0").filter(Boolean)) {
  try {
    for (const entry of extract(path, fs.readFileSync(path, "utf8"))) out.push(JSON.stringify(entry) + "\n");
  } catch (err) {
    errors.push(`${path}: ${err.message}`);
  }
}
if (errors.length) {
  fs.writeSync(2, errors.join("\n") + "\n");
  process.exitCode = 1;
} else process.stdout.write(out.join(""));
