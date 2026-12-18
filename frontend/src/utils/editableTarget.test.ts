import { describe, expect, it } from "vitest";
import { isEditableTarget } from "./editableTarget.ts";

function element(html: string): HTMLElement {
  const host = document.createElement("div");
  host.innerHTML = html;
  return host.firstElementChild as HTMLElement;
}

describe("isEditableTarget", () => {
  it("treats text-like inputs, textareas, selects, and contenteditable as editable", () => {
    expect(isEditableTarget(element("<input type=\"text\">"))).toBe(true);
    expect(isEditableTarget(element("<input>"))).toBe(true);
    expect(isEditableTarget(element("<input type=\"password\">"))).toBe(true);
    expect(isEditableTarget(element("<input type=\"number\">"))).toBe(true);
    expect(isEditableTarget(element("<textarea></textarea>"))).toBe(true);
    expect(isEditableTarget(element("<select><option>a</option></select>"))).toBe(true);
    expect(isEditableTarget(element("<div contenteditable=\"true\">x</div>"))).toBe(true);
  });

  it("treats a child of a contenteditable element as editable", () => {
    const editable = element("<div contenteditable=\"true\"><span>x</span></div>");
    expect(isEditableTarget(editable.firstElementChild)).toBe(true);
  });

  it("does not treat buttons or non-text inputs as editable", () => {
    expect(isEditableTarget(element("<button type=\"button\">Create</button>"))).toBe(false);
    expect(isEditableTarget(element("<input type=\"checkbox\">"))).toBe(false);
    expect(isEditableTarget(element("<input type=\"radio\">"))).toBe(false);
    expect(isEditableTarget(element("<input type=\"range\">"))).toBe(false);
  });

  it("does not treat non-element targets as editable", () => {
    expect(isEditableTarget(null)).toBe(false);
    expect(isEditableTarget(document.createElement("div"))).toBe(false);
    expect(isEditableTarget(document)).toBe(false);
  });
});
