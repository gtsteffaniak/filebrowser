export type ThemeScope = ":root" | ".dark-mode";

interface Declaration {
  name: string;
  value: string;
  start: number;
  valueStart: number;
  end: number;
  important: boolean;
  shared: boolean;
  ruleEnd: number;
}

interface Rule {
  start: number;
  bodyStart: number;
  bodyEnd: number;
  shared: boolean;
  declarations: Declaration[];
}

const CSS_TOKEN = /\/\*[\s\S]*?(?:\*\/|$)|"(?:\\[\s\S]|[^"\\\n])*"?|'(?:\\[\s\S]|[^'\\\n])*'?|[()[\]{}:;,]/g;

function maskSource(source: string): { code: string; masked: string } {
  const code = source.replace(CSS_TOKEN, (token) => (token.startsWith("/*") ? " ".repeat(token.length) : token));
  let depth = 0;
  const masked = code.replace(CSS_TOKEN, (token) => {
    if (token.startsWith('"') || token.startsWith("'")) return "_".repeat(token.length);
    if (token === "(" || token === "[") depth++;
    else if (token === ")" || token === "]") depth--;
    else if (depth > 0) return "_";
    return token;
  });
  return { code, masked };
}

function isNested(source: string, index: number): boolean {
  const before = source.slice(0, index);
  return before.split("{").length > before.split("}").length;
}

function findRules(source: string, scope: ThemeScope): Rule[] {
  const rules: Rule[] = [];
  const { code, masked } = maskSource(source);
  for (const match of masked.matchAll(/([^{}]*)\{([^{}]*)\}/g)) {
    const [text, selector = "", body = ""] = match;
    const selectors = selector.split(",").map((entry) => entry.trim());
    if (!selectors.includes(scope) || isNested(masked, match.index)) continue;
    const shared = selectors.length > 1;
    const bodyStart = match.index + selector.length + 1;
    const bodyEnd = match.index + text.length - 1;
    const declarations: Declaration[] = [];
    let offset = bodyStart;
    for (const part of body.split(";")) {
      const colon = part.indexOf(":");
      if (colon >= 0) {
        const raw = code.slice(offset, offset + part.length);
        const rest = raw.slice(colon + 1);
        const priority = part.slice(colon + 1).match(/!\s*important\s*$/i)?.[0] ?? "";
        declarations.push({
          name: raw.slice(0, colon).trim(),
          value: rest.slice(0, rest.length - priority.length).trim(),
          start: offset + raw.length - raw.trimStart().length,
          valueStart: offset + colon + 1 + rest.length - rest.trimStart().length,
          end: offset + raw.trimEnd().length,
          important: priority !== "",
          shared,
          ruleEnd: bodyEnd + 1,
        });
      }
      offset += part.length + 1;
    }
    rules.push({
      start: match.index + selector.length - selector.trimStart().length,
      bodyStart,
      bodyEnd,
      shared,
      declarations,
    });
  }
  return rules;
}

function findDeclarations(source: string, scope: ThemeScope, name: string): Declaration[] {
  return findRules(source, scope)
    .flatMap((rule) => rule.declarations)
    .filter((declaration) => declaration.name === name);
}

// the last !important otherwise the last one
function findWinner(source: string, scope: ThemeScope, name: string): Declaration | undefined {
  const declarations = findDeclarations(source, scope, name);
  return declarations.findLast((declaration) => declaration.important) ?? declarations.at(-1);
}

export function getThemeVar(source: string, scope: ThemeScope, name: string): string | undefined {
  return findWinner(source, scope, name)?.value;
}

export function setThemeVar(
  source: string,
  scope: ThemeScope,
  name: string,
  value: string,
  important = false,
): string {
  const existing = findWinner(source, scope, name);
  const priority = important || !!existing?.important;
  const text = priority ? `${value} !important` : value;
  if (existing && !existing.shared) {
    if (existing.value === value && existing.important === priority) return source;
    return source.slice(0, existing.valueStart) + text + source.slice(existing.end);
  }
  const line = `  ${name}: ${text};\n`;
  const rule = findRules(source, scope)
    .filter((candidate) => !candidate.shared && (!existing || candidate.start > existing.ruleEnd))
    .at(-1);
  if (rule) {
    const body = maskSource(source).masked.slice(rule.bodyStart, rule.bodyEnd).trimEnd();
    const separatorAt = rule.bodyStart + body.length;
    const separator = body && !body.endsWith(";") ? ";" : "";
    const head = source.slice(0, separatorAt) + separator + source.slice(separatorAt, rule.bodyEnd);
    return `${head.trimEnd()}\n${line}${source.slice(rule.bodyEnd)}`;
  }
  const block = `${scope} {\n${line}}\n`;
  if (!source.trim()) return block;
  if (existing && scope === ":root") {
    return `${source.slice(0, existing.ruleEnd)}\n\n${block.trimEnd()}${source.slice(existing.ruleEnd)}`;
  }
  return scope === ":root" ? `${block}\n${source}` : `${source.trimEnd()}\n\n${block}`;
}

export function removeThemeVar(source: string, scope: ThemeScope, name: string): string {
  let next = source;
  for (const declaration of findDeclarations(source, scope, name).toReversed()) {
    const after = next.slice(declaration.end).replace(/^[ \t]*;?[ \t]*\n?/, "");
    next = next.slice(0, declaration.start).replace(/[ \t]+$/, "") + after;
  }
  if (next === source) return source;
  for (const rule of findRules(next, scope).toReversed()) {
    if (next.slice(rule.bodyStart, rule.bodyEnd).trim()) continue;
    next = next.slice(0, rule.start) + next.slice(rule.bodyEnd + 1).replace(/^\n{1,2}/, "");
  }
  return next;
}
