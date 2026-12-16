import { describe, expect, it } from "vitest";
import { collectionPath } from "./product-collection";

const id = "12345678-1234-4234-8234-123456789abc";
const draft = `items/${id}/adopted/9007199254740993/shein-preview/draft`;
const routes = [
  ["GET", "batches", "batches"],
  ["GET", `batches/${id}`, "batch"],
  ["GET", `batches/${id}/items`, "items"],
  ["GET", "own-products", "own"],
  ["GET", `items/${id}`, "detail"],
  ["GET", `items/${id}/history`, "history"],
  ["GET", `items/${id}/history/9007199254740993`, "history-detail"],
  ["GET", `items/${id}/adopted/9007199254740993/shein-preview`, "adopted-shein-preview"],
  ["GET", draft, "adopted-shein-draft"],
  ["POST", draft, "save-adopted-shein-draft"],
  ["GET", `by-key/${id}`, "operation"],
  ["POST", "commands", "command"],
  ["POST", "imports/preview", "import-preview"],
  ["GET", "imports/template", "import-template"],
  ["POST", "media", "media-upload"],
  ["GET", `media/${"a".repeat(64)}`, "media-read"],
] as const;

describe("collection route contract", () => {
  it.each(routes)("%s %s stays bound to %s", (method, suffix, name) => {
    const path = ["collections", ...suffix.split("/")];
    expect(collectionPath(method, path)).toBe(name);
    const other = method === "GET" ? "POST" : "GET";
    expect(collectionPath(other, path)).toBe(routes.find(([verb, target]) => verb === other && target === suffix)?.[2] ?? null);
    expect(collectionPath("PATCH", path)).toBeNull();
    expect(collectionPath(method, [...path, "extra"])).toBeNull();
    expect(collectionPath(method, ["other", ...path.slice(1)])).toBeNull();
  });

  it.each([
    ["GET", "items/not-a-uuid"],
    ["GET", `batches/not-a-uuid/items`],
    ["GET", `items/${id}/history/01`],
    ["POST", `items/${id}/adopted/9223372036854775808/shein-preview/draft`],
    ["GET", `media/${"A".repeat(64)}`],
  ])("rejects invalid identifiers for %s %s", (method, suffix) => {
    expect(collectionPath(method, ["collections", ...suffix.split("/")])).toBeNull();
  });
});
