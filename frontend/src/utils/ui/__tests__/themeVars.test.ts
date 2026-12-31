import { describe, expect, it } from "vitest";
import { getThemeVar, removeThemeVar, setThemeVar } from "../themeVars.ts";

const source = `:root {
  --borderRadius: 1em;
  /* accent */
  --primaryColor: #00796b !important
}

.listing-item:hover {
  color: red;
}
`;

describe("themeVars", () => {
  it("reads values without !important", () => {
    expect(getThemeVar(source, ":root", "--primaryColor")).toBe("#00796b");
    expect(getThemeVar(source, ".dark-mode", "--primaryColor")).toBeUndefined();
  });

  it("ignores commented declarations", () => {
    expect(getThemeVar(":root { /* --borderWidth: 4px; */ }", ":root", "--borderWidth")).toBeUndefined();
  });

  it("replaces a value and keeps the rest", () => {
    expect(setThemeVar(source, ":root", "--borderRadius", "2px")).toBe(source.replace("1em", "2px"));
  });

  it("appends to a rule without a trailing semicolon", () => {
    const next = setThemeVar(source, ":root", "--borderWidth", "4px");
    expect(next).toContain("#00796b !important;\n  --borderWidth: 4px;\n}");
    expect(getThemeVar(next, ":root", "--primaryColor")).toBe("#00796b");
  });

  it("puts a new :root before and a new .dark-mode after other rules", () => {
    const dark = setThemeVar(".card {\n  color: red;\n}\n", ".dark-mode", "--background", "#000000");
    const both = setThemeVar(dark, ":root", "--background", "#ffffff");
    expect(both.indexOf(":root")).toBeLessThan(both.indexOf(".card"));
    expect(both.indexOf(".card")).toBeLessThan(both.indexOf(".dark-mode"));
  });

  it("removes a declaration and then the empty rule", () => {
    const added = setThemeVar(source, ".dark-mode", "--background", "#000000");
    expect(removeThemeVar(added, ".dark-mode", "--background").trim()).toBe(source.trim());
  });

  it("leaves rules inside at-rules alone", () => {
    const nested = "@media print { :root { --red: blue; } }\n";
    expect(removeThemeVar(nested, ":root", "--red")).toBe(nested);
  });
});
