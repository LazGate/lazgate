import { describe, expect, it } from "vitest";
import { auditDetails, auditEntityURL } from "./auditModel";

describe("audit presentation", () => {
  it("formats structured details and preserves legacy text", () => {
    expect(auditDetails('{"n":1}')).toBe('{\n  "n": 1\n}');
    expect(auditDetails("plain text")).toBe("plain text");
    expect(auditDetails()).toBe("");
  });
  it("links only supported entities and escapes identifiers", () => {
    expect(auditEntityURL("user", "a/b")).toBe("/user/a%2Fb");
    expect(auditEntityURL("node", "n")).toBe("/nodes/n");
    expect(auditEntityURL("policy_tag", "p")).toBeUndefined();
  });
});
